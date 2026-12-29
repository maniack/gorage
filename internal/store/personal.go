package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// PersonalPhoto is a photo file of an export.
type PersonalPhoto struct {
	File    string `json:"file"` // in the archive
	BlobKey string `json:"key"`
}

// PersonalData is everything kept about a person, for themselves. Names of
// others appear only where the app shows them too (DESIGN §2).
type PersonalData struct {
	Sections  map[string]json.RawMessage
	Photos    []PersonalPhoto
	AvatarKey *string
}

const photoFile = `'photos/' || p.listing_id || '/' || (p.position + 1) || '.jpg'`

// counterpartName: only the sides of a reserved or completed deal know each other.
const counterpartName = `CASE WHEN d.status IN ('reserved', 'completed') THEN o.display_name END`

// personalSections: $1 is the person. The "experienced member" mark is left out:
// its holder is not to see it in the app, and the policy says whom to ask. TestExportCoversEveryTable fails when a
// new table refers to people and is missing here.
var personalSections = map[string]string{
	"profile": `SELECT id, tg_id, tg_username, display_name, name_custom, tg_photo_url, avatar_consent, preferred_currency, language, bot_started,
		created_at, banned_at, ban_reason, delete_at, delete_held_until, mark_opt_out AS no_mark_wanted FROM users WHERE id = $1`,
	"sessions": `SELECT created_at, last_seen_at, expires_at FROM sessions WHERE user_id = $1 ORDER BY id`,
	"memberships": `SELECT c.title AS community, m.role, m.status, m.joined_at, m.suspended_at, m.invite_uid AS invite, i.display_name AS invited_by
		FROM memberships m JOIN communities c ON c.id = m.community_id LEFT JOIN users i ON i.id = m.invited_by WHERE m.user_id = $1 ORDER BY m.joined_at`,
	"people_invited": `SELECT c.title AS community, u.display_name AS name, m.joined_at
		FROM memberships m JOIN communities c ON c.id = m.community_id JOIN users u ON u.id = m.user_id WHERE m.invited_by = $1 ORDER BY m.joined_at`,
	"invites": `SELECT c.title AS community, i.uid AS invite, i.created_at, i.expires_at, i.max_uses, i.uses, i.revoked_at
		FROM invites i JOIN communities c ON c.id = i.community_id WHERE i.created_by = $1 ORDER BY i.created_at`,
	"communities_created": `SELECT title, description, created_at FROM communities WHERE created_by = $1 ORDER BY id`,
	"ownership_transfers": `SELECT c.title AS community, CASE WHEN t.from_user_id = $1 THEN 'offered' ELSE 'received' END AS direction, t.offered_at, t.accepted_at
		FROM ownership_transfers t JOIN communities c ON c.id = t.community_id WHERE $1 IN (t.from_user_id, t.to_user_id) ORDER BY t.id`,
	"listings": `SELECT l.id, l.title, l.description, l.category, l.condition, l.price_type, l.price_amount::text, l.currency, l.visibility, l.status,
		l.created_at, l.published_at, l.updated_at, l.deleted_at,
		(SELECT jsonb_agg(c.title ORDER BY c.id) FROM listing_communities lc JOIN communities c ON c.id = lc.community_id WHERE lc.listing_id = l.id) AS communities,
		(SELECT jsonb_agg(jsonb_build_object('price_type', h.price_type, 'price_amount', h.price_amount::text, 'currency', h.currency,
			'replaced_at', h.replaced_at) ORDER BY h.id) FROM listing_price_history h WHERE h.listing_id = l.id) AS past_prices,
		(SELECT jsonb_agg(jsonb_build_object('file', ` + photoFile + `, 'fingerprint', p.phash::text, 'had_exif', p.had_exif, 'camera', p.camera,
			'taken_at', p.taken_at, 'added_at', p.created_at) ORDER BY p.position) FROM listing_photos p WHERE p.listing_id = l.id) AS photos
		FROM listings l WHERE l.seller_id = $1 ORDER BY l.id`,
	"favourites": `SELECT l.id AS listing_id, l.title, f.created_at FROM favorites f JOIN listings l ON l.id = f.listing_id WHERE f.user_id = $1 ORDER BY f.created_at`,
	"waitlist":   `SELECT l.id AS listing_id, l.title, w.created_at FROM waitlist w JOIN listings l ON l.id = w.listing_id WHERE w.user_id = $1 ORDER BY w.created_at`,
	"conversations": `SELECT l.id AS listing_id, l.title AS listing, CASE WHEN c.buyer_id = $1 THEN 'buyer' ELSE 'seller' END AS role, c.created_at,
		(SELECT jsonb_agg(jsonb_build_object('mine', m.author_id = $1, 'text', m.body, 'offer', m.offer_amount::text, 'sent_at', m.created_at,
			'read_at', m.read_at, 'accepted_at', m.accepted_at) ORDER BY m.id) FROM messages m WHERE m.conversation_id = c.id) AS messages
		FROM conversations c JOIN listings l ON l.id = c.listing_id WHERE $1 IN (c.buyer_id, l.seller_id) ORDER BY c.id`,
	"deals": `SELECT d.id, l.title AS listing, CASE WHEN d.buyer_id = $1 THEN 'buyer' ELSE 'seller' END AS role, ` + counterpartName + ` AS counterpart,
		d.agreed_price::text, d.accepted_price::text, d.consent_price::text, d.cancelled_for_price, d.currency, d.status, d.created_at, d.closed_at, d.seller_confirmed_at, d.buyer_confirmed_at, d.auto_completed, d.met AS confirmed_by_code,
		d.cancelled_by = $1 AS cancelled_by_me
		FROM deals d JOIN listings l ON l.id = d.listing_id JOIN users o ON o.id = CASE WHEN d.buyer_id = $1 THEN l.seller_id ELSE d.buyer_id END
		WHERE $1 IN (d.buyer_id, l.seller_id) ORDER BY d.id`,
	"reviews_written":  `SELECT deal_id, positive, text, created_at FROM reviews WHERE author_id = $1 ORDER BY created_at`,
	"reviews_received": `SELECT deal_id, positive, text, created_at FROM reviews WHERE target_id = $1 ORDER BY created_at`,
	"reports_made":     `SELECT target_type, reason, status, created_at, resolved_at FROM reports WHERE reporter_id = $1 ORDER BY id`,
	"reports_resolved": `SELECT target_type, status, resolved_at FROM reports WHERE resolved_by = $1 ORDER BY id`,
	"rescuer_of": `SELECT c.title AS community, r.created_at, r.recipient AS public_key, r.key_added_at
		FROM rescuers r JOIN communities c ON c.id = r.community_id WHERE r.user_id = $1 ORDER BY r.created_at`,
	"backup_consents": `SELECT b.community_title AS community, s.name AS server, x.allowed, x.answered_at, x.asked_at
		FROM backup_consents x JOIN backup_links b ON b.id = x.link_id LEFT JOIN servers s ON s.key = b.server_key WHERE x.user_id = $1 ORDER BY x.link_id`,
	"kept_for_other_servers": `SELECT b.community_title AS community, s.name AS server, k.role, k.status, k.rescuer, k.allowed
		FROM kept_people k JOIN users u ON u.tg_id = k.tg_id JOIN backup_links b ON b.id = k.link_id LEFT JOIN servers s ON s.key = b.server_key
		WHERE u.id = $1 ORDER BY k.link_id`,
	"recovery_requests": `SELECT b.community_title AS community, r.status, r.created_at, r.decided_at
		FROM recovery_requests r JOIN backup_links b ON b.id = r.link_id WHERE r.user_id = $1 ORDER BY r.created_at`,
	"warnings": `SELECT c.title AS community, w.reason, w.created_at, w.withdrawn_at FROM warnings w LEFT JOIN communities c ON c.id = w.community_id
		WHERE w.user_id = $1 ORDER BY w.id`,
	"warnings_given": `SELECT c.title AS community, w.reason, w.created_at, w.withdrawn_at FROM warnings w LEFT JOIN communities c ON c.id = w.community_id
		WHERE w.issued_by = $1 ORDER BY w.id`,
	"deletion_request": `SELECT message, created_at, refused_at, refusal FROM deletion_requests WHERE user_id = $1`,
	"notifications": `SELECT payload->>'template' AS kind, payload->'data' AS data, created_at, done_at AS sent_at
		FROM outbox WHERE payload->>'user_id' = $1::bigint::text ORDER BY id`,
	"messages_to_the_bot": `SELECT t.payload->'message'->>'text' AS text, t.received_at
		FROM tg_updates t JOIN users u ON t.payload->'message'->'from'->>'id' = u.tg_id::text WHERE u.id = $1 ORDER BY t.update_id`,
}

// PersonalData reads one consistent state of what is kept about a person.
func (db *DB) PersonalData(ctx context.Context, userID int64) (PersonalData, error) {
	out := PersonalData{Sections: map[string]json.RawMessage{}}
	err := pgx.BeginTxFunc(ctx, db.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		for name, sql := range personalSections {
			var raw []byte
			if err := tx.QueryRow(ctx, `SELECT coalesce(json_agg(x), '[]') FROM (`+sql+`) x`, userID).Scan(&raw); err != nil {
				return fmt.Errorf("export %s: %w", name, err)
			}
			out.Sections[name] = raw
		}
		if err := tx.QueryRow(ctx, `SELECT avatar_key FROM users WHERE id = $1`, userID).Scan(&out.AvatarKey); err != nil {
			return fmt.Errorf("export avatar: %w", err)
		}
		rows, err := tx.Query(ctx, `SELECT `+photoFile+`, p.blob_key FROM listing_photos p JOIN listings l ON l.id = p.listing_id
			WHERE l.seller_id = $1 ORDER BY p.listing_id, p.position`, userID)
		if err != nil {
			return fmt.Errorf("export photos: %w", err)
		}
		out.Photos, err = pgx.CollectRows(rows, pgx.RowToStructByPos[PersonalPhoto])
		return err
	})
	return out, translate(err, "export personal data")
}
