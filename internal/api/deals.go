package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/maniack/gorage/internal/app"
	"github.com/maniack/gorage/internal/store"
)

type contactJSON struct {
	Name     string  `json:"name"`
	Username *string `json:"username"`
	Link     string  `json:"link"` // https://t.me/<username> or tg://user?id=<id>
}

type reviewJSON struct {
	AuthorID  int64     `json:"author_id"`
	Positive  bool      `json:"positive"`
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"created_at"`
}

type dealJSON struct {
	ID          int64      `json:"id"`
	Status      string     `json:"status"`
	CreatedAt   time.Time  `json:"created_at"`
	ClosedAt    *time.Time `json:"closed_at"`
	AgreedPrice *string    `json:"agreed_price"`
	Currency    *string    `json:"currency"`
	// What both had accepted in the chat; only if the seller reserved at another price.
	AcceptedPrice *string `json:"accepted_price,omitempty"`
	// The most the buyer had consented to; only if the seller reserved above it.
	ConsentPrice *string `json:"consent_price,omitempty"`
	// Until then the buyer can cancel, and it counts as the seller's cancellation.
	FreeCancelUntil   *time.Time `json:"free_cancel_until,omitempty"`
	CancelledForPrice bool       `json:"cancelled_for_price,omitempty"`
	// The buyer sees the code, the seller only that one can be entered.
	HandoverCode *string `json:"handover_code,omitempty"`
	CodeWorks    bool    `json:"code_works,omitempty"`
	Met          bool    `json:"met,omitempty"` // completed by the code
	Role         string  `json:"role"`
	// Two-sided confirmation (DESIGN §3 step 6).
	SellerConfirmedAt *time.Time `json:"seller_confirmed_at"`
	BuyerConfirmedAt  *time.Time `json:"buyer_confirmed_at"`
	AutoCompleted     bool       `json:"auto_completed"`
	AutoConfirmAt     *time.Time `json:"autoconfirm_at"` // while only one side has confirmed
	CancelledByMe     bool       `json:"cancelled_by_me"`
	Listing           struct {
		ID       int64   `json:"id"`
		Title    string  `json:"title"`
		Status   string  `json:"status"`
		CoverURL *string `json:"cover_url"`
	} `json:"listing"`
	Counterpart            personJSON   `json:"counterpart"`
	CounterpartExperienced bool         `json:"counterpart_experienced,omitempty"` // the mark
	Contact                *contactJSON `json:"contact"`                           // only while reserved or completed
	ConversationID         *int64       `json:"conversation_id"`
	Reviews                []reviewJSON `json:"reviews"`
}

func (h *handlers) dealJSON(r *http.Request, v app.DealView, viewer int64) (dealJSON, error) {
	d := v.Deal
	out := dealJSON{ID: d.ID, Status: d.Status, CreatedAt: d.CreatedAt.UTC(), Role: v.Role, ConversationID: v.ConversationID,
		Reviews: []reviewJSON{}}
	// The deal reveals the partner while it is reserved or completed, like the contact.
	if v.Contact != nil {
		out.Counterpart = h.knownPerson(v.Counterpart, viewer)
	} else {
		out.Counterpart = personJSON{ID: v.Counterpart.ID}
	}
	out.ClosedAt, out.SellerConfirmedAt, out.BuyerConfirmedAt = utcPtr(d.ClosedAt), utcPtr(d.SellerConfirmedAt), utcPtr(d.BuyerConfirmedAt)
	out.AutoCompleted, out.AutoConfirmAt = d.AutoCompleted, utcPtr(v.AutoConfirmAt)
	out.CancelledByMe = d.CancelledBy != nil && *d.CancelledBy == viewer
	priced := toListingJSON(store.ListingRow{Listing: store.Listing{PriceAmount: d.AgreedPrice, Currency: d.Currency}}, viewer)
	out.AgreedPrice, out.Currency = priced.PriceAmount, priced.Currency
	out.FreeCancelUntil, out.CancelledForPrice = utcPtr(v.FreeCancelUntil), d.CancelledForPrice
	out.CodeWorks, out.Met = d.CodeWorks(), d.Met
	out.CounterpartExperienced = v.Experienced && d.Status != store.DealCancelled
	if v.Role == "buyer" && d.CodeWorks() {
		out.HandoverCode = d.HandoverCode
	}
	if d.PriceRaised() {
		out.ConsentPrice = toListingJSON(store.ListingRow{Listing: store.Listing{PriceAmount: d.ConsentPrice, Currency: d.Currency}}, viewer).PriceAmount
	}
	if d.PriceChanged() {
		out.AcceptedPrice = toListingJSON(store.ListingRow{Listing: store.Listing{PriceAmount: d.AcceptedPrice, Currency: d.Currency}}, viewer).PriceAmount
	}
	out.Listing.ID, out.Listing.Title, out.Listing.Status = v.Listing.ID, v.Listing.Title, v.Listing.Status
	if h.photos != nil {
		ps, err := h.photos.ViewsOf(r.Context(), v.Listing.ID, viewer)
		if err != nil {
			return dealJSON{}, err
		}
		if len(ps) > 0 {
			out.Listing.CoverURL = &ps[0].ThumbURL
		}
	}
	if v.Contact != nil {
		out.Contact = &contactJSON{Name: v.Contact.Name, Username: v.Contact.Username, Link: v.Contact.Link}
	}
	for _, rv := range v.Reviews {
		out.Reviews = append(out.Reviews, reviewJSON{AuthorID: rv.AuthorID, Positive: rv.Positive, Text: rv.Text, CreatedAt: rv.CreatedAt.UTC()})
	}
	return out, nil
}

func (h *handlers) respondDeal(w http.ResponseWriter, r *http.Request, status int, v app.DealView, err error) {
	if err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	out, err := h.dealJSON(r, v, principal(r.Context()).User.ID)
	h.respond(w, r, status, out, err)
}

// POST /listings/{id}/deals: {"buyer_id": 7, "agreed_price"?: "3500"}
func (h *handlers) reserve(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		BuyerID     int64   `json:"buyer_id"`
		AgreedPrice *string `json:"agreed_price"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	v, err := h.deals.Reserve(r.Context(), principal(r.Context()), id, body.BuyerID, body.AgreedPrice)
	h.respondDeal(w, r, http.StatusCreated, v, err)
}

// GET /deals/{id}
func (h *handlers) getDeal(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	v, err := h.deals.Get(r.Context(), principal(r.Context()), id)
	h.respondDeal(w, r, http.StatusOK, v, err)
}

// POST /deals/{id}/confirm and /deals/{id}/cancel
func (h *handlers) closeDeal(complete bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r, "id")
		if !ok {
			return
		}
		do := h.deals.Cancel
		if complete {
			do = h.deals.Confirm
		}
		v, err := do(r.Context(), principal(r.Context()), id)
		h.respondDeal(w, r, http.StatusOK, v, err)
	}
}

// POST /deals/{id}/handover: {"code": "123456"} from the seller
func (h *handlers) handOver(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Code string `json:"code"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	v, err := h.deals.HandOver(r.Context(), principal(r.Context()), id, body.Code)
	h.respondDeal(w, r, http.StatusOK, v, err)
}

// POST /deals/{id}/review: {"positive": true, "text": "…"}
func (h *handlers) review(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Positive *bool  `json:"positive"`
		Text     string `json:"text"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.Positive == nil {
		writeError(w, r, http.StatusUnprocessableEntity, CodeValidation, "positive: required")
		return
	}
	if err := h.deals.Review(r.Context(), principal(r.Context()), id, *body.Positive, body.Text); err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

// PUT and DELETE /listings/{id}/waitlist
func (h *handlers) waitlist(on bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r, "id")
		if !ok {
			return
		}
		if err := h.deals.SetWaitlist(r.Context(), principal(r.Context()), id, on); err != nil {
			writeAppError(w, r, h.logger, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

type profileJSON struct {
	ID            int64               `json:"id"`
	DisplayName   *string             `json:"display_name"` // null unless the identity is visible
	AvatarURL     *string             `json:"avatar_url"`
	Trust         *trustJSON          `json:"trust"`
	MemberSince   time.Time           `json:"member_since"`
	Banned        bool                `json:"banned"`
	DealsAsSeller int64               `json:"deals_as_seller"`
	DealsAsBuyer  int64               `json:"deals_as_buyer"`
	Positive      int64               `json:"positive"`
	Negative      int64               `json:"negative"`
	Reviews       []profileReviewJSON `json:"reviews"`
}

type profileReviewJSON struct {
	Author    personJSON `json:"author"`
	AuthorWas string     `json:"author_was"` // buyer or seller
	Listing   string     `json:"listing"`
	Positive  bool       `json:"positive"`
	Text      string     `json:"text"`
	CreatedAt time.Time  `json:"created_at"`
}

// GET /users/{id}: visible only with a shared community; no contacts.
func (h *handlers) getProfile(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	caller := principal(r.Context())
	p, err := h.deals.Profile(r.Context(), caller, id)
	if err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	if h.guard != nil && id != caller.User.ID {
		h.guard.Viewed(r.Context(), caller, "u", id)
	}
	who := h.person(p.Person, caller.User.ID, caller.IsAdmin)
	out := profileJSON{ID: who.ID, DisplayName: who.DisplayName, AvatarURL: who.AvatarURL, Trust: who.Trust, MemberSince: p.Person.Since.UTC(), Banned: p.Banned,
		DealsAsSeller: p.Counts.AsSeller, DealsAsBuyer: p.Counts.AsBuyer, Positive: p.Counts.Positive, Negative: p.Counts.Negative}
	out.Reviews = make([]profileReviewJSON, len(p.Reviews))
	for i, rv := range p.Reviews {
		o := &out.Reviews[i]
		o.Author = h.person(rv.Author, caller.User.ID, caller.IsAdmin)
		o.Author.Trust = nil
		o.AuthorWas = "seller"
		if rv.AuthorWasBuyer {
			o.AuthorWas = "buyer"
		}
		o.Listing, o.Positive, o.Text, o.CreatedAt = rv.ListingTitle, rv.Positive, strings.TrimSpace(rv.Text), rv.CreatedAt.UTC()
	}
	h.respond(w, r, http.StatusOK, out, nil)
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}
