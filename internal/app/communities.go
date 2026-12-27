package app

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/maniack/gorage/internal/store"
)

// InvitePolicies (DESIGN §2): who may invite and whether invitees wait for approval.
var InvitePolicies = []string{"members", "moderators", "approval"}

var slugRE = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// Communities holds community, membership and invite use cases.
type Communities struct {
	db    *store.DB
	now   func() time.Time
	quota QuotaConfig
}

func NewCommunities(db *store.DB) *Communities {
	return &Communities{db: db, now: func() time.Time { return time.Now().UTC() }, quota: DefaultQuotaConfig()}
}

// SetClock replaces the clock; for tests.
func (s *Communities) SetClock(now func() time.Time) { s.now = now }

// CommunityView is a community with the caller's standing in it.
type CommunityView struct {
	Community   store.Community
	MemberCount int
	Membership  *store.Membership // nil for an admin who is not a member
	Invites     InviteAllowance   // the caller's invite quota
	Offer       *OwnershipOffer   // of the owner's role, for its two sides
}

// Mine lists the caller's communities (active and pending memberships).
func (s *Communities) Mine(ctx context.Context, p Principal) ([]store.MyCommunity, error) {
	return s.db.MyCommunities(ctx, p.User.ID)
}

// NewCommunity is the input of Create.
type NewCommunity struct {
	Slug, Title, Description, InvitePolicy string
}

// Create makes a community; only instance admins may, and the creator
// becomes its owner.
func (s *Communities) Create(ctx context.Context, p Principal, in NewCommunity) (CommunityView, error) {
	if !p.IsAdmin {
		return CommunityView{}, ErrForbidden
	}
	in.Title, in.Description = strings.TrimSpace(in.Title), strings.TrimSpace(in.Description)
	if in.InvitePolicy == "" {
		in.InvitePolicy = "members"
	}
	if err := validateCommunity(&in.Slug, &in.Title, &in.Description, &in.InvitePolicy); err != nil {
		return CommunityView{}, err
	}
	c, err := s.db.CreateCommunity(ctx, store.Community{
		Slug: in.Slug, Title: in.Title, Description: in.Description, InvitePolicy: in.InvitePolicy, CreatedBy: p.User.ID,
	}, s.now())
	if errors.Is(err, store.ErrDuplicate) {
		return CommunityView{}, ErrConflict
	}
	if err != nil {
		return CommunityView{}, err
	}
	return s.Get(ctx, p, c.ID)
}

// Get returns a visible community.
func (s *Communities) Get(ctx context.Context, p Principal, id int64) (CommunityView, error) {
	a, c, err := visible(ctx, s.db, id, p)
	if err != nil {
		return CommunityView{}, err
	}
	n, err := s.db.MemberCount(ctx, id)
	if err != nil {
		return CommunityView{}, err
	}
	v := CommunityView{Community: c, MemberCount: n}
	if a.found {
		m := a.member
		v.Membership = &m
	}
	if v.Invites, err = s.allowance(ctx, s.db, c, a); err != nil {
		return CommunityView{}, err
	}
	if v.Offer, err = s.ownershipOffer(ctx, a, c); err != nil {
		return CommunityView{}, err
	}
	return v, nil
}

// CommunityPatch is a partial update by the owner.
type CommunityPatch struct {
	Title, Description, InvitePolicy *string
	InviteQuota                      *bool
}

// Update changes community settings; owner only.
func (s *Communities) Update(ctx context.Context, p Principal, id int64, in CommunityPatch) (CommunityView, error) {
	a, c, err := visible(ctx, s.db, id, p)
	if err != nil {
		return CommunityView{}, err
	}
	if !a.owner() {
		return CommunityView{}, ErrForbidden
	}
	slug, title, desc, policy := c.Slug, c.Title, c.Description, c.InvitePolicy
	if in.Title != nil {
		title = strings.TrimSpace(*in.Title)
	}
	if in.Description != nil {
		desc = strings.TrimSpace(*in.Description)
	}
	if in.InvitePolicy != nil {
		policy = *in.InvitePolicy
	}
	if err := validateCommunity(&slug, &title, &desc, &policy); err != nil {
		return CommunityView{}, err
	}
	if _, err := s.db.UpdateCommunity(ctx, id, &title, &desc, &policy, in.InviteQuota); err != nil {
		return CommunityView{}, err
	}
	return s.Get(ctx, p, id)
}

func validateCommunity(slug, title, description, policy *string) error {
	switch {
	case !slugRE.MatchString(*slug) || len(*slug) < 3 || len(*slug) > 40:
		return invalid("slug", "3–40 lowercase letters, digits and single hyphens")
	case *title == "" || utf8.RuneCountInString(*title) > 100:
		return invalid("title", "1–100 characters")
	case utf8.RuneCountInString(*description) > 2000:
		return invalid("description", "at most 2000 characters")
	case !slices.Contains(InvitePolicies, *policy):
		return invalid("invite_policy", "must be one of: "+strings.Join(InvitePolicies, ", "))
	}
	return nil
}
