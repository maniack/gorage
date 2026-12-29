package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/maniack/gorage/internal/notify"
	"github.com/maniack/gorage/internal/store"
)

// Report actions (PATCH /reports/{id}).
const (
	ActionHideListing = "hide_listing"
	ActionSuspendUser = "suspend_user"
	ActionWarnUser    = "warn_user"
	ActionDismiss     = "dismiss"

	photoMatchDistance = 6 // of 64 bits: re-encodes and resizes stay well below
	reportQueueLimit   = 200
)

// Moderation holds reports, their resolution and global bans (DESIGN §3 step 7).
type Moderation struct {
	db          *store.DB
	communities *Communities
	adminTgIDs  []int64
	now         func() time.Time
}

func NewModeration(db *store.DB, communities *Communities, adminTgIDs []int64) *Moderation {
	return &Moderation{db: db, communities: communities, adminTgIDs: adminTgIDs, now: func() time.Time { return time.Now().UTC() }}
}

// NewReport is a member's complaint about a listing or a user.
type NewReport struct {
	TargetType  string
	TargetID    int64
	CommunityID *int64 // optional: otherwise the first eligible community
	Reason      string
}

// Report files a complaint. The reporter must see the target; the report
// goes to the moderators of a community where they meet it.
func (s *Moderation) Report(ctx context.Context, p Principal, in NewReport) (store.Report, error) {
	in.Reason = strings.TrimSpace(in.Reason)
	if in.Reason == "" || utf8.RuneCountInString(in.Reason) > 1000 {
		return store.Report{}, invalid("reason", "1–1000 characters")
	}
	var (
		eligible []int64
		target   string
	)
	switch in.TargetType {
	case store.TargetListing:
		l, err := s.db.ListingFor(ctx, in.TargetID, p.User.ID)
		if errors.Is(err, store.ErrNotFound) {
			return store.Report{}, ErrNotFound
		}
		if err != nil {
			return store.Report{}, err
		}
		if l.SellerID == p.User.ID {
			return store.Report{}, invalid("target_id", "you cannot report your own listing")
		}
		if eligible, err = s.db.ListingReportCommunities(ctx, l.ID, p.User.ID); err != nil {
			return store.Report{}, err
		}
		if len(eligible) == 0 { // an instance listing from another community: its seller's moderators
			if eligible, err = s.db.ActiveCommunityIDs(ctx, l.SellerID); err != nil {
				return store.Report{}, err
			}
		}
		target = "«" + l.Title + "»"
	case store.TargetUser:
		if in.TargetID == p.User.ID {
			return store.Report{}, invalid("target_id", "you cannot report yourself")
		}
		var err error
		if eligible, err = s.db.SharedCommunities(ctx, p.User.ID, in.TargetID); err != nil {
			return store.Report{}, err
		}
		if len(eligible) == 0 {
			return store.Report{}, ErrNotFound // no shared community: the user is invisible to the reporter
		}
		u, err := s.db.UserByID(ctx, in.TargetID)
		if err != nil {
			return store.Report{}, err
		}
		target = u.DisplayName
	default:
		return store.Report{}, invalid("target_type", "must be listing or user")
	}
	if len(eligible) == 0 {
		return store.Report{}, invalid("community_id", "no community can review this report")
	}
	cid := eligible[0]
	if in.CommunityID != nil {
		if !slices.Contains(eligible, *in.CommunityID) {
			return store.Report{}, invalid("community_id", "not a community where you meet the target")
		}
		cid = *in.CommunityID
	}
	var out store.Report
	err := s.db.InTx(ctx, func(tx *store.DB) error {
		var err error
		out, err = tx.CreateReport(ctx, store.Report{ReporterID: p.User.ID, TargetType: in.TargetType, TargetID: in.TargetID,
			CommunityID: cid, Reason: in.Reason, Status: store.ReportOpen, CreatedAt: s.now()})
		if errors.Is(err, store.ErrDuplicate) {
			return ErrConflict
		}
		if err != nil {
			return err
		}
		c, err := tx.CommunityByID(ctx, cid)
		if err != nil {
			return err
		}
		mods, err := tx.ModeratorIDs(ctx, cid)
		if err != nil {
			return err
		}
		for _, m := range mods {
			if m == p.User.ID {
				continue
			}
			data := map[string]any{"Community": c.Title, "CommunityID": cid, "Target": target, "Reason": preview(in.Reason)}
			if err := notify.Enqueue(ctx, tx.Gorm, m, notify.ReportNew, data, fmt.Sprintf("report:%d:%d", out.ID, m)); err != nil {
				return err
			}
		}
		return s.warnIfLeaving(ctx, tx, in)
	})
	return out, err
}

// warnIfLeaving tells moderators and admins that the person in a new report is
// about to erase the account, and the report with it.
func (s *Moderation) warnIfLeaving(ctx context.Context, tx *store.DB, in NewReport) error {
	if in.TargetType != store.TargetUser {
		return nil // the listings of somebody who is leaving are hidden
	}
	u, err := tx.UserByID(ctx, in.TargetID)
	if err != nil || u.DeleteAt == nil {
		return err
	}
	reported, err := tx.OpenReportsAbout(ctx, u.ID)
	if err != nil {
		return err
	}
	return tellReportedLeaves(ctx, tx, s.adminTgIDs, u, reported, *u.DeleteAt, false)
}

// ReportView is a report in a moderation queue.
type ReportView struct {
	store.ReportRow
	PhotoMatches []store.PhotoMatch // listing reports: other sellers' listings with near-identical photos
}

// Queue lists a community's open (or closed) reports for its moderators.
func (s *Moderation) Queue(ctx context.Context, p Principal, communityID int64, open bool) ([]ReportView, error) {
	a, _, err := visible(ctx, s.db, communityID, p)
	if err != nil {
		return nil, err
	}
	if !a.moderator() {
		return nil, ErrForbidden
	}
	rows, err := s.db.CommunityReports(ctx, communityID, open, reportQueueLimit)
	if err != nil {
		return nil, err
	}
	out := make([]ReportView, 0, len(rows))
	for _, r := range rows {
		v := ReportView{ReportRow: r}
		if r.TargetType == store.TargetListing && r.Status == store.ReportOpen {
			if v.PhotoMatches, err = s.db.PhotoMatches(ctx, r.TargetID, p.User.ID, photoMatchDistance, 10); err != nil {
				return nil, err
			}
		}
		out = append(out, v)
	}
	return out, nil
}

// Resolve applies a moderator's decision. Acting on a target closes every
// open report about it in the community.
func (s *Moderation) Resolve(ctx context.Context, p Principal, reportID int64, action string, cascade bool, reason string) error {
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > maxReason {
		return invalid("reason", fmt.Sprintf("at most %d characters", maxReason))
	}
	r, err := s.db.ReportByID(ctx, reportID)
	if errors.Is(err, store.ErrNotFound) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	a, err := accessOf(ctx, s.db, r.CommunityID, p)
	if err != nil {
		return err
	}
	if !a.moderator() {
		return ErrNotFound // the queue is invisible to everyone else
	}
	if r.Status != store.ReportOpen {
		return ErrConflict
	}
	now := s.now()
	uid := r.TargetID // the person the report is about
	if r.TargetType == store.TargetListing {
		l, err := s.db.ListingByID(ctx, r.TargetID)
		if err != nil {
			return err
		}
		uid = l.SellerID
	}
	switch action {
	case ActionDismiss:
		return s.db.InTx(ctx, func(tx *store.DB) error {
			if err := tx.SetReportStatus(ctx, r.ID, store.ReportDismissed, p.User.ID, now); err != nil {
				return err
			}
			return journal(ctx, tx, r.CommunityID, store.JournalReportDismissed, reason, r.TargetType, uid, now)
		})
	case ActionHideListing:
		if r.TargetType != store.TargetListing {
			return invalid("action", "only listings can be hidden")
		}
		return s.hide(ctx, p, r, uid, reason, now)
	case ActionWarnUser:
		if reason == "" {
			return invalid("reason", "say why")
		}
		in, err := s.db.WarnableIn(ctx, p.User.ID, uid)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(in, func(c store.CommunityRef) bool { return c.ID == r.CommunityID }) {
			return ErrForbidden
		}
		return s.db.InTx(ctx, func(tx *store.DB) error {
			if err := s.warn(ctx, tx, p, uid, &r.CommunityID, reason); err != nil {
				return err
			}
			return tx.ResolveReports(ctx, r.CommunityID, r.TargetType, r.TargetID, store.ReportActioned, p.User.ID, now)
		})
	case ActionSuspendUser:
		suspended := store.StatusSuspended
		return s.db.InTx(ctx, func(tx *store.DB) error {
			if _, err := s.communities.updateMember(ctx, tx, a, r.CommunityID, uid,
				MemberPatch{Status: &suspended, Cascade: cascade, Reason: reason}); err != nil {
				return err
			}
			return tx.ResolveReports(ctx, r.CommunityID, r.TargetType, r.TargetID, store.ReportActioned, p.User.ID, now)
		})
	}
	return invalid("action", "must be hide_listing, warn_user, suspend_user or dismiss")
}

// journal records an action about uid by their trust numbers only.
func journal(ctx context.Context, tx *store.DB, communityID int64, action, reason, kind string, uid int64, now time.Time) error {
	t, err := tx.TrustNumbers(ctx, uid)
	if err != nil {
		return err
	}
	t.Kind = "member"
	if kind == store.TargetListing {
		t.Kind = "listing"
	}
	return tx.AppendJournal(ctx, communityID, action, reason, t, now)
}

func (s *Moderation) hide(ctx context.Context, p Principal, r store.Report, seller int64, reason string, now time.Time) error {
	return s.db.InTx(ctx, func(tx *store.DB) error {
		l, err := tx.LockListing(ctx, r.TargetID)
		if err != nil {
			return err
		}
		switch l.Status {
		case store.ListingActive, store.ListingReserved:
			if err := tx.SetListingStatus(ctx, l.ID, store.ListingHidden, now); err != nil {
				return err
			}
			c, err := tx.CommunityByID(ctx, r.CommunityID)
			if err != nil {
				return err
			}
			data := map[string]any{"Listing": l.Title, "ListingID": l.ID, "Community": c.Title, "Reason": reason}
			if err := notify.Enqueue(ctx, tx.Gorm, l.SellerID, notify.ListingHidden, data, fmt.Sprintf("hidden:%d:%d", l.ID, r.ID)); err != nil {
				return err
			}
			if err := journal(ctx, tx, r.CommunityID, store.JournalListingHidden, reason, store.TargetListing, seller, now); err != nil {
				return err
			}
		case store.ListingHidden: // already hidden by another report
		default:
			return ErrConflict // sold, archived or a draft: nothing to hide
		}
		return tx.ResolveReports(ctx, r.CommunityID, r.TargetType, r.TargetID, store.ReportActioned, p.User.ID, now)
	})
}

// Ban sets or lifts a global ban; instance admins only. A ban needs a reason:
// the person gets it, with their last notification and when they try to sign
// in, and so do the journals of their communities. It revokes every session;
// listings of a banned seller disappear through the visibility predicate.
func (s *Moderation) Ban(ctx context.Context, p Principal, userID int64, banned bool, reason string) error {
	if !p.IsAdmin {
		return ErrForbidden
	}
	if userID == p.User.ID {
		return invalid("user", "you cannot ban yourself")
	}
	u, err := s.db.UserByID(ctx, userID)
	if errors.Is(err, store.ErrNotFound) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if banned && slices.Contains(s.adminTgIDs, u.TgID) {
		return invalid("user", "instance admins cannot be banned")
	}
	if reason, err = cleanReason(reason); err != nil {
		return err
	}
	if banned && reason == "" {
		return invalid("reason", "say why")
	}
	action, template := store.JournalMemberUnbanned, notify.AccountUnbanned
	if banned {
		action, template = store.JournalMemberBanned, notify.AccountBanned
	}
	now := s.now()
	return s.db.InTx(ctx, func(tx *store.DB) error {
		changed, err := tx.BanUser(ctx, userID, banned, reason, now)
		if err != nil || !changed {
			return err
		}
		if !banned {
			if err := tx.DropDeletionRequest(ctx, userID); err != nil {
				return err
			}
		} else if err := s.holdDeletion(ctx, tx, userID); err != nil {
			return err
		}
		communities, err := tx.ActiveJournals(ctx, userID)
		if err != nil {
			return err
		}
		t, err := tx.TrustNumbers(ctx, userID)
		if err != nil {
			return err
		}
		t.Kind = "member"
		for _, id := range communities {
			if err := tx.AppendJournal(ctx, id, action, reason, t, now); err != nil {
				return err
			}
		}
		return notify.Enqueue(ctx, tx.Gorm, userID, template, map[string]any{"Reason": reason}, fmt.Sprintf("%s:%d:%d", template, userID, now.UnixNano()))
	})
}

// holdDeletion turns an erasure that a person scheduled before the ban into a
// request: otherwise a fraudster could have the traces removed in time.
func (s *Moderation) holdDeletion(ctx context.Context, tx *store.DB, userID int64) error {
	u, err := tx.UserByID(ctx, userID)
	if err != nil || u.DeleteAt == nil {
		return err
	}
	if _, err := tx.SetDeletion(ctx, userID, nil); err != nil {
		return err
	}
	if err := tx.SaveDeletionRequest(ctx, userID, "", s.now()); err != nil {
		return err
	}
	return s.tellAdmins(ctx, tx, u)
}
