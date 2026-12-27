package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm/clause"
)

// Sides and statuses of a backup link (migration 00015).
const (
	SideMain   = "main"
	SideBackup = "backup"

	LinkRequested    = "requested"
	LinkApproved     = "approved"
	LinkOffered      = "offered"
	LinkAccepted     = "accepted"
	LinkConnected    = "connected"
	LinkDisconnected = "disconnected"
	LinkLeading      = "leading" // backup side: this server leads now
	LinkMoved        = "moved"   // main side: that server leads now
)

// ServerIdentity is this server's own key and current card data.
type ServerIdentity struct {
	PrivateKey  []byte // the Ed25519 seed; never logged
	Name        string
	URL         string
	CardVersion int64
	Introduce   *bool // nil: the admin has not been asked
	// The last version everybody was told about.
	AnnouncedVersion int64
	Farewell         bool
}

func (ServerIdentity) TableName() string { return "server_identity" }

// Server is another server we know.
type Server struct {
	Key         []byte `gorm:"primaryKey"`
	Name        string
	URL         string
	CardVersion int64
	Card        json.RawMessage
	CreatedAt   time.Time
	LastSeenAt  time.Time
	Bot         *string
	Introduce   bool
	BlockedAt   *time.Time
}

// BackupLink connects a community with another server.
type BackupLink struct {
	ID             int64
	Side           string
	CommunityID    *int64
	CommunityUID   string
	CommunityTitle string
	ServerKey      []byte
	Status         string
	SecretHash     []byte
	SecretExpires  *time.Time
	CreatedAt      time.Time
	ConnectedAt    *time.Time
	DisconnectedAt *time.Time
	CopiedAt       *time.Time
	CopyProblem    *string
	Term           int64
	Lead           json.RawMessage
	LeadByOwner    bool
	MergedAt       *time.Time
}

// BackupLinkRow is a link with the server's current card data.
type BackupLinkRow struct {
	BackupLink
	ServerName string
	ServerURL  string
	ServerBot  *string
	LastSeenAt *time.Time
	Size       int64
}

const linkRowSelect = `
	SELECT b.*, coalesce(s.name, '') AS server_name, coalesce(s.url, '') AS server_url, s.bot AS server_bot, s.last_seen_at,
	       (SELECT coalesce(sum(i.size), 0) FROM backup_items i WHERE i.link_id = b.id)::bigint AS size
	FROM backup_links b LEFT JOIN servers s ON s.key = b.server_key `

// EnsureIdentity returns this server's identity, creating it with seed on
// first use and raising the card version when the name or address changed.
func (db *DB) EnsureIdentity(ctx context.Context, seed []byte, name, url string) (ServerIdentity, error) {
	var id ServerIdentity
	// Every request from another server comes here, so do not write needlessly.
	if err := db.Gorm.WithContext(ctx).Where("name = ? AND url = ?", name, url).Limit(1).Find(&id).Error; err != nil {
		return id, translate(err, "get server identity")
	}
	if id.CardVersion > 0 {
		return id, nil
	}
	err := db.InTx(ctx, func(tx *DB) error {
		// GORM would expand a []byte right after "(" into a list.
		if err := tx.Gorm.Exec(`INSERT INTO server_identity (name, url, private_key, card_version) VALUES (?, ?, ?, 1) ON CONFLICT DO NOTHING`, name, url, seed).Error; err != nil {
			return translate(err, "create server identity")
		}
		if err := tx.Gorm.Exec(`UPDATE server_identity SET name = ?, url = ?, card_version = card_version + 1 WHERE (name, url) <> (?, ?)`, name, url, name, url).Error; err != nil {
			return translate(err, "update server identity")
		}
		return translate(tx.Gorm.Take(&id).Error, "get server identity")
	})
	return id, err
}

func (db *DB) ServerByKey(ctx context.Context, key []byte) (Server, error) {
	var s Server
	err := db.Gorm.WithContext(ctx).Where("key = ?", key).Take(&s).Error
	return s, translate(err, "get server")
}

// SaveServer stores a verified card; an older one than we have only counts as
// a sign of life.
func (db *DB) SaveServer(ctx context.Context, s Server) error {
	g := db.Gorm.WithContext(ctx)
	if err := g.Exec(`INSERT INTO server_addresses (url, server_key, left_at) SELECT url, key, CAST(? AS timestamptz) FROM servers WHERE key = ? AND card_version < ? AND url <> ?
		ON CONFLICT (server_key, url) DO UPDATE SET left_at = EXCLUDED.left_at`, s.LastSeenAt, s.Key, s.CardVersion, s.URL).Error; err != nil {
		return translate(err, "save former address")
	}
	if err := g.Exec(`
		INSERT INTO servers (name, url, key, card_version, card, introduce, created_at, last_seen_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (key) DO UPDATE SET
			name         = CASE WHEN EXCLUDED.card_version > servers.card_version THEN EXCLUDED.name ELSE servers.name END,
			url          = CASE WHEN EXCLUDED.card_version > servers.card_version THEN EXCLUDED.url ELSE servers.url END,
			introduce    = CASE WHEN EXCLUDED.card_version > servers.card_version THEN EXCLUDED.introduce ELSE servers.introduce END,
			card         = CASE WHEN EXCLUDED.card_version > servers.card_version THEN EXCLUDED.card ELSE servers.card END,
			card_version = greatest(EXCLUDED.card_version, servers.card_version),
			last_seen_at = greatest(EXCLUDED.last_seen_at, servers.last_seen_at)`, s.Name, s.URL, s.Key, s.CardVersion, s.Card, s.Introduce, s.LastSeenAt, s.LastSeenAt).Error; err != nil {
		return translate(err, "save server")
	}
	return translate(g.Exec(`DELETE FROM server_addresses a USING servers s WHERE s.key = ? AND a.server_key = s.key AND a.url = s.url`, s.Key).Error, "save former address")
}

// LinkedServers are those with a live link.
func (db *DB) LinkedServers(ctx context.Context) ([]Server, error) {
	var out []Server
	err := db.Gorm.WithContext(ctx).Raw(`SELECT * FROM servers s WHERE EXISTS (
		SELECT 1 FROM backup_links b WHERE b.server_key = s.key AND b.status IN ('offered', 'accepted', 'connected', 'leading', 'moved')) ORDER BY s.created_at, s.key`).Scan(&out).Error
	return out, translate(err, "list linked servers")
}

func (db *DB) CreateBackupLink(ctx context.Context, l BackupLink) (BackupLink, error) {
	err := translate(db.Gorm.WithContext(ctx).Create(&l).Error, "create backup link")
	return l, err
}

// BackupLink returns a link; lock holds it until the transaction ends.
func (db *DB) BackupLink(ctx context.Context, id int64, lock bool) (BackupLink, error) {
	var l BackupLink
	g := db.Gorm.WithContext(ctx)
	if lock {
		g = g.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	err := g.Take(&l, id).Error
	return l, translate(err, "get backup link")
}

func (db *DB) BackupLinkRow(ctx context.Context, id int64) (BackupLinkRow, error) {
	rows, err := db.linkRows(ctx, `WHERE b.id = ?`, id)
	if err == nil && len(rows) == 0 {
		err = ErrNotFound
	}
	if err != nil {
		return BackupLinkRow{}, err
	}
	return rows[0], nil
}

// BackupLinkBySecret finds the link a pairing code belongs to.
func (db *DB) BackupLinkBySecret(ctx context.Context, hash []byte) (BackupLink, error) {
	var l BackupLink
	err := db.Gorm.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("secret_hash = ?", hash).Take(&l).Error
	return l, translate(err, "get backup link by code")
}

func (db *DB) SaveBackupLink(ctx context.Context, l BackupLink) error {
	return translate(db.Gorm.WithContext(ctx).Save(&l).Error, "save backup link")
}

// CommunityBackups are a community's links on the main side.
func (db *DB) CommunityBackups(ctx context.Context, communityID int64) ([]BackupLinkRow, error) {
	return db.linkRows(ctx, `WHERE b.side = 'main' AND b.community_id = ? ORDER BY b.id`, communityID)
}

// KeptBackups are the communities this server keeps for others.
func (db *DB) KeptBackups(ctx context.Context) ([]BackupLinkRow, error) {
	return db.linkRows(ctx, `WHERE b.side = 'backup' ORDER BY b.id`)
}

// RequestedBackups wait for the instance admin.
func (db *DB) RequestedBackups(ctx context.Context) ([]BackupLinkRow, error) {
	return db.linkRows(ctx, `WHERE b.side = 'main' AND b.status = 'requested' ORDER BY b.id`)
}

func (db *DB) linkRows(ctx context.Context, where string, args ...any) ([]BackupLinkRow, error) {
	var out []BackupLinkRow
	err := db.Gorm.WithContext(ctx).Raw(linkRowSelect+where, args...).Scan(&out).Error
	return out, translate(err, "list backup links")
}

// LiveLinks are the links with one server that are not over.
func (db *DB) LiveLinks(ctx context.Context, key []byte, lock bool) ([]BackupLink, error) {
	var out []BackupLink
	g := db.Gorm.WithContext(ctx)
	if lock {
		g = g.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	err := g.Where("server_key = ? AND status IN ('offered', 'accepted', 'connected', 'leading', 'moved')", key).Order("id").Find(&out).Error
	return out, translate(err, "list live links")
}

// CommunityUID is the community's id shared by all servers.
func (db *DB) CommunityUID(ctx context.Context, id int64) (string, error) {
	var uid string
	err := db.Gorm.WithContext(ctx).Raw(`SELECT uid::text FROM communities WHERE id = ?`, id).Scan(&uid).Error
	if err == nil && uid == "" {
		err = errors.New("no such community")
	}
	return uid, translate(err, "community uid")
}
