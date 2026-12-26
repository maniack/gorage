package app

import (
	"regexp"
	"strings"
	"unicode"
)

// Chat safety hints (DESIGN §2): risky patterns in the counterpart's
// message. They are computed on read and never stored or blocked: a hint
// is a warning to the reader, not a verdict on the author.
const (
	HintLink       = "link"       // a URL: phishing "pay here" pages
	HintCard       = "card"       // a payment card number
	HintPrepayment = "prepayment" // asks to pay before meeting
	HintPhone      = "phone"      // moves the talk off the app before a deal
	HintMessenger  = "messenger"  // the same, via Telegram/WhatsApp/…
)

var (
	linkRe = regexp.MustCompile(`(?i)\bhttps?://|\bwww\.|\b[a-z0-9-]{2,}\.(?:ru|com|net|org|me|io|su|рф|link|site|online|xyz|top|shop|store|app|pro|info|biz|cc|ly|gl|sh)\b`)
	// Digit runs with the separators people type inside numbers.
	digitsRe    = regexp.MustCompile(`\+?\d[\d\s\-().]{8,}\d`)
	messengerRe = regexp.MustCompile(`(?i)telegram|телеграм|телеге|телегу|\bтг\b|\btg\b|whats\s?app|ватсап|вотсап|viber|вайбер|signal|\bt\.me\b|\bwa\.me\b|(?:^|[^\w@])@[a-z][a-z0-9_]{4,}`)
	prepayRe    = regexp.MustCompile(`(?i)предоплат|аванс|задат|переве(?:ди|дите|сти)|скинь(?:те)? (?:деньги|на карт)|на карт[уы]|оплат\S* (?:по ссылке|доставк)|залог|prepay|pay (?:in advance|upfront|first)|advance payment|deposit|send (?:the |me )?money|bank transfer`)
)

// SafetyHints returns the hints for a message body; afterDeal drops the
// "contact elsewhere" ones, since contacts are exchanged by then anyway.
func SafetyHints(body string, afterDeal bool) []string {
	var out []string
	if linkRe.MatchString(body) {
		out = append(out, HintLink)
	}
	card, phone := false, false
	for _, run := range digitsRe.FindAllString(body, -1) {
		d := strings.Map(func(r rune) rune {
			if unicode.IsDigit(r) {
				return r
			}
			return -1
		}, run)
		switch {
		case len(d) >= 13 && len(d) <= 19 && luhn(d):
			card = true
		case len(d) >= 10 && len(d) <= 12:
			phone = true
		}
	}
	if card {
		out = append(out, HintCard)
	}
	if prepayRe.MatchString(body) {
		out = append(out, HintPrepayment)
	}
	if !afterDeal {
		if phone {
			out = append(out, HintPhone)
		}
		if messengerRe.MatchString(body) {
			out = append(out, HintMessenger)
		}
	}
	return out
}

func luhn(digits string) bool {
	sum := 0
	double := false
	for i := len(digits) - 1; i >= 0; i-- {
		n := int(digits[i] - '0')
		if double {
			if n *= 2; n > 9 {
				n -= 9
			}
		}
		sum += n
		double = !double
	}
	return sum%10 == 0
}
