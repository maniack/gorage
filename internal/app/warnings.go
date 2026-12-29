package app

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/maniack/gorage/internal/notify"
	"github.com/maniack/gorage/internal/store"
)

// WarningsView is what the caller may see and do about warnings of a person.
type WarningsView struct {
	Warnings []WarningView
	In       []store.CommunityRef // where the caller may warn them
	Server   bool                 // or on the whole server
}

type WarningView struct {
	store.WarningRow
	Withdrawable bool
}

// Warnings: a person sees their own, moderators those of their communities,
// instance admins all. For everybody else there is nothing to see.
func (s *Moderation) Warnings(ctx context.Context, p Principal, userID int64) (WarningsView, error) {
	var out WarningsView
	rows, err := s.db.Warnings(ctx, userID)
	if err != nil {
		return out, err
	}
	moderated, err := s.db.ModeratedBy(ctx, p.User.ID)
	if err != nil {
		return out, err
	}
	mine := userID == p.User.ID
	for _, w := range rows {
		staff := !mine && (p.IsAdmin || (w.CommunityID != nil && slices.Contains(moderated, *w.CommunityID)))
		if mine || staff {
			out.Warnings = append(out.Warnings, WarningView{WarningRow: w, Withdrawable: staff})
		}
	}
	if !mine {
		u, err := s.db.UserByID(ctx, userID)
		if errors.Is(err, store.ErrNotFound) {
			return WarningsView{}, ErrNotFound
		}
		if err != nil {
			return out, err
		}
		out.Server = p.IsAdmin && u.BannedAt == nil && !slices.Contains(s.adminTgIDs, u.TgID)
	}
	out.In, err = s.db.WarnableIn(ctx, p.User.ID, userID)
	return out, err
}

// Warn warns a member of one community, or on the whole server with nil. It
// blocks nothing; the person gets the reason and the journal an entry.
func (s *Moderation) Warn(ctx context.Context, p Principal, userID int64, communityID *int64, reason string) error {
	reason, err := cleanReason(reason)
	if err != nil {
		return err
	}
	if reason == "" {
		return invalid("reason", "say why")
	}
	v, err := s.Warnings(ctx, p, userID)
	if err != nil {
		return err
	}
	if communityID == nil && !v.Server {
		return ErrForbidden
	}
	if communityID != nil && !slices.ContainsFunc(v.In, func(c store.CommunityRef) bool { return c.ID == *communityID }) {
		return ErrForbidden
	}
	return s.db.InTx(ctx, func(tx *store.DB) error { return s.warn(ctx, tx, p, userID, communityID, reason) })
}

func (s *Moderation) warn(ctx context.Context, tx *store.DB, p Principal, userID int64, communityID *int64, reason string) error {
	now := s.now()
	id, err := tx.AddWarning(ctx, store.Warning{UserID: userID, CommunityID: communityID, IssuedBy: &p.User.ID, Reason: reason, CreatedAt: now})
	if err != nil {
		return err
	}
	title := ""
	journals := []int64{}
	if communityID != nil {
		c, err := tx.CommunityByID(ctx, *communityID)
		if err != nil {
			return err
		}
		title, journals = c.Title, append(journals, c.ID)
	} else {
		if journals, err = tx.ActiveJournals(ctx, userID); err != nil {
			return err
		}
	}
	for _, cid := range journals {
		if err := journal(ctx, tx, cid, store.JournalMemberWarned, reason, store.TargetUser, userID, now); err != nil {
			return err
		}
	}
	return notify.Enqueue(ctx, tx.Gorm, userID, notify.MemberWarned, map[string]any{"Community": title, "Reason": reason}, fmt.Sprintf("member_warned:%d", id))
}

// WithdrawWarning takes a warning back: moderators of its community, or an
// instance admin.
func (s *Moderation) WithdrawWarning(ctx context.Context, p Principal, id int64) error {
	w, err := s.db.WarningByID(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	moderated, err := s.db.ModeratedBy(ctx, p.User.ID)
	if err != nil {
		return err
	}
	if w.UserID == p.User.ID || (!p.IsAdmin && (w.CommunityID == nil || !slices.Contains(moderated, *w.CommunityID))) {
		return ErrNotFound
	}
	if w.WithdrawnAt != nil {
		return nil
	}
	return s.db.InTx(ctx, func(tx *store.DB) error {
		now := s.now()
		if err := tx.WithdrawWarning(ctx, id, now); err != nil {
			return err
		}
		title := ""
		if w.CommunityID != nil {
			c, err := tx.CommunityByID(ctx, *w.CommunityID)
			if err != nil {
				return err
			}
			title = c.Title
		}
		return notify.Enqueue(ctx, tx.Gorm, w.UserID, notify.WarningWithdrawn, map[string]any{"Community": title, "Reason": w.Reason}, fmt.Sprintf("warning_withdrawn:%d", id))
	})
}
