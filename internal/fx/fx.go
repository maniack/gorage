// Package fx fetches exchange rates from public providers and converts
// between currencies (DESIGN §9).
package fx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/maniack/gorage/internal/money"
)

// Base is the currency rates are stored against; every other pair is a
// cross rate, so one request per refresh is enough.
const Base = "USD"

// RefreshAfter is how old stored rates get before they are fetched again.
const RefreshAfter = 12 * time.Hour

// Rates maps a currency code to the price of one unit of the base in it.
type Rates map[string]decimal.Decimal

// ratePrecision keeps cross rates meaningful for pairs like IDR → KWD.
const ratePrecision = 16

// Cross returns the rate from one currency to another given rates against
// a common base.
func (r Rates) Cross(from, to string) (decimal.Decimal, bool) {
	f, okF := r[from]
	t, okT := r[to]
	if !okF || !okT || !f.IsPositive() {
		return decimal.Decimal{}, false
	}
	return t.DivRound(f, ratePrecision), true
}

// Provider is a source of rates.
type Provider interface {
	Name() string
	// Fetch returns the rates against base, limited to currencies the
	// application knows, base included.
	Fetch(ctx context.Context, base string) (Rates, error)
}

// Modes of --fx-provider.
const (
	ModeERAPI       = "erapi"
	ModeFrankfurter = "frankfurter"
	ModeNone        = "none"
)

// Modes lists the valid --fx-provider values.
var Modes = []string{ModeERAPI, ModeFrankfurter, ModeNone}

// New returns the provider for a mode, nil for "none". ExchangeRate-API
// falls back to Frankfurter, which knows only the ECB's ~30 currencies.
func New(mode string) (Provider, error) {
	client := &http.Client{Timeout: 15 * time.Second}
	frankfurter := &Frankfurter{Client: client, URL: "https://api.frankfurter.dev/v1"}
	switch mode {
	case ModeNone:
		return nil, nil
	case ModeFrankfurter:
		return frankfurter, nil
	case ModeERAPI:
		return Fallback{&ERAPI{Client: client, URL: "https://open.er-api.com/v6"}, frankfurter}, nil
	}
	return nil, fmt.Errorf("unknown fx provider %q", mode)
}

// Fallback asks its providers in order until one answers.
type Fallback []Provider

func (f Fallback) Name() string {
	names := make([]string, 0, len(f))
	for _, p := range f {
		names = append(names, p.Name())
	}
	return strings.Join(names, ",")
}

func (f Fallback) Fetch(ctx context.Context, base string) (Rates, error) {
	var errs []error
	for _, p := range f {
		r, err := p.Fetch(ctx, base)
		if err == nil {
			return r, nil
		}
		errs = append(errs, fmt.Errorf("%s: %w", p.Name(), err))
	}
	return nil, errors.Join(errs...)
}

// ERAPI is ExchangeRate-API's open endpoint: no key, ~160 currencies, daily
// updates; its terms require an attribution link in the UI.
type ERAPI struct {
	Client *http.Client
	URL    string
}

func (*ERAPI) Name() string { return ModeERAPI }

func (p *ERAPI) Fetch(ctx context.Context, base string) (Rates, error) {
	var body struct {
		Result string                     `json:"result"`
		Error  string                     `json:"error-type"`
		Base   string                     `json:"base_code"`
		Rates  map[string]decimal.Decimal `json:"rates"`
	}
	if err := getJSON(ctx, p.Client, p.URL+"/latest/"+url.PathEscape(base), &body); err != nil {
		return nil, err
	}
	if body.Result != "success" {
		return nil, fmt.Errorf("result %q, error %q", body.Result, body.Error)
	}
	return clean(base, body.Base, body.Rates)
}

// Frankfurter serves the ECB reference rates: no key, working days only.
type Frankfurter struct {
	Client *http.Client
	URL    string
}

func (*Frankfurter) Name() string { return ModeFrankfurter }

func (p *Frankfurter) Fetch(ctx context.Context, base string) (Rates, error) {
	var body struct {
		Base  string                     `json:"base"`
		Rates map[string]decimal.Decimal `json:"rates"`
	}
	if err := getJSON(ctx, p.Client, p.URL+"/latest?base="+url.QueryEscape(base), &body); err != nil {
		return nil, err
	}
	return clean(base, body.Base, body.Rates)
}

// maxBody is far above the ~3 KB a provider sends.
const maxBody = 1 << 20

func getJSON(ctx context.Context, client *http.Client, u string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return fmt.Errorf("fx request: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("fx request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("fx request: status %d", resp.StatusCode)
	}
	// decimal.Decimal reads JSON numbers from their text, never via float64.
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(dst); err != nil {
		return fmt.Errorf("fx response: %w", err)
	}
	return nil
}

// clean checks an answer and drops what the application does not know
// (providers also list withdrawn and offshore codes).
func clean(want, got string, in map[string]decimal.Decimal) (Rates, error) {
	if got != want {
		return nil, fmt.Errorf("fx response: base %q, want %q", got, want)
	}
	out := Rates{want: decimal.NewFromInt(1)}
	for code, rate := range in {
		if money.IsCurrency(code) && rate.IsPositive() && code != want {
			out[code] = rate
		}
	}
	if len(out) == 1 {
		return nil, errors.New("fx response: no usable rates")
	}
	return out, nil
}
