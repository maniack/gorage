//go:build integration

package api

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/shopspring/decimal"

	"github.com/maniack/gorage/internal/app"
	"github.com/maniack/gorage/internal/fx"
)

func usdRates(pairs ...string) fx.Rates {
	out := fx.Rates{}
	for i := 0; i < len(pairs); i += 2 {
		out[pairs[i]] = decimal.RequireFromString(pairs[i+1])
	}
	return out
}

func (a *testAPI) saveRates(at time.Time, pairs ...string) {
	a.t.Helper()
	if err := a.db.SaveFXRates(a.t.Context(), fx.Base, usdRates(pairs...), at); err != nil {
		a.t.Fatal(err)
	}
}

type fxResp struct {
	Base  string            `json:"base"`
	Rates map[string]string `json:"rates"`
	AsOf  *time.Time        `json:"as_of"`
}

func (a *testAPI) rates(token, base string) fxResp {
	a.t.Helper()
	var out fxResp
	a.expect(a.do("GET", "/fx/rates?base="+base, token, nil), 200).decode(a.t, &out)
	return out
}

func TestFXRates(t *testing.T) {
	a := newTestAPI(t, app.AuthConfig{DevUsers: devUsers})
	tok := a.devSignIn(tgBoris).Token
	now := a.clock.Now()

	if got := a.rates(tok, "RUB"); len(got.Rates) != 0 || got.AsOf != nil {
		t.Errorf("without stored rates: %+v", got)
	}
	a.saveRates(now, "USD", "1", "EUR", "0.8", "RUB", "80")
	a.saveRates(now.Add(-2*24*time.Hour), "GEL", "2.5") // the fallback provider did not know it

	got := a.rates(tok, "RUB")
	want := map[string]string{"USD": "0.0125", "EUR": "0.01", "RUB": "1", "GEL": "0.03125"}
	if diff := cmp.Diff(want, got.Rates); diff != "" {
		t.Errorf("rates (-want +got):\n%s", diff)
	}
	if got.AsOf == nil || !got.AsOf.Equal(now.Add(-2*24*time.Hour)) {
		t.Errorf("as_of %v, want the oldest rate's time", got.AsOf)
	}

	a.clock.Advance(25 * time.Hour) // GEL is now over 3 days old
	if _, ok := a.rates(tok, "RUB").Rates["GEL"]; ok {
		t.Error("a rate older than 3 days must not be shown")
	}
	a.clock.Advance(3 * 24 * time.Hour)
	if got := a.rates(tok, "RUB"); len(got.Rates) != 0 {
		t.Errorf("all rates are stale: %+v", got)
	}

	a.expect(a.do("GET", "/fx/rates?base=RUB", "", nil), 401)
	for _, base := range []string{"", "rub", "XXX", "RUB'--"} {
		if c := a.expect(a.do("GET", "/fx/rates?base="+base, tok, nil), 422).errorCode(t); c != CodeValidation {
			t.Errorf("base %q: %s", base, c)
		}
	}
}

func TestPriceFilterConvertsToTheViewersCurrency(t *testing.T) {
	m := newMarket(t)
	m.create(tgBoris, map[string]any{"title": "Euro", "price_amount": "100", "currency": "EUR"})    // 10 000 RUB
	m.create(tgBoris, map[string]any{"title": "Rouble", "price_amount": "9000", "currency": "RUB"}) // 90 EUR
	m.create(tgBoris, map[string]any{"title": "Lari", "price_amount": "100", "currency": "GEL"})    // no rate
	m.create(tgBoris, map[string]any{"title": "Gift", "price_type": "free", "price_amount": nil, "currency": nil})
	m.saveRates(m.clock.Now(), "USD", "1", "EUR", "0.8", "RUB", "80")

	check := func(name, query string, want ...string) {
		t.Helper()
		if want == nil {
			want = []string{}
		}
		if diff := cmp.Diff(want, titles(m.feed(tgClara, query))); diff != "" {
			t.Errorf("%s: %s (-want +got):\n%s", name, query, diff)
		}
	}
	check("no currency chosen yet: amounts as they are", "max=100", "Euro", "Lari")
	m.expect(m.do("PATCH", "/me", m.tok[tgClara], `{"preferred_currency":"RUB"}`), 200)
	check("roubles", "min=9500&max=10500", "Euro")
	check("exact bounds are included", "min=9000&max=10000", "Euro", "Rouble")
	check("nothing at the nominal amount", "max=100")
	m.expect(m.do("PATCH", "/me", m.tok[tgClara], `{"preferred_currency":"EUR"}`), 200)
	check("euros", "max=95", "Rouble")
	m.expect(m.do("PATCH", "/me", m.tok[tgClara], `{"preferred_currency":"GEL"}`), 200)
	check("own currency works without rates", "min=1", "Lari")
	check("no filter hides nothing", "", "Euro", "Gift", "Lari", "Rouble")

	m.expect(m.do("PATCH", "/me", m.tok[tgClara], `{"preferred_currency":"RUB"}`), 200)
	m.clock.Advance(30 * 24 * time.Hour)
	m.relogin(tgClara)
	check("the last stored rates still filter during an outage", "min=9500&max=10500", "Euro")
}

type fakeRates struct {
	rates fx.Rates
	err   error
	calls int
}

func (*fakeRates) Name() string { return "fake" }
func (f *fakeRates) Fetch(context.Context, string) (fx.Rates, error) {
	f.calls++
	return f.rates, f.err
}

func TestFXRefresh(t *testing.T) {
	a := newTestAPI(t, app.AuthConfig{DevUsers: devUsers})
	p := &fakeRates{err: errors.New("down")}
	svc := app.NewFX(a.db, p, slog.New(slog.DiscardHandler))
	svc.SetClock(a.clock.Now)
	stored := func() map[string]string {
		rows, err := a.db.FXRates(t.Context(), fx.Base)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, r := range rows {
			out[r.Quote] = r.Rate.String()
		}
		return out
	}
	if err := svc.Refresh(t.Context()); err == nil {
		t.Error("a provider failure must be reported")
	}
	p.err, p.rates = nil, usdRates("USD", "1", "EUR", "0.8", "RUB", "80")
	for range 2 { // the second call finds fresh rates
		if err := svc.Refresh(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if p.calls != 2 {
		t.Errorf("%d requests, want 2", p.calls)
	}
	a.clock.Advance(fx.RefreshAfter)
	p.rates = usdRates("USD", "1", "EUR", "0.9") // a provider without RUB
	if err := svc.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(map[string]string{"USD": "1", "EUR": "0.9", "RUB": "80"}, stored()); diff != "" {
		t.Errorf("stored (-want +got):\n%s", diff)
	}
	if err := a.fx.Refresh(t.Context()); err != nil { // provider "none"
		t.Error(err)
	}
}
