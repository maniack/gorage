package money

import (
	"slices"
	"strings"
	"testing"
)

func TestIsCurrency(t *testing.T) {
	for code, want := range map[string]bool{
		"RUB": true, "USD": true, "EUR": true, "BYN": true, "VES": true, "XAF": true, "JPY": true,
		"rub": false, "BYR": false, "XXX": false, "XTS": false, "XAU": false, "CHE": false,
		"": false, "US": false, "USDT": false,
	} {
		if got := IsCurrency(code); got != want {
			t.Errorf("IsCurrency(%q) = %v, want %v", code, got, want)
		}
	}
}

func TestCurrenciesAreSortedUniqueAndWellFormed(t *testing.T) {
	cs := Currencies()
	if len(cs) < 150 {
		t.Fatalf("only %d currencies", len(cs))
	}
	codes := make([]string, len(cs))
	for i, c := range cs {
		codes[i] = c.Code
		if len(c.Code) != 3 || strings.ToUpper(c.Code) != c.Code {
			t.Errorf("malformed code %q", c.Code)
		}
		if c.MinorUnits < 0 || c.MinorUnits > 4 {
			t.Errorf("%s: minor units %d", c.Code, c.MinorUnits)
		}
	}
	if !slices.IsSorted(codes) || len(slices.Compact(slices.Clone(codes))) != len(codes) {
		t.Fatal("codes must be sorted and unique (Lookup relies on it)")
	}
	if jpy, _ := Lookup("JPY"); jpy.MinorUnits != 0 {
		t.Errorf("JPY minor units = %d", jpy.MinorUnits)
	}
}
