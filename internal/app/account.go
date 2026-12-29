package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/maniack/gorage/internal/media"
	"github.com/maniack/gorage/internal/notify"
	"github.com/maniack/gorage/internal/store"
)

// DeletionDelays are the days a person can choose before the erasure.
var DeletionDelays = []int{7, 14, 30}

// Retention is how long some data is kept (DESIGN §2, "Personal data rights").
type Retention struct {
	Chats time.Duration // after the listing was closed
	Bans  time.Duration // hashes of banned people who erased their accounts
}

// Accounts erases what people asked to erase, and what is too old to keep.
type Accounts struct {
	db         *store.DB
	blobs      *media.Store
	retention  Retention
	adminTgIDs []int64
	logger     *slog.Logger
	now        func() time.Time
}

func NewAccounts(db *store.DB, blobs *media.Store, retention Retention, adminTgIDs []int64, logger *slog.Logger) *Accounts {
	return &Accounts{db: db, blobs: blobs, retention: retention, adminTgIDs: adminTgIDs, logger: logger, now: func() time.Time { return time.Now().UTC() }}
}

// SetClock replaces the clock; for tests.
func (s *Accounts) SetClock(now func() time.Time) { s.now = now }

// RequestDeletion hides the caller's account at once and erases it after the
// given number of days. Asking again changes the day.
func (s *Accounts) RequestDeletion(ctx context.Context, p Principal, days int) (store.User, error) {
	if p.User.BannedAt != nil {
		return store.User{}, ErrBanned // must ask: RequestBannedDeletion
	}
	if !slices.Contains(DeletionDelays, days) {
		return store.User{}, invalid("days", "must be 7, 14 or 30")
	}
	var u store.User
	err := s.db.InTx(ctx, func(tx *store.DB) error {
		at := s.now().AddDate(0, 0, days)
		var err error
		// First: from here on nobody can reserve for or from this person.
		if u, err = tx.SetDeletion(ctx, p.User.ID, &at); err != nil {
			return err
		}
		if err := obligations(ctx, tx, u.ID); err != nil {
			return err
		}
		reported, err := tx.OpenReportsAbout(ctx, u.ID)
		if err != nil {
			return err
		}
		if err := tellReportedLeaves(ctx, tx, s.adminTgIDs, u, reported, at, false); err != nil {
			return err
		}
		latest := ""
		if len(reported) > 0 {
			latest = at.Add(maxHold).Format(time.DateOnly)
		}
		return notify.Enqueue(ctx, tx.Gorm, u.ID, notify.AccountClosing, map[string]any{"Date": at.Format(time.DateOnly), "Latest": latest},
			fmt.Sprintf("account_closing:%d:%d", u.ID, at.UnixNano()))
	})
	return u, err
}

// obligations to others come before an erasure.
func obligations(ctx context.Context, tx *store.DB, userID int64) error {
	if found, err := tx.OwnsSharedCommunity(ctx, userID); err != nil {
		return err
	} else if found {
		return ErrOwnsCommunity
	}
	if found, err := tx.HasOpenDeals(ctx, userID); err != nil {
		return err
	} else if found {
		return ErrOpenDeals
	}
	return nil
}

// CancelDeletion restores the account.
func (s *Accounts) CancelDeletion(ctx context.Context, p Principal) (store.User, error) {
	if p.User.BannedAt != nil {
		return store.User{}, ErrBanned
	}
	return s.db.SetDeletion(ctx, p.User.ID, nil)
}

// EraseDue erases the accounts whose time has come; a job.
func (s *Accounts) EraseDue(ctx context.Context) error {
	ids, err := s.db.DueErasures(ctx, s.now())
	if err != nil {
		return err
	}
	var errs []error
	for _, id := range ids {
		if held, err := s.hold(ctx, id); err != nil {
			errs = append(errs, fmt.Errorf("hold account %d: %w", id, err))
			continue
		} else if held {
			continue
		}
		photos, avatar, err := s.db.EraseAccount(ctx, id, s.now())
		if err != nil {
			errs = append(errs, fmt.Errorf("erase account %d: %w", id, err))
			continue
		}
		var files []string
		for _, key := range photos {
			files = append(files, blobPath(key, SizeThumb), blobPath(key, SizeFull))
		}
		if avatar != nil {
			files = append(files, *avatar)
		}
		for _, f := range files {
			if err := s.blobs.Delete(context.WithoutCancel(ctx), f); err != nil {
				errs = append(errs, fmt.Errorf("a file of an erased account is left: %w", err))
			}
		}
		s.logger.InfoContext(ctx, "account erased", "files", len(files))
	}
	return errors.Join(errs...)
}

// DropOld erases what is kept only for a time; a job.
func (s *Accounts) DropOld(ctx context.Context) error {
	chats, err := s.db.DeleteOldChats(ctx, s.now().Add(-s.retention.Chats))
	if err != nil {
		return err
	}
	bans, err := s.db.ForgetErasedBans(ctx, s.now().Add(-s.retention.Bans))
	if chats+bans > 0 {
		s.logger.InfoContext(ctx, "old data erased", "chats", chats, "bans", bans)
	}
	return err
}
