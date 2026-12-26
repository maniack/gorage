package app

import (
	"context"
	"errors"

	"github.com/maniack/gorage/internal/store"
)

// access is the caller's standing in one community. Every community handler
// goes through it, so the rules live in one place.
type access struct {
	member store.Membership
	found  bool
	admin  bool
}

func (a access) active() bool { return a.found && a.member.Status == store.StatusActive }
func (a access) moderator() bool {
	return a.active() && (a.member.Role == store.RoleModerator || a.member.Role == store.RoleOwner)
}
func (a access) owner() bool { return a.active() && a.member.Role == store.RoleOwner }

// canSee: active and pending members (a pending member sees the community it
// waits for) and instance admins. Everyone else gets 404, not 403, so the
// existence of a community is not disclosed.
func (a access) canSee() bool {
	return a.admin || (a.found && (a.member.Status == store.StatusActive || a.member.Status == store.StatusPending))
}

// canActOn reports whether a moderator may change target's role or status:
// never the owner or oneself; other moderators only if the caller is the owner.
func (a access) canActOn(target store.Membership) bool {
	switch {
	case !a.moderator(), target.UserID == a.member.UserID, target.Role == store.RoleOwner:
		return false
	case target.Role == store.RoleModerator:
		return a.owner()
	}
	return true
}

func accessOf(ctx context.Context, db *store.DB, communityID int64, p Principal) (access, error) {
	m, err := db.MembershipOf(ctx, communityID, p.User.ID)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return access{admin: p.IsAdmin}, nil
	case err != nil:
		return access{}, err
	}
	return access{member: m, found: true, admin: p.IsAdmin}, nil
}

// visible loads the caller's access and fails with ErrNotFound if the
// community does not exist or is not visible to them.
func visible(ctx context.Context, db *store.DB, communityID int64, p Principal) (access, store.Community, error) {
	c, err := db.CommunityByID(ctx, communityID)
	if errors.Is(err, store.ErrNotFound) {
		return access{}, store.Community{}, ErrNotFound
	}
	if err != nil {
		return access{}, store.Community{}, err
	}
	a, err := accessOf(ctx, db, communityID, p)
	if err != nil {
		return access{}, store.Community{}, err
	}
	if !a.canSee() {
		return access{}, store.Community{}, ErrNotFound
	}
	return a, c, nil
}
