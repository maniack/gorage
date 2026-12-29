package api

import (
	"time"

	"github.com/maniack/gorage/internal/store"
)

// personJSON is anyone shown to the caller (DESIGN §2): display_name and
// avatar_url are null unless the caller may see the identity; the trust card
// is always there.
type personJSON struct {
	ID          int64      `json:"id"`
	DisplayName *string    `json:"display_name"`
	AvatarURL   *string    `json:"avatar_url"`
	Trust       *trustJSON `json:"trust,omitempty"`
}

type trustJSON struct {
	// The "experienced member" mark: only next to a listing, in a chat and in a
	// deal, and never to the person themselves.
	Experienced bool  `json:"experienced,omitempty"`
	Deals       int64 `json:"deals"`      // completed and confirmed by both sides
	AutoDeals   int64 `json:"auto_deals"` // completed by timeout, one side's word
	MetDeals    int64 `json:"met_deals"`  // of deals: confirmed by the code at the hand-over
	// Cancellations (DESIGN "Transparency"): reservations the person cancelled out of all they were party to.
	Cancelled    int64       `json:"cancelled"`
	Reservations int64       `json:"reservations"`
	Tenure       *tenureJSON `json:"tenure"`   // earliest membership in a community shared with the viewer
	Listings     int64       `json:"listings"` // active or reserved
	Positive     int64       `json:"positive"`
	Negative     int64       `json:"negative"`
	Rating       *int        `json:"rating"` // % positive; null without reviews
	Since        time.Time   `json:"since"`
	Newcomer     bool        `json:"newcomer"`
	// Vouching (DESIGN §2): numbers only, never who.
	Voucher  *voucherJSON `json:"voucher"` // null for founders
	Invitees inviteesJSON `json:"invitees"`
}

type tenureJSON struct {
	Community string    `json:"community"`
	Since     time.Time `json:"since"`
}

type voucherJSON struct {
	Deals  int64 `json:"deals"`
	Rating *int  `json:"rating"`
}

type inviteesJSON struct {
	Count      int64 `json:"count"`
	Deals      int64 `json:"deals"`
	Violations int64 `json:"violations"`
}

func rating(pos, neg int64) *int {
	if n := pos + neg; n > 0 {
		r := int(pos * 100 / n)
		return &r
	}
	return nil
}

// person renders p for the caller; admins always see identities.
func (h *handlers) person(p store.Person, viewer int64, admin bool) personJSON {
	out := personJSON{ID: p.ID, Trust: trust(p)}
	if p.Visible || admin || p.ID == viewer {
		name := p.Name
		out.DisplayName = &name
		if h.avatars != nil && (p.Visible || p.ID == viewer) {
			out.AvatarURL = h.avatars.URL(p.ID, p.AvatarKey, p.AvatarConsent, viewer)
		}
	}
	return out
}

// partner is person for somebody the caller deals with, or may: with the mark.
func (h *handlers) partner(p store.Person, viewer int64, admin bool) personJSON {
	out := h.person(p, viewer, admin)
	out.Trust.Experienced = p.Trusted && p.ID != viewer
	return out
}

func trust(p store.Person) *trustJSON {
	t := &trustJSON{Deals: p.Deals, Listings: p.Listings, Positive: p.Positive, Negative: p.Negative,
		Since: p.Since.UTC(), Newcomer: time.Since(p.Since) < store.NewcomerAge, Rating: rating(p.Positive, p.Negative),
		Invitees: inviteesJSON{Count: p.InviteesCount, Deals: p.InviteesDeals, Violations: p.InviteesViolations}}
	t.AutoDeals, t.MetDeals, t.Cancelled, t.Reservations = p.AutoDeals, p.MetDeals, p.Cancelled, p.Reservations
	if p.Tenure != nil {
		t.Tenure = &tenureJSON{Community: p.Tenure.Title, Since: p.Tenure.Since.UTC()}
	}
	if p.VoucherDeals != nil {
		t.Voucher = &voucherJSON{Deals: *p.VoucherDeals, Rating: rating(deref(p.VoucherPositive), deref(p.VoucherNegative))}
	}
	return t
}

// knownPerson renders someone whose identity the caller may see (deal
// partners, moderators' views), without a trust card.
func (h *handlers) knownPerson(u store.User, viewer int64) personJSON {
	name := u.DisplayName
	out := personJSON{ID: u.ID, DisplayName: &name}
	if h.avatars != nil {
		out.AvatarURL = h.avatars.URL(u.ID, u.AvatarKey, u.AvatarConsent, viewer)
	}
	return out
}
