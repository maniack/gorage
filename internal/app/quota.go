package app

import (
	"context"
	"time"

	"github.com/maniack/gorage/internal/store"
)

// QuotaConfig holds the instance-wide invite quota numbers (DESIGN §2
// "Vouching and invite quota"); a community only turns the quota on or off.
type QuotaConfig struct {
	Base        int           // invites per window without any bonus
	Cap         int           // the most a member can have per window
	Window      time.Duration // rolling window for joins and bonus reviews
	FreeMembers int           // below this many active members the quota does not apply
	Penalty     time.Duration // quota is 0 this long after an invitee's violation
}

// DefaultQuotaConfig matches the command-line defaults.
func DefaultQuotaConfig() QuotaConfig {
	return QuotaConfig{Base: 3, Cap: 10, Window: 30 * 24 * time.Hour, FreeMembers: 50, Penalty: 30 * 24 * time.Hour}
}

// InviteAllowance is a member's quota in one community.
type InviteAllowance struct {
	Limited   bool // false: no quota applies to this member right now
	Allowance int
	Used      int
	Left      int
	NextAt    *time.Time // when the next invite frees up, if none is left
}

// SetInviteQuota replaces the quota numbers.
func (s *Communities) SetInviteQuota(q QuotaConfig) { s.quota = q }

// allowance computes the quota of the member with access a; db may be a
// transaction.
func (s *Communities) allowance(ctx context.Context, db *store.DB, c store.Community, a access) (InviteAllowance, error) {
	if !c.InviteQuota || !a.active() || a.moderator() {
		return InviteAllowance{}, nil
	}
	n, err := db.MemberCount(ctx, c.ID)
	if err != nil {
		return InviteAllowance{}, err
	}
	if n < s.quota.FreeMembers {
		return InviteAllowance{}, nil // a young community grows freely
	}
	now := s.now()
	u, err := db.InviteQuotaUsage(ctx, c.ID, a.member.UserID, now, s.quota.Window, s.quota.Penalty)
	if err != nil {
		return InviteAllowance{}, err
	}
	out := InviteAllowance{Limited: true, Used: u.Used, Allowance: min(s.quota.Cap, s.quota.Base+u.Bonus)}
	if u.PenaltyUntil != nil && u.PenaltyUntil.After(now) {
		out.Allowance = 0
	}
	out.Left = max(0, out.Allowance-out.Used)
	if out.Left == 0 {
		switch {
		case out.Allowance == 0 && u.PenaltyUntil != nil:
			t := u.PenaltyUntil.UTC()
			out.NextAt = &t
		case u.OldestUse != nil:
			t := u.OldestUse.Add(s.quota.Window).UTC()
			out.NextAt = &t
		}
	}
	return out, nil
}
