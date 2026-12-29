package store

import (
	"context"
	"time"
)

// DeletionRequest is a banned person's request to erase their account.
type DeletionRequest struct {
	UserID    int64
	Message   string
	CreatedAt time.Time
	RefusedAt *time.Time
	Refusal   string
}

// SaveDeletionRequest asks, or asks again after a refusal.
func (db *DB) SaveDeletionRequest(ctx context.Context, userID int64, message string, now time.Time) error {
	return translate(db.Gorm.WithContext(ctx).Exec(`
		INSERT INTO deletion_requests (user_id, message, created_at) VALUES (?, ?, ?)
		ON CONFLICT (user_id) DO UPDATE SET message = EXCLUDED.message, created_at = EXCLUDED.created_at, refused_at = NULL, refusal = ''`,
		userID, message, now).Error, "save deletion request")
}

func (db *DB) DeletionRequestOf(ctx context.Context, userID int64) (DeletionRequest, error) {
	var r DeletionRequest
	err := db.Gorm.WithContext(ctx).Where("user_id = ?", userID).Take(&r).Error
	return r, translate(err, "get deletion request")
}

func (db *DB) DropDeletionRequest(ctx context.Context, userID int64) error {
	return translate(db.Gorm.WithContext(ctx).Exec(`DELETE FROM deletion_requests WHERE user_id = ?`, userID).Error, "drop deletion request")
}

// RefuseDeletion fails with ErrNotFound if nothing waits for an answer.
func (db *DB) RefuseDeletion(ctx context.Context, userID int64, reason string, now time.Time) error {
	r := db.Gorm.WithContext(ctx).Exec(`UPDATE deletion_requests SET refused_at = ?, refusal = ? WHERE user_id = ? AND refused_at IS NULL`, now, reason, userID)
	if r.Error == nil && r.RowsAffected == 0 {
		return ErrNotFound
	}
	return translate(r.Error, "refuse deletion")
}

// DeletionRequestRow is a request with what the admin needs to decide.
type DeletionRequestRow struct {
	DeletionRequest
	Name        string
	BannedAt    time.Time
	BanReason   string
	OpenReports int64 // about the person or their listings
}

// WaitingDeletionRequests are those without an answer, the oldest first.
func (db *DB) WaitingDeletionRequests(ctx context.Context) ([]DeletionRequestRow, error) {
	var out []DeletionRequestRow
	err := db.Gorm.WithContext(ctx).Raw(`
		SELECT q.*, u.display_name AS name, u.banned_at, u.ban_reason,
			(SELECT count(*) FROM reports r WHERE r.status = 'open' AND ((r.target_type = 'user' AND r.target_id = u.id)
				OR (r.target_type = 'listing' AND r.target_id IN (SELECT id FROM listings WHERE seller_id = u.id)))) AS open_reports
		FROM deletion_requests q JOIN users u ON u.id = q.user_id
		WHERE q.refused_at IS NULL AND u.banned_at IS NOT NULL AND u.delete_at IS NULL ORDER BY q.created_at`).Scan(&out).Error
	return out, translate(err, "list deletion requests")
}
