package app

import (
	"context"
	"errors"
	"strings"

	"filippo.io/age"

	"github.com/maniack/gorage/internal/federation"
	"github.com/maniack/gorage/internal/store"
)

// Rescuers are the people who can open a community's locked copies. Every
// active member sees them: a rescue key opens everybody's data.
func (s *Backups) Rescuers(ctx context.Context, p Principal, communityID int64) ([]store.Rescuer, error) {
	a, _, err := visible(ctx, s.db, communityID, p)
	if err != nil {
		return nil, err
	}
	if !a.active() && !a.admin {
		return nil, ErrForbidden
	}
	return s.db.Rescuers(ctx, communityID)
}

// SetRescuer appoints or dismisses a rescuer: the owner anybody, a rescuer
// themselves. The owner is always one.
func (s *Backups) SetRescuer(ctx context.Context, p Principal, communityID, userID int64, on bool) error {
	a, _, err := visible(ctx, s.db, communityID, p)
	if err != nil {
		return err
	}
	if !a.owner() && (on || !a.active() || userID != p.User.ID) {
		return ErrForbidden
	}
	m, err := s.db.MembershipOf(ctx, communityID, userID)
	if err != nil {
		return unwrapNotFound(err)
	}
	switch {
	case m.Role == store.RoleOwner:
		return ErrConflict
	case !on:
		return s.db.RemoveRescuer(ctx, communityID, userID)
	case m.Status != store.StatusActive:
		return ErrConflict
	}
	return s.db.AddRescuer(ctx, communityID, userID)
}

// SetRescueKey stores the caller's public key. Copies are locked anew with
// the next one.
func (s *Backups) SetRescueKey(ctx context.Context, p Principal, communityID int64, key string) error {
	a, _, err := visible(ctx, s.db, communityID, p)
	if err != nil {
		return err
	}
	if !a.active() {
		return ErrForbidden
	}
	key = strings.TrimSpace(key)
	// The value is never repeated: it may be the secret key, by mistake.
	if strings.HasPrefix(strings.ToUpper(key), "AGE-SECRET-KEY") {
		return invalid("public_key", "this is the secret key; keep it to yourself and give the public one")
	}
	if _, err := age.ParseHybridRecipient(key); err != nil {
		return invalid("public_key", "not a public rescue key")
	}
	return s.db.InTx(ctx, func(tx *store.DB) error {
		if a.owner() {
			if err := tx.AddRescuer(ctx, communityID, p.User.ID); err != nil {
				return err
			}
		}
		err := tx.SetRescueKey(ctx, communityID, p.User.ID, key, s.now())
		if errors.Is(err, store.ErrNotFound) {
			return ErrForbidden
		}
		return err
	})
}

// ServerCode identifies this server to a rescuer's program.
func (s *Backups) ServerCode(ctx context.Context) (string, error) {
	key, _, err := s.Self(ctx)
	if err != nil {
		return "", err
	}
	return federation.Fingerprint(publicKey(key)), nil
}
