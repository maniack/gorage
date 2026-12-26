// Package money holds currency metadata. currencies.json is the single
// source of truth for valid currency codes; the SPA imports the same file.
//
// It lists active ISO 4217 currencies from the maintenance agency's
// "list one", excluding funds, precious metals, bond units, SDR and the
// testing/no-currency codes. To refresh: download list-one.xml from the ISO
// 4217 maintenance agency and regenerate with the same filter.
package money

import (
	_ "embed"
	"encoding/json"
	"slices"
)

// Currency is one ISO 4217 currency.
type Currency struct {
	Code       string `json:"code"`
	MinorUnits int    `json:"minor_units"`
	Name       string `json:"name"`
}

//go:embed currencies.json
var raw []byte

var currencies = func() []Currency {
	var doc struct {
		Currencies []Currency `json:"currencies"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		panic("money: currencies.json: " + err.Error())
	}
	return doc.Currencies
}()

// Currencies returns all known currencies sorted by code.
func Currencies() []Currency { return slices.Clone(currencies) }

// Lookup returns the currency for an exact, upper-case code.
func Lookup(code string) (Currency, bool) {
	i, ok := slices.BinarySearchFunc(currencies, code, func(c Currency, code string) int {
		switch {
		case c.Code < code:
			return -1
		case c.Code > code:
			return 1
		}
		return 0
	})
	if !ok {
		return Currency{}, false
	}
	return currencies[i], true
}

// IsCurrency reports whether code is a known currency code (exact, upper-case).
func IsCurrency(code string) bool {
	_, ok := Lookup(code)
	return ok
}
