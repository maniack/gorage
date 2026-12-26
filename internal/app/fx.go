package app

import (
	"context"
	"log/slog"
	"time"

	"github.com/shopspring/decimal"

	"github.com/maniack/gorage/internal/fx"
	"github.com/maniack/gorage/internal/money"
	"github.com/maniack/gorage/internal/store"
)

// FXMaxAge: older rates are not shown to users (DESIGN §9).
const FXMaxAge = 3 * 24 * time.Hour

// FX keeps exchange rates in the database and serves them to users, who
// never cause a request to a provider.
type FX struct {
	db       *store.DB
	provider fx.Provider // nil: never fetched
	logger   *slog.Logger
	now      func() time.Time
}

func NewFX(db *store.DB, provider fx.Provider, logger *slog.Logger) *FX {
	return &FX{db: db, provider: provider, logger: logger, now: func() time.Time { return time.Now().UTC() }}
}

// SetClock replaces the clock; for tests.
func (s *FX) SetClock(now func() time.Time) { s.now = now }

// Refresh fetches rates if the stored ones are older than fx.RefreshAfter. It is
// meant to be called more often than that, so that a failed attempt is
// repeated soon instead of after another half a day.
func (s *FX) Refresh(ctx context.Context) error {
	if s.provider == nil {
		return nil
	}
	stored, err := s.db.FXRates(ctx, fx.Base)
	if err != nil {
		return err
	}
	now := s.now()
	for _, r := range stored {
		if r.Quote == fx.Base && now.Sub(r.FetchedAt) < fx.RefreshAfter {
			return nil
		}
	}
	rates, err := s.provider.Fetch(ctx, fx.Base)
	if err != nil {
		return err
	}
	if err := s.db.SaveFXRates(ctx, fx.Base, rates, now); err != nil {
		return err
	}
	s.logger.InfoContext(ctx, "exchange rates updated", "currencies", len(rates))
	return nil
}

// FXView is what one unit of Base costs in other currencies.
type FXView struct {
	Base  string
	Rates map[string]decimal.Decimal
	AsOf  *time.Time // age of the oldest rate shown; nil without rates
}

// Rates returns fresh enough rates for a base. Without a rate for the base
// itself the result is empty, not an error: the UI then shows no estimates.
func (s *FX) Rates(ctx context.Context, base string) (FXView, error) {
	if !money.IsCurrency(base) {
		return FXView{}, invalid("base", "unknown currency")
	}
	stored, err := s.db.FXRates(ctx, fx.Base)
	if err != nil {
		return FXView{}, err
	}
	oldest := s.now().Add(-FXMaxAge)
	fresh, at := fx.Rates{}, map[string]time.Time{}
	for _, r := range stored {
		if !r.FetchedAt.Before(oldest) {
			fresh[r.Quote], at[r.Quote] = r.Rate, r.FetchedAt.UTC()
		}
	}
	out := FXView{Base: base, Rates: map[string]decimal.Decimal{}}
	for code := range fresh {
		rate, ok := fresh.Cross(base, code)
		if !ok {
			break // no rate for the base
		}
		out.Rates[code] = rate
		if t := at[code]; out.AsOf == nil || t.Before(*out.AsOf) {
			out.AsOf = &t
		}
	}
	return out, nil
}
