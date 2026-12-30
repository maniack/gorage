package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shopspring/decimal"

	"github.com/maniack/gorage/internal/events"
	"github.com/maniack/gorage/internal/money"
	"github.com/maniack/gorage/internal/notify"
	"github.com/maniack/gorage/internal/store"
)

// Deals holds reservations, completion, cancellation, the waitlist,
// reviews and profiles (DESIGN §3 steps 5–6).
type Deals struct {
	db          *store.DB
	now         func() time.Time
	autoConfirm time.Duration
}

func NewDeals(db *store.DB) *Deals {
	return &Deals{db: db, now: func() time.Time { return time.Now().UTC() }, autoConfirm: DefaultAutoConfirm}
}

// SetAutoConfirm sets how long a half-confirmed deal waits (--deal-autoconfirm).
func (s *Deals) SetAutoConfirm(d time.Duration) { s.autoConfirm = d }

// AutoCompleteDue completes the deals whose wait is over.
func (s *Deals) AutoCompleteDue(ctx context.Context) (int, error) {
	return s.AutoComplete(ctx, s.autoConfirm)
}

// SetClock replaces the clock; for tests.
func (s *Deals) SetClock(now func() time.Time) { s.now = now }

// Contact is how to reach a counterpart in Telegram (DESIGN §8): a username
// link, or a mention by id whose reach depends on their privacy settings.
type Contact struct {
	Name     string
	Username *string
	Link     string
}

func contactOf(u store.User) Contact {
	if u.TgUsername != nil && *u.TgUsername != "" {
		return Contact{Name: "@" + *u.TgUsername, Username: u.TgUsername, Link: "https://t.me/" + *u.TgUsername}
	}
	return Contact{Name: u.DisplayName, Link: "tg://user?id=" + strconv.FormatInt(u.TgID, 10)}
}

// DealView is a deal as one of its parties sees it.
type DealView struct {
	Deal            store.Deal
	Listing         store.Listing
	Role            string // the caller's: buyer or seller
	Counterpart     store.User
	Contact         *Contact // only while reserved or completed
	ConversationID  *int64
	Reviews         []store.Review
	Experienced     bool       // the counterpart has the mark, and the viewer sees marks
	AutoConfirmAt   *time.Time // when a half-confirmed deal completes on its own
	FreeCancelUntil *time.Time // until then the buyer can refuse a raised price at the seller's expense
}

// Reserve reserves the seller's listing for a buyer who has a conversation
// about it. Two concurrent reservations: exactly one succeeds (row lock and
// the partial unique index), the other gets ErrConflict. Without a price it is
// the one accepted in the conversation, or else the listing's.
func (s *Deals) Reserve(ctx context.Context, p Principal, listingID, buyerID int64, agreed *string) (DealView, error) {
	var deal store.Deal
	err := s.db.InTx(ctx, func(tx *store.DB) error {
		l, err := tx.LockListing(ctx, listingID)
		if errors.Is(err, store.ErrNotFound) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if l.SellerID != p.User.ID {
			// Others learn nothing beyond what visibility allows.
			if _, err := tx.ListingFor(ctx, listingID, p.User.ID); err != nil {
				return ErrNotFound
			}
			return ErrForbidden
		}
		if l.Status != store.ListingActive {
			return ErrConflict
		}
		if open, err := tx.AccountsOpen(ctx, l.SellerID, buyerID); err != nil {
			return err
		} else if !open {
			return ErrConflict
		}
		conv, err := tx.ConversationByBuyer(ctx, listingID, buyerID)
		if errors.Is(err, store.ErrNotFound) {
			return invalid("buyer_id", "reserve only for someone you have a conversation with")
		}
		if err != nil {
			return err
		}
		var talk store.PriceTalk
		if l.PriceType != "free" {
			if talk, err = tx.PriceTalk(ctx, conv.ID); err != nil {
				return err
			}
			if agreed == nil {
				if agreed, err = agreedAmount(ctx, tx, conv.ID); err != nil {
					return err
				}
			}
		}
		deal = store.Deal{ListingID: listingID, BuyerID: buyerID, Status: store.DealReserved, CreatedAt: s.now()}
		if err := priceDeal(&deal, l, agreed); err != nil {
			return err
		}
		deal.ConsentPrice = talk.Consent()
		if !talk.Own.Valid || !talk.Own.Decimal.Equal(deal.AgreedPrice.Decimal) { // not a price the buyer named
			deal.AcceptedPrice = talk.Accepted
		}
		code, err := newHandoverCode()
		if err != nil {
			return err
		}
		deal.HandoverCode = &code
		if deal, err = tx.CreateDeal(ctx, deal); errors.Is(err, store.ErrDuplicate) {
			return ErrConflict
		} else if err != nil {
			return err
		}
		if err := tx.SetListingStatus(ctx, listingID, store.ListingReserved, s.now()); err != nil {
			return err
		}
		if err := tx.SetWaitlist(ctx, listingID, buyerID, false); err != nil {
			return err
		}
		return s.exchangeContacts(ctx, tx, deal, l)
	})
	if err != nil {
		return DealView{}, err
	}
	return s.Get(ctx, p, deal.ID)
}

// exchangeContacts tells both sides how to reach each other (DESIGN §8).
func (s *Deals) exchangeContacts(ctx context.Context, tx *store.DB, d store.Deal, l store.Listing) error {
	seller, err := tx.UserByID(ctx, l.SellerID)
	if err != nil {
		return err
	}
	buyer, err := tx.UserByID(ctx, d.BuyerID)
	if err != nil {
		return err
	}
	price, before, asked, freeUntil := "", "", "", ""
	if d.AgreedPrice.Valid {
		price = formatAmount(d.AgreedPrice.Decimal, d.Currency)
	}
	if d.PriceChanged() {
		before = formatAmount(d.AcceptedPrice.Decimal, d.Currency)
	}
	if until := d.FreeCancelUntil(s.now()); until != nil {
		freeUntil = until.Format(time.DateOnly)
		if before == "" {
			asked = formatAmount(d.ConsentPrice.Decimal, d.Currency)
		}
	}
	for _, n := range []struct {
		to, other store.User
		template  string
	}{{buyer, seller, notify.DealReservedBuyer}, {seller, buyer, notify.DealReservedSeller}} {
		c := contactOf(n.other)
		data := map[string]any{"Counterpart": n.other.DisplayName, "Listing": l.Title, "DealID": d.ID, "ContactName": c.Name, "ContactURL": c.Link, "Price": price, "PriceBefore": before, "PriceAsked": asked, "FreeUntil": freeUntil}
		if err := notify.Enqueue(ctx, tx.Gorm, n.to.ID, n.template, data, fmt.Sprintf("deal_reserved:%d:%d", d.ID, n.to.ID)); err != nil {
			return err
		}
	}
	return events.Publish(ctx, tx.Gorm, []int64{seller.ID, buyer.ID}, "deal", map[string]int64{"deal_id": d.ID, "listing_id": l.ID})
}

func priceDeal(d *store.Deal, l store.Listing, agreed *string) error {
	if l.PriceType == "free" {
		if agreed != nil {
			return invalid("agreed_price", "free listings have no price")
		}
		return nil
	}
	amount := l.PriceAmount
	if agreed != nil {
		v, err := decimal.NewFromString(strings.TrimSpace(*agreed))
		if err != nil || !v.IsPositive() || v.GreaterThan(maxPrice) {
			return invalid("agreed_price", "must be a positive decimal number")
		}
		cur, _ := money.Lookup(strings.TrimSpace(*l.Currency))
		if !v.Equal(v.Truncate(int32(cur.MinorUnits))) { //nolint:gosec // minor units are 0..4
			return invalid("agreed_price", "too many decimal places for "+cur.Code)
		}
		amount = decimal.NewNullDecimal(v)
	}
	d.AgreedPrice = amount
	if amount.Valid {
		cur := strings.TrimSpace(*l.Currency)
		d.Currency = &cur
	}
	return nil
}

// DefaultAutoConfirm is how long a deal confirmed by one side waits for the
// other before it completes on its own (DESIGN §3 step 6).
const DefaultAutoConfirm = 7 * 24 * time.Hour

// Confirm records the caller's side of the hand-over: the seller "handed
// over", the buyer "received", in any order. The other side is asked to
// confirm too; once both have, the deal completes.
func (s *Deals) Confirm(ctx context.Context, p Principal, dealID int64) (DealView, error) {
	err := s.db.InTx(ctx, func(tx *store.DB) error {
		d, l, err := s.partyDeal(ctx, tx, p, dealID, true)
		if err != nil {
			return err
		}
		if d.Status != store.DealReserved {
			return ErrConflict
		}
		seller := l.SellerID == p.User.ID
		mine, theirs := d.BuyerConfirmedAt, d.SellerConfirmedAt
		if seller {
			mine, theirs = d.SellerConfirmedAt, d.BuyerConfirmedAt
		}
		if mine != nil {
			return ErrConflict
		}
		now := s.now()
		if err := tx.ConfirmDeal(ctx, d.ID, seller, now); err != nil {
			return err
		}
		if theirs != nil {
			return finishDeal(ctx, tx, d, l, false, now)
		}
		other, tmpl := l.SellerID, notify.DealConfirmBuyer
		if seller {
			other, tmpl = d.BuyerID, notify.DealConfirmSeller
		}
		data := map[string]any{"Counterpart": p.User.DisplayName, "Listing": l.Title, "DealID": d.ID}
		if err := notify.Enqueue(ctx, tx.Gorm, other, tmpl, data, fmt.Sprintf("deal_confirm:%d:%d", d.ID, other)); err != nil {
			return err
		}
		return events.Publish(ctx, tx.Gorm, []int64{l.SellerID, d.BuyerID}, "deal", map[string]int64{"deal_id": d.ID, "listing_id": l.ID})
	})
	if err != nil {
		return DealView{}, err
	}
	return s.Get(ctx, p, dealID)
}

// AutoComplete completes deals one side confirmed longer than after ago,
// marked as such: they do not count on trust cards or toward the quota.
func (s *Deals) AutoComplete(ctx context.Context, after time.Duration) (int, error) {
	ids, err := s.db.HalfConfirmedDeals(ctx, s.now().Add(-after), 100)
	if err != nil {
		return 0, err
	}
	done := 0
	for _, id := range ids {
		err := s.db.InTx(ctx, func(tx *store.DB) error {
			d, err := tx.LockDeal(ctx, id)
			if err != nil {
				return err
			}
			if d.Status != store.DealReserved { // closed meanwhile
				return nil
			}
			l, err := tx.ListingByID(ctx, d.ListingID)
			if err != nil {
				return err
			}
			done++
			return finishDeal(ctx, tx, d, l, true, s.now())
		})
		if err != nil {
			return done, fmt.Errorf("auto-complete deal %d: %w", id, err)
		}
	}
	return done, nil
}

// finishDeal completes a deal: the listing is sold, nobody waits for it any
// more, both sides are asked for a review.
func finishDeal(ctx context.Context, tx *store.DB, d store.Deal, l store.Listing, auto bool, now time.Time) error {
	if err := tx.CompleteDeal(ctx, d.ID, auto, now); err != nil {
		return err
	}
	if err := tx.SetListingStatus(ctx, l.ID, store.ListingSold, now, store.ListingReserved); err != nil {
		return err
	}
	if _, err := tx.TakeWaitlist(ctx, l.ID); err != nil {
		return err
	}
	names, err := partyNames(ctx, tx, l.SellerID, d.BuyerID)
	if err != nil {
		return err
	}
	for to, other := range map[int64]int64{l.SellerID: d.BuyerID, d.BuyerID: l.SellerID} {
		data := map[string]any{"Counterpart": names[other], "Listing": l.Title, "DealID": d.ID}
		if err := notify.Enqueue(ctx, tx.Gorm, to, notify.ReviewRequest, data, fmt.Sprintf("review_request:%d:%d", d.ID, to)); err != nil {
			return err
		}
	}
	return events.Publish(ctx, tx.Gorm, []int64{l.SellerID, d.BuyerID}, "deal", map[string]int64{"deal_id": d.ID, "listing_id": l.ID})
}

// Cancel releases a reservation (either side may): the listing is active
// again, the other side and the waitlist are told.
func (s *Deals) Cancel(ctx context.Context, p Principal, dealID int64) (DealView, error) {
	err := s.db.InTx(ctx, func(tx *store.DB) error {
		d, l, err := s.partyDeal(ctx, tx, p, dealID, true)
		if err != nil {
			return err
		}
		if d.Status != store.DealReserved {
			return ErrConflict
		}
		now := s.now()
		forPrice := p.User.ID == d.BuyerID && d.FreeCancelUntil(now) != nil
		if err := tx.CancelDeal(ctx, d.ID, p.User.ID, forPrice, now); err != nil {
			return err
		}
		if err := tx.SetListingStatus(ctx, l.ID, store.ListingActive, now, store.ListingReserved); err != nil {
			return err
		}
		other := d.BuyerID
		if p.User.ID == d.BuyerID {
			other = l.SellerID
		}
		data := map[string]any{"Counterpart": p.User.DisplayName, "Listing": l.Title, "DealID": d.ID, "ForPrice": forPrice}
		if err := notify.Enqueue(ctx, tx.Gorm, other, notify.DealCancelled, data, fmt.Sprintf("deal_cancelled:%d", d.ID)); err != nil {
			return err
		}
		waiting, err := tx.TakeWaitlist(ctx, l.ID)
		if err != nil {
			return err
		}
		for _, uid := range waiting {
			data := map[string]any{"Listing": l.Title, "ListingID": l.ID}
			if err := notify.Enqueue(ctx, tx.Gorm, uid, notify.ListingAvailable, data, fmt.Sprintf("available:%d:%d:%d", l.ID, d.ID, uid)); err != nil {
				return err
			}
		}
		return events.Publish(ctx, tx.Gorm, []int64{l.SellerID, d.BuyerID}, "deal", map[string]int64{"deal_id": d.ID, "listing_id": l.ID})
	})
	if err != nil {
		return DealView{}, err
	}
	return s.Get(ctx, p, dealID)
}

// Get returns a deal to one of its parties; everyone else gets ErrNotFound.
// The contact is included only while the deal is reserved or completed.
func (s *Deals) Get(ctx context.Context, p Principal, dealID int64) (DealView, error) {
	d, l, err := s.partyDeal(ctx, s.db, p, dealID, false)
	if err != nil {
		return DealView{}, err
	}
	v := DealView{Deal: d, Listing: l, Role: "buyer"}
	other := l.SellerID
	if p.User.ID == l.SellerID {
		v.Role, other = "seller", d.BuyerID
	}
	if v.Counterpart, err = s.db.UserByID(ctx, other); err != nil {
		return DealView{}, err
	}
	// Somebody known only from another server's deals cannot be contacted.
	if v.Counterpart.TgID != 0 && (d.Status == store.DealReserved || d.Status == store.DealCompleted) {
		c := contactOf(v.Counterpart)
		v.Contact = &c
	}
	if c, err := s.db.ConversationByBuyer(ctx, l.ID, d.BuyerID); err == nil {
		v.ConversationID = &c.ID
	}
	v.FreeCancelUntil = d.FreeCancelUntil(s.now())
	if v.Experienced, err = s.db.MarkShown(ctx, other, p.User.ID); err != nil {
		return DealView{}, err
	}
	if v.Reviews, err = s.db.DealReviews(ctx, d.ID); err != nil {
		return DealView{}, err
	}
	if first := cmp.Or(d.SellerConfirmedAt, d.BuyerConfirmedAt); d.Status == store.DealReserved && first != nil {
		at := first.Add(s.autoConfirm)
		v.AutoConfirmAt = &at
	}
	return v, nil
}

// partyDeal loads a deal for one of its parties; lock (inside a
// transaction) holds the row for a state change.
func (s *Deals) partyDeal(ctx context.Context, db *store.DB, p Principal, dealID int64, lock bool) (store.Deal, store.Listing, error) {
	load := db.DealByID
	if lock {
		load = db.LockDeal
	}
	d, err := load(ctx, dealID)
	if errors.Is(err, store.ErrNotFound) {
		return store.Deal{}, store.Listing{}, ErrNotFound
	}
	if err != nil {
		return store.Deal{}, store.Listing{}, err
	}
	l, err := db.ListingByID(ctx, d.ListingID)
	if err != nil {
		return store.Deal{}, store.Listing{}, err
	}
	if p.User.ID != d.BuyerID && p.User.ID != l.SellerID {
		return store.Deal{}, store.Listing{}, ErrNotFound
	}
	return d, l, nil
}

func partyNames(ctx context.Context, db *store.DB, ids ...int64) (map[int64]string, error) {
	out := map[int64]string{}
	for _, id := range ids {
		u, err := db.UserByID(ctx, id)
		if err != nil {
			return nil, err
		}
		out[id] = u.DisplayName
	}
	return out, nil
}

// CurrentDealID returns the caller's reserved or completed deal on a listing.
func (s *Deals) CurrentDealID(ctx context.Context, p Principal, listingID int64) (*int64, error) {
	d, err := s.db.CurrentDealFor(ctx, listingID, p.User.ID)
	if err != nil || d == nil {
		return nil, err
	}
	return &d.ID, nil
}

// DealIDBetween returns the current deal of a conversation's listing and
// buyer; callers must have checked access to the conversation.
func (s *Deals) DealIDBetween(ctx context.Context, listingID, buyerID int64) (*int64, error) {
	d, err := s.db.DealBetween(ctx, listingID, buyerID)
	if err != nil || d == nil {
		return nil, err
	}
	return &d.ID, nil
}

// Review leaves the caller's review of the other side of a completed deal.
func (s *Deals) Review(ctx context.Context, p Principal, dealID int64, positive bool, text string) error {
	d, l, err := s.partyDeal(ctx, s.db, p, dealID, false)
	if err != nil {
		return err
	}
	if d.Status != store.DealCompleted {
		return ErrConflict
	}
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) > 1000 {
		return invalid("text", "at most 1000 characters")
	}
	target := l.SellerID
	if p.User.ID == l.SellerID {
		target = d.BuyerID
	}
	err = s.db.AddReview(ctx, store.Review{DealID: d.ID, AuthorID: p.User.ID, TargetID: target, Positive: positive, Text: text, CreatedAt: s.now()})
	if errors.Is(err, store.ErrDuplicate) {
		return ErrConflict
	}
	return err
}

// SetWaitlist joins or leaves the waitlist of a visible reserved listing.
func (s *Deals) SetWaitlist(ctx context.Context, p Principal, listingID int64, on bool) error {
	l, err := s.db.ListingFor(ctx, listingID, p.User.ID)
	if errors.Is(err, store.ErrNotFound) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if on {
		if l.SellerID == p.User.ID {
			return ErrForbidden
		}
		if l.Status != store.ListingReserved {
			return ErrConflict
		}
		if d, err := s.db.CurrentDealFor(ctx, listingID, p.User.ID); err != nil {
			return err
		} else if d != nil {
			return ErrConflict // it is reserved for the caller
		}
	}
	return s.db.SetWaitlist(ctx, listingID, p.User.ID, on)
}

// Waitlisted reports whether the caller waits for a listing.
func (s *Deals) Waitlisted(ctx context.Context, p Principal, listingID int64) (bool, error) {
	return s.db.Waitlisted(ctx, listingID, p.User.ID)
}

// Profile is a user's page (DESIGN §6): the trust card always, the identity
// only when Person.Visible (or for admins).
type Profile struct {
	Person  store.Person
	Banned  bool
	Counts  store.DealCounts
	Reviews []store.ReviewRow
}

// Profile is visible only to users who share an active community with the
// subject, to the subject and to instance admins.
func (s *Deals) Profile(ctx context.Context, p Principal, userID int64) (Profile, error) {
	if userID != p.User.ID && !p.IsAdmin { // admins may look anyone up (global bans)
		ok, err := s.db.SharesCommunity(ctx, p.User.ID, userID)
		if err != nil {
			return Profile{}, err
		}
		if !ok {
			return Profile{}, ErrNotFound
		}
	}
	u, err := s.db.UserByID(ctx, userID)
	if errors.Is(err, store.ErrNotFound) {
		return Profile{}, ErrNotFound
	}
	if err != nil {
		return Profile{}, err
	}
	out := Profile{Banned: u.BannedAt != nil}
	if out.Person, err = s.db.PersonFor(ctx, userID, p.User.ID); err != nil {
		return Profile{}, err
	}
	if out.Counts, err = s.db.ProfileCounts(ctx, userID); err != nil {
		return Profile{}, err
	}
	if out.Reviews, err = s.db.ReviewsAbout(ctx, userID, p.User.ID, 50); err != nil {
		return Profile{}, err
	}
	return out, nil
}
