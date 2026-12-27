package store

import (
	"context"
	"time"
)

// OwnershipTransfer is an offer of the owner's role, or an accepted one.
type OwnershipTransfer struct {
	ID          int64
	CommunityID int64
	FromUserID  int64
	ToUserID    int64
	OfferedAt   time.Time
	ExpiresAt   time.Time
	AcceptedAt  *time.Time
}

// LockCommunity serialises changes of roles, so that a community always has
// exactly one owner. Call it in a transaction, before reading memberships.
func (db *DB) LockCommunity(ctx context.Context, communityID int64) error {
	return translate(db.Gorm.WithContext(ctx).Exec(`SELECT 1 FROM communities WHERE id = ? FOR NO KEY UPDATE`, communityID).Error, "lock community")
}

// OwnershipOffer returns the offer waiting for an answer, or ErrNotFound.
func (db *DB) OwnershipOffer(ctx context.Context, communityID int64, now time.Time) (OwnershipTransfer, error) {
	var o OwnershipTransfer
	err := db.Gorm.WithContext(ctx).Where("community_id = ? AND accepted_at IS NULL AND expires_at > ?", communityID, now).Take(&o).Error
	return o, translate(err, "get ownership offer")
}

// CreateOwnershipOffer fails with ErrDuplicate while another offer waits.
func (db *DB) CreateOwnershipOffer(ctx context.Context, o OwnershipTransfer) error {
	g := db.Gorm.WithContext(ctx)
	if err := g.Exec(`DELETE FROM ownership_transfers WHERE community_id = ? AND accepted_at IS NULL AND expires_at <= ?`, o.CommunityID, o.OfferedAt).Error; err != nil {
		return translate(err, "drop expired ownership offer")
	}
	return translate(g.Create(&o).Error, "create ownership offer")
}

func (db *DB) DeleteOwnershipOffer(ctx context.Context, id int64) error {
	return translate(db.Gorm.WithContext(ctx).Exec(`DELETE FROM ownership_transfers WHERE id = ? AND accepted_at IS NULL`, id).Error, "delete ownership offer")
}

// TransferOwnership carries out an offer: the previous owner stays as a
// moderator and a rescuer, so that backups keep being made.
func (db *DB) TransferOwnership(ctx context.Context, o OwnershipTransfer, now time.Time) error {
	g := db.Gorm.WithContext(ctx)
	if err := g.Exec(`UPDATE memberships SET role = CASE WHEN user_id = ? THEN 'owner' ELSE 'moderator' END WHERE community_id = ? AND user_id IN ?`,
		o.ToUserID, o.CommunityID, []int64{o.FromUserID, o.ToUserID}).Error; err != nil {
		return translate(err, "transfer ownership")
	}
	if err := db.AddRescuer(ctx, o.CommunityID, o.FromUserID); err != nil {
		return err
	}
	return translate(g.Exec(`UPDATE ownership_transfers SET accepted_at = ? WHERE id = ?`, now, o.ID).Error, "record ownership transfer")
}

// OwnerChangedSinceCopy reports whether the owner's role has changed hands
// after a server got its last copy; with fromTgID, whether that person gave
// it away then. Such a server names the wrong owner.
func (db *DB) OwnerChangedSinceCopy(ctx context.Context, communityID int64, serverKey []byte, fromTgID *int64) (bool, error) {
	since, err := db.LastCopy(ctx, communityID, serverKey)
	if err != nil {
		return false, err
	}
	var changed bool
	err = db.Gorm.WithContext(ctx).Raw(`
		SELECT EXISTS (SELECT 1 FROM ownership_transfers t JOIN users u ON u.id = t.from_user_id
			WHERE t.community_id = ? AND t.accepted_at > coalesce(CAST(? AS timestamptz), '-infinity') AND (CAST(? AS bigint) IS NULL OR u.tg_id = ?))`,
		communityID, since, fromTgID, fromTgID).Scan(&changed).Error
	return changed, translate(err, "check for a change of owner")
}
