package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/maniack/gorage/internal/notify"
	"github.com/maniack/gorage/internal/store"
)

// maxHold is how long unresolved reports may put an erasure off. GDPR allows
// to extend its month for an answer if the person is told why.
const maxHold = 30 * 24 * time.Hour

// hold puts a due erasure off while moderators have not looked at a report
// about the person. It does not concern banned people: an admin has decided.
func (s *Accounts) hold(ctx context.Context, userID int64) (held bool, err error) {
	err = s.db.InTx(ctx, func(tx *store.DB) error {
		u, err := tx.UserByID(ctx, userID)
		if err != nil {
			return err
		}
		if u.BannedAt != nil || u.DeleteAt == nil {
			return nil
		}
		until := u.DeleteAt.Add(maxHold)
		if !s.now().Before(until) {
			return nil
		}
		reported, err := tx.OpenReportsAbout(ctx, u.ID)
		if err != nil || len(reported) == 0 {
			return err
		}
		held = true
		if u.DeleteHeldUntil != nil {
			return nil // everybody knows
		}
		if err := tx.HoldDeletion(ctx, u.ID, until); err != nil {
			return err
		}
		if err := notify.Enqueue(ctx, tx.Gorm, u.ID, notify.AccountHeld, map[string]any{"Date": until.Format(time.DateOnly)},
			fmt.Sprintf("account_held:%d:%d", u.ID, until.UnixNano())); err != nil {
			return err
		}
		return tellReportedLeaves(ctx, tx, s.adminTgIDs, u, reported, until, true)
	})
	return held, err
}

// LatestErasure is until when unresolved reports about the person can put the
// erasure off; nil if there are none.
func (s *Accounts) LatestErasure(ctx context.Context, u store.User) (*time.Time, error) {
	if u.DeleteAt == nil || u.BannedAt != nil {
		return nil, nil
	}
	reported, err := s.db.OpenReportsAbout(ctx, u.ID)
	if err != nil || len(reported) == 0 {
		return nil, err
	}
	latest := u.DeleteAt.Add(maxHold).UTC()
	return &latest, nil
}

// tellReportedLeaves warns the moderators of the communities concerned and the
// instance admins that somebody with unresolved reports deletes the account.
func tellReportedLeaves(ctx context.Context, tx *store.DB, adminTgIDs []int64, u store.User, reported []store.ReportedIn, date time.Time, held bool) error {
	admins, err := adminIDs(ctx, tx, adminTgIDs)
	if err != nil {
		return err
	}
	for _, in := range reported {
		staff, err := tx.ModeratorIDs(ctx, in.CommunityID)
		if err != nil {
			return err
		}
		staff = append(staff, admins...)
		slices.Sort(staff)
		for _, id := range slices.Compact(staff) {
			if id == u.ID {
				continue
			}
			data := map[string]any{"Member": u.DisplayName, "Community": in.Community, "CommunityID": in.CommunityID, "Count": in.Count, "Date": date.Format(time.DateOnly), "Held": held}
			// The count: a new report about somebody who is leaving is news.
			key := fmt.Sprintf("reported_leaves:%d:%d:%d:%d:%d:%t", u.ID, in.CommunityID, id, date.UnixNano(), in.Count, held)
			if err := notify.Enqueue(ctx, tx.Gorm, id, notify.ReportedLeaves, data, key); err != nil {
				return err
			}
		}
	}
	return nil
}

// adminIDs are the instance admins who have an account.
func adminIDs(ctx context.Context, tx *store.DB, tgIDs []int64) ([]int64, error) {
	var out []int64
	for _, tg := range tgIDs {
		admin, err := tx.UserByTgID(ctx, tg)
		if errors.Is(err, store.ErrNotFound) {
			continue // has never signed in
		}
		if err != nil {
			return nil, err
		}
		out = append(out, admin.ID)
	}
	return out, nil
}
