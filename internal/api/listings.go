package api

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shopspring/decimal"

	"github.com/maniack/gorage/internal/app"
	"github.com/maniack/gorage/internal/money"
	"github.com/maniack/gorage/internal/store"
)

type communityRefJSON struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

type listingJSON struct {
	ID          int64              `json:"id"`
	Title       string             `json:"title"`
	Description string             `json:"description"`
	Category    string             `json:"category"`
	Condition   string             `json:"condition"`
	PriceType   string             `json:"price_type"`
	PriceAmount *string            `json:"price_amount"` // decimal string, never a float
	Currency    *string            `json:"currency"`
	Visibility  string             `json:"visibility"`
	Status      string             `json:"status"`
	CreatedAt   time.Time          `json:"created_at"`
	UpdatedAt   time.Time          `json:"updated_at"`
	BumpedAt    time.Time          `json:"bumped_at"`
	PublishedAt *time.Time         `json:"published_at"` // the first time; null for a draft that never was
	Seller      personJSON         `json:"seller"`
	Favorite    bool               `json:"favorite"`
	IsMine      bool               `json:"is_mine"`
	Communities []communityRefJSON `json:"communities,omitempty"`
	CoverURL    *string            `json:"cover_url"`        // feed thumbnail
	Photos      []photoJSON        `json:"photos,omitempty"` // detail only
	// The caller's conversation about the listing (detail only, buyers).
	ConversationID *int64 `json:"conversation_id,omitempty"`
	// The caller's reserved or completed deal on the listing (detail only).
	DealID *int64 `json:"deal_id,omitempty"`
	// Whether the caller waits for this reserved listing (detail only).
	Waitlisted bool `json:"waitlisted,omitempty"`
	// The "photos taken by the seller" badge (detail only).
	OwnPhotos bool `json:"own_photos,omitempty"`
	// Earlier published prices, oldest first (detail only).
	PriceHistory []pastPriceJSON `json:"price_history,omitempty"`
}

type pastPriceJSON struct {
	PriceType   string    `json:"price_type"`
	PriceAmount *string   `json:"price_amount"`
	Currency    *string   `json:"currency"`
	ReplacedAt  time.Time `json:"replaced_at"`
}

func toListingJSON(r store.ListingRow, viewer int64) listingJSON {
	out := listingJSON{
		ID: r.ID, Title: r.Title, Description: r.Description, Category: r.Category, Condition: r.Condition,
		PriceType: r.PriceType, Visibility: r.Visibility, Status: r.Status,
		CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC(), BumpedAt: r.BumpedAt.UTC(),
		Favorite: r.Favorite, IsMine: r.SellerID == viewer,
	}
	if r.PublishedAt != nil {
		t := r.PublishedAt.UTC()
		out.PublishedAt = &t
	}
	if r.PriceAmount.Valid && r.Currency != nil {
		cur := strings.TrimSpace(*r.Currency)
		places := int32(2)
		if c, ok := money.Lookup(cur); ok {
			places = int32(c.MinorUnits) //nolint:gosec // 0..4
		}
		amount := r.PriceAmount.Decimal.StringFixed(places)
		out.PriceAmount, out.Currency = &amount, &cur
	}
	return out
}

func (h *handlers) listingJSON(r store.ListingRow, p app.Principal) listingJSON {
	viewer := p.User.ID
	out := toListingJSON(r, viewer)
	out.Seller = h.partner(r.Seller, viewer, p.IsAdmin)
	if r.CoverPhotoID != nil && h.photos != nil {
		u := h.photos.CoverURL(*r.CoverPhotoID, viewer)
		out.CoverURL = &u
	}
	return out
}

func (h *handlers) viewToJSON(req *http.Request, v app.ListingView, viewer int64) (listingJSON, error) {
	out := h.listingJSON(v.ListingRow, principal(req.Context()))
	if h.photos != nil && v.ID != 0 {
		ps, err := h.photos.ViewsOf(req.Context(), v.ID, viewer)
		if err != nil {
			return listingJSON{}, err
		}
		out.Photos = photosJSON(ps)
	}
	if h.conversations != nil && v.ID != 0 && !v.IsMine {
		id, err := h.conversations.MyConversationID(req.Context(), app.Principal{User: store.User{ID: viewer}}, v.ID)
		if err != nil {
			return listingJSON{}, err
		}
		out.ConversationID = id
	}
	if h.deals != nil && v.ID != 0 {
		p := app.Principal{User: store.User{ID: viewer}}
		var err error
		if out.DealID, err = h.deals.CurrentDealID(req.Context(), p, v.ID); err != nil {
			return listingJSON{}, err
		}
		if !v.IsMine {
			if out.Waitlisted, err = h.deals.Waitlisted(req.Context(), p, v.ID); err != nil {
				return listingJSON{}, err
			}
		}
	}
	out.OwnPhotos = v.OwnPhotos
	for _, h := range v.PastPrices {
		// Reuse the listing formatter for the price.
		priced := toListingJSON(store.ListingRow{Listing: store.Listing{PriceAmount: h.PriceAmount, Currency: h.Currency}}, viewer)
		out.PriceHistory = append(out.PriceHistory, pastPriceJSON{h.PriceType, priced.PriceAmount, priced.Currency, h.ReplacedAt.UTC()})
	}
	out.Communities = make([]communityRefJSON, 0, len(v.Communities))
	for _, c := range v.Communities {
		out.Communities = append(out.Communities, communityRefJSON(c))
	}
	return out, nil
}

// respondListing writes a listing view (with its photos) or the error.
func (h *handlers) respondListing(w http.ResponseWriter, r *http.Request, status int, v app.ListingView, viewer int64, err error) {
	if err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	out, err := h.viewToJSON(r, v, viewer)
	h.respond(w, r, status, out, err)
}

type listingBody struct {
	Title        *string  `json:"title"`
	Description  *string  `json:"description"`
	Category     *string  `json:"category"`
	Condition    *string  `json:"condition"`
	PriceType    *string  `json:"price_type"`
	PriceAmount  *string  `json:"price_amount"`
	Currency     *string  `json:"currency"`
	Visibility   *string  `json:"visibility"`
	Status       *string  `json:"status"`
	CommunityIDs *[]int64 `json:"community_ids"`
}

func (b listingBody) input() app.ListingInput {
	return app.ListingInput{
		Title: b.Title, Description: b.Description, Category: b.Category, Condition: b.Condition,
		PriceType: b.PriceType, PriceAmount: b.PriceAmount, Currency: b.Currency,
		Visibility: b.Visibility, Status: b.Status, CommunityIDs: b.CommunityIDs,
	}
}

// POST /listings
func (h *handlers) createListing(w http.ResponseWriter, r *http.Request) {
	var body listingBody
	if !decodeJSON(w, r, &body) {
		return
	}
	p := principal(r.Context())
	v, err := h.listings.Create(r.Context(), p, body.input())
	h.respondListing(w, r, http.StatusCreated, v, p.User.ID, err)
}

// GET /listings/{id}
func (h *handlers) getListing(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	p := principal(r.Context())
	v, err := h.listings.Detail(r.Context(), p, id)
	if err == nil && h.guard != nil && !v.IsMine {
		h.guard.Viewed(r.Context(), p, "l", id)
	}
	h.respondListing(w, r, http.StatusOK, v, p.User.ID, err)
}

// PATCH /listings/{id}
func (h *handlers) patchListing(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body listingBody
	if !decodeJSON(w, r, &body) {
		return
	}
	p := principal(r.Context())
	v, err := h.listings.Update(r.Context(), p, id, body.input())
	h.respondListing(w, r, http.StatusOK, v, p.User.ID, err)
}

// PUT and DELETE /listings/{id}/favorite
func (h *handlers) favorite(on bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r, "id")
		if !ok {
			return
		}
		if err := h.listings.SetFavorite(r.Context(), principal(r.Context()), id, on); err != nil {
			writeAppError(w, r, h.logger, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// GET /listings?community=&q=&category=&price_type=&min=&max=&mine=&favorites=&status=&cursor=&limit=
func (h *handlers) listListings(w http.ResponseWriter, r *http.Request) {
	f, msg := parseListingFilter(r)
	if msg != "" {
		writeError(w, r, http.StatusBadRequest, CodeInvalidRequest, msg)
		return
	}
	p := principal(r.Context())
	feed, err := h.listings.List(r.Context(), p, f)
	out := make([]listingJSON, 0, len(feed.Listings))
	for _, l := range feed.Listings {
		out = append(out, h.listingJSON(l, p))
	}
	var next *string
	if feed.Next != nil {
		c := encodeCursor(*feed.Next)
		next = &c
	}
	h.respond(w, r, http.StatusOK, map[string]any{"listings": out, "next_cursor": next}, err)
}

func parseListingFilter(r *http.Request) (store.ListingFilter, string) {
	q := r.URL.Query()
	var f store.ListingFilter
	var err error
	if v := q.Get("community"); v != "" {
		if f.CommunityID, err = strconv.ParseInt(v, 10, 64); err != nil || f.CommunityID <= 0 {
			return f, "community must be a community id"
		}
	}
	f.Query = strings.TrimSpace(q.Get("q"))
	if utf8.RuneCountInString(f.Query) > 200 {
		return f, "q is longer than 200 characters"
	}
	f.Category, f.PriceType = q.Get("category"), q.Get("price_type")
	for name, dst := range map[string]*decimal.NullDecimal{"min": &f.Min, "max": &f.Max} {
		if v := q.Get(name); v != "" {
			d, err := decimal.NewFromString(v)
			if err != nil || d.IsNegative() {
				return f, name + " must be a non-negative decimal number"
			}
			*dst = decimal.NewNullDecimal(d)
		}
	}
	for name, dst := range map[string]*bool{"mine": &f.Mine, "favorites": &f.Favorites} {
		if v := q.Get(name); v != "" {
			if *dst, err = strconv.ParseBool(v); err != nil {
				return f, name + " must be true or false"
			}
		}
	}
	if v := q.Get("status"); v != "" {
		if !f.Mine {
			return f, "status filters only your own listings (mine=true)"
		}
		f.Statuses = strings.Split(v, ",")
	}
	if v := q.Get("limit"); v != "" {
		if f.Limit, err = strconv.Atoi(v); err != nil || f.Limit < 1 || f.Limit > app.MaxPageSize {
			return f, fmt.Sprintf("limit must be between 1 and %d", app.MaxPageSize)
		}
	}
	if v := q.Get("cursor"); v != "" {
		c, ok := decodeCursor(v)
		if !ok {
			return f, "cursor is invalid"
		}
		f.After = &c
	}
	return f, ""
}

// Cursors are opaque to clients: base64url of "<unix nanos>.<id>".
func encodeCursor(c store.Cursor) string {
	return base64.RawURLEncoding.EncodeToString(fmt.Appendf(nil, "%d.%d", c.BumpedAt.UnixNano(), c.ID))
}

func decodeCursor(s string) (store.Cursor, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return store.Cursor{}, false
	}
	ns, id, ok := strings.Cut(string(raw), ".")
	if !ok {
		return store.Cursor{}, false
	}
	n, err1 := strconv.ParseInt(ns, 10, 64)
	i, err2 := strconv.ParseInt(id, 10, 64)
	if err1 != nil || err2 != nil || i <= 0 {
		return store.Cursor{}, false
	}
	return store.Cursor{BumpedAt: time.Unix(0, n).UTC(), ID: i}, true
}
