package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/maniack/gorage/internal/notify"
	"github.com/maniack/gorage/internal/store"
)

// ownershipOfferTTL is how long an offer of the owner's role waits.
const ownershipOfferTTL = 7 * 24 * time.Hour

// OwnershipOffer is an offer of the owner's role as its two sides see it.
type OwnershipOffer struct {
	UserID      int64 // to whom
	DisplayName string
	ExpiresAt   time.Time
}

// ownershipOffer returns nil if nothing waits or it is not the caller's affair.
func (s *Communities) ownershipOffer(ctx context.Context, a access, c store.Community) (*OwnershipOffer, error) {
	if !a.active() || c.MovedTo != nil {
		return nil, nil
	}
	o, err := s.db.OwnershipOffer(ctx, c.ID, s.now())
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !a.owner() && o.ToUserID != a.member.UserID {
		return nil, nil
	}
	u, err := s.db.UserByID(ctx, o.ToUserID)
	if err != nil {
		return nil, err
	}
	return &OwnershipOffer{UserID: u.ID, DisplayName: u.DisplayName, ExpiresAt: o.ExpiresAt}, nil
}

// OfferOwnership offers the owner's role to an active member. Nothing changes
// until they accept.
func (s *Communities) OfferOwnership(ctx context.Context, p Principal, communityID, userID int64) error {
	return s.ownershipTx(ctx, p, communityID, func(tx *store.DB, a access, c store.Community) error {
		if !a.owner() {
			return ErrForbidden
		}
		if userID == p.User.ID {
			return invalid("user_id", "you are the owner already")
		}
		m, err := tx.MembershipOf(ctx, communityID, userID)
		if err != nil {
			return unwrapNotFound(err)
		}
		u, err := tx.UserByID(ctx, userID)
		if err != nil {
			return unwrapNotFound(err)
		}
		if m.Status != store.StatusActive || u.BannedAt != nil {
			return invalid("user_id", "only an active member can become the owner")
		}
		now := s.now()
		err = tx.CreateOwnershipOffer(ctx, store.OwnershipTransfer{CommunityID: communityID, FromUserID: p.User.ID, ToUserID: userID, OfferedAt: now, ExpiresAt: now.Add(ownershipOfferTTL)})
		if errors.Is(err, store.ErrDuplicate) {
			return ErrConflict
		}
		if err != nil {
			return err
		}
		return notify.Enqueue(ctx, tx.Gorm, userID, notify.OwnershipOffer, map[string]any{"Community": c.Title, "CommunityID": c.ID}, "")
	})
}

// CancelOwnershipOffer: the owner withdraws the offer, or the other side
// declines it.
func (s *Communities) CancelOwnershipOffer(ctx context.Context, p Principal, communityID int64) error {
	return s.ownershipTx(ctx, p, communityID, func(tx *store.DB, a access, c store.Community) error {
		o, err := s.offerFor(ctx, tx, a, communityID)
		if err != nil {
			return err
		}
		if err := tx.DeleteOwnershipOffer(ctx, o.ID); err != nil {
			return err
		}
		if a.owner() {
			return nil
		}
		return s.tellOwner(ctx, tx, notify.OwnershipDeclined, o, c, p)
	})
}

// AcceptOwnership makes the caller the owner.
func (s *Communities) AcceptOwnership(ctx context.Context, p Principal, communityID int64) error {
	return s.ownershipTx(ctx, p, communityID, func(tx *store.DB, a access, c store.Community) error {
		o, err := s.offerFor(ctx, tx, a, communityID)
		if err != nil {
			return err
		}
		if o.ToUserID != p.User.ID {
			return ErrForbidden
		}
		if err := tx.TransferOwnership(ctx, o, s.now()); err != nil {
			return err
		}
		return s.tellOwner(ctx, tx, notify.OwnershipAccepted, o, c, p)
	})
}

// ownershipTx runs fn under the community's lock, with the caller's access
// read after it was taken.
func (s *Communities) ownershipTx(ctx context.Context, p Principal, communityID int64, fn func(tx *store.DB, a access, c store.Community) error) error {
	return s.db.InTx(ctx, func(tx *store.DB) error {
		if err := tx.LockCommunity(ctx, communityID); err != nil {
			return err
		}
		a, c, err := visible(ctx, tx, communityID, p)
		if err != nil {
			return err
		}
		return fn(tx, a, c)
	})
}

// offerFor returns the waiting offer to one of its sides. Others do not learn
// whether there is one.
func (s *Communities) offerFor(ctx context.Context, tx *store.DB, a access, communityID int64) (store.OwnershipTransfer, error) {
	if !a.active() {
		return store.OwnershipTransfer{}, ErrForbidden
	}
	o, err := tx.OwnershipOffer(ctx, communityID, s.now())
	if err != nil {
		return o, unwrapNotFound(err)
	}
	if !a.owner() && o.ToUserID != a.member.UserID {
		return o, ErrNotFound
	}
	return o, nil
}

func (s *Communities) tellOwner(ctx context.Context, tx *store.DB, template string, o store.OwnershipTransfer, c store.Community, p Principal) error {
	return notify.Enqueue(ctx, tx.Gorm, o.FromUserID, template, map[string]any{"Community": c.Title, "CommunityID": c.ID, "Member": p.User.DisplayName},
		fmt.Sprintf("%s:%d", template, o.ID))
}
