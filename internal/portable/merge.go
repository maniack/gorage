package portable

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/maniack/gorage/internal/store"
)

// Merger adds opened items to a community that Found has set up. Everything
// it does can be repeated.
type Merger struct {
	db        *store.DB
	community int64
	people    []Identity
}

func NewMerger(db *store.DB, community int64, ix Index) *Merger {
	return &Merger{db: db, community: community, people: ix.People}
}

func (m *Merger) run(ctx context.Context, doc Document, keys map[string]string, fn func(*restorer) error) error {
	in := &restorer{doc: doc, keys: keys, community: m.community, used: map[string]bool{}, existing: map[string]bool{},
		users: map[string]int64{}, listings: map[string]int64{}, conversation: map[string]int64{}, deals: map[string]int64{}}
	return pgx.BeginFunc(ctx, m.db.Pool, func(tx pgx.Tx) error {
		in.tx = tx
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('portable_restore', 0))`); err != nil {
			return fmt.Errorf("lock: %w", err)
		}
		for _, p := range m.people {
			if p.TgID == nil {
				continue
			}
			if v, ok, err := in.insertID(ctx, "user", `SELECT id FROM users WHERE tg_id = $1`, *p.TgID); err != nil {
				return err
			} else if ok {
				in.users[p.UID] = v
			}
		}
		return fn(in)
	})
}

// nameless makes sure that everybody a document mentions exists.
func (in *restorer) nameless(ctx context.Context, uids ...string) error {
	for _, uid := range uids {
		if _, ok := in.users[uid]; ok || uid == "" {
			continue
		}
		v, ok, err := in.insertID(ctx, "user", `SELECT id FROM users WHERE uid::text = $1`, uid)
		if err != nil {
			return err
		}
		if !ok {
			if v, _, err = in.insertID(ctx, "user", `INSERT INTO users (uid, display_name, language) VALUES ($1, $2, 'en') RETURNING id`, uid, AnonymousName); err != nil {
				return err
			}
		}
		in.users[uid] = v
	}
	return nil
}

// Person adds a member's profile, listings, deals, reviews and reports. avatar
// is the blob key of their picture, if it came.
func (m *Merger) Person(ctx context.Context, p Person) error {
	doc := Document{Listings: append(append([]Listing{}, p.Listings...), p.Bought...), Waitlist: p.Waitlist, Deals: p.Deals, Reviews: p.Reviews}
	return m.run(ctx, doc, nil, func(in *restorer) error {
		user, err := id(in.users, "user", p.User.UID)
		if err != nil {
			return err
		}
		if err := in.exec(ctx, "profile", `
			UPDATE users SET display_name = $2, name_custom = true WHERE id = $1 AND NOT name_custom AND $3`, user, p.User.DisplayName, p.User.NameCustom); err != nil {
			return err
		}
		if err := in.exec(ctx, "profile", `UPDATE users SET preferred_currency = $2 WHERE id = $1 AND preferred_currency IS NULL`, user, p.User.PreferredCurrency); err != nil {
			return err
		}
		for _, l := range doc.Listings {
			if err := in.nameless(ctx, l.Seller); err != nil {
				return err
			}
		}
		for _, w := range p.Waitlist {
			if err := in.nameless(ctx, w.User); err != nil {
				return err
			}
		}
		for _, d := range p.Deals {
			if err := in.nameless(ctx, d.Buyer); err != nil {
				return err
			}
			if d.CancelledBy != nil {
				if err := in.nameless(ctx, *d.CancelledBy); err != nil {
					return err
				}
			}
		}
		if err := in.insertListings(ctx); err != nil {
			return err
		}
		// A buyer may have come first, with a listing without description.
		for _, l := range p.Listings {
			if err := in.exec(ctx, "listing", `UPDATE listings SET description = $2 WHERE uid = $1 AND description = '' AND $2 <> ''`, l.UID, l.Description); err != nil {
				return err
			}
		}
		if err := in.insertConversations(ctx); err != nil { // the waitlist
			return err
		}
		if err := in.insertDeals(ctx); err != nil {
			return err
		}
		for _, r := range p.Reports {
			_, person := in.users[r.Target]
			_, listing := in.listings[r.Target]
			if !person && !listing {
				continue // about somebody's listing that is not here
			}
			if r.ResolvedBy != nil {
				if err := in.nameless(ctx, *r.ResolvedBy); err != nil {
					return err
				}
			}
			in.doc.Reports = append(in.doc.Reports, r)
		}
		return in.insertReports(ctx)
	})
}

// Avatar shows the picture the person had allowed to show.
func (m *Merger) Avatar(ctx context.Context, personUID, blobKey string) (used bool, err error) {
	err = m.run(ctx, Document{}, nil, func(in *restorer) error {
		user, err := id(in.users, "user", personUID)
		if err != nil {
			return err
		}
		_, used, err = in.insertID(ctx, "avatar", `UPDATE users SET avatar_consent = true, avatar_key = $2 WHERE id = $1 AND avatar_key IS NULL RETURNING id`, user, blobKey)
		return err
	})
	return used, err
}

// Photo adds one photo, stored under blobKey, to its listing.
func (m *Merger) Photo(ctx context.Context, p Photo, blobKey string) (used bool, err error) {
	err = m.run(ctx, Document{}, nil, func(in *restorer) error {
		_, used, err = in.insertID(ctx, "photo", `
			INSERT INTO listing_photos (uid, listing_id, position, blob_key, width, height, phash, had_exif, camera, taken_at, created_at)
			SELECT $1::uuid, l.id, $3::int, $4::text, $5::int, $6::int, $7::bigint, $8::boolean, $9::text, $10::timestamp, $11::timestamptz FROM listings l WHERE l.uid = $2
			  AND NOT EXISTS (SELECT 1 FROM listing_photos o WHERE o.uid = $1 OR (o.listing_id = l.id AND o.position = $3)) RETURNING id`,
			p.UID, p.Listing, p.Position, blobKey, p.Width, p.Height, p.Phash, p.HadExif, p.Camera, p.TakenAt, p.CreatedAt)
		return err
	})
	return used, err
}

// Chat adds a chat; its listing must be here.
func (m *Merger) Chat(ctx context.Context, c Chat) error {
	return m.run(ctx, Document{Conversations: []Conversation{c.Conversation}, Messages: c.Messages}, nil, func(in *restorer) error {
		v, ok, err := in.insertID(ctx, "listing", `SELECT id FROM listings WHERE uid = $1`, c.Conversation.Listing)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("%w: the chat's listing is not here", ErrBadFile)
		}
		in.listings[c.Conversation.Listing] = v
		return in.insertConversations(ctx)
	})
}
