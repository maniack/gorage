package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/maniack/gorage/internal/notify"
	"github.com/maniack/gorage/internal/store"
)

// RequestBannedDeletion asks the instance admins to erase the account of the
// caller, who is banned. Everybody else does it themselves.
func (s *Moderation) RequestBannedDeletion(ctx context.Context, p Principal, message string) error {
	if p.User.BannedAt == nil || p.User.DeleteAt != nil {
		return ErrConflict
	}
	message, err := cleanText("message", message)
	if err != nil {
		return err
	}
	return s.db.InTx(ctx, func(tx *store.DB) error {
		if err := tx.SaveDeletionRequest(ctx, p.User.ID, message, s.now()); err != nil {
			return err
		}
		return s.tellAdmins(ctx, tx, p.User)
	})
}

func (s *Moderation) tellAdmins(ctx context.Context, tx *store.DB, u store.User) error {
	for _, tg := range s.adminTgIDs {
		admin, err := tx.UserByTgID(ctx, tg)
		if errors.Is(err, store.ErrNotFound) {
			continue // has never signed in
		}
		if err != nil {
			return err
		}
		// Once a day: asking again and again must not flood them.
		key := fmt.Sprintf("deletion_request:%d:%d:%s", u.ID, admin.ID, s.now().Format("2006-01-02"))
		if err := notify.Enqueue(ctx, tx.Gorm, admin.ID, notify.DeletionRequest, map[string]any{"Member": u.DisplayName}, key); err != nil {
			return err
		}
	}
	return nil
}

// BannedDeletion returns the caller's request, or nil.
func (s *Moderation) BannedDeletion(ctx context.Context, p Principal) (*store.DeletionRequest, error) {
	r, err := s.db.DeletionRequestOf(ctx, p.User.ID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	return &r, err
}

// WithdrawBannedDeletion takes the caller's request back.
func (s *Moderation) WithdrawBannedDeletion(ctx context.Context, p Principal) error {
	if p.User.DeleteAt != nil {
		return ErrConflict // approved
	}
	return s.db.DropDeletionRequest(ctx, p.User.ID)
}

// DeletionRequests wait for an answer; instance admins only.
func (s *Moderation) DeletionRequests(ctx context.Context, p Principal) ([]store.DeletionRequestRow, error) {
	if !p.IsAdmin {
		return nil, ErrForbidden
	}
	return s.db.WaitingDeletionRequests(ctx)
}

// ApproveDeletion lets the next erasure job take the account. The same
// obligations hold as for everybody else.
func (s *Moderation) ApproveDeletion(ctx context.Context, p Principal, userID int64) error {
	if !p.IsAdmin {
		return ErrForbidden
	}
	return s.db.InTx(ctx, func(tx *store.DB) error {
		r, err := tx.DeletionRequestOf(ctx, userID)
		if errors.Is(err, store.ErrNotFound) || (err == nil && r.RefusedAt != nil) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		now := s.now()
		if _, err := tx.SetDeletion(ctx, userID, &now); err != nil {
			return err
		}
		return obligations(ctx, tx, userID)
	})
}

// RefuseDeletion needs a reason, which the person sees.
func (s *Moderation) RefuseDeletion(ctx context.Context, p Principal, userID int64, reason string) error {
	if !p.IsAdmin {
		return ErrForbidden
	}
	reason, err := cleanReason(reason)
	if err != nil {
		return err
	}
	if reason == "" {
		return invalid("reason", "say why")
	}
	if err := s.db.RefuseDeletion(ctx, userID, reason, s.now()); errors.Is(err, store.ErrNotFound) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	return nil
}
