package store

import (
	"context"
	"time"
)

// --- Main side: what members answered

// SetConsent records a member's answer about one backup.
func (db *DB) SetConsent(ctx context.Context, linkID, communityID, userID int64, allowed bool, now time.Time) error {
	return translate(db.Gorm.WithContext(ctx).Exec(`
		INSERT INTO backup_consents (link_id, community_id, user_id, allowed, answered_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (link_id, user_id) DO UPDATE SET allowed = EXCLUDED.allowed, answered_at = EXCLUDED.answered_at
		WHERE backup_consents.allowed IS DISTINCT FROM EXCLUDED.allowed`, linkID, communityID, userID, allowed, now).Error, "record consent")
}

// Consents are one member's answers by link; no entry means no answer.
func (db *DB) Consents(ctx context.Context, communityID, userID int64) (map[int64]bool, error) {
	var rows []struct {
		LinkID  int64
		Allowed bool
	}
	err := db.Gorm.WithContext(ctx).Raw(`SELECT link_id, allowed FROM backup_consents WHERE community_id = ? AND user_id = ? AND allowed IS NOT NULL`, communityID, userID).Scan(&rows).Error
	out := make(map[int64]bool, len(rows))
	for _, r := range rows {
		out[r.LinkID] = r.Allowed
	}
	return out, translate(err, "list consents")
}

// AllowedPeople are the global ids of members whose data a backup may read.
func (db *DB) AllowedPeople(ctx context.Context, linkID int64) (map[string]bool, error) {
	var uids []string
	err := db.Gorm.WithContext(ctx).Raw(`SELECT u.uid::text FROM backup_consents c JOIN users u ON u.id = c.user_id WHERE c.link_id = ? AND c.allowed`, linkID).Scan(&uids).Error
	out := make(map[string]bool, len(uids))
	for _, uid := range uids {
		out[uid] = true
	}
	return out, translate(err, "list allowed people")
}

// ConsentQuestion is a member to be asked about a backup.
type ConsentQuestion struct {
	LinkID      int64
	CommunityID int64
	UserID      int64
	Community   string
	Server      string
	Asked       int
	Active      bool // can answer; the others are only told, once
}

// UnansweredConsents are members never asked, or last asked before the given
// time and fewer than times times. Those who are pending or suspended are in
// the list a backup gets, too.
func (db *DB) UnansweredConsents(ctx context.Context, before time.Time, times int) ([]ConsentQuestion, error) {
	var out []ConsentQuestion
	err := db.Gorm.WithContext(ctx).Raw(`
		SELECT b.id AS link_id, b.community_id, m.user_id, co.title AS community, s.name AS server, coalesce(c.asked, 0) AS asked, m.status = 'active' AS active
		FROM backup_links b JOIN communities co ON co.id = b.community_id JOIN servers s ON s.key = b.server_key
		     JOIN memberships m ON m.community_id = b.community_id JOIN users u ON u.id = m.user_id
		     LEFT JOIN backup_consents c ON c.link_id = b.id AND c.user_id = m.user_id
		WHERE b.side = 'main' AND b.status = 'connected' AND NOT community_moved(b.community_id) AND u.banned_at IS NULL AND u.tg_id IS NOT NULL
		  AND (c.link_id IS NULL OR (m.status = 'active' AND c.allowed IS NULL AND c.asked < ? AND (c.asked_at IS NULL OR c.asked_at < ?)))
		ORDER BY b.id, m.user_id LIMIT 1000`, times, before).Scan(&out).Error
	return out, translate(err, "list unanswered consents")
}

func (db *DB) CountQuestion(ctx context.Context, q ConsentQuestion, now time.Time) error {
	return translate(db.Gorm.WithContext(ctx).Exec(`
		INSERT INTO backup_consents (link_id, community_id, user_id, asked, asked_at) VALUES (?, ?, ?, 1, ?)
		ON CONFLICT (link_id, user_id) DO UPDATE SET asked = backup_consents.asked + 1, asked_at = EXCLUDED.asked_at`, q.LinkID, q.CommunityID, q.UserID, now).Error, "count question")
}

// SetServerBot remembers the username of another server's bot.
func (db *DB) SetServerBot(ctx context.Context, key []byte, bot *string) error {
	return translate(db.Gorm.WithContext(ctx).Exec(`UPDATE servers SET bot = ? WHERE key = ? AND bot IS DISTINCT FROM ?`, bot, key, bot).Error, "save server bot")
}

// --- Backup side

// CurrentItems are the names of everything in a copy.
func (db *DB) CurrentItems(ctx context.Context, linkID int64) ([]string, error) {
	var out []string
	err := db.Gorm.WithContext(ctx).Raw(`SELECT name FROM backup_items WHERE link_id = ? AND replaced_at IS NULL ORDER BY name`, linkID).Scan(&out).Error
	return out, translate(err, "list items")
}

// UnmergedLinks lead a community here, but the readable part of its copy has
// not been added completely.
func (db *DB) UnmergedLinks(ctx context.Context) ([]BackupLink, error) {
	var out []BackupLink
	err := db.Gorm.WithContext(ctx).Where("side = 'backup' AND status = 'leading' AND merged_at IS NULL").Order("id").Find(&out).Error
	return out, translate(err, "list unmerged links")
}

func (db *DB) MergeDone(ctx context.Context, linkID int64, now time.Time) error {
	return translate(db.Gorm.WithContext(ctx).Exec(`UPDATE backup_links SET merged_at = ? WHERE id = ?`, now, linkID).Error, "record merge")
}

// KeptAllowed are the people of a kept community who allowed this server.
func (db *DB) KeptAllowed(ctx context.Context, linkID int64) ([]string, error) {
	var out []string
	err := db.Gorm.WithContext(ctx).Raw(`SELECT person_uid::text FROM kept_people WHERE link_id = ? AND allowed ORDER BY 1`, linkID).Scan(&out).Error
	return out, translate(err, "list people who allowed")
}
