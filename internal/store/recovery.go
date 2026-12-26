package store

import (
	"context"
	"encoding/json"
	"time"
)

// Recovery statuses.
const (
	RecoveryRequested = "requested"
	RecoveryDone      = "done"
	RecoveryRefused   = "refused"
)

type RecoveryRequest struct {
	LinkID    int64  `gorm:"primaryKey"`
	PersonUID string `gorm:"primaryKey"`
	UserID    int64
	BotID     int64
	InitData  string
	Status    string
	CreatedAt time.Time
	DecidedAt *time.Time
	Person    json.RawMessage
}

type RecoveryRow struct {
	RecoveryRequest
	DisplayName string
	TgUsername  *string
}

// SaveRecovery stores a request; asking again reopens a refused one.
func (db *DB) SaveRecovery(ctx context.Context, r RecoveryRequest) error {
	return translate(db.Gorm.WithContext(ctx).Exec(`
		INSERT INTO recovery_requests (link_id, person_uid, user_id, bot_id, init_data, created_at) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (link_id, person_uid) DO UPDATE SET user_id = EXCLUDED.user_id, bot_id = EXCLUDED.bot_id, init_data = EXCLUDED.init_data,
			status = 'requested', created_at = EXCLUDED.created_at, decided_at = NULL
		WHERE recovery_requests.status <> 'done'`, r.LinkID, r.PersonUID, r.UserID, r.BotID, r.InitData, r.CreatedAt).Error, "save recovery request")
}

func (db *DB) Recovery(ctx context.Context, linkID int64, personUID string) (RecoveryRequest, error) {
	var r RecoveryRequest
	err := db.Gorm.WithContext(ctx).Where("link_id = ? AND person_uid::text = ?", linkID, personUID).Take(&r).Error
	return r, translate(err, "get recovery request")
}

func (db *DB) Recoveries(ctx context.Context, linkID int64) ([]RecoveryRow, error) {
	var out []RecoveryRow
	err := db.Gorm.WithContext(ctx).Raw(`SELECT r.*, u.display_name, u.tg_username FROM recovery_requests r JOIN users u ON u.id = r.user_id WHERE r.link_id = ? ORDER BY r.created_at, r.person_uid`, linkID).Scan(&out).Error
	return out, translate(err, "list recovery requests")
}

func (db *DB) KeepOpenedPerson(ctx context.Context, linkID int64, personUID string, person json.RawMessage) error {
	return translate(db.Gorm.WithContext(ctx).Exec(`UPDATE recovery_requests SET person = ? WHERE link_id = ? AND person_uid::text = ?`, person, linkID, personUID).Error, "keep opened person")
}

func (db *DB) DecideRecovery(ctx context.Context, linkID int64, personUID, status string, now time.Time) error {
	return translate(db.Gorm.WithContext(ctx).Exec(`UPDATE recovery_requests SET status = ?, decided_at = ?, person = NULL WHERE link_id = ? AND person_uid::text = ?`,
		status, now, linkID, personUID).Error, "decide recovery")
}

// RescueSession is the access of a rescuer's program.
type RescueSession struct {
	TokenHash []byte `gorm:"primaryKey"`
	LinkID    int64
	UserID    int64
	ExpiresAt time.Time
}

func (db *DB) CreateRescueSession(ctx context.Context, s RescueSession) error {
	return translate(db.Gorm.WithContext(ctx).Create(&s).Error, "create rescue session")
}

func (db *DB) RescueSession(ctx context.Context, hash []byte, now time.Time) (RescueSession, error) {
	var s RescueSession
	err := db.Gorm.WithContext(ctx).Where("token_hash = ? AND expires_at > ?", hash, now).Take(&s).Error
	return s, translate(err, "get rescue session")
}

func (db *DB) DeleteExpiredRescueSessions(ctx context.Context, now time.Time) error {
	return translate(db.Gorm.WithContext(ctx).Exec(`DELETE FROM rescue_sessions WHERE expires_at <= ?`, now).Error, "delete rescue sessions")
}

// ListingSellerPerson finds, by a listing's global id, which person of the
// kept community sells it.
func (db *DB) ListingSellerPerson(ctx context.Context, linkID int64, listingUID string) (string, error) {
	var uid string
	r := db.Gorm.WithContext(ctx).Raw(`SELECT p.person_uid::text FROM listings l JOIN users u ON u.id = l.seller_id JOIN kept_people p ON p.tg_id = u.tg_id AND p.link_id = ? WHERE l.uid::text = ?`, linkID, listingUID).Scan(&uid)
	if r.Error == nil && r.RowsAffected == 0 {
		return "", ErrNotFound
	}
	return uid, translate(r.Error, "find seller")
}
