package store

import (
	"context"
	"time"
)

// Warning is a moderator's, or an instance admin's without a community.
type Warning struct {
	ID          int64
	UserID      int64
	CommunityID *int64
	IssuedBy    *int64
	Reason      string
	CreatedAt   time.Time
	WithdrawnAt *time.Time
}

type WarningRow struct {
	Warning
	Community *string
}

func (db *DB) AddWarning(ctx context.Context, w Warning) (id int64, err error) {
	err = db.Gorm.WithContext(ctx).Create(&w).Error
	return w.ID, translate(err, "add warning")
}

func (db *DB) WarningByID(ctx context.Context, id int64) (Warning, error) {
	var w Warning
	err := db.Gorm.WithContext(ctx).Take(&w, id).Error
	return w, translate(err, "get warning")
}

func (db *DB) WithdrawWarning(ctx context.Context, id int64, now time.Time) error {
	return translate(db.Gorm.WithContext(ctx).Exec(`UPDATE warnings SET withdrawn_at = ? WHERE id = ?`, now, id).Error, "withdraw warning")
}

// Warnings about a person that stand, newest first.
func (db *DB) Warnings(ctx context.Context, userID int64) ([]WarningRow, error) {
	var out []WarningRow
	err := db.Gorm.WithContext(ctx).Raw(`SELECT w.*, c.title AS community FROM warnings w LEFT JOIN communities c ON c.id = w.community_id
		WHERE w.user_id = ? AND w.withdrawn_at IS NULL ORDER BY w.id DESC`, userID).Scan(&out).Error
	return out, translate(err, "list warnings")
}

// WarnableIn are the communities where moderator may warn user: their own
// ones, as for a suspension (nobody warns an owner, only an owner a moderator).
func (db *DB) WarnableIn(ctx context.Context, moderator, user int64) ([]CommunityRef, error) {
	var out []CommunityRef
	err := db.Gorm.WithContext(ctx).Raw(`SELECT c.id, c.title FROM memberships a JOIN memberships t ON t.community_id = a.community_id JOIN communities c ON c.id = a.community_id
		WHERE a.user_id = ? AND t.user_id = ? AND a.user_id <> t.user_id AND a.status = 'active' AND t.status = 'active' AND c.moved_to IS NULL
			AND ((a.role = 'owner' AND t.role <> 'owner') OR (a.role = 'moderator' AND t.role = 'member')) ORDER BY c.id`, moderator, user).Scan(&out).Error
	return out, translate(err, "list communities to warn in")
}

// ModeratedBy are the communities somebody moderates.
func (db *DB) ModeratedBy(ctx context.Context, userID int64) ([]int64, error) {
	var ids []int64
	err := db.Gorm.WithContext(ctx).Raw(`SELECT community_id FROM memberships WHERE user_id = ? AND status = 'active' AND role IN ('moderator', 'owner')`, userID).Scan(&ids).Error
	return ids, translate(err, "list moderated communities")
}
