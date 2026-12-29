package app

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/maniack/gorage/internal/notify"
	"github.com/maniack/gorage/internal/store"
)

const (
	DefaultInviteTTL  = 7 * 24 * time.Hour
	MaxInviteTTL      = 30 * 24 * time.Hour
	DefaultInviteUses = 10
	MaxInviteUses     = 100
	listInvitesLimit  = 100
)

// Invite codes: 10 random bytes as lowercase base32, 16 characters.
var (
	inviteEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)
	inviteCodeRE   = regexp.MustCompile(`^[a-z2-7]{16}$`)
)

// ValidInviteCode reports whether code has the shape of an invite code;
// anything else is answered with 404 without a database lookup.
func ValidInviteCode(code string) bool { return inviteCodeRE.MatchString(code) }

func newInviteCode() string {
	var b [10]byte
	_, _ = rand.Read(b[:]) // crypto/rand.Read never returns an error
	return strings.ToLower(inviteEncoding.EncodeToString(b[:]))
}

// InviteState summarises whether an invite can still be used.
func InviteState(inv store.Invite, now time.Time) string {
	switch {
	case inv.RevokedAt != nil:
		return "revoked"
	case !now.Before(inv.ExpiresAt):
		return "expired"
	case inv.Uses >= inv.MaxUses:
		return "used_up"
	}
	return "active"
}

// NewInvite is the input of CreateInvite; zero values take the defaults.
type NewInvite struct {
	TTL     time.Duration
	MaxUses int
}

// CreateInvite issues an invite according to the community's invite_policy.
func (s *Communities) CreateInvite(ctx context.Context, p Principal, communityID int64, in NewInvite) (store.InviteRow, error) {
	a, c, err := visible(ctx, s.db, communityID, p)
	if err != nil {
		return store.InviteRow{}, err
	}
	if !a.active() || (c.InvitePolicy == "moderators" && !a.moderator()) {
		return store.InviteRow{}, ErrForbidden
	}
	if q, err := s.allowance(ctx, s.db, c, a); err != nil {
		return store.InviteRow{}, err
	} else if q.Limited && q.Left == 0 {
		return store.InviteRow{}, ErrQuotaExhausted
	}
	if in.TTL == 0 {
		in.TTL = DefaultInviteTTL
	}
	if in.MaxUses == 0 {
		in.MaxUses = DefaultInviteUses
	}
	if in.TTL < time.Hour || in.TTL > MaxInviteTTL {
		return store.InviteRow{}, invalid("expires_in_hours", "between 1 and 720")
	}
	if in.MaxUses < 1 || in.MaxUses > MaxInviteUses {
		return store.InviteRow{}, invalid("max_uses", "between 1 and 100")
	}
	now := s.now()
	inv, err := s.db.CreateInvite(ctx, store.Invite{
		Code: newInviteCode(), CommunityID: communityID, CreatedBy: p.User.ID,
		CreatedAt: now, ExpiresAt: now.Add(in.TTL), MaxUses: in.MaxUses,
	})
	if err != nil {
		return store.InviteRow{}, err
	}
	return store.InviteRow{Invite: inv, CreatorName: p.User.DisplayName}, nil
}

// Invites lists invites: all of them for moderators, one's own for members.
func (s *Communities) Invites(ctx context.Context, p Principal, communityID int64) ([]store.InviteRow, error) {
	a, _, err := visible(ctx, s.db, communityID, p)
	if err != nil {
		return nil, err
	}
	switch {
	case a.moderator():
		return s.db.Invites(ctx, communityID, nil, listInvitesLimit)
	case a.active():
		return s.db.Invites(ctx, communityID, &p.User.ID, listInvitesLimit)
	}
	return nil, ErrForbidden
}

// RevokeInvite: the creator or a moderator of the community.
func (s *Communities) RevokeInvite(ctx context.Context, p Principal, code string) error {
	inv, err := s.inviteByCode(ctx, code)
	if err != nil {
		return err
	}
	a, err := accessOf(ctx, s.db, inv.CommunityID, p)
	if err != nil {
		return err
	}
	switch {
	case a.moderator(), a.active() && inv.CreatedBy == p.User.ID:
		return s.db.RevokeInvite(ctx, code, s.now())
	case a.active():
		return ErrForbidden
	}
	return ErrNotFound
}

// InvitePreview is what an invite link shows before joining.
type InvitePreview struct {
	Invite      store.Invite
	Community   store.Community
	MemberCount int
	InviterName string
	Backups     []string          // names of the servers that get the member list, too
	Membership  *store.Membership // the caller's, if signed in and a member
}

// PreviewInvite needs no membership: holding the code is the permission.
// p may be nil for an anonymous visitor.
func (s *Communities) PreviewInvite(ctx context.Context, p *Principal, code string) (InvitePreview, error) {
	inv, c, inviter, err := s.usableInvite(ctx, code)
	if err != nil {
		return InvitePreview{}, err
	}
	n, err := s.db.MemberCount(ctx, c.ID)
	if err != nil {
		return InvitePreview{}, err
	}
	out := InvitePreview{Invite: inv, Community: c, MemberCount: n, InviterName: inviter.DisplayName}
	links, err := s.db.CommunityBackups(ctx, c.ID)
	if err != nil {
		return InvitePreview{}, err
	}
	for _, l := range links {
		if l.Status == store.LinkConnected {
			out.Backups = append(out.Backups, l.ServerName)
		}
	}
	if p != nil {
		if m, err := s.db.MembershipOf(ctx, c.ID, p.User.ID); err == nil {
			out.Membership = &m
		} else if !errors.Is(err, store.ErrNotFound) {
			return InvitePreview{}, err
		}
	}
	return out, nil
}

// AcceptInvite joins the community. An existing active or pending member
// gets their membership back without using the invite; a suspended member
// cannot rejoin through an invite.
func (s *Communities) AcceptInvite(ctx context.Context, p Principal, code string) (store.Membership, error) {
	var out store.Membership
	err := s.db.InTx(ctx, func(tx *store.DB) error {
		txs := &Communities{db: tx, now: s.now, quota: s.quota}
		// Serialise joins through this inviter so that concurrent accepts
		// cannot exceed their quota.
		if inv, err := txs.inviteByCode(ctx, code); err != nil {
			return err
		} else if err := tx.LockMembership(ctx, inv.CommunityID, inv.CreatedBy); err != nil {
			return err
		}
		inv, c, _, err := txs.usableInvite(ctx, code)
		if err != nil {
			return err
		}
		existing, err := tx.MembershipOf(ctx, c.ID, p.User.ID)
		switch {
		case err == nil && existing.Status == store.StatusSuspended:
			return ErrForbidden
		case err == nil:
			out = existing
			return nil
		case !errors.Is(err, store.ErrNotFound):
			return err
		}
		if suspended, err := tx.ErasedWhileBanned(ctx, p.User.TgID, &c.ID); err != nil {
			return err
		} else if suspended {
			return ErrForbidden
		}
		if _, err := tx.ConsumeInvite(ctx, code, s.now()); errors.Is(err, store.ErrNotFound) {
			return ErrInviteUnavailable // used up by a concurrent accept
		} else if err != nil {
			return err
		}
		status := store.StatusActive
		if c.InvitePolicy == "approval" {
			status = store.StatusPending
		}
		inviter := inv.CreatedBy
		out = store.Membership{CommunityID: c.ID, UserID: p.User.ID, Role: store.RoleMember, Status: status, InvitedBy: &inviter, InviteUID: &inv.UID, JoinedAt: s.now()}
		if err := tx.AddMembership(ctx, out); err != nil {
			return err
		}
		if status != store.StatusPending {
			return nil
		}
		// Moderators learn about the request in the same transaction.
		mods, err := tx.ModeratorIDs(ctx, c.ID)
		if err != nil {
			return err
		}
		for _, mod := range mods {
			data := map[string]any{"Member": p.User.DisplayName, "Community": c.Title, "CommunityID": c.ID}
			key := fmt.Sprintf("member_pending:%d:%d:%d", c.ID, p.User.ID, mod)
			if err := notify.Enqueue(ctx, tx.Gorm, mod, notify.MemberPending, data, key); err != nil {
				return err
			}
		}
		return nil
	})
	if errors.Is(err, store.ErrDuplicate) {
		// A concurrent accept by the same user won; the use was rolled back.
		inv, ierr := s.inviteByCode(ctx, code)
		if ierr != nil {
			return store.Membership{}, ierr
		}
		return s.db.MembershipOf(ctx, inv.CommunityID, p.User.ID)
	}
	return out, err
}

func (s *Communities) inviteByCode(ctx context.Context, code string) (store.Invite, error) {
	if !ValidInviteCode(code) {
		return store.Invite{}, ErrNotFound
	}
	inv, err := s.db.InviteByCode(ctx, code)
	if errors.Is(err, store.ErrNotFound) {
		return store.Invite{}, ErrNotFound
	}
	return inv, err
}

// usableInvite loads an invite that can still admit someone: live, and its
// creator still allowed to invite under the current policy (suspending a
// member disables their outstanding invites).
func (s *Communities) usableInvite(ctx context.Context, code string) (store.Invite, store.Community, store.User, error) {
	inv, err := s.inviteByCode(ctx, code)
	if err != nil {
		return store.Invite{}, store.Community{}, store.User{}, err
	}
	if InviteState(inv, s.now()) != "active" {
		return store.Invite{}, store.Community{}, store.User{}, ErrInviteUnavailable
	}
	c, err := s.db.CommunityByID(ctx, inv.CommunityID)
	if err != nil {
		return store.Invite{}, store.Community{}, store.User{}, err
	}
	creator := access{}
	if m, err := s.db.MembershipOf(ctx, c.ID, inv.CreatedBy); err == nil {
		creator = access{member: m, found: true}
	} else if !errors.Is(err, store.ErrNotFound) {
		return store.Invite{}, store.Community{}, store.User{}, err
	}
	if !creator.active() || (c.InvitePolicy == "moderators" && !creator.moderator()) {
		return store.Invite{}, store.Community{}, store.User{}, ErrInviteUnavailable
	}
	// The quota is spent on joining: a link whose creator has nothing left is
	// unusable like an expired one.
	if q, err := s.allowance(ctx, s.db, c, creator); err != nil {
		return store.Invite{}, store.Community{}, store.User{}, err
	} else if q.Limited && q.Left == 0 {
		return store.Invite{}, store.Community{}, store.User{}, ErrInviteUnavailable
	}
	inviter, err := s.db.UserByID(ctx, inv.CreatedBy)
	if err != nil {
		return store.Invite{}, store.Community{}, store.User{}, err
	}
	if inviter.DeleteAt != nil {
		return store.Invite{}, store.Community{}, store.User{}, ErrInviteUnavailable
	}
	return inv, c, inviter, nil
}
