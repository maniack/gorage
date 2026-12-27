package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// --- People who can open locked copies

// Rescuer is the owner or somebody the owner appointed.
type Rescuer struct {
	UserID      int64
	DisplayName string
	Role        string
	KeyAddedAt  *time.Time
}

// Rescuers are the active ones: a suspended member opens nothing new.
func (db *DB) Rescuers(ctx context.Context, communityID int64) ([]Rescuer, error) {
	var out []Rescuer
	err := db.Gorm.WithContext(ctx).Raw(`
		SELECT m.user_id, u.display_name, m.role, r.key_added_at
		FROM memberships m JOIN users u ON u.id = m.user_id LEFT JOIN rescuers r ON r.community_id = m.community_id AND r.user_id = m.user_id
		WHERE m.community_id = ? AND m.status = 'active' AND u.banned_at IS NULL AND (m.role = 'owner' OR r.user_id IS NOT NULL)
		ORDER BY (m.role = 'owner') DESC, r.created_at, m.user_id`, communityID).Scan(&out).Error
	return out, translate(err, "list rescuers")
}

// RescueKeys are the public keys copies are locked to.
func (db *DB) RescueKeys(ctx context.Context, communityID int64) ([]string, error) {
	var out []string
	err := db.Gorm.WithContext(ctx).Raw(`
		SELECT r.recipient FROM rescuers r JOIN memberships m ON m.community_id = r.community_id AND m.user_id = r.user_id JOIN users u ON u.id = r.user_id
		WHERE r.community_id = ? AND r.recipient IS NOT NULL AND m.status = 'active' AND u.banned_at IS NULL ORDER BY r.recipient`, communityID).Scan(&out).Error
	return out, translate(err, "list rescue keys")
}

func (db *DB) AddRescuer(ctx context.Context, communityID, userID int64) error {
	return translate(db.Gorm.WithContext(ctx).Exec(`INSERT INTO rescuers (community_id, user_id) VALUES (?, ?) ON CONFLICT DO NOTHING`, communityID, userID).Error, "add rescuer")
}

func (db *DB) RemoveRescuer(ctx context.Context, communityID, userID int64) error {
	return translate(db.Gorm.WithContext(ctx).Exec(`DELETE FROM rescuers WHERE community_id = ? AND user_id = ?`, communityID, userID).Error, "remove rescuer")
}

// SetRescueKey fails with ErrNotFound for somebody who is not a rescuer.
func (db *DB) SetRescueKey(ctx context.Context, communityID, userID int64, recipient string, now time.Time) error {
	r := db.Gorm.WithContext(ctx).Exec(`UPDATE rescuers SET recipient = ?, key_added_at = ? WHERE community_id = ? AND user_id = ?`, recipient, now, communityID, userID)
	if r.Error == nil && r.RowsAffected == 0 {
		return ErrNotFound
	}
	return translate(r.Error, "set rescue key")
}

// --- Main side

// DueCopies are connected backups whose last complete copy is older than
// before; than soon, if somebody lets the backup read their data; or than the
// latest answer to that question or the last change of owner.
func (db *DB) DueCopies(ctx context.Context, before, soon time.Time) ([]BackupLink, error) {
	var out []BackupLink
	err := db.Gorm.WithContext(ctx).Where(`side = 'main' AND status = 'connected' AND NOT community_moved(community_id) AND (copied_at IS NULL OR copied_at < ? OR EXISTS (
		SELECT 1 FROM backup_consents c WHERE c.link_id = backup_links.id AND ((c.allowed AND copied_at < ?) OR c.answered_at >= copied_at)) OR EXISTS (
		SELECT 1 FROM ownership_transfers o WHERE o.community_id = backup_links.community_id AND o.accepted_at >= copied_at))`, before, soon).Order("copied_at NULLS FIRST, id").Find(&out).Error
	return out, translate(err, "list due copies")
}

// CopyDone and CopyFailed touch only their own columns: the link may change
// meanwhile.
func (db *DB) CopyDone(ctx context.Context, linkID int64, at time.Time) error {
	return translate(db.Gorm.WithContext(ctx).Exec(`UPDATE backup_links SET copied_at = ?, copy_problem = NULL WHERE id = ?`, at, linkID).Error, "record copy")
}

func (db *DB) CopyFailed(ctx context.Context, linkID int64, problem string) error {
	return translate(db.Gorm.WithContext(ctx).Exec(`UPDATE backup_links SET copy_problem = ? WHERE id = ?`, problem, linkID).Error, "record copy problem")
}

// WithCopyLock runs fn unless another replica is copying this link.
func (db *DB) WithCopyLock(ctx context.Context, linkID int64, fn func() error) error {
	conn, err := db.Pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("copy lock: %w", err)
	}
	defer conn.Release()
	const key = `hashtextextended('backup_copy:' || $1::bigint, 0)`
	var ok bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(`+key+`)`, linkID).Scan(&ok); err != nil {
		return fmt.Errorf("copy lock: %w", err)
	}
	if !ok {
		return nil
	}
	err = fn()
	if _, uerr := conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock(`+key+`)`, linkID); uerr != nil {
		// The lock belongs to the connection, so do not give it back to the pool.
		err = errors.Join(err, uerr, conn.Conn().Close(context.WithoutCancel(ctx)))
	}
	return err
}

// SentItems maps the names a backup has to their digests.
func (db *DB) SentItems(ctx context.Context, linkID int64) (map[string][]byte, error) {
	r, err := db.Pool.Query(ctx, `SELECT name, digest FROM backup_sent WHERE link_id = $1`, linkID)
	if err != nil {
		return nil, fmt.Errorf("list sent items: %w", err)
	}
	out := map[string][]byte{}
	var name string
	var digest []byte
	_, err = pgx.ForEachRow(r, []any{&name, &digest}, func() error { out[name] = digest; digest = nil; return nil })
	if err != nil {
		return nil, fmt.Errorf("list sent items: %w", err)
	}
	return out, nil
}

func (db *DB) SaveSentItems(ctx context.Context, linkID int64, names []string, digests [][]byte) error {
	_, err := db.Pool.Exec(ctx, `INSERT INTO backup_sent (link_id, name, digest) SELECT $1, * FROM unnest($2::text[], $3::bytea[])
		ON CONFLICT (link_id, name) DO UPDATE SET digest = EXCLUDED.digest`, linkID, names, digests)
	return translate(err, "save sent items")
}

func (db *DB) ForgetSentItems(ctx context.Context, linkID int64, names []string) error {
	_, err := db.Pool.Exec(ctx, `DELETE FROM backup_sent WHERE link_id = $1 AND name = ANY($2)`, linkID, names)
	return translate(err, "forget sent items")
}

// --- Backup side

// KeptLink is the connected link a server may send copies for.
func (db *DB) KeptLink(ctx context.Context, serverKey []byte, communityUID string) (BackupLink, error) {
	var l BackupLink
	err := db.Gorm.WithContext(ctx).Where("side = 'backup' AND status = 'connected' AND server_key = ? AND community_uid::text = ?", serverKey, communityUID).Take(&l).Error
	return l, translate(err, "get kept link")
}

// CopySize is what a community's copy takes, replaced versions included.
func (db *DB) CopySize(ctx context.Context, linkID int64) (int64, error) {
	var n int64
	err := db.Gorm.WithContext(ctx).Raw(`SELECT coalesce(sum(size), 0)::bigint FROM backup_items WHERE link_id = ?`, linkID).Scan(&n).Error
	return n, translate(err, "copy size")
}

// ReplaceItem makes blobKey the current version of an item. Of the earlier
// ones it keeps one a day, and returns the file no longer needed, if any.
func (db *DB) ReplaceItem(ctx context.Context, linkID int64, name, blobKey string, size int64, now time.Time) (drop []string, err error) {
	err = db.InTx(ctx, func(tx *DB) error {
		// One writer per link: the main server may repeat a request.
		if err := tx.Gorm.Exec(`SELECT 1 FROM backup_links WHERE id = ? FOR UPDATE`, linkID).Error; err != nil {
			return translate(err, "lock backup link")
		}
		if err := tx.Gorm.Raw(`DELETE FROM backup_items c WHERE link_id = ? AND name = ? AND replaced_at IS NULL AND EXISTS (
				SELECT 1 FROM backup_items o WHERE o.link_id = c.link_id AND o.name = c.name AND o.replaced_at IS NOT NULL AND o.received_at > c.received_at - interval '1 day')
			RETURNING blob_key`, linkID, name).Scan(&drop).Error; err != nil {
			return translate(err, "drop item version")
		}
		if err := tx.Gorm.Exec(`UPDATE backup_items SET replaced_at = ? WHERE link_id = ? AND name = ? AND replaced_at IS NULL`, now, linkID, name).Error; err != nil {
			return translate(err, "replace item")
		}
		return translate(tx.Gorm.Exec(`INSERT INTO backup_items (link_id, name, blob_key, size, received_at) VALUES (?, ?, ?, ?, ?)`, linkID, name, blobKey, size, now).Error, "add item")
	})
	return drop, err
}

// FinishCopy retires the items that are not in names and returns the names
// that never arrived, as many as fit into an answer.
func (db *DB) FinishCopy(ctx context.Context, linkID int64, names []string, now time.Time) (missing []string, err error) {
	err = pgx.BeginFunc(ctx, db.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE backup_items SET replaced_at = $3 WHERE link_id = $1 AND replaced_at IS NULL AND name <> ALL($2)`, linkID, names, now); err != nil {
			return err
		}
		r, err := tx.Query(ctx, `SELECT n FROM unnest($2::text[]) n WHERE NOT EXISTS (SELECT 1 FROM backup_items WHERE link_id = $1 AND name = n AND replaced_at IS NULL) LIMIT 10000`, linkID, names)
		if err != nil {
			return err
		}
		if missing, err = pgx.CollectRows(r, pgx.RowTo[string]); err != nil || len(missing) > 0 {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE backup_links SET copied_at = $2 WHERE id = $1`, linkID, now)
		return err
	})
	return missing, translate(err, "finish copy")
}

// CurrentItem is where an item's current version is stored.
func (db *DB) CurrentItem(ctx context.Context, linkID int64, name string) (string, error) {
	var key string
	err := db.Pool.QueryRow(ctx, `SELECT blob_key FROM backup_items WHERE link_id = $1 AND name = $2 AND replaced_at IS NULL`, linkID, name).Scan(&key)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return key, translate(err, "get item")
}

// DropReplacedItems forgets versions replaced before the given time and
// returns their files.
func (db *DB) DropReplacedItems(ctx context.Context, before time.Time) ([]string, error) {
	var keys []string
	err := db.Gorm.WithContext(ctx).Raw(`DELETE FROM backup_items WHERE replaced_at < ? RETURNING blob_key`, before).Scan(&keys).Error
	return keys, translate(err, "drop replaced items")
}

// DropCopy forgets everything kept for a link and returns the files.
func (db *DB) DropCopy(ctx context.Context, linkID int64) ([]string, error) {
	var keys []string
	err := db.Gorm.WithContext(ctx).Raw(`DELETE FROM backup_items WHERE link_id = ? RETURNING blob_key`, linkID).Scan(&keys).Error
	return keys, translate(err, "drop copy")
}
