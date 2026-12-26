package store

import (
	"context"
	"fmt"
	"time"
)

// QuotaUsage is the raw material of a member's invite quota (DESIGN §2
// "Vouching and invite quota") in one community.
type QuotaUsage struct {
	Used         int        // joins through the member's invites within the window
	OldestUse    *time.Time // the earliest of those joins
	Bonus        int        // distinct authors of counted positive reviews within the window
	PenaltyUntil *time.Time // set while a violation by an invitee is within the penalty period
}

// InviteQuotaUsage counts what the quota rules need. Reviews from people with
// a direct invite link to the member (either direction, any community) do not
// count, and each author counts once per window.
func (db *DB) InviteQuotaUsage(ctx context.Context, communityID, userID int64, now time.Time, window, penalty time.Duration) (QuotaUsage, error) {
	var out QuotaUsage
	err := db.Gorm.WithContext(ctx).Raw(`
		SELECT
			(SELECT count(*) FROM memberships j
				WHERE j.community_id = @c AND j.invited_by = @u AND j.user_id <> @u AND j.joined_at > @since) AS used,
			(SELECT min(j.joined_at) FROM memberships j
				WHERE j.community_id = @c AND j.invited_by = @u AND j.user_id <> @u AND j.joined_at > @since) AS oldest_use,
			(SELECT count(DISTINCT r.author_id) FROM reviews r
				WHERE r.target_id = @u AND r.positive AND r.created_at > @since
				  AND NOT EXISTS (SELECT 1 FROM memberships e
					WHERE (e.user_id = r.author_id AND e.invited_by = @u) OR (e.user_id = @u AND e.invited_by = r.author_id))) AS bonus,
			(SELECT max(v.at) + CAST(@penalty AS interval) FROM (
				SELECT iu.banned_at AS at FROM memberships i JOIN users iu ON iu.id = i.user_id
					WHERE i.invited_by = @u AND i.user_id <> @u
				UNION ALL
				SELECT s.suspended_at FROM memberships i JOIN memberships s ON s.user_id = i.user_id
					WHERE i.invited_by = @u AND i.user_id <> @u
			) v WHERE v.at > @penaltySince) AS penalty_until`,
		map[string]any{
			"c": communityID, "u": userID, "since": now.Add(-window),
			"penalty": fmt.Sprintf("%d seconds", int64(penalty.Seconds())), "penaltySince": now.Add(-penalty),
		}).Scan(&out).Error
	return out, translate(err, "count invite quota")
}

// LockMembership takes a row lock on a membership until the transaction
// ends; accepts through one inviter's invites are serialised by it, so that
// concurrent joins cannot exceed the quota.
func (db *DB) LockMembership(ctx context.Context, communityID, userID int64) error {
	var n int
	err := db.Gorm.WithContext(ctx).Raw(`SELECT 1 FROM memberships WHERE community_id = ? AND user_id = ? FOR UPDATE`, communityID, userID).Scan(&n).Error
	return translate(err, "lock membership")
}
