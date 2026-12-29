package store

import (
	"context"
	"time"

	"github.com/shopspring/decimal"
)

// PastPrice is a price the seller has replaced.
type PastPrice struct {
	PriceType   string
	PriceAmount decimal.NullDecimal
	Currency    *string
	ReplacedAt  time.Time
}

// ShownPrices lists the past prices of a listing that others could see,
// oldest first. The caller checks that the listing is visible.
func (db *DB) ShownPrices(ctx context.Context, listingID int64) ([]PastPrice, error) {
	var out []PastPrice
	err := db.Gorm.WithContext(ctx).Raw(`SELECT price_type, price_amount, currency, replaced_at FROM listing_price_history
		WHERE listing_id = ? AND shown ORDER BY replaced_at, id`, listingID).Scan(&out).Error
	return out, translate(err, "list past prices")
}

// noteHistory saves the current price to the history if updates change it, and
// notes whether the price that stays was ever published and when the listing
// first was. The row is locked, so concurrent edits do not lose a price.
func (db *DB) noteHistory(ctx context.Context, id int64, updates map[string]any) error {
	if _, ok := updates["price_type"]; !ok {
		return nil
	}
	const changed = `(price_type, price_amount, currency) IS DISTINCT FROM (CAST(@type AS text), CAST(@amount AS numeric), CAST(@currency AS char(3)))`
	const shown = `(status <> 'draft' OR price_was_shown)`
	args := map[string]any{"id": id, "now": updates["updated_at"], "type": updates["price_type"], "amount": updates["price_amount"], "currency": updates["currency"], "status": updates["status"]}
	err := db.Gorm.WithContext(ctx).Exec(`
		INSERT INTO listing_price_history (listing_id, price_type, price_amount, currency, replaced_at, shown)
		SELECT id, price_type, price_amount, currency, @now, `+shown+` FROM listings WHERE id = @id AND `+changed, args).Error
	if err != nil {
		return translate(err, "keep the old price")
	}
	err = db.Gorm.WithContext(ctx).Exec(`UPDATE listings SET price_was_shown = `+shown+` AND NOT (`+changed+`),
		published_at = coalesce(published_at, CASE WHEN CAST(@status AS text) = 'active' THEN CAST(@now AS timestamptz) END) WHERE id = @id`, args).Error
	return translate(err, "note what was published")
}
