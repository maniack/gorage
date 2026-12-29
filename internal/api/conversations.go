package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/maniack/gorage/internal/app"
	"github.com/maniack/gorage/internal/store"
)

type messageJSON struct {
	ID          int64      `json:"id"`
	AuthorID    int64      `json:"author_id"`
	Mine        bool       `json:"mine"`
	Body        string     `json:"body"`
	OfferAmount *string    `json:"offer_amount"` // in the listing's currency
	CreatedAt   time.Time  `json:"created_at"`
	ReadAt      *time.Time `json:"read_at"`
	AcceptedAt  *time.Time `json:"accepted_at"`        // an offer the other side agreed to
	Erased      bool       `json:"erased,omitempty"`   // the text went with its author's account
	Warnings    []string   `json:"warnings,omitempty"` // safety hints on the counterpart's messages
}

func toMessageJSON(m store.Message, viewer int64) messageJSON {
	out := messageJSON{ID: m.ID, AuthorID: m.AuthorID, Mine: m.AuthorID == viewer, Body: m.Body, CreatedAt: m.CreatedAt.UTC(), Erased: m.ErasedAt != nil}
	if m.OfferAmount.Valid {
		s := m.OfferAmount.Decimal.String()
		out.OfferAmount = &s
	}
	if m.ReadAt != nil {
		t := m.ReadAt.UTC()
		out.ReadAt = &t
	}
	if m.AcceptedAt != nil {
		t := m.AcceptedAt.UTC()
		out.AcceptedAt = &t
	}
	return out
}

type conversationJSON struct {
	ID      int64 `json:"id"`
	Listing struct {
		ID          int64   `json:"id"`
		Title       string  `json:"title"`
		Status      string  `json:"status"`
		PriceType   string  `json:"price_type"`
		PriceAmount *string `json:"price_amount"`
		Currency    *string `json:"currency"`
		CoverURL    *string `json:"cover_url"`
	} `json:"listing"`
	Counterpart personJSON `json:"counterpart"`
	Role        string     `json:"role"` // the caller's: buyer or seller
	LastMessage struct {
		Body        string  `json:"body"`
		OfferAmount *string `json:"offer_amount"`
		Mine        bool    `json:"mine"`
	} `json:"last_message"`
	Unread        int64     `json:"unread"`
	LastMessageAt time.Time `json:"last_message_at"`
	BuyerID       int64     `json:"buyer_id"`
	DealID        *int64    `json:"deal_id,omitempty"`       // the current deal between the two (single conversation only)
	Closed        bool      `json:"closed,omitempty"`        // the other side has no account any more (single conversation only)
	AgreedAmount  *string   `json:"agreed_amount,omitempty"` // the accepted offer, unless a newer one follows (single conversation only)
}

func (h *handlers) conversationJSON(r store.ConversationRow, p app.Principal) conversationJSON {
	viewer := p.User.ID
	var out conversationJSON
	out.ID, out.Unread, out.LastMessageAt, out.BuyerID = r.ID, r.Unread, r.LastMessageAt.UTC(), r.BuyerID
	out.Listing.ID, out.Listing.Title, out.Listing.Status, out.Listing.PriceType = r.ListingID, r.ListingTitle, r.ListingStatus, r.ListingPriceType
	// Reuse the listing formatter for the price.
	priced := toListingJSON(store.ListingRow{Listing: store.Listing{PriceAmount: r.ListingAmount, Currency: r.ListingCurrency}}, viewer)
	out.Listing.PriceAmount, out.Listing.Currency = priced.PriceAmount, priced.Currency
	if r.CoverPhotoID != nil && h.photos != nil {
		u := h.photos.CoverURL(*r.CoverPhotoID, viewer)
		out.Listing.CoverURL = &u
	}
	out.Counterpart = h.partner(r.Counterpart, viewer, p.IsAdmin)
	out.Role = "buyer"
	if r.SellerID == viewer {
		out.Role = "seller"
	}
	out.LastMessage.Body, out.LastMessage.Mine = r.LastBody, r.LastAuthorID == viewer
	if r.LastOffer.Valid {
		s := r.LastOffer.Decimal.String()
		out.LastMessage.OfferAmount = &s
	}
	return out
}

type messageBody struct {
	Body        string  `json:"body"`
	OfferAmount *string `json:"offer_amount"`
}

// POST /listings/{id}/conversations: "I want it" / "I offer N".
func (h *handlers) startConversation(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body messageBody
	if !decodeJSON(w, r, &body) {
		return
	}
	p := principal(r.Context())
	conv, msg, err := h.conversations.Start(r.Context(), p, id, app.MessageInput(body))
	h.respond(w, r, http.StatusCreated, map[string]any{"conversation_id": conv.ID, "message": toMessageJSON(msg, p.User.ID)}, err)
}

// GET /conversations
func (h *handlers) listConversations(w http.ResponseWriter, r *http.Request) {
	p := principal(r.Context())
	rows, err := h.conversations.Inbox(r.Context(), p)
	out := make([]conversationJSON, 0, len(rows))
	for _, c := range rows {
		out = append(out, h.conversationJSON(c, p))
	}
	h.respond(w, r, http.StatusOK, map[string]any{"conversations": out}, err)
}

// GET /conversations/{id}
func (h *handlers) getConversation(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	p := principal(r.Context())
	c, err := h.conversations.Get(r.Context(), p, id)
	if err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	out := h.conversationJSON(c, p)
	if out.Closed, err = h.conversations.Gone(r.Context(), c.Counterpart.ID); err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	if out.AgreedAmount, err = h.conversations.AgreedAmount(r.Context(), c.ID); err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	if h.deals != nil {
		if out.DealID, err = h.deals.DealIDBetween(r.Context(), c.ListingID, c.BuyerID); err != nil {
			writeAppError(w, r, h.logger, err)
			return
		}
	}
	h.respond(w, r, http.StatusOK, out, nil)
}

// GET /conversations/{id}/messages?cursor=<id>&limit=: newest first; the
// first page marks the counterpart's messages read.
func (h *handlers) listMessages(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var before int64
	if c := r.URL.Query().Get("cursor"); c != "" {
		var err error
		if before, err = strconv.ParseInt(c, 10, 64); err != nil || before <= 0 {
			writeError(w, r, http.StatusBadRequest, CodeInvalidRequest, "cursor is invalid")
			return
		}
	}
	limit := 50
	if l := r.URL.Query().Get("limit"); l != "" {
		var err error
		if limit, err = strconv.Atoi(l); err != nil || limit < 1 || limit > 100 {
			writeError(w, r, http.StatusBadRequest, CodeInvalidRequest, "limit must be between 1 and 100")
			return
		}
	}
	p := principal(r.Context())
	msgs, err := h.conversations.Messages(r.Context(), p, id, before, limit)
	out := make([]messageJSON, 0, len(msgs))
	for _, m := range msgs {
		j := toMessageJSON(m.Message, p.User.ID)
		j.Warnings = m.Hints
		out = append(out, j)
	}
	var next *string
	if n := len(msgs); n == limit {
		c := strconv.FormatInt(msgs[n-1].ID, 10)
		next = &c
	}
	h.respond(w, r, http.StatusOK, map[string]any{"messages": out, "next_cursor": next}, err)
}

// POST /conversations/{id}/messages
func (h *handlers) postMessage(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body messageBody
	if !decodeJSON(w, r, &body) {
		return
	}
	body.Body = strings.TrimRight(body.Body, "\n")
	p := principal(r.Context())
	msg, err := h.conversations.Send(r.Context(), p, id, app.MessageInput(body))
	h.respond(w, r, http.StatusCreated, toMessageJSON(msg, p.User.ID), err)
}

// POST /conversations/{id}/messages/{messageID}/accept: agree to the
// counterpart's last offer.
func (h *handlers) acceptOffer(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	messageID, ok := pathID(w, r, "messageID")
	if !ok {
		return
	}
	p := principal(r.Context())
	msg, err := h.conversations.AcceptOffer(r.Context(), p, id, messageID)
	h.respond(w, r, http.StatusOK, toMessageJSON(msg, p.User.ID), err)
}
