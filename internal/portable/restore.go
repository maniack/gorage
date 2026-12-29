package portable

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"slices"
	"strings"
	"time"

	"filippo.io/age"
	"github.com/jackc/pgx/v5"

	"github.com/maniack/gorage/internal/media"
	"github.com/maniack/gorage/internal/store"
)

var (
	// ErrNewerFormat: the file needs a newer server.
	ErrNewerFormat = errors.New("the file was made by a newer version of gorage; update this server first")
	// ErrBadFile: not an export, damaged, or cut short.
	ErrBadFile = errors.New("not a complete community export")
)

// Restore adds the community in r to this server. People who already have an
// account here keep it as it is. A community that is already here is left
// alone, so running it twice changes nothing.
//
// Nothing is written to the database before the whole file has been read and
// authenticated.
func Restore(ctx context.Context, db *store.DB, blobs *media.Store, keys []age.Identity, r io.Reader) (Summary, error) {
	dec, err := age.Decrypt(r, keys...)
	if err != nil {
		return Summary{}, fmt.Errorf("decrypt: %w", err)
	}
	tr := tar.NewReader(dec)
	doc, err := readDocument(tr)
	if err != nil {
		return Summary{}, err
	}
	var present bool
	if err := db.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM communities WHERE uid = $1)`, doc.Community.UID).Scan(&present); err != nil {
		return Summary{}, fmt.Errorf("look for the community: %w", err)
	}
	if present {
		return Summary{AlreadyPresent: true}, nil
	}

	in := &restorer{blobs: blobs, doc: doc, keys: map[string]string{}}
	committed := false
	defer func() {
		if !committed {
			in.removeBlobs(ctx)
		}
	}()
	if err := in.copyFiles(ctx, tr); err != nil {
		return Summary{}, err
	}
	// The end of the encrypted stream is authenticated only when it is read.
	if _, err := io.Copy(io.Discard, dec); err != nil {
		return Summary{}, fmt.Errorf("%w: %w", ErrBadFile, err)
	}

	err = pgx.BeginFunc(ctx, db.Pool, func(tx pgx.Tx) error {
		in.tx = tx
		return in.insert(ctx)
	})
	if err != nil {
		return Summary{}, fmt.Errorf("restore community: %w", err)
	}
	committed = true
	// Files of listings that were here already are not needed twice.
	in.removeUnused(ctx)
	return in.sum, nil
}

func readDocument(tr *tar.Reader) (Document, error) {
	var doc Document
	h, err := tr.Next()
	if err != nil || h.Name != documentName || h.Size > maxDocument {
		return doc, ErrBadFile
	}
	if err := json.NewDecoder(tr).Decode(&doc); err != nil {
		return doc, fmt.Errorf("%w: %w", ErrBadFile, err)
	}
	if doc.Format > Format {
		return doc, ErrNewerFormat
	}
	if doc.Format < 1 || doc.Community.UID == "" {
		return doc, ErrBadFile
	}
	return doc, nil
}

type restorer struct {
	adopt bool // items of one community may name people others hide
	blobs *media.Store
	tx    pgx.Tx
	doc   Document
	sum   Summary
	// File name in the archive → blob key here; used ones are marked.
	keys map[string]string
	used map[string]bool

	community                            int64
	users, listings, conversation, deals map[string]int64
	existing                             map[string]bool // listings that were here before
}

// copyFiles stores the photos under new keys. Only names the document
// mentions are accepted, and only JPEG images.
func (in *restorer) copyFiles(ctx context.Context, tr *tar.Reader) error {
	prefix := func() string {
		var rnd [12]byte
		_, _ = rand.Read(rnd[:]) // crypto/rand.Read never returns an error
		return hex.EncodeToString(rnd[:])
	}
	want := map[string]string{}
	for _, p := range in.doc.Photos {
		base := "photos/restored/" + prefix()
		for i, size := range []string{"thumb", "full"} {
			want[photoFiles(p.UID)[i]] = base + "/" + size + ".jpg"
		}
	}
	for _, u := range in.doc.Users {
		if u.Avatar {
			want[avatarFile(u.UID)] = "avatars/restored/" + prefix() + ".jpg"
		}
	}
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("%w: %w", ErrBadFile, err)
		}
		key, ok := want[h.Name]
		if !ok || h.Typeflag != tar.TypeReg || h.Size > maxImage {
			return fmt.Errorf("%w: unexpected file %q", ErrBadFile, h.Name)
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrBadFile, err)
		}
		if _, err := jpeg.DecodeConfig(bytes.NewReader(data)); err != nil {
			return fmt.Errorf("%w: %q is not a JPEG image", ErrBadFile, h.Name)
		}
		in.keys[h.Name] = key // before writing, so that a failed write is cleaned up too
		if err := in.blobs.Put(ctx, key, data); err != nil {
			return err
		}
	}
}

func (in *restorer) removeBlobs(ctx context.Context) {
	for _, key := range in.keys {
		_ = in.blobs.Delete(context.WithoutCancel(ctx), key) // an orphan file at worst
	}
}

func (in *restorer) removeUnused(ctx context.Context) {
	for name, key := range in.keys {
		if !in.used[name] {
			_ = in.blobs.Delete(context.WithoutCancel(ctx), key) // an orphan file at worst
		}
	}
}

func (in *restorer) insert(ctx context.Context) error {
	in.used, in.existing = map[string]bool{}, map[string]bool{}
	in.users, in.listings, in.conversation, in.deals = map[string]int64{}, map[string]int64{}, map[string]int64{}, map[string]int64{}
	// Two restores at once would race for the slug and for people's accounts.
	if _, err := in.tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('portable_restore', 0))`); err != nil {
		return fmt.Errorf("lock: %w", err)
	}
	for _, step := range []func(context.Context) error{
		in.insertUsers, in.insertCommunity, in.insertMembers, in.insertListings, in.insertPhotos,
		in.insertConversations, in.insertDeals, in.insertReports, in.insertJournal,
	} {
		if err := step(ctx); err != nil {
			return err
		}
	}
	return nil
}

// id resolves a reference inside the file.
func id(m map[string]int64, kind, uid string) (int64, error) {
	v, ok := m[uid]
	if !ok {
		return 0, fmt.Errorf("%w: unknown %s %q", ErrBadFile, kind, uid)
	}
	return v, nil
}

func optionalID(m map[string]int64, kind string, uid *string) (*int64, error) {
	if uid == nil {
		return nil, nil
	}
	v, err := id(m, kind, *uid)
	return &v, err
}

// insertID runs an INSERT ... ON CONFLICT DO NOTHING RETURNING id; false if
// the row was not inserted.
func (in *restorer) insertID(ctx context.Context, what, sql string, args ...any) (int64, bool, error) {
	var v int64
	err := in.tx.QueryRow(ctx, sql, args...).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("insert %s: %w", what, err)
	}
	return v, true, nil
}

func (in *restorer) exec(ctx context.Context, what, sql string, args ...any) error {
	if _, err := in.tx.Exec(ctx, sql, args...); err != nil {
		return fmt.Errorf("insert %s: %w", what, err)
	}
	return nil
}

func (in *restorer) insertUsers(ctx context.Context) error {
	for _, u := range in.doc.Users {
		// An account with this Telegram id, or the nameless side of a deal
		// that an earlier restore left. bot_started stays false: this
		// server has another bot.
		found, ok, err := in.insertID(ctx, "user", `
			SELECT id FROM users WHERE tg_id = $1 OR (uid = $2 AND ($1::bigint IS NULL OR tg_id IS NULL))
			ORDER BY tg_id NULLS LAST LIMIT 1`, u.TgID, u.UID)
		if err != nil {
			return err
		}
		if ok {
			in.users[u.UID] = found
			// The nameless one turns out to be a member here.
			if u.TgID != nil {
				if err := in.exec(ctx, "user", `
					UPDATE users SET tg_id = $2, tg_username = $3, display_name = $4, name_custom = $5, preferred_currency = $6, language = $7, created_at = $8
					WHERE id = $1 AND tg_id IS NULL`,
					found, u.TgID, u.TgUsername, u.DisplayName, u.NameCustom, u.PreferredCurrency, u.Language, u.CreatedAt); err != nil {
					return err
				}
			}
			continue
		}
		var avatar *string
		if key, ok := in.keys[avatarFile(u.UID)]; ok && u.Avatar {
			avatar = &key
			in.used[avatarFile(u.UID)] = true
		}
		// A uid taken by somebody else's account can only come from a
		// forged file; the constraint then fails the restore.
		created, _, err := in.insertID(ctx, "user", `
			INSERT INTO users (uid, tg_id, tg_username, display_name, name_custom, preferred_currency, language, created_at, avatar_consent, avatar_key)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING id`,
			u.UID, u.TgID, u.TgUsername, u.DisplayName, u.NameCustom, u.PreferredCurrency, u.Language, u.CreatedAt, avatar != nil, avatar)
		if err != nil {
			return err
		}
		in.users[u.UID] = created
	}
	return nil
}

func (in *restorer) insertCommunity(ctx context.Context) error {
	c := in.doc.Community
	by, err := id(in.users, "user", c.CreatedBy)
	if err != nil {
		return err
	}
	slug, err := in.freeSlug(ctx, c.Slug)
	if err != nil {
		return err
	}
	in.community, _, err = in.insertID(ctx, "community", `
		INSERT INTO communities (uid, slug, title, description, invite_policy, invite_quota, created_by, created_at, journal_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING id`,
		c.UID, slug, c.Title, c.Description, c.InvitePolicy, c.InviteQuota, by, c.CreatedAt, c.JournalID)
	return err
}

// freeSlug returns the slug, or the slug with a number if another community
// here has it.
func (in *restorer) freeSlug(ctx context.Context, slug string) (string, error) {
	taken, err := rows[struct {
		Slug string `db:"slug"`
	}](ctx, in.tx, `SELECT slug FROM communities`)
	if err != nil {
		return "", err
	}
	isTaken := func(s string) bool {
		return slices.ContainsFunc(taken, func(t struct {
			Slug string `db:"slug"`
		}) bool {
			return t.Slug == s
		})
	}
	candidate := slug
	for n := 2; isTaken(candidate); n++ {
		suffix := fmt.Sprintf("-%d", n)
		candidate = strings.TrimRight(slug[:min(len(slug), 40-len(suffix))], "-") + suffix
	}
	return candidate, nil
}

func (in *restorer) insertMembers(ctx context.Context) error {
	for _, m := range in.doc.Members {
		user, err := id(in.users, "user", m.User)
		if err != nil {
			return err
		}
		inviter, err := optionalID(in.users, "user", m.InvitedBy)
		if err != nil {
			return err
		}
		if err := in.exec(ctx, "member", `
			INSERT INTO memberships (community_id, user_id, role, status, invited_by, joined_at, suspended_at) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			in.community, user, m.Role, m.Status, inviter, m.JoinedAt, m.SuspendedAt); err != nil {
			return err
		}
		in.sum.Members++
	}
	return nil
}

// publishedAt: files made before it was kept have only the last publication.
func publishedAt(l Listing) *time.Time {
	if l.PublishedAt == nil && l.Status != store.ListingDraft {
		return &l.BumpedAt
	}
	return l.PublishedAt
}

// insertListings: a listing that came with another community is only added to
// this one. Listings for the whole old server become the community's: the
// members of other communities here never were their audience.
func (in *restorer) insertListings(ctx context.Context) error {
	for _, l := range in.doc.Listings {
		seller, err := id(in.users, "user", l.Seller)
		if err != nil {
			return err
		}
		v, inserted, err := in.insertID(ctx, "listing", `
			INSERT INTO listings (uid, seller_id, title, description, category, condition, price_type, price_amount, currency, visibility, status, created_at, updated_at, bumped_at, price_was_shown, published_at, deleted_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8::text::numeric, $9, 'communities', $10, $11, $12, $13, $14, $15, $16) ON CONFLICT (uid) DO NOTHING RETURNING id`,
			l.UID, seller, l.Title, l.Description, l.Category, l.Condition, l.PriceType, l.PriceAmount, l.Currency, l.Status, l.CreatedAt, l.UpdatedAt, l.BumpedAt, l.PriceWasShown, publishedAt(l), l.DeletedAt)
		if err != nil {
			return err
		}
		if !inserted {
			// The seller must be the same person, or a forged file could
			// attach itself to somebody's listing.
			var here int64
			if err := in.tx.QueryRow(ctx, `SELECT id, seller_id FROM listings WHERE uid = $1`, l.UID).Scan(&v, &here); err != nil {
				return fmt.Errorf("find listing: %w", err)
			}
			change, err := in.sameParty(ctx, l.Seller, here)
			if err != nil {
				return err
			}
			if change {
				if err := in.exec(ctx, "listing", `UPDATE listings SET seller_id = $2 WHERE id = $1`, v, seller); err != nil {
					return err
				}
				if err := in.takePlace(ctx, here, seller, `listing_id = $3`, v); err != nil {
					return err
				}
			}
			in.existing[l.UID] = true
		}
		in.listings[l.UID] = v
		// Also for a listing already here: a buyer's item brings it without them.
		for _, h := range l.PastPrices {
			if err := in.exec(ctx, "past price", `
				INSERT INTO listing_price_history (listing_id, price_type, price_amount, currency, replaced_at, shown)
				SELECT $1::bigint, $2::text, $3::text::numeric, $4::text, $5::timestamptz, $6::boolean
				WHERE NOT EXISTS (SELECT 1 FROM listing_price_history WHERE listing_id = $1 AND replaced_at = $5)`,
				v, h.PriceType, h.PriceAmount, h.Currency, h.ReplacedAt, h.Shown); err != nil {
				return err
			}
		}
		if err := in.exec(ctx, "listing community", `INSERT INTO listing_communities (listing_id, community_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, v, in.community); err != nil {
			return err
		}
		in.sum.Listings++
	}
	return nil
}

func (in *restorer) insertPhotos(ctx context.Context) error {
	for _, p := range in.doc.Photos {
		if in.existing[p.Listing] {
			continue
		}
		listing, err := id(in.listings, "listing", p.Listing)
		if err != nil {
			return err
		}
		names := photoFiles(p.UID)
		thumb, full := in.keys[names[0]], in.keys[names[1]]
		if thumb == "" || full == "" {
			in.sum.MissingPhotos++
			continue
		}
		if err := in.exec(ctx, "photo", `
			INSERT INTO listing_photos (uid, listing_id, position, blob_key, width, height, phash, had_exif, camera, taken_at, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
			p.UID, listing, p.Position, strings.TrimSuffix(full, "/full.jpg"), p.Width, p.Height, p.Phash, p.HadExif, p.Camera, p.TakenAt, p.CreatedAt); err != nil {
			return err
		}
		in.used[names[0]], in.used[names[1]] = true, true
		in.sum.Photos++
	}
	return nil
}

func (in *restorer) insertConversations(ctx context.Context) error {
	for _, w := range in.doc.Waitlist {
		listing, err := id(in.listings, "listing", w.Listing)
		if err != nil {
			return err
		}
		user, err := id(in.users, "user", w.User)
		if err != nil {
			return err
		}
		if err := in.exec(ctx, "waitlist", `INSERT INTO waitlist (listing_id, user_id, created_at) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`,
			listing, user, w.CreatedAt); err != nil {
			return err
		}
	}
	for _, c := range in.doc.Conversations {
		listing, err := id(in.listings, "listing", c.Listing)
		if err != nil {
			return err
		}
		buyer, err := id(in.users, "user", c.Buyer)
		if err != nil {
			return err
		}
		v, inserted, err := in.insertID(ctx, "conversation", `
			INSERT INTO conversations (uid, listing_id, buyer_id, created_at, last_message_at) VALUES ($1, $2, $3, $4, $5) ON CONFLICT DO NOTHING RETURNING id`,
			c.UID, listing, buyer, c.CreatedAt, c.LastMessageAt)
		if err != nil {
			return err
		}
		if inserted { // otherwise it came with another community, messages included
			in.conversation[c.UID] = v
			in.sum.Conversations++
		}
	}
	batch := &pgx.Batch{}
	for _, m := range in.doc.Messages {
		conversation, ok := in.conversation[m.Conversation]
		if !ok {
			continue
		}
		author, err := id(in.users, "user", m.Author)
		if err != nil {
			return err
		}
		batch.Queue(`INSERT INTO messages (uid, conversation_id, author_id, body, offer_amount, created_at, read_at, accepted_at, erased_at) VALUES ($1, $2, $3, $4, $5::text::numeric, $6, $7, $8, $9)`,
			m.UID, conversation, author, m.Body, m.OfferAmount, m.CreatedAt, m.ReadAt, m.AcceptedAt, m.ErasedAt)
	}
	if err := in.tx.SendBatch(ctx, batch).Close(); err != nil {
		return fmt.Errorf("insert messages: %w", err)
	}
	return nil
}

func (in *restorer) insertDeals(ctx context.Context) error {
	for _, d := range in.doc.Deals {
		listing, err := id(in.listings, "listing", d.Listing)
		if err != nil {
			return err
		}
		buyer, err := id(in.users, "user", d.Buyer)
		if err != nil {
			return err
		}
		by, err := optionalID(in.users, "user", d.CancelledBy)
		if err != nil {
			return err
		}
		v, inserted, err := in.insertID(ctx, "deal", `
			INSERT INTO deals (uid, listing_id, buyer_id, agreed_price, currency, status, created_at, closed_at, seller_confirmed_at, buyer_confirmed_at, auto_completed, cancelled_by, accepted_price, consent_price, cancelled_for_price, met)
			VALUES ($1, $2, $3, $4::text::numeric, $5, $6, $7, $8, $9, $10, $11, $12, $13::text::numeric, $14::text::numeric, $15, $16) ON CONFLICT DO NOTHING RETURNING id`,
			d.UID, listing, buyer, d.AgreedPrice, d.Currency, d.Status, d.CreatedAt, d.ClosedAt, d.SellerConfirmedAt, d.BuyerConfirmedAt, d.AutoCompleted, by, d.AcceptedPrice, d.ConsentPrice, d.CancelledForPrice, d.Met)
		if err != nil {
			return err
		}
		if inserted { // otherwise it came with another community, reviews included
			in.deals[d.UID] = v
			in.sum.Deals++
		} else if in.adopt {
			if err := in.adoptDeal(ctx, d, buyer); err != nil {
				return err
			}
		}
	}
	for _, r := range in.doc.Reviews {
		deal, ok := in.deals[r.Deal]
		if !ok {
			continue
		}
		author, err := id(in.users, "user", r.Author)
		if err != nil {
			return err
		}
		target, err := id(in.users, "user", r.Target)
		if err != nil {
			return err
		}
		if err := in.exec(ctx, "review", `INSERT INTO reviews (deal_id, author_id, target_id, positive, text, created_at) VALUES ($1, $2, $3, $4, $5, $6)`,
			deal, author, target, r.Positive, r.Text, r.CreatedAt); err != nil {
			return err
		}
	}
	return nil
}

// adoptDeal: the deal came with the other side, who may have been nameless.
func (in *restorer) adoptDeal(ctx context.Context, d Deal, buyer int64) error {
	var v, here int64
	err := in.tx.QueryRow(ctx, `SELECT id, buyer_id FROM deals WHERE uid = $1`, d.UID).Scan(&v, &here)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("find deal: %w", err)
	}
	change, err := in.sameParty(ctx, d.Buyer, here)
	if err != nil || !change {
		return err
	}
	if err := in.exec(ctx, "deal", `UPDATE deals SET buyer_id = $2 WHERE id = $1`, v, buyer); err != nil {
		return err
	}
	return in.takePlace(ctx, here, buyer, `id = $3`, v)
}

func (in *restorer) insertReports(ctx context.Context) error {
	for _, r := range in.doc.Reports {
		reporter, err := id(in.users, "user", r.Reporter)
		if err != nil {
			return err
		}
		targets := in.users
		if r.TargetType == "listing" {
			targets = in.listings
		}
		target, err := id(targets, r.TargetType, r.Target)
		if err != nil {
			return err
		}
		by, err := optionalID(in.users, "user", r.ResolvedBy)
		if err != nil {
			return err
		}
		if err := in.exec(ctx, "report", `
			INSERT INTO reports (uid, reporter_id, target_type, target_id, community_id, reason, status, resolved_by, resolved_at, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) ON CONFLICT DO NOTHING`,
			r.UID, reporter, r.TargetType, target, in.community, r.Reason, r.Status, by, r.ResolvedAt, r.CreatedAt); err != nil {
			return err
		}
	}
	return nil
}

func (in *restorer) insertJournal(ctx context.Context) error {
	for _, e := range in.doc.Journal {
		if err := in.exec(ctx, "journal entry", `
			INSERT INTO mod_journal (community_id, action, reason, target, created_at, prev_hash, hash) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			in.community, e.Action, e.Reason, e.Target, e.CreatedAt, e.PrevHash, e.Hash); err != nil {
			return err
		}
	}
	return nil
}
