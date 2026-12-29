package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shopspring/decimal"

	"github.com/maniack/gorage/internal/catalog"
	"github.com/maniack/gorage/internal/fx"
	"github.com/maniack/gorage/internal/money"
	"github.com/maniack/gorage/internal/store"
)

// PriceTypes (DESIGN §3).
var PriceTypes = []string{"fixed", "negotiable", "free"}

const (
	DefaultPageSize = 20
	MaxPageSize     = 50
)

// maxPrice keeps amounts sane; numeric itself has no practical limit.
var maxPrice = decimal.New(1, 12)

// Listings holds listing, feed and favourite use cases.
type Listings struct {
	db  *store.DB
	now func() time.Time
}

func NewListings(db *store.DB) *Listings {
	return &Listings{db: db, now: func() time.Time { return time.Now().UTC() }}
}

// SetClock replaces the clock; for tests.
func (s *Listings) SetClock(now func() time.Time) { s.now = now }

// ListingInput is the editable part of a listing. On update, nil fields are
// left unchanged.
type ListingInput struct {
	Title, Description, Category, Condition, PriceType, Visibility, Status *string
	PriceAmount                                                            *string // decimal as a string
	Currency                                                               *string
	CommunityIDs                                                           *[]int64
}

// ListingView is a listing as returned to a viewer.
type ListingView struct {
	store.ListingRow
	Communities []store.CommunityRef
	IsMine      bool
	OwnPhotos   bool              // the "photos taken by the seller" badge; set by Detail only
	PastPrices  []store.PastPrice // published ones, oldest first; set by Detail only
}

// Create publishes (or drafts) a listing. The seller must be an active
// member somewhere; with visibility=communities the listing goes to the
// chosen communities (default: all of the seller's).
func (s *Listings) Create(ctx context.Context, p Principal, in ListingInput) (ListingView, error) {
	mine, err := s.db.ActiveCommunityIDs(ctx, p.User.ID)
	if err != nil {
		return ListingView{}, err
	}
	if len(mine) == 0 {
		return ListingView{}, ErrForbidden
	}
	l := store.Listing{SellerID: p.User.ID, Visibility: store.VisibilityCommunities, Status: store.ListingActive}
	communities, err := applyInput(&l, in, mine)
	if err != nil {
		return ListingView{}, err
	}
	if l.Status != store.ListingDraft && l.Status != store.ListingActive {
		return ListingView{}, invalid("status", "a new listing is draft or active")
	}
	now := s.now()
	l.CreatedAt, l.UpdatedAt, l.BumpedAt = now, now, now
	created, err := s.db.CreateListing(ctx, l, communities)
	if err != nil {
		return ListingView{}, err
	}
	return s.Get(ctx, p, created.ID)
}

// Get returns a visible listing or ErrNotFound.
func (s *Listings) Get(ctx context.Context, p Principal, id int64) (ListingView, error) {
	row, err := s.db.ListingFor(ctx, id, p.User.ID)
	if errors.Is(err, store.ErrNotFound) {
		return ListingView{}, ErrNotFound
	}
	if err != nil {
		return ListingView{}, err
	}
	cs, err := s.db.ListingCommunitiesFor(ctx, id, p.User.ID)
	if err != nil {
		return ListingView{}, err
	}
	return ListingView{ListingRow: row, Communities: cs, IsMine: row.SellerID == p.User.ID}, nil
}

// Detail is Get plus what only the listing page shows.
func (s *Listings) Detail(ctx context.Context, p Principal, id int64) (ListingView, error) {
	v, err := s.Get(ctx, p, id)
	if err != nil {
		return ListingView{}, err
	}
	if v.OwnPhotos, err = s.db.OwnPhotos(ctx, id, photoMatchDistance); err != nil {
		return ListingView{}, err
	}
	past, err := s.db.ShownPrices(ctx, id)
	if err != nil {
		return ListingView{}, err
	}
	v.PastPrices = visibleChanges(past, v.Listing)
	return v, nil
}

// visibleChanges drops a price followed by the same one: what changed in
// between was only in a draft.
func visibleChanges(past []store.PastPrice, l store.Listing) []store.PastPrice {
	next := store.PastPrice{PriceType: l.PriceType, PriceAmount: l.PriceAmount, Currency: l.Currency}
	var out []store.PastPrice
	for _, p := range slices.Backward(past) {
		if !samePrice(p, next) {
			out = append(out, p)
			next = p
		}
	}
	slices.Reverse(out)
	return out
}

func samePrice(a, b store.PastPrice) bool {
	return a.PriceType == b.PriceType && a.PriceAmount.Valid == b.PriceAmount.Valid && a.PriceAmount.Decimal.Equal(b.PriceAmount.Decimal) &&
		(a.Currency == nil) == (b.Currency == nil) && (a.Currency == nil || *a.Currency == *b.Currency)
}

// Seller-controlled status transitions in this step: draft ↔ active →
// archived (and draft → archived). Reserved, sold and hidden are reached
// through deals and moderation.
var listingTransitions = map[string][]string{
	store.ListingDraft:  {store.ListingActive, store.ListingArchived},
	store.ListingActive: {store.ListingDraft, store.ListingArchived},
}

// lockedConflict maps a frozen listing (reserved meanwhile) to ErrConflict.
func lockedConflict(err error) error {
	if errors.Is(err, store.ErrListingLocked) {
		return ErrConflict
	}
	return err
}

// Update edits the seller's own draft or active listing.
func (s *Listings) Update(ctx context.Context, p Principal, id int64, in ListingInput) (ListingView, error) {
	current, err := s.Get(ctx, p, id)
	if err != nil {
		return ListingView{}, err
	}
	if !current.IsMine {
		return ListingView{}, ErrForbidden
	}
	l := current.Listing
	if _, editable := listingTransitions[l.Status]; !editable {
		return ListingView{}, ErrConflict // reserved, sold, archived or hidden
	}
	mine, err := s.db.ActiveCommunityIDs(ctx, p.User.ID)
	if err != nil {
		return ListingView{}, err
	}
	oldStatus := l.Status
	communities, err := applyInput(&l, in, mine)
	if err != nil {
		return ListingView{}, err
	}
	if l.Status != oldStatus && !slices.Contains(listingTransitions[oldStatus], l.Status) {
		return ListingView{}, invalid("status", "cannot change from "+oldStatus+" to "+l.Status)
	}
	now := s.now()
	updates := map[string]any{
		"title": l.Title, "description": l.Description, "category": l.Category, "condition": l.Condition,
		"price_type": l.PriceType, "price_amount": l.PriceAmount, "currency": l.Currency,
		"visibility": l.Visibility, "status": l.Status, "updated_at": now,
	}
	if oldStatus == store.ListingDraft && l.Status == store.ListingActive {
		updates["bumped_at"] = now // publishing a draft puts it at the top
	}
	var replace *[]int64
	if in.CommunityIDs != nil || in.Visibility != nil {
		replace = &communities
	}
	if err := s.db.UpdateListing(ctx, id, updates, replace); err != nil {
		return ListingView{}, lockedConflict(err)
	}
	return s.Get(ctx, p, id)
}

// applyInput validates in and applies it to l; it returns the communities
// the listing should belong to.
func applyInput(l *store.Listing, in ListingInput, mine []int64) ([]int64, error) {
	set := func(dst *string, src *string) {
		if src != nil {
			*dst = strings.TrimSpace(*src)
		}
	}
	set(&l.Title, in.Title)
	set(&l.Description, in.Description)
	set(&l.Category, in.Category)
	set(&l.Condition, in.Condition)
	set(&l.PriceType, in.PriceType)
	set(&l.Visibility, in.Visibility)
	set(&l.Status, in.Status)

	switch {
	case l.Title == "" || utf8.RuneCountInString(l.Title) > 120:
		return nil, invalid("title", "1–120 characters")
	case utf8.RuneCountInString(l.Description) > 5000:
		return nil, invalid("description", "at most 5000 characters")
	case !catalog.IsCategory(l.Category):
		return nil, invalid("category", "unknown category")
	case !catalog.IsCondition(l.Condition):
		return nil, invalid("condition", "unknown condition")
	case !slices.Contains(PriceTypes, l.PriceType):
		return nil, invalid("price_type", "must be fixed, negotiable or free")
	case l.Visibility != store.VisibilityCommunities && l.Visibility != store.VisibilityInstance:
		return nil, invalid("visibility", "must be communities or instance")
	}
	if err := applyPrice(l, in); err != nil {
		return nil, err
	}
	if l.Visibility == store.VisibilityInstance {
		return []int64{}, nil
	}
	if in.CommunityIDs == nil || len(*in.CommunityIDs) == 0 {
		return mine, nil // default: all of the seller's communities
	}
	for _, id := range *in.CommunityIDs {
		if !slices.Contains(mine, id) {
			return nil, invalid("community_ids", "you can only post to communities you are an active member of")
		}
	}
	return *in.CommunityIDs, nil
}

func applyPrice(l *store.Listing, in ListingInput) error {
	if l.PriceType == "free" {
		l.PriceAmount, l.Currency = decimal.NullDecimal{}, nil
		return nil
	}
	if in.PriceAmount != nil {
		d, err := decimal.NewFromString(strings.TrimSpace(*in.PriceAmount))
		if err != nil {
			return invalid("price_amount", "must be a decimal number")
		}
		l.PriceAmount = decimal.NewNullDecimal(d)
	}
	if in.Currency != nil {
		c := strings.TrimSpace(*in.Currency)
		l.Currency = &c
	}
	switch {
	case !l.PriceAmount.Valid:
		return invalid("price_amount", "required unless the item is free")
	case l.Currency == nil || !money.IsCurrency(*l.Currency):
		return invalid("currency", "unknown currency code")
	case !l.PriceAmount.Decimal.IsPositive() || l.PriceAmount.Decimal.GreaterThan(maxPrice):
		return invalid("price_amount", "must be positive and at most 10^12")
	}
	cur, _ := money.Lookup(*l.Currency)
	if !l.PriceAmount.Decimal.Equal(l.PriceAmount.Decimal.Truncate(int32(cur.MinorUnits))) { //nolint:gosec // minor units are 0..4
		return invalid("price_amount", "too many decimal places for "+cur.Code)
	}
	return nil
}

// Feed is a page of listings plus the cursor of the next page.
type Feed struct {
	Listings []store.ListingRow
	Next     *store.Cursor
}

// List returns one page of the viewer's feed. A community filter requires
// active membership in that community.
func (s *Listings) List(ctx context.Context, p Principal, f store.ListingFilter) (Feed, error) {
	f.Viewer = p.User.ID
	if f.Limit <= 0 || f.Limit > MaxPageSize {
		f.Limit = DefaultPageSize
	}
	if f.CommunityID != 0 {
		m, err := s.db.MembershipOf(ctx, f.CommunityID, p.User.ID)
		if errors.Is(err, store.ErrNotFound) || (err == nil && m.Status != store.StatusActive) {
			return Feed{}, ErrNotFound
		}
		if err != nil {
			return Feed{}, err
		}
	}
	if f.Category != "" && !catalog.IsCategory(f.Category) {
		return Feed{}, invalid("category", "unknown category")
	}
	if f.PriceType != "" && !slices.Contains(PriceTypes, f.PriceType) {
		return Feed{}, invalid("price_type", "must be fixed, negotiable or free")
	}
	f.FXBase = fx.Base
	if c := p.User.PreferredCurrency; c != nil {
		f.Currency = *c
	}
	// Fetch one extra row to know whether there is a next page.
	want := f.Limit
	f.Limit++
	rows, err := s.db.Listings(ctx, f)
	if err != nil {
		return Feed{}, err
	}
	out := Feed{Listings: rows}
	if len(rows) > want {
		out.Listings = rows[:want]
		last := out.Listings[want-1]
		out.Next = &store.Cursor{BumpedAt: last.BumpedAt, ID: last.ID}
	}
	return out, nil
}

// SetFavorite marks or unmarks a visible listing.
func (s *Listings) SetFavorite(ctx context.Context, p Principal, id int64, on bool) error {
	if _, err := s.Get(ctx, p, id); err != nil {
		return err
	}
	return s.db.SetFavorite(ctx, p.User.ID, id, on)
}
