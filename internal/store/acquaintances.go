package store

import (
	"context"
	"encoding/json"
	"time"
)

// SetIntroduce records whether this server may be introduced to others. The
// card says so, therefore it gets a new version.
func (db *DB) SetIntroduce(ctx context.Context, on bool) error {
	return translate(db.Gorm.WithContext(ctx).Exec(`
		UPDATE server_identity SET introduce = ?, farewell = coalesce(introduce, false) AND NOT ?,
			card_version = card_version + CASE WHEN coalesce(introduce, false) <> ? THEN 1 ELSE 0 END`, on, on, on).Error, "save introduction setting")
}

// Announced records that everybody reachable was told about this version.
func (db *DB) Announced(ctx context.Context, version int64) error {
	return translate(db.Gorm.WithContext(ctx).Exec(`UPDATE server_identity SET announced_version = ?, farewell = false WHERE card_version = ?`, version, version).Error, "record announcement")
}

const linked = `EXISTS (SELECT 1 FROM backup_links b WHERE b.server_key = s.key AND b.status IN ('offered', 'accepted', 'connected', 'leading', 'moved'))`

// Acquaintances are servers known without a live link, seen since; in random
// order, so that nobody is always the last.
func (db *DB) Acquaintances(ctx context.Context, since time.Time) ([]Server, error) {
	var out []Server
	err := db.Gorm.WithContext(ctx).Raw(`SELECT * FROM servers s WHERE introduce AND blocked_at IS NULL AND last_seen_at > ? AND NOT `+linked+` ORDER BY random()`, since).Scan(&out).Error
	return out, translate(err, "list acquaintances")
}

// CardsToIntroduce are the cards worth passing on to a server.
func (db *DB) CardsToIntroduce(ctx context.Context, to []byte, since time.Time, limit int) ([]json.RawMessage, error) {
	var rows []Server
	err := db.Gorm.WithContext(ctx).Raw(`SELECT card FROM servers WHERE key <> ? AND introduce AND blocked_at IS NULL AND last_seen_at > ? ORDER BY last_seen_at DESC LIMIT ?`, to, since, limit).Scan(&rows).Error
	out := make([]json.RawMessage, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.Card)
	}
	return out, translate(err, "list cards")
}

// CountServers counts all known servers, and those one server introduced.
func (db *DB) CountServers(ctx context.Context, by []byte) (all, introduced int, err error) {
	var n struct{ Total, Introduced int }
	err = db.Gorm.WithContext(ctx).Raw(`SELECT count(*) AS total, count(*) FILTER (WHERE introduced_by = ?) AS introduced FROM servers`, by).Scan(&n).Error
	return n.Total, n.Introduced, translate(err, "count servers")
}

func (db *DB) SetIntroducedBy(ctx context.Context, key, by []byte) error {
	return translate(db.Gorm.WithContext(ctx).Exec(`UPDATE servers SET introduced_by = ? WHERE key = ?`, by, key).Error, "save who introduced")
}

// KnownServer is a row of the "Known servers" page.
type KnownServer struct {
	Server
	Linked       bool
	IntroducedBy string // the name
	Former       []string
}

// KnownServers: all of them for the admin, otherwise those that agreed to be
// introduced.
func (db *DB) KnownServers(ctx context.Context, all bool) ([]KnownServer, error) {
	var out []KnownServer
	err := db.Gorm.WithContext(ctx).Raw(`
		SELECT s.*, `+linked+` AS linked, coalesce(i.name, '') AS introduced_by
		FROM servers s LEFT JOIN servers i ON i.key = s.introduced_by
		WHERE ? OR (s.introduce AND s.blocked_at IS NULL) ORDER BY lower(s.name), s.key`, all).Scan(&out).Error
	if err != nil {
		return nil, translate(err, "list known servers")
	}
	var old []struct {
		ServerKey []byte
		URL       string
	}
	if err := db.Gorm.WithContext(ctx).Raw(`SELECT server_key, url FROM server_addresses ORDER BY left_at DESC`).Scan(&old).Error; err != nil {
		return nil, translate(err, "list former addresses")
	}
	former := map[string][]string{}
	for _, o := range old {
		former[string(o.ServerKey)] = append(former[string(o.ServerKey)], o.URL)
	}
	for i := range out {
		out[i].Former = former[string(out[i].Key)]
	}
	return out, nil
}

// BlockServer blocks or unblocks; a server with a live link is ErrNotFound.
func (db *DB) BlockServer(ctx context.Context, key []byte, at *time.Time) error {
	r := db.Gorm.WithContext(ctx).Exec(`UPDATE servers s SET blocked_at = ? WHERE key = ? AND NOT `+linked, at, key)
	if r.Error == nil && r.RowsAffected == 0 {
		return ErrNotFound
	}
	return translate(r.Error, "block server")
}

// ForgetSilentServers drops those not heard of since, unless something here
// still refers to them. A blocked one stays, or it could come back.
func (db *DB) ForgetSilentServers(ctx context.Context, since time.Time) error {
	return translate(db.Gorm.WithContext(ctx).Exec(`
		DELETE FROM servers s WHERE last_seen_at < ? AND blocked_at IS NULL
		  AND NOT EXISTS (SELECT 1 FROM backup_links WHERE server_key = s.key) AND NOT EXISTS (SELECT 1 FROM lead_claims WHERE server_key = s.key)`, since).Error, "forget silent servers")
}
