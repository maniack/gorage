package app

import (
	"context"
	"errors"

	"github.com/maniack/gorage/internal/store"
)

// SuspendInvited suspends everyone who joined through the invite together
// with everyone they brought in, and revokes the invite, or the next person
// would come in by the same link. It returns the users it suspended.
//
// The rules are those of UpdateMember with Cascade: moderators only, and
// people the caller may not act on are skipped while their invitees are not.
func (s *Communities) SuspendInvited(ctx context.Context, p Principal, communityID int64, uid, reason string) ([]int64, error) {
	a, _, err := visible(ctx, s.db, communityID, p)
	if err != nil {
		return nil, err
	}
	if !a.moderator() {
		return nil, ErrForbidden
	}
	if reason, err = cleanReason(reason); err != nil {
		return nil, err
	}
	var out []int64
	err = s.db.InTx(ctx, func(tx *store.DB) error {
		inv, err := tx.InviteByUID(ctx, communityID, uid)
		if errors.Is(err, store.ErrNotFound) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		// Before reading the members: this waits for a concurrent accept, so
		// nobody slips in between.
		if err := tx.RevokeInvite(ctx, inv.Code, s.now()); err != nil {
			return err
		}
		if err := tx.LockCommunity(ctx, communityID); err != nil {
			return err
		}
		queue, err := tx.MembersByInvite(ctx, communityID, uid)
		if err != nil {
			return err
		}
		suspended := store.StatusSuspended
		seen := map[int64]bool{}
		for len(queue) > 0 {
			m := queue[0]
			queue = queue[1:]
			if seen[m.UserID] {
				continue
			}
			seen[m.UserID] = true
			if m.Status == store.StatusSuspended || !a.canActOn(m) {
				// Going on from their invitees gives each of those an entry in
				// the journal; one cascade from here would leave no trace.
				below, err := tx.InviteesOf(ctx, communityID, m.UserID)
				if err != nil {
					return err
				}
				queue = append(queue, below...)
				continue
			}
			ch, err := s.updateMember(ctx, tx, a, communityID, m.UserID, MemberPatch{Status: &suspended, Cascade: true, Reason: reason})
			if err != nil {
				return err
			}
			out = append(append(out, m.UserID), ch.Cascaded...)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
