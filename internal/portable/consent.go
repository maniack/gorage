package portable

import (
	"crypto/hmac"
	"crypto/sha256"
	"fmt"
	"slices"
)

// Consent is whose items the backup may read. Everybody else is locked, and
// appears in the readable items only as somebody nameless.
type Consent struct {
	Allowed map[string]bool
	// Secret makes the nameless ids. The backup knows everybody's real id, so
	// without a secret it could find out who is behind one.
	Secret []byte
}

// alias is another id for a person, a different one in every context, so
// that a nameless person's deals cannot be put together.
func (c Consent) alias(context, uid string) string {
	h := hmac.New(sha256.New, c.Secret)
	_, _ = fmt.Fprintf(h, "gorage-alias-v1\n%s\n%s", context, uid) // a hash never fails
	b := h.Sum(nil)[:16]
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// redact returns what the backup may read of somebody who allowed it. people
// are the members; others have been nameless all along. When a hidden person
// recovers their own item, the merge puts them in the place of the alias.
func (c Consent) redact(p Person, people map[string]*Person, sellers map[string]string) Person {
	open := func(uid string) bool { return people[uid] == nil || uid == p.User.UID || c.Allowed[uid] }
	hide := func(context, uid string) string {
		if open(uid) {
			return uid
		}
		return c.alias(context, uid)
	}
	p.Waitlist = slices.DeleteFunc(slices.Clone(p.Waitlist), func(w Waiting) bool { return !open(w.User) })
	p.Bought = slices.Clone(p.Bought)
	for i, l := range p.Bought {
		p.Bought[i].Seller = hide(l.UID, l.Seller)
	}
	listingOf := map[string]string{}
	// A seller is hidden by the listing, a buyer by the deal.
	party := func(deal, uid string) string {
		if listing := listingOf[deal]; sellers[listing] == uid {
			return hide(listing, uid)
		}
		return hide(deal, uid)
	}
	p.Deals = slices.Clone(p.Deals)
	for i, d := range p.Deals {
		listingOf[d.UID] = d.Listing
		p.Deals[i].Buyer = party(d.UID, d.Buyer)
		if d.CancelledBy != nil {
			by := party(d.UID, *d.CancelledBy)
			p.Deals[i].CancelledBy = &by
		}
	}
	p.Reviews = slices.Clone(p.Reviews)
	for i, r := range p.Reviews {
		p.Reviews[i].Author, p.Reviews[i].Target = party(r.Deal, r.Author), party(r.Deal, r.Target)
	}
	p.Reports = slices.DeleteFunc(slices.Clone(p.Reports), func(r Report) bool {
		if r.TargetType == "listing" {
			return !open(sellers[r.Target])
		}
		return !open(r.Target)
	})
	for i, r := range p.Reports {
		if r.ResolvedBy != nil {
			by := hide(r.UID, *r.ResolvedBy)
			p.Reports[i].ResolvedBy = &by
		}
	}
	return p
}
