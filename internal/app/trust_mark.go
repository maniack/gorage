package app

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/maniack/gorage/internal/store"
)

// DefaultTrustRules are only a start: they are in the open source code, so a
// server should set its own (--trust-weights, --trust-threshold).
func DefaultTrustRules() store.TrustRules {
	return store.TrustRules{Deal: 10, Met: 5, GoodReview: 5, Month: 1, Invitee: 3, BadReview: -15, Cancelled: -5, Hidden: -20, Warning: -15, BadInvitee: -10,
		Threshold: 60, HalfLife: 180 * 24 * time.Hour, DelayAtMost: 9 * 24 * time.Hour}
}

// ParseTrustWeights changes the weights named in "deal=10,warning=-20".
func ParseTrustWeights(r *store.TrustRules, list string) error {
	fields := map[string]*float64{"deal": &r.Deal, "met": &r.Met, "good_review": &r.GoodReview, "month": &r.Month, "invitee": &r.Invitee,
		"bad_review": &r.BadReview, "cancelled": &r.Cancelled, "hidden": &r.Hidden, "warning": &r.Warning, "bad_invitee": &r.BadInvitee}
	penalties := map[string]bool{"bad_review": true, "cancelled": true, "hidden": true, "warning": true, "bad_invitee": true}
	for part := range strings.SplitSeq(list, ",") {
		if part = strings.TrimSpace(part); part == "" {
			continue
		}
		name, value, _ := strings.Cut(part, "=")
		dst, known := fields[name]
		v, err := strconv.ParseFloat(value, 64)
		switch {
		case !known:
			return fmt.Errorf("unknown weight %q", name)
		case err != nil || math.IsNaN(v) || v < -1000 || v > 1000:
			return fmt.Errorf("weight %s: not a number between -1000 and 1000", name)
		case (v > 0) == penalties[name] && v != 0:
			return fmt.Errorf("weight %s has the wrong sign", name)
		}
		*dst = v
	}
	return nil
}

// TrustMarks keeps the "reliable member" marks up to date.
type TrustMarks struct {
	db    *store.DB
	rules store.TrustRules
	now   func() time.Time
}

func NewTrustMarks(db *store.DB, rules store.TrustRules) *TrustMarks {
	return &TrustMarks{db: db, rules: rules, now: func() time.Time { return time.Now().UTC() }}
}

// SetClock replaces the clock; for tests.
func (s *TrustMarks) SetClock(now func() time.Time) { s.now = now }

// Update recomputes the marks; a job.
func (s *TrustMarks) Update(ctx context.Context) error {
	return s.db.UpdateTrustMarks(ctx, s.rules, s.now())
}
