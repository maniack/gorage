package store

import (
	"context"

	"github.com/shopspring/decimal"
)

// PriceTalk is what a conversation says about the price, in the listing's
// current currency.
type PriceTalk struct {
	// Accepted is the last offer that either side accepted, even if a newer
	// one follows: a seller must not void it by an offer nobody answered.
	Accepted decimal.NullDecimal
	// Own is the buyer's last offer after that.
	Own decimal.NullDecimal
	// Asking is the listing's price as of the buyer's last message: raising it
	// just before a reservation is not something the buyer has seen.
	Asking decimal.NullDecimal
}

// Consent is the most the buyer has agreed to pay.
func (t PriceTalk) Consent() decimal.NullDecimal {
	base := t.Accepted
	if !base.Valid {
		base = t.Asking
	}
	if t.Own.Valid && (!base.Valid || t.Own.Decimal.GreaterThan(base.Decimal)) {
		return t.Own
	}
	return base
}

func (db *DB) PriceTalk(ctx context.Context, conversationID int64) (PriceTalk, error) {
	var t PriceTalk
	err := db.Gorm.WithContext(ctx).Raw(`
		WITH c AS (SELECT c.id, c.buyer_id, l.id AS listing_id, l.price_amount, l.currency FROM conversations c JOIN listings l ON l.id = c.listing_id WHERE c.id = ?),
		offers AS (
			SELECT m.* FROM messages m JOIN c ON c.id = m.conversation_id
			WHERE m.offer_amount IS NOT NULL AND NOT EXISTS (
				SELECT 1 FROM listing_price_history h WHERE h.listing_id = c.listing_id AND h.replaced_at >= m.created_at AND h.currency IS DISTINCT FROM c.currency)),
		accepted AS (SELECT id, offer_amount FROM offers WHERE accepted_at IS NOT NULL ORDER BY id DESC LIMIT 1),
		seen AS (
			SELECT h.* FROM c JOIN listing_price_history h ON h.listing_id = c.listing_id
			WHERE h.replaced_at >= (SELECT max(m.created_at) FROM messages m WHERE m.conversation_id = c.id AND m.author_id = c.buyer_id)
			ORDER BY h.replaced_at, h.id LIMIT 1)
		SELECT (SELECT offer_amount FROM accepted) AS accepted,
			(SELECT o.offer_amount FROM offers o WHERE o.author_id = c.buyer_id AND o.id > coalesce((SELECT id FROM accepted), 0) ORDER BY o.id DESC LIMIT 1) AS own,
			coalesce((SELECT CASE WHEN s.price_type = 'free' THEN 0 WHEN s.currency = c.currency THEN s.price_amount END FROM seen s), c.price_amount) AS asking
		FROM c`, conversationID).Scan(&t).Error
	return t, translate(err, "read price talk")
}
