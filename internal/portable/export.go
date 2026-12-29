package portable

import (
	"archive/tar"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"filippo.io/age"
	"github.com/jackc/pgx/v5"

	"github.com/maniack/gorage/internal/media"
	"github.com/maniack/gorage/internal/store"
)

// The temporary tables name what belongs to the community once, so that the
// queries below cannot disagree about it.
const (
	// Members' listings published in the community, and those of active
	// members for the whole instance.
	selectListings = `
		CREATE TEMP TABLE px_listings ON COMMIT DROP AS
		SELECT l.id FROM listings l
		JOIN memberships m ON m.community_id = $1 AND m.user_id = l.seller_id
		WHERE EXISTS (SELECT 1 FROM listing_communities lc WHERE lc.listing_id = l.id AND lc.community_id = $1)
		   OR (l.visibility = 'instance' AND m.status = 'active')`
	selectMembers = `
		CREATE TEMP TABLE px_members ON COMMIT DROP AS
		SELECT user_id AS id FROM memberships WHERE community_id = $1
		UNION SELECT created_by FROM communities WHERE id = $1`
	// Buyers from other communities.
	selectOutsiders = `
		CREATE TEMP TABLE px_outsiders ON COMMIT DROP AS
		SELECT DISTINCT d.buyer_id AS id FROM deals d
		WHERE d.listing_id IN (SELECT id FROM px_listings) AND d.buyer_id NOT IN (SELECT id FROM px_members)`
)

type blobSource struct{ name, key string }

// Export writes the community to w, readable only with one of the keys. It
// reads one consistent snapshot; the server may keep running.
func Export(ctx context.Context, db *store.DB, blobs *media.Store, communityID int64, to []age.Recipient, w io.Writer, now time.Time) (Summary, error) {
	doc, files, err := read(ctx, db, communityID)
	if err != nil {
		return Summary{}, err
	}
	doc.Format, doc.ExportedAt = Format, now.UTC()
	sum := Summary{Members: len(doc.Members), Listings: len(doc.Listings), Photos: len(doc.Photos), Conversations: len(doc.Conversations), Deals: len(doc.Deals)}

	enc, err := age.Encrypt(w, to...)
	if err != nil {
		return Summary{}, fmt.Errorf("encrypt: %w", err)
	}
	tw := tar.NewWriter(enc)
	data, err := json.Marshal(doc)
	if err != nil {
		return Summary{}, fmt.Errorf("encode community: %w", err)
	}
	if err := writeEntry(tw, documentName, data, now); err != nil {
		return Summary{}, err
	}
	for _, f := range files {
		data, err := readBlob(ctx, blobs, f.key)
		if errors.Is(err, media.ErrNotFound) {
			// Deleted since the snapshot, or lost earlier: no reason to refuse
			// to save everything else.
			sum.MissingPhotos++
			continue
		}
		if err != nil {
			return Summary{}, err
		}
		if err := writeEntry(tw, f.name, data, now); err != nil {
			return Summary{}, err
		}
	}
	if err := tw.Close(); err != nil {
		return Summary{}, fmt.Errorf("finish archive: %w", err)
	}
	if err := enc.Close(); err != nil {
		return Summary{}, fmt.Errorf("finish encryption: %w", err)
	}
	return sum, nil
}

func writeEntry(tw *tar.Writer, name string, data []byte, now time.Time) error {
	h := &tar.Header{Name: name, Mode: 0o600, Size: int64(len(data)), ModTime: now.UTC().Truncate(time.Second), Typeflag: tar.TypeReg}
	if err := tw.WriteHeader(h); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	if _, err := tw.Write(data); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	return nil
}

func readBlob(ctx context.Context, blobs *media.Store, key string) ([]byte, error) {
	r, _, err := blobs.Open(ctx, key)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("read photo: %w", err)
	}
	return data, nil
}

func read(ctx context.Context, db *store.DB, communityID int64) (Document, []blobSource, error) {
	var doc Document
	// Not read-only: temporary tables are writes to Postgres.
	tx, err := db.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return doc, nil, fmt.Errorf("begin export: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	communities, err := rows[Community](ctx, tx, `
		SELECT c.uid::text, c.slug, c.title, c.description, c.invite_policy, c.invite_quota, u.uid::text AS created_by,
		       c.created_at, coalesce(c.journal_id, c.id) AS journal_id
		FROM communities c JOIN users u ON u.id = c.created_by WHERE c.id = $1`, communityID)
	if err != nil {
		return doc, nil, err
	}
	if len(communities) == 0 {
		return doc, nil, store.ErrNotFound
	}
	doc.Community = communities[0]
	for _, q := range []string{selectListings, selectMembers} {
		if _, err := tx.Exec(ctx, q, communityID); err != nil {
			return doc, nil, fmt.Errorf("select community data: %w", err)
		}
	}
	if _, err := tx.Exec(ctx, selectOutsiders); err != nil {
		return doc, nil, fmt.Errorf("select community data: %w", err)
	}

	steps := []func() error{
		load(ctx, tx, &doc.Users, `
			SELECT uid::text, tg_id, tg_username, display_name, name_custom, preferred_currency::text, language, created_at,
			       (avatar_consent AND avatar_key IS NOT NULL) AS avatar
			FROM users WHERE id IN (SELECT id FROM px_members)
			UNION ALL
			SELECT uid::text, NULL, NULL, $1, false, NULL, 'en', date_trunc('month', created_at), false
			FROM users WHERE id IN (SELECT id FROM px_outsiders)
			ORDER BY 1`, AnonymousName),
		// A ban on this server becomes a suspension: bans do not travel.
		load(ctx, tx, &doc.Members, `
			SELECT u.uid::text AS "user", m.role, CASE WHEN u.banned_at IS NULL THEN m.status ELSE 'suspended' END AS status,
			       i.uid::text AS invited_by, m.joined_at, coalesce(m.suspended_at, u.banned_at) AS suspended_at
			FROM memberships m JOIN users u ON u.id = m.user_id
			LEFT JOIN users i ON i.id = m.invited_by AND i.id IN (SELECT id FROM px_members)
			WHERE m.community_id = $1 ORDER BY m.joined_at, u.uid`, communityID),
		load(ctx, tx, &doc.Listings, `
			SELECT l.uid::text, u.uid::text AS seller, l.title, l.description, l.category, l.condition, l.price_type,
			       l.price_amount::text, l.currency::text, l.status, l.created_at, l.updated_at, l.bumped_at, l.published_at, l.deleted_at, l.price_was_shown,
			       (SELECT jsonb_agg(jsonb_build_object('price_type', h.price_type, 'price_amount', h.price_amount::text, 'currency', h.currency::text,
			               'replaced_at', h.replaced_at, 'shown', h.shown) ORDER BY h.replaced_at, h.id)
			        FROM listing_price_history h WHERE h.listing_id = l.id) AS past_prices
			FROM listings l JOIN users u ON u.id = l.seller_id
			WHERE l.id IN (SELECT id FROM px_listings) ORDER BY l.id`),
		load(ctx, tx, &doc.Photos, `
			SELECT p.uid::text, l.uid::text AS listing, p.position, p.width, p.height, p.phash, p.had_exif, p.camera, p.taken_at, p.created_at
			FROM listing_photos p JOIN listings l ON l.id = p.listing_id
			WHERE l.id IN (SELECT id FROM px_listings) ORDER BY l.id, p.position`),
		load(ctx, tx, &doc.Waitlist, `
			SELECT l.uid::text AS listing, u.uid::text AS "user", w.created_at
			FROM waitlist w JOIN listings l ON l.id = w.listing_id JOIN users u ON u.id = w.user_id
			WHERE l.id IN (SELECT id FROM px_listings) AND u.id IN (SELECT id FROM px_members) ORDER BY w.created_at, u.uid`),
		// Not with outsiders: their words are not this community's to take.
		load(ctx, tx, &doc.Conversations, `
			SELECT c.uid::text, l.uid::text AS listing, u.uid::text AS buyer, c.created_at, c.last_message_at
			FROM conversations c JOIN listings l ON l.id = c.listing_id JOIN users u ON u.id = c.buyer_id
			WHERE l.id IN (SELECT id FROM px_listings) AND u.id IN (SELECT id FROM px_members) ORDER BY c.id`),
		load(ctx, tx, &doc.Messages, `
			SELECT m.uid::text, c.uid::text AS conversation, u.uid::text AS author, m.body, m.offer_amount::text, m.created_at, m.read_at, m.accepted_at, m.erased_at
			FROM messages m JOIN conversations c ON c.id = m.conversation_id JOIN users u ON u.id = m.author_id
			WHERE c.listing_id IN (SELECT id FROM px_listings) AND c.buyer_id IN (SELECT id FROM px_members) ORDER BY m.id`),
		load(ctx, tx, &doc.Deals, `
			SELECT d.uid::text, l.uid::text AS listing, u.uid::text AS buyer, d.agreed_price::text, d.accepted_price::text, d.consent_price::text, d.cancelled_for_price, d.currency::text, d.status, d.created_at,
			       d.closed_at, d.seller_confirmed_at, d.buyer_confirmed_at, d.auto_completed, d.met, x.uid::text AS cancelled_by
			FROM deals d JOIN listings l ON l.id = d.listing_id JOIN users u ON u.id = d.buyer_id LEFT JOIN users x ON x.id = d.cancelled_by
			WHERE l.id IN (SELECT id FROM px_listings) ORDER BY d.id`),
		load(ctx, tx, &doc.Reviews, `
			SELECT d.uid::text AS deal, a.uid::text AS author, t.uid::text AS target, r.positive, r.text, r.created_at
			FROM reviews r JOIN deals d ON d.id = r.deal_id JOIN users a ON a.id = r.author_id JOIN users t ON t.id = r.target_id
			WHERE d.listing_id IN (SELECT id FROM px_listings) ORDER BY r.created_at, d.id, a.uid`),
		load(ctx, tx, &doc.Reports, `
			SELECT r.uid::text, u.uid::text AS reporter, r.target_type, coalesce(l.uid, t.uid)::text AS target, r.reason, r.status,
			       x.uid::text AS resolved_by, r.resolved_at, r.created_at
			FROM reports r JOIN users u ON u.id = r.reporter_id
			LEFT JOIN listings l ON r.target_type = 'listing' AND l.id = r.target_id AND l.id IN (SELECT id FROM px_listings)
			LEFT JOIN users t ON r.target_type = 'user' AND t.id = r.target_id AND t.id IN (SELECT id FROM px_members)
			LEFT JOIN users x ON x.id = r.resolved_by AND x.id IN (SELECT id FROM px_members)
			WHERE r.community_id = $1 AND u.id IN (SELECT id FROM px_members) AND coalesce(l.uid, t.uid) IS NOT NULL ORDER BY r.id`, communityID),
		load(ctx, tx, &doc.Journal, `
			SELECT action, reason, target, created_at, prev_hash, hash FROM mod_journal WHERE community_id = $1 ORDER BY id`, communityID),
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return doc, nil, err
		}
	}

	files, err := blobSources(ctx, tx)
	return doc, files, err
}

func blobSources(ctx context.Context, tx pgx.Tx) ([]blobSource, error) {
	type keyed struct {
		UID string `db:"uid"`
		Key string `db:"key"`
	}
	photos, err := rows[keyed](ctx, tx, `SELECT uid::text, blob_key AS key FROM listing_photos WHERE listing_id IN (SELECT id FROM px_listings) ORDER BY id`)
	if err != nil {
		return nil, err
	}
	avatars, err := rows[keyed](ctx, tx, `
		SELECT uid::text, avatar_key AS key FROM users
		WHERE id IN (SELECT id FROM px_members) AND avatar_consent AND avatar_key IS NOT NULL ORDER BY id`)
	if err != nil {
		return nil, err
	}
	var out []blobSource
	for _, p := range photos {
		for i, size := range []string{"thumb", "full"} {
			out = append(out, blobSource{name: photoFiles(p.UID)[i], key: p.Key + "/" + size + ".jpg"})
		}
	}
	for _, a := range avatars {
		out = append(out, blobSource{name: avatarFile(a.UID), key: a.Key})
	}
	return out, nil
}

func load[T any](ctx context.Context, tx pgx.Tx, dst *[]T, sql string, args ...any) func() error {
	return func() (err error) {
		*dst, err = rows[T](ctx, tx, sql, args...)
		return err
	}
}

func rows[T any](ctx context.Context, tx pgx.Tx, sql string, args ...any) ([]T, error) {
	r, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("read community: %w", err)
	}
	out, err := pgx.CollectRows(r, pgx.RowToStructByName[T])
	if err != nil {
		return nil, fmt.Errorf("read community: %w", err)
	}
	return out, nil
}
