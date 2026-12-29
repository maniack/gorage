package store

import (
	"context"
	"time"
)

// Invite mirrors the invites table.
type Invite struct {
	Code        string `gorm:"primaryKey"`  // secret: whoever has it can join
	UID         string `gorm:"default:(-)"` // set by the database; safe to show
	CommunityID int64
	CreatedBy   int64
	CreatedAt   time.Time
	ExpiresAt   time.Time
	MaxUses     int
	Uses        int
	RevokedAt   *time.Time
}

// InviteRow adds the creator's display name.
type InviteRow struct {
	Invite
	CreatorName string
}

func (db *DB) CreateInvite(ctx context.Context, inv Invite) (Invite, error) {
	return inv, translate(db.Gorm.WithContext(ctx).Create(&inv).Error, "create invite")
}

func (db *DB) InviteByCode(ctx context.Context, code string) (Invite, error) {
	var inv Invite
	err := db.Gorm.WithContext(ctx).Where("code = ?", code).Take(&inv).Error
	return inv, translate(err, "get invite")
}

// InviteByUID finds an invite by its public number.
func (db *DB) InviteByUID(ctx context.Context, communityID int64, uid string) (Invite, error) {
	var inv Invite
	err := db.Gorm.WithContext(ctx).Where("community_id = ? AND uid = ?", communityID, uid).Take(&inv).Error
	return inv, translate(err, "get invite by uid")
}

// Invites lists a community's invites, newest first; createdBy limits them
// to one creator.
func (db *DB) Invites(ctx context.Context, communityID int64, createdBy *int64, limit int) ([]InviteRow, error) {
	q := db.Gorm.WithContext(ctx).Table("invites i").
		Select("i.*, u.display_name AS creator_name").
		Joins("JOIN users u ON u.id = i.created_by").
		Where("i.community_id = ?", communityID)
	if createdBy != nil {
		q = q.Where("i.created_by = ?", *createdBy)
	}
	var out []InviteRow
	err := q.Order("i.created_at DESC, i.code").Limit(limit).Scan(&out).Error
	return out, translate(err, "list invites")
}

// RevokeInvite marks the invite revoked (idempotent).
func (db *DB) RevokeInvite(ctx context.Context, code string, now time.Time) error {
	err := db.Gorm.WithContext(ctx).Model(&Invite{}).Where("code = ? AND revoked_at IS NULL", code).Update("revoked_at", now).Error
	return translate(err, "revoke invite")
}

// ConsumeInvite atomically takes one use of a live invite; ErrNotFound if it
// is revoked, expired or used up.
func (db *DB) ConsumeInvite(ctx context.Context, code string, now time.Time) (Invite, error) {
	var inv Invite
	res := db.Gorm.WithContext(ctx).Raw(`
		UPDATE invites SET uses = uses + 1
		WHERE code = ? AND revoked_at IS NULL AND expires_at > ? AND uses < max_uses
		RETURNING *`, code, now).Scan(&inv)
	if res.Error != nil {
		return Invite{}, translate(res.Error, "consume invite")
	}
	if res.RowsAffected == 0 {
		return Invite{}, ErrNotFound
	}
	return inv, nil
}
