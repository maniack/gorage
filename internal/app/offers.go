package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/maniack/gorage/internal/events"
	"github.com/maniack/gorage/internal/notify"
	"github.com/maniack/gorage/internal/store"
)

// AcceptOffer agrees to the counterpart's offer. Only the last offer of the
// conversation can be accepted, while the listing is active; a newer offer
// reopens the negotiation. Accepting twice changes nothing.
func (s *Conversations) AcceptOffer(ctx context.Context, p Principal, conversationID, messageID int64) (store.Message, error) {
	conv, sellerID, err := s.access(ctx, p, conversationID)
	if err != nil {
		return store.Message{}, err
	}
	var msg store.Message
	err = s.db.InTx(ctx, func(tx *store.DB) error {
		// The listing first, as in Reserve.
		l, err := tx.LockListing(ctx, conv.ListingID)
		if errors.Is(err, store.ErrNotFound) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if err := tx.LockConversation(ctx, conv.ID); err != nil {
			return err
		}
		msg, err = tx.MessageIn(ctx, conv.ID, messageID)
		if errors.Is(err, store.ErrNotFound) || (err == nil && !msg.OfferAmount.Valid) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if msg.AuthorID == p.User.ID {
			return ErrForbidden // nobody agrees with themselves
		}
		standing, err := tx.StandingOffer(ctx, conv.ID)
		if errors.Is(err, store.ErrNotFound) || (err == nil && standing.ID != msg.ID) {
			return ErrConflict
		}
		if err != nil {
			return err
		}
		if l.Status != store.ListingActive || l.PriceType != "negotiable" { // the seller has fixed the price since
			return ErrConflict
		}
		if msg.AcceptedAt != nil {
			return nil
		}
		now := s.now()
		if err := tx.AcceptOffer(ctx, msg.ID, now); err != nil {
			return err
		}
		msg.AcceptedAt = &now
		from := "buyer"
		if p.User.ID == sellerID {
			from = "seller"
		}
		data := map[string]any{"From": from, "Listing": l.Title, "Amount": formatAmount(msg.OfferAmount.Decimal, l.Currency), "ConversationID": conv.ID}
		if err := notify.Enqueue(ctx, tx.Gorm, msg.AuthorID, notify.OfferAccepted, data, fmt.Sprintf("offer_accepted:%d", msg.ID)); err != nil {
			return err
		}
		return events.Publish(ctx, tx.Gorm, []int64{conv.BuyerID, sellerID}, "message",
			map[string]int64{"conversation_id": conv.ID, "message_id": msg.ID})
	})
	return msg, err
}

// AgreedAmount is the price both sides agreed on in a conversation the caller
// was already allowed to read; nil if there is none.
func (s *Conversations) AgreedAmount(ctx context.Context, conversationID int64) (*string, error) {
	return agreedAmount(ctx, s.db, conversationID)
}

func agreedAmount(ctx context.Context, db *store.DB, conversationID int64) (*string, error) {
	m, err := db.StandingOffer(ctx, conversationID)
	if errors.Is(err, store.ErrNotFound) || (err == nil && m.AcceptedAt == nil) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	v := m.OfferAmount.Decimal.String()
	return &v, nil
}
