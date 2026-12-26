package app

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestSafetyHints(t *testing.T) {
	for _, tc := range []struct {
		body      string
		afterDeal bool
		want      []string
	}{
		{"Здравствуйте, ещё актуально?", false, nil},
		{"Can I pick it up at 18:30 on 12.05?", false, nil},
		{"Цена 15 000, размер 120x60, т.е. почти новый", false, nil},
		{"Оплатите тут: https://pay-secure.example/checkout", false, []string{HintLink}},
		{"зайдите на avito-dostavka.ru", false, []string{HintLink}},
		{"Карта 4276 3800 1234 5679 — Сбер", false, []string{HintCard}}, // passes Luhn
		{"order 4276 3800 1234 5678", false, nil},                       // 16 digits, fails Luhn
		{"Нужна предоплата 50%", false, []string{HintPrepayment}},
		{"Please send me a deposit first", false, []string{HintPrepayment}},
		{"Звоните +7 (916) 123-45-67", false, []string{HintPhone}},
		{"Звоните +7 (916) 123-45-67", true, nil},
		{"Пишите в телеграм @seller_anna", false, []string{HintMessenger}},
		{"text me on WhatsApp", false, []string{HintMessenger}},
		{"Пишите в телеграм", true, nil},
		{"mail me: anna@example.com", false, []string{HintLink}}, // the domain, not a @handle
		{"переведите на карту 4276380012345679, ссылка www.pay.me", true, []string{HintLink, HintCard, HintPrepayment}},
	} {
		if got := SafetyHints(tc.body, tc.afterDeal); !cmp.Equal(got, tc.want) {
			t.Errorf("SafetyHints(%q, %v) = %v, want %v", tc.body, tc.afterDeal, got, tc.want)
		}
	}
}

func FuzzSafetyHints(f *testing.F) {
	f.Add("4276 3800 1234 5678 @handle https://x.ru")
	f.Fuzz(func(_ *testing.T, s string) { SafetyHints(s, false) })
}
