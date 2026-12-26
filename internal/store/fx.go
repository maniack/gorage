package store

import (
	"context"
	"time"

	"github.com/shopspring/decimal"
)

// FXRate is one row of fx_rates: one unit of the base costs Rate units of
// Quote.
type FXRate struct {
	Quote     string
	Rate      decimal.Decimal
	FetchedAt time.Time
}

// SaveFXRates stores rates against base, replacing older ones. Currencies
// missing from rates keep what they have; a rate newer than at stays.
func (db *DB) SaveFXRates(ctx context.Context, base string, rates map[string]decimal.Decimal, at time.Time) error {
	return db.InTx(ctx, func(tx *DB) error {
		for quote, rate := range rates {
			err := tx.Gorm.Exec(`
				INSERT INTO fx_rates (base, quote, rate, fetched_at) VALUES (?, ?, ?, ?)
				ON CONFLICT (base, quote) DO UPDATE SET rate = excluded.rate, fetched_at = excluded.fetched_at
				WHERE fx_rates.fetched_at < excluded.fetched_at`, base, quote, rate, at).Error
			if err != nil {
				return translate(err, "save fx rate")
			}
		}
		return nil
	})
}

// FXRates returns the stored rates against base.
func (db *DB) FXRates(ctx context.Context, base string) ([]FXRate, error) {
	var out []FXRate
	err := db.Gorm.WithContext(ctx).Raw(`SELECT quote, rate, fetched_at FROM fx_rates WHERE base = ? ORDER BY quote`, base).Scan(&out).Error
	return out, translate(err, "list fx rates")
}

// convertedPrice is a listing's price in the currency @currency. It is NULL,
// and therefore outside every price range, when a rate is missing.
const convertedPrice = `(CASE WHEN l.currency = @currency THEN l.price_amount
	ELSE l.price_amount
		* (SELECT r.rate FROM fx_rates r WHERE r.base = @fx_base AND r.quote = @currency)
		/ (SELECT r.rate FROM fx_rates r WHERE r.base = @fx_base AND r.quote = l.currency)
	END)`
