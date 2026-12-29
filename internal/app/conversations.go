package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shopspring/decimal"

	"github.com/maniack/gorage/internal/events"
	"github.com/maniack/gorage/internal/money"
	"github.com/maniack/gorage/internal/notify"
	"github.com/maniack/gorage/internal/store"
)

const (
	maxMessage      = 2000
	messagesPage    = 50
	maxMessagesPage = 100
	inboxLimit      = 200
	previewRunes    = 120
)

// Conversations holds buyer–seller messaging (DESIGN §3 step 4): before a
// reservation all contact happens here; no Telegram contacts are shown.
type Conversations struct {
	db  *store.DB
	now func() time.Time
}

func NewConversations(db *store.DB) *Conversations {
	return &Conversations{db: db, now: func() time.Time { return time.Now().UTC() }}
}

// SetClock replaces the clock; for tests.
func (s *Conversations) SetClock(now func() time.Time) { s.now = now }

// MessageInput is a message and/or an offer.
type MessageInput struct {
	Body        string
	OfferAmount *string // decimal string, in the listing's currency
}

// Start opens (or continues) the caller's conversation about a listing with
// a first message: "I want it" or "I offer N".
func (s *Conversations) Start(ctx context.Context, p Principal, listingID int64, in MessageInput) (store.Conversation, store.Message, error) {
	l, err := s.db.ListingFor(ctx, listingID, p.User.ID)
	if errors.Is(err, store.ErrNotFound) {
		return store.Conversation{}, store.Message{}, ErrNotFound
	}
	if err != nil {
		return store.Conversation{}, store.Message{}, err
	}
	if l.SellerID == p.User.ID {
		return store.Conversation{}, store.Message{}, ErrForbidden // nobody negotiates with themselves
	}
	if l.Status != store.ListingActive && l.Status != store.ListingReserved {
		return store.Conversation{}, store.Message{}, ErrConflict
	}
	msg, err := validateMessage(in, l.Listing)
	if err != nil {
		return store.Conversation{}, store.Message{}, err
	}
	var conv store.Conversation
	err = s.db.InTx(ctx, func(tx *store.DB) error {
		var err error
		if conv, err = tx.OpenConversation(ctx, listingID, p.User.ID, s.now()); err != nil {
			return err
		}
		msg, err = s.post(ctx, tx, p, conv, l.Listing, msg, l.SellerID)
		return err
	})
	return conv, msg, err
}

// Send posts to an existing conversation. Both sides may make offers (a
// seller's counter-offer).
func (s *Conversations) Send(ctx context.Context, p Principal, conversationID int64, in MessageInput) (store.Message, error) {
	conv, sellerID, err := s.access(ctx, p, conversationID)
	if err != nil {
		return store.Message{}, err
	}
	l, err := s.db.ListingByID(ctx, conv.ListingID)
	if err != nil {
		return store.Message{}, err
	}
	msg, err := validateMessage(in, l)
	if err != nil {
		return store.Message{}, err
	}
	counterpart := sellerID
	if p.User.ID == sellerID {
		counterpart = conv.BuyerID
	}
	if gone, err := s.Gone(ctx, counterpart); err != nil {
		return store.Message{}, err
	} else if gone {
		return store.Message{}, ErrConflict
	}
	err = s.db.InTx(ctx, func(tx *store.DB) error {
		var err error
		msg, err = s.post(ctx, tx, p, conv, l, msg, counterpart)
		return err
	})
	return msg, err
}

// Gone reports whether nobody can read messages to this person any more:
// the account was erased, or never was on this server.
func (s *Conversations) Gone(ctx context.Context, userID int64) (bool, error) {
	u, err := s.db.UserByID(ctx, userID)
	return u.TgID == 0, err
}

// post stores the message, notifies the counterpart about the first unread
// message only (not every line of a chat), and pushes a live event to both.
func (s *Conversations) post(ctx context.Context, tx *store.DB, p Principal, conv store.Conversation, l store.Listing, msg store.Message, counterpart int64) (store.Message, error) {
	pending, err := tx.UnreadFrom(ctx, conv.ID, p.User.ID)
	if err != nil {
		return store.Message{}, err
	}
	msg.ConversationID, msg.AuthorID, msg.CreatedAt = conv.ID, p.User.ID, s.now()
	if msg, err = tx.AddMessage(ctx, msg); err != nil {
		return store.Message{}, err
	}
	if pending == 0 || msg.OfferAmount.Valid {
		// Roles, not names: before a deal the sides do not see each other's identity (DESIGN §2).
		from := "buyer"
		if p.User.ID == l.SellerID {
			from = "seller"
		}
		data := map[string]any{"From": from, "Listing": l.Title, "Preview": preview(msg.Body), "ConversationID": conv.ID}
		template := notify.NewMessage
		if msg.OfferAmount.Valid {
			template = notify.NewOffer
			data["Amount"] = formatAmount(msg.OfferAmount.Decimal, l.Currency)
		}
		if err := notify.Enqueue(ctx, tx.Gorm, counterpart, template, data, fmt.Sprintf("message:%d", msg.ID)); err != nil {
			return store.Message{}, err
		}
	}
	err = events.Publish(ctx, tx.Gorm, []int64{conv.BuyerID, l.SellerID}, "message",
		map[string]int64{"conversation_id": conv.ID, "message_id": msg.ID})
	return msg, err
}

// Messages returns a page (newest first, before the given id) and marks the
// counterpart's messages read.
func (s *Conversations) Messages(ctx context.Context, p Principal, conversationID, before int64, limit int) ([]MessageView, error) {
	conv, _, err := s.access(ctx, p, conversationID)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > maxMessagesPage {
		limit = messagesPage
	}
	msgs, err := s.db.Messages(ctx, conversationID, before, limit)
	if err != nil {
		return nil, err
	}
	if before == 0 {
		if _, err := s.db.MarkRead(ctx, conversationID, p.User.ID, s.now()); err != nil {
			return nil, err
		}
	}
	deal, err := s.db.DealBetween(ctx, conv.ListingID, conv.BuyerID)
	if err != nil {
		return nil, err
	}
	out := make([]MessageView, len(msgs))
	for i, m := range msgs {
		out[i].Message = m
		if m.AuthorID != p.User.ID {
			out[i].Hints = SafetyHints(m.Body, deal != nil)
		}
	}
	return out, nil
}

// MessageView is a message with the safety hints for its reader.
type MessageView struct {
	store.Message
	Hints []string
}

// Get returns a conversation the caller takes part in.
func (s *Conversations) Get(ctx context.Context, p Principal, conversationID int64) (store.ConversationRow, error) {
	conv, _, err := s.access(ctx, p, conversationID)
	if err != nil {
		return store.ConversationRow{}, err
	}
	rows, err := s.db.Inbox(ctx, p.User.ID, inboxLimit)
	if err != nil {
		return store.ConversationRow{}, err
	}
	for _, r := range rows {
		if r.ID == conv.ID {
			return r, nil
		}
	}
	return store.ConversationRow{}, ErrNotFound
}

// Inbox lists the caller's conversations.
func (s *Conversations) Inbox(ctx context.Context, p Principal) ([]store.ConversationRow, error) {
	return s.db.Inbox(ctx, p.User.ID, inboxLimit)
}

// MyConversationID returns the caller's conversation about a listing, if any.
func (s *Conversations) MyConversationID(ctx context.Context, p Principal, listingID int64) (*int64, error) {
	c, err := s.db.ConversationByBuyer(ctx, listingID, p.User.ID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c.ID, nil
}

func (s *Conversations) access(ctx context.Context, p Principal, id int64) (store.Conversation, int64, error) {
	c, seller, err := s.db.ConversationFor(ctx, id, p.User.ID)
	if errors.Is(err, store.ErrNotFound) {
		return store.Conversation{}, 0, ErrNotFound
	}
	return c, seller, err
}

func validateMessage(in MessageInput, l store.Listing) (store.Message, error) {
	body := strings.TrimSpace(in.Body)
	if utf8.RuneCountInString(body) > maxMessage {
		return store.Message{}, invalid("body", fmt.Sprintf("at most %d characters", maxMessage))
	}
	m := store.Message{Body: body}
	if in.OfferAmount != nil {
		if l.PriceType == "free" || l.Currency == nil {
			return store.Message{}, invalid("offer_amount", "free listings take no offers")
		}
		if l.PriceType != "negotiable" {
			return store.Message{}, invalid("offer_amount", "the price is fixed")
		}
		d, err := decimal.NewFromString(strings.TrimSpace(*in.OfferAmount))
		if err != nil || !d.IsPositive() || d.GreaterThan(maxPrice) {
			return store.Message{}, invalid("offer_amount", "must be a positive decimal number")
		}
		cur, _ := money.Lookup(strings.TrimSpace(*l.Currency))
		if !d.Equal(d.Truncate(int32(cur.MinorUnits))) { //nolint:gosec // minor units are 0..4
			return store.Message{}, invalid("offer_amount", "too many decimal places for "+cur.Code)
		}
		m.OfferAmount = decimal.NewNullDecimal(d)
	}
	if m.Body == "" && !m.OfferAmount.Valid {
		return store.Message{}, invalid("body", "write a message or make an offer")
	}
	return m, nil
}

func preview(body string) string {
	if utf8.RuneCountInString(body) <= previewRunes {
		return body
	}
	return string([]rune(body)[:previewRunes]) + "…"
}

func formatAmount(d decimal.Decimal, currency *string) string {
	if currency == nil {
		return d.String()
	}
	cur := strings.TrimSpace(*currency)
	places := int32(2)
	if c, ok := money.Lookup(cur); ok {
		places = int32(c.MinorUnits) //nolint:gosec // 0..4
	}
	return d.StringFixed(places) + " " + cur
}
