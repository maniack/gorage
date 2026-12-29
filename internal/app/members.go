package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/maniack/gorage/internal/notify"
	"github.com/maniack/gorage/internal/store"
)

// Members lists a community's members. Moderators see every status (to
// approve and reinstate); members see active members only.
func (s *Communities) Members(ctx context.Context, p Principal, communityID int64) ([]store.MemberRow, error) {
	a, _, err := visible(ctx, s.db, communityID, p)
	if err != nil {
		return nil, err
	}
	statuses := []string{store.StatusActive}
	switch {
	case a.moderator() || a.admin:
		statuses = []string{store.StatusActive, store.StatusPending, store.StatusSuspended}
	case !a.active():
		return nil, ErrForbidden // pending members do not see the member list yet
	}
	// Ordinary members see only themselves, their inviter and their invitees.
	near := !a.moderator() && !a.admin
	rows, err := s.db.Members(ctx, communityID, statuses, p.User.ID, near)
	if near {
		// How their inviter got in is not their business.
		for i, m := range rows {
			if m.UserID != p.User.ID && (m.InvitedBy == nil || *m.InvitedBy != p.User.ID) {
				rows[i].InviteUID = nil
			}
		}
	}
	return rows, err
}

// MemberPatch changes a member's role and/or status. Cascade (only with
// status=suspended) also suspends everyone the member brought in, directly
// or transitively.
type MemberPatch struct {
	Role    *string
	Status  *string
	Cascade bool
	Reason  string // the moderator's stated reason, published in the journal
}

// MemberChange is the outcome of UpdateMember.
type MemberChange struct {
	Member   store.Membership
	Cascaded []int64 // users suspended through the cascade
}

// UpdateMember applies a moderation action:
//   - role member↔moderator: owner only, active members only;
//   - status: moderators; pending→active (approve), pending→suspended
//     (reject), active→suspended, suspended→active (reinstate).
//
// Nobody can act on the owner or on themselves; only the owner acts on
// moderators. Cascade skips members the caller may not act on, but walks
// through them to their own invitees.
func (s *Communities) UpdateMember(ctx context.Context, p Principal, communityID, userID int64, in MemberPatch) (MemberChange, error) {
	a, _, err := visible(ctx, s.db, communityID, p)
	if err != nil {
		return MemberChange{}, err
	}
	if !a.moderator() {
		return MemberChange{}, ErrForbidden
	}
	if in.Role == nil && in.Status == nil {
		return MemberChange{}, invalid("role", "nothing to change: set role or status")
	}
	if in.Cascade && (in.Status == nil || *in.Status != store.StatusSuspended) {
		return MemberChange{}, invalid("cascade", "only applies to status=suspended")
	}
	if in.Reason, err = cleanReason(in.Reason); err != nil {
		return MemberChange{}, err
	}
	var out MemberChange
	err = s.db.InTx(ctx, func(tx *store.DB) error {
		var err error
		out, err = s.updateMember(ctx, tx, a, communityID, userID, in)
		return err
	})
	return out, err
}

// updateMember applies a checked patch inside tx. Suspending an active
// member and reinstating a suspended one are sanctions and go to the
// journal; approving or rejecting a pending one is not.
func (s *Communities) updateMember(ctx context.Context, tx *store.DB, a access, communityID, userID int64, in MemberPatch) (MemberChange, error) {
	var out MemberChange
	err := func() error {
		// The target may be accepting the owner's role right now.
		if err := tx.LockCommunity(ctx, communityID); err != nil {
			return err
		}
		target, err := tx.MembershipOf(ctx, communityID, userID)
		if errors.Is(err, store.ErrNotFound) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if !a.canActOn(target) {
			return ErrForbidden
		}
		if in.Role != nil {
			if err := checkRoleChange(a, target, *in.Role); err != nil {
				return err
			}
		}
		if in.Status != nil {
			if err := checkStatusChange(target.Status, *in.Status); err != nil {
				return err
			}
		}
		if err := tx.SetMembership(ctx, communityID, userID, in.Role, in.Status, s.now()); err != nil {
			return err
		}
		if target.Status == store.StatusPending && in.Status != nil && *in.Status == store.StatusActive {
			c, err := tx.CommunityByID(ctx, communityID)
			if err != nil {
				return err
			}
			data := map[string]any{"Community": c.Title, "CommunityID": c.ID}
			if err := notify.Enqueue(ctx, tx.Gorm, userID, notify.MemberApproved, data, fmt.Sprintf("member_approved:%d:%d", communityID, userID)); err != nil {
				return err
			}
		}
		if in.Cascade {
			if out.Cascaded, err = suspendDescendants(ctx, tx, a, communityID, userID, s.now()); err != nil {
				return err
			}
		}
		if in.Status != nil && *in.Status == store.StatusSuspended && target.Status != store.StatusSuspended {
			if err := s.tellSuspended(ctx, tx, target, out.Cascaded, in.Reason); err != nil {
				return err
			}
		}
		if in.Status != nil {
			action := ""
			switch {
			case target.Status == store.StatusActive && *in.Status == store.StatusSuspended:
				action = store.JournalMemberSuspended
			case target.Status == store.StatusSuspended && *in.Status == store.StatusActive:
				action = store.JournalMemberReinstated
			}
			if action != "" {
				t, err := tx.TrustNumbers(ctx, userID)
				if err != nil {
					return err
				}
				t.Kind, t.Invitees = "member", len(out.Cascaded)
				if err := tx.AppendJournal(ctx, communityID, action, in.Reason, t, s.now()); err != nil {
					return err
				}
			}
		}
		out.Member, err = tx.MembershipOf(ctx, communityID, userID)
		return err
	}()
	return out, err
}

// tellSuspended gives the people concerned the reason and a way to object.
// The reason is about target: those suspended along with them learn only that.
func (s *Communities) tellSuspended(ctx context.Context, tx *store.DB, target store.Membership, cascaded []int64, reason string) error {
	c, err := tx.CommunityByID(ctx, target.CommunityID)
	if err != nil {
		return err
	}
	tell := func(userID int64, how, reason string) error {
		// The time: somebody may be suspended again later.
		return notify.Enqueue(ctx, tx.Gorm, userID, notify.MemberSuspended, map[string]any{"Community": c.Title, "How": how, "Reason": reason},
			fmt.Sprintf("member_suspended:%d:%d:%d", c.ID, userID, s.now().UnixNano()))
	}
	how := "suspended"
	if target.Status == store.StatusPending {
		how = "rejected"
	}
	if err := tell(target.UserID, how, reason); err != nil {
		return err
	}
	for _, id := range cascaded {
		if err := tell(id, "with_inviter", ""); err != nil {
			return err
		}
	}
	return nil
}

// maxReason bounds a moderator's stated reason (the journal's column check).
const maxReason = 1000

func cleanReason(reason string) (string, error) { return cleanText("reason", reason) }

func cleanText(field, text string) (string, error) {
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) > maxReason {
		return "", invalid(field, fmt.Sprintf("at most %d characters", maxReason))
	}
	return text, nil
}

func checkRoleChange(a access, target store.Membership, role string) error {
	switch {
	case !a.owner():
		return ErrForbidden
	case role != store.RoleMember && role != store.RoleModerator:
		return invalid("role", "must be member or moderator")
	case target.Status != store.StatusActive:
		return invalid("role", "only active members can change role")
	}
	return nil
}

var statusTransitions = map[string][]string{
	store.StatusPending:   {store.StatusActive, store.StatusSuspended},
	store.StatusActive:    {store.StatusSuspended},
	store.StatusSuspended: {store.StatusActive},
}

func checkStatusChange(from, to string) error {
	if from == to {
		return nil
	}
	for _, ok := range statusTransitions[from] {
		if ok == to {
			return nil
		}
	}
	return invalid("status", "cannot change from "+from+" to "+to)
}

func suspendDescendants(ctx context.Context, tx *store.DB, a access, communityID, rootID int64, now time.Time) ([]int64, error) {
	desc, err := tx.Descendants(ctx, communityID, rootID)
	if err != nil {
		return nil, err
	}
	suspended := store.StatusSuspended
	var ids []int64
	for _, m := range desc {
		if m.Status == store.StatusSuspended || !a.canActOn(m) {
			continue
		}
		if err := tx.SetMembership(ctx, communityID, m.UserID, nil, &suspended, now); err != nil {
			return nil, err
		}
		ids = append(ids, m.UserID)
	}
	return ids, nil
}
