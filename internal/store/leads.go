package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// IsMoved reports a write refused because the community is led by another
// server now (the trigger of migration 00017).
func IsMoved(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "GR001"
}

// Leadership is who leads a community that exists here.
type Leadership struct {
	CommunityID int64
	Title       string
	Term        int64
	Lead        json.RawMessage
	LeadByOwner bool
	MovedTo     []byte
	MovedAt     *time.Time
}

const leadershipSelect = `SELECT id AS community_id, title, term, lead, lead_by_owner, moved_to, moved_at FROM communities `

func (db *DB) LeadershipByUID(ctx context.Context, uid string, lock bool) (Leadership, error) {
	q := leadershipSelect + `WHERE uid::text = ?`
	if lock {
		q += ` FOR UPDATE`
	}
	return db.leadership(ctx, q, uid)
}

func (db *DB) LeadershipByID(ctx context.Context, id int64) (Leadership, error) {
	return db.leadership(ctx, leadershipSelect+`WHERE id = ?`, id)
}

func (db *DB) leadership(ctx context.Context, q string, arg any) (Leadership, error) {
	var l Leadership
	r := db.Gorm.WithContext(ctx).Raw(q, arg).Scan(&l)
	if r.Error == nil && r.RowsAffected == 0 {
		return l, ErrNotFound
	}
	return l, translate(r.Error, "get leadership")
}

// MoveCommunity makes another server the main one.
func (db *DB) MoveCommunity(ctx context.Context, communityID int64, to []byte, term int64, lead json.RawMessage, byOwner bool, now time.Time) error {
	g := db.Gorm.WithContext(ctx)
	if err := g.Exec(`UPDATE communities SET moved_to = ?, moved_at = ?, term = ?, lead = ?, lead_by_owner = ? WHERE id = ?`, to, now, term, lead, byOwner, communityID).Error; err != nil {
		return translate(err, "move community")
	}
	if err := g.Exec(`UPDATE backup_links SET status = 'moved' WHERE community_id = ? AND server_key = ? AND side = 'main' AND status = 'connected'`, communityID, to).Error; err != nil {
		return translate(err, "move backup link")
	}
	return translate(g.Exec(`DELETE FROM lead_claims WHERE community_id = ?`, communityID).Error, "settle claim")
}

// LeadsFor are the proofs worth telling a server: those of all communities it
// has a live link for.
func (db *DB) LeadsFor(ctx context.Context, serverKey []byte) ([]json.RawMessage, error) {
	var out []json.RawMessage
	rows, err := db.Pool.Query(ctx, `
		SELECT DISTINCT ON (b.community_uid) coalesce(c.lead, b.lead) FROM backup_links b LEFT JOIN communities c ON c.uid = b.community_uid
		WHERE b.server_key = $1 AND b.status IN ('connected', 'leading', 'moved') AND coalesce(c.lead, b.lead) IS NOT NULL ORDER BY b.community_uid, b.id`, serverKey)
	if err != nil {
		return nil, translate(err, "list leads")
	}
	defer rows.Close()
	for rows.Next() {
		var raw json.RawMessage
		if err := rows.Scan(&raw); err != nil {
			return nil, translate(err, "list leads")
		}
		out = append(out, raw)
	}
	return out, translate(rows.Err(), "list leads")
}

// NoteLead records, on a third server, where a community it keeps has moved.
func (db *DB) NoteLead(ctx context.Context, communityUID string, term int64, lead json.RawMessage, byOwner bool) error {
	return translate(db.Gorm.WithContext(ctx).Exec(`UPDATE backup_links SET term = ?, lead = ?, lead_by_owner = ? WHERE side = 'backup' AND community_uid::text = ? AND status = 'connected'`,
		term, lead, byOwner, communityUID).Error, "note lead")
}

// LeadClaim is a switch waiting for the owner's consent.
type LeadClaim struct {
	CommunityID int64 `gorm:"primaryKey"`
	ServerKey   []byte
	Term        int64
	Lead        json.RawMessage
	ByTgID      int64
	ByOwner     bool
	SignedAt    time.Time
	RefusedAt   *time.Time
}

func (db *DB) LeadClaim(ctx context.Context, communityID int64) (LeadClaim, error) {
	var c LeadClaim
	err := db.Gorm.WithContext(ctx).Where("community_id = ?", communityID).Take(&c).Error
	return c, translate(err, "get lead claim")
}

func (db *DB) SaveLeadClaim(ctx context.Context, c LeadClaim) error {
	return translate(db.Gorm.WithContext(ctx).Save(&c).Error, "save lead claim")
}

// RefusedLeads are the communities a server wrongly considers its own.
func (db *DB) RefusedLeads(ctx context.Context, serverKey []byte) ([]string, error) {
	var out []string
	err := db.Gorm.WithContext(ctx).Raw(`SELECT c.uid::text FROM lead_claims l JOIN communities c ON c.id = l.community_id WHERE l.server_key = ? AND l.refused_at IS NOT NULL`, serverKey).Scan(&out).Error
	return out, translate(err, "list refused leads")
}

// --- Who is in a kept community

type KeptPerson struct {
	LinkID    int64 `gorm:"primaryKey"`
	TgID      int64 `gorm:"primaryKey"`
	PersonUID string
	Role      string
	Status    string
	Rescuer   bool
	Allowed   bool // this server may read their data
}

func (KeptPerson) TableName() string { return "kept_people" }

func (db *DB) ReplaceKeptPeople(ctx context.Context, linkID int64, people []KeptPerson) error {
	return db.InTx(ctx, func(tx *DB) error {
		if err := tx.Gorm.Exec(`DELETE FROM kept_people WHERE link_id = ?`, linkID).Error; err != nil {
			return translate(err, "replace kept people")
		}
		if len(people) == 0 {
			return nil
		}
		return translate(tx.Gorm.CreateInBatches(people, 1000).Error, "replace kept people")
	})
}

func (db *DB) KeptPerson(ctx context.Context, linkID, tgID int64) (KeptPerson, error) {
	var p KeptPerson
	err := db.Gorm.WithContext(ctx).Where("link_id = ? AND tg_id = ?", linkID, tgID).Take(&p).Error
	return p, translate(err, "get kept person")
}

// KeptFor are the links whose communities somebody is an active member of.
type KeptFor struct {
	BackupLinkRow
	Role      string
	Rescuer   bool
	Allowed   bool
	PersonUID string
}

func (db *DB) KeptFor(ctx context.Context, tgID int64) ([]KeptFor, error) {
	var out []KeptFor
	err := db.Gorm.WithContext(ctx).Raw(`
		SELECT b.*, coalesce(s.name, '') AS server_name, coalesce(s.url, '') AS server_url, s.last_seen_at, p.role, p.rescuer, p.allowed, p.person_uid
		FROM kept_people p JOIN backup_links b ON b.id = p.link_id LEFT JOIN servers s ON s.key = b.server_key
		WHERE p.tg_id = ? AND p.status = 'active' AND b.side = 'backup' AND b.status IN ('connected', 'leading') ORDER BY b.community_title, b.id`, tgID).Scan(&out).Error
	return out, translate(err, "list kept communities")
}

// --- When this server was running

// Beat records that the server is running; called every minute.
func (db *DB) Beat(ctx context.Context, now time.Time) error {
	r := db.Gorm.WithContext(ctx).Exec(`UPDATE server_uptime SET seen_at = ? WHERE started_at = (SELECT max(started_at) FROM server_uptime) AND seen_at > ?`, now, now.Add(-5*time.Minute))
	if r.Error == nil && r.RowsAffected == 0 {
		r = db.Gorm.WithContext(ctx).Exec(`INSERT INTO server_uptime (started_at, seen_at) VALUES (?, ?) ON CONFLICT DO NOTHING`, now, now)
	}
	return translate(r.Error, "record uptime")
}

// WasDown reports whether the server is known to have been down at a moment,
// and for at least atLeast around it.
func (db *DB) WasDown(ctx context.Context, at, now time.Time, atLeast time.Duration) (bool, error) {
	var v struct {
		Seen *time.Time
		Back *time.Time
	}
	err := db.Gorm.WithContext(ctx).Raw(`SELECT (SELECT max(seen_at) FROM server_uptime WHERE started_at <= ?) AS seen, (SELECT min(started_at) FROM server_uptime WHERE started_at > ?) AS back`, at, at).Scan(&v).Error
	if err != nil || v.Seen == nil || !v.Seen.Before(at) {
		return false, translate(err, "read uptime")
	}
	back := now
	if v.Back != nil {
		back = *v.Back
	}
	return back.Sub(*v.Seen) >= atLeast, nil
}

// --- What did not reach the new main server

type Uncopied struct {
	Kind  string // listing, message, deal, ownership
	ID    int64  // of the listing, conversation, deal or community
	Title string // of the listing or the community
	Count int
}

// Uncopied lists what a person changed in a community after its last copy.
func (db *DB) Uncopied(ctx context.Context, communityID, userID int64, since *time.Time) ([]Uncopied, error) {
	var out []Uncopied
	err := db.Gorm.WithContext(ctx).Raw(`
		WITH ls AS (SELECT l.* FROM listings l JOIN listing_communities lc ON lc.listing_id = l.id WHERE lc.community_id = @community),
		     t AS (SELECT coalesce(CAST(@since AS timestamptz), '-infinity') AS since)
		SELECT 'listing' AS kind, l.id, l.title, 1 AS count FROM ls l, t WHERE l.seller_id = @user AND l.updated_at > t.since
		UNION ALL
		SELECT 'message', c.id, l.title, count(*) FROM ls l JOIN conversations c ON c.listing_id = l.id JOIN messages m ON m.conversation_id = c.id, t
			WHERE m.author_id = @user AND m.created_at > t.since GROUP BY c.id, l.title
		UNION ALL
		SELECT 'deal', d.id, l.title, 1 FROM ls l JOIN deals d ON d.listing_id = l.id, t
			WHERE @user IN (l.seller_id, d.buyer_id) AND greatest(d.created_at, d.closed_at, d.seller_confirmed_at, d.buyer_confirmed_at) > t.since
		UNION ALL
		SELECT 'ownership', c.id, c.title, 1 FROM communities c JOIN memberships m ON m.community_id = c.id AND m.role = 'owner', t
			WHERE c.id = @community AND m.user_id = @user AND EXISTS (SELECT 1 FROM ownership_transfers o WHERE o.community_id = c.id AND o.accepted_at > t.since)
		ORDER BY 1, 2`, map[string]any{"community": communityID, "user": userID, "since": since}).Scan(&out).Error
	return out, translate(err, "list uncopied changes")
}

// --- Lookups for the above

// RescueRole is "owner", "rescuer" or "" for somebody who may not switch.
func (db *DB) RescueRole(ctx context.Context, communityID, tgID int64) (string, error) {
	var role string
	err := db.Gorm.WithContext(ctx).Raw(`
		SELECT CASE WHEN m.role = 'owner' THEN 'owner' WHEN r.user_id IS NOT NULL THEN 'rescuer' ELSE '' END
		FROM users u JOIN memberships m ON m.user_id = u.id AND m.community_id = ? LEFT JOIN rescuers r ON r.community_id = m.community_id AND r.user_id = u.id
		WHERE u.tg_id = ? AND m.status = 'active' AND u.banned_at IS NULL`, communityID, tgID).Scan(&role).Error
	return role, translate(err, "get rescue role")
}

func (db *DB) CommunityOwner(ctx context.Context, communityID int64) (int64, error) {
	var id int64
	err := db.Gorm.WithContext(ctx).Raw(`SELECT user_id FROM memberships WHERE community_id = ? AND role = 'owner'`, communityID).Scan(&id).Error
	return id, translate(err, "get community owner")
}

func (db *DB) KeptByCommunity(ctx context.Context, uid string) ([]BackupLink, error) {
	var out []BackupLink
	err := db.Gorm.WithContext(ctx).Where("side = 'backup' AND status = 'connected' AND community_uid::text = ?", uid).Order("id").Find(&out).Error
	return out, translate(err, "list kept links")
}

// LastCopy is when a server got the last complete copy; nil if never.
func (db *DB) LastCopy(ctx context.Context, communityID int64, serverKey []byte) (*time.Time, error) {
	var v struct{ At *time.Time }
	err := db.Gorm.WithContext(ctx).Raw(`SELECT max(copied_at) AS at FROM backup_links WHERE side = 'main' AND community_id = ? AND server_key = ?`, communityID, serverKey).Scan(&v).Error
	return v.At, translate(err, "get last copy")
}

func (db *DB) DisconnectBackup(ctx context.Context, communityID int64, serverKey []byte, now time.Time) error {
	return translate(db.Gorm.WithContext(ctx).Exec(`UPDATE backup_links SET status = 'disconnected', disconnected_at = ? WHERE side = 'main' AND community_id = ? AND server_key = ? AND status IN ('offered', 'connected')`,
		now, communityID, serverKey).Error, "disconnect backup")
}

// StepDown: the owner told the main server that this one does not lead.
func (db *DB) StepDown(ctx context.Context, l BackupLink, now time.Time) error {
	g := db.Gorm.WithContext(ctx)
	if err := g.Exec(`UPDATE communities SET moved_to = ?, moved_at = ? WHERE id = ? AND moved_to IS NULL`, l.ServerKey, now, l.CommunityID).Error; err != nil {
		return translate(err, "step down")
	}
	return translate(g.Exec(`UPDATE backup_links SET status = 'disconnected', disconnected_at = ?, community_id = NULL WHERE id = ?`, now, l.ID).Error, "step down")
}

// RaiseTerm remembers how many switches a kept community has seen.
func (db *DB) RaiseTerm(ctx context.Context, linkID, term int64) error {
	return translate(db.Gorm.WithContext(ctx).Exec(`UPDATE backup_links SET term = greatest(term, ?) WHERE id = ?`, term, linkID).Error, "raise term")
}

// CommunityExists reports whether a community with this global id is here.
func (db *DB) CommunityExists(ctx context.Context, uid string) (bool, error) {
	var ok bool
	err := db.Gorm.WithContext(ctx).Raw(`SELECT EXISTS (SELECT 1 FROM communities WHERE uid::text = ?)`, uid).Scan(&ok).Error
	return ok, translate(err, "look for community")
}
