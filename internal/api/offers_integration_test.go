//go:build integration

package api

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func (m *market) accept(tg, conv, msg int64) response {
	m.t.Helper()
	return m.do("POST", fmt.Sprintf("/conversations/%d/messages/%d/accept", conv, msg), m.tok[tg], nil)
}

func (m *market) offer(tg, conv int64, amount string) int64 {
	m.t.Helper()
	var out convMessage
	m.expect(m.say(tg, conv, map[string]any{"offer_amount": amount}), 201).decode(m.t, &out)
	return out.ID
}

// agreed is the conversation's agreed price as tg sees it; "" if none.
func (m *market) agreed(tg, conv int64) string {
	m.t.Helper()
	var out struct {
		AgreedAmount string `json:"agreed_amount"`
	}
	m.expect(m.do("GET", fmt.Sprintf("/conversations/%d", conv), m.tok[tg], nil), 200).decode(m.t, &out)
	return out.AgreedAmount
}

func (m *market) edit(tg, listing int64, body any) response {
	m.t.Helper()
	return m.do("PATCH", fmt.Sprintf("/listings/%d", listing), m.tok[tg], body)
}

func TestAcceptOffer(t *testing.T) {
	m := newMarket(t)
	l := m.create(tgBoris, map[string]any{"title": "Oak chairs", "price_amount": "4000", "currency": "RUB", "price_type": "negotiable"})
	conv := m.start(tgClara, l.ID, map[string]any{"body": "Hello"})
	plain := m.read(tgClara, conv, "")[0].ID
	first := m.offer(tgClara, conv, "3500")
	counter := m.offer(tgBoris, conv, "3800")

	for name, tc := range map[string]struct {
		tg, conv, msg int64
		status        int
	}{
		"own offer":            {tgBoris, conv, counter, 403},
		"superseded offer":     {tgBoris, conv, first, 409},
		"not an offer":         {tgBoris, conv, plain, 404},
		"no such message":      {tgClara, conv, 999999, 404},
		"no such conversation": {tgClara, 999999, counter, 404},
		"an outsider":          {tgAnna, conv, counter, 404},
	} {
		t.Run(name, func(t *testing.T) { m.expect(m.accept(tc.tg, tc.conv, tc.msg), tc.status) })
	}
	m.expect(m.do("POST", fmt.Sprintf("/conversations/%d/messages/%d/accept", conv, counter), "", nil), 401)
	if got := m.agreed(tgBoris, conv); got != "" {
		t.Fatalf("agreed on %q before anybody accepted", got)
	}

	var msg convMessage
	m.expect(m.accept(tgClara, conv, counter), 200).decode(t, &msg)
	if msg.AcceptedAt == nil || msg.Mine {
		t.Errorf("accepted message %+v", msg)
	}
	m.expect(m.accept(tgClara, conv, counter), 200) // twice: no change
	if text := m.lastFor(tgBoris, "offer_accepted"); !strings.Contains(text, "3800.00 RUB") || strings.Contains(text, "Clara") {
		t.Errorf("notification %q", text)
	}
	for _, tg := range []int64{tgBoris, tgClara} {
		if got := m.agreed(tg, conv); got != "3800" {
			t.Errorf("agreed amount %q", got)
		}
	}

	// A newer offer reopens the negotiation.
	last := m.offer(tgClara, conv, "3600")
	if got := m.agreed(tgBoris, conv); got != "" {
		t.Errorf("still agreed on %q after a new offer", got)
	}
	m.expect(m.accept(tgClara, conv, counter), 409)
	m.expect(m.accept(tgBoris, conv, last), 200)

	// The reservation takes the agreed price, not the listing's.
	var d deal
	m.expect(m.reserve(tgBoris, l.ID, tgClara, nil), 201).decode(t, &d)
	if d.AgreedPrice == nil || *d.AgreedPrice != "3600.00" {
		t.Errorf("deal price %v", d.AgreedPrice)
	}
	late := m.offer(tgClara, conv, "3000")
	m.expect(m.accept(tgBoris, conv, late), 409) // reserved: the terms are binding
}

func TestNoAcceptingInACommunityThatMoved(t *testing.T) {
	m := newMarket(t)
	l := m.create(tgBoris, map[string]any{"title": "Chair", "price_amount": "40", "currency": "EUR", "price_type": "negotiable", "community_ids": []int64{m.maple}})
	conv := m.start(tgClara, l.ID, map[string]any{"offer_amount": "35"})
	id := m.read(tgBoris, conv, "")[0].ID // marks it read, which stays possible
	m.sql(`INSERT INTO servers (key, name, url, card_version, card) VALUES (decode(repeat('01', 32), 'hex'), 'Bob', 'https://bob.example', 1, '{}')`)
	m.sql(`UPDATE communities SET moved_to = decode(repeat('01', 32), 'hex'), moved_at = now(), term = term + 1 WHERE id = $1`, m.maple)
	if code := m.expect(m.accept(tgBoris, conv, id), 409).errorCode(t); code != CodeMoved {
		t.Errorf("code %q", code)
	}
}

func TestCurrencyChangeVoidsOffers(t *testing.T) {
	m := newMarket(t)
	l := m.create(tgBoris, map[string]any{"title": "Lamp", "price_amount": "4000", "currency": "RUB", "price_type": "negotiable"})
	conv := m.start(tgClara, l.ID, map[string]any{"offer_amount": "3500"})
	id := m.read(tgBoris, conv, "")[0].ID
	m.expect(m.accept(tgBoris, conv, id), 200)
	m.expect(m.edit(tgBoris, l.ID, map[string]any{"price_amount": "3900"}), 200)
	if got := m.agreed(tgClara, conv); got != "3500" {
		t.Errorf("a new asking price does not undo the agreement: %q", got)
	}
	m.expect(m.edit(tgBoris, l.ID, map[string]any{"price_amount": "50", "currency": "EUR"}), 200)
	if got := m.agreed(tgClara, conv); got != "" {
		t.Errorf("3500 RUB became %q EUR", got)
	}
	m.expect(m.accept(tgBoris, conv, id), 409)
}

func TestPriceHistory(t *testing.T) {
	m := newMarket(t)
	l := m.create(tgBoris, map[string]any{"title": "Sofa", "price_amount": "100", "currency": "EUR", "price_type": "fixed"})
	history := func() []string {
		t.Helper()
		rows, err := m.db.Pool.Query(t.Context(), `SELECT concat_ws(' ', price_type, price_amount, currency) FROM listing_price_history WHERE listing_id = $1 ORDER BY id`, l.ID)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		out := []string{}
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			out = append(out, s)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return out
	}
	for _, step := range []struct {
		name   string
		tg     int64
		body   map[string]any
		status int
		want   []string
	}{
		{"title only", tgBoris, map[string]any{"title": "Red sofa"}, 200, []string{}},
		{"the same price", tgBoris, map[string]any{"price_amount": "100.00"}, 200, []string{}},
		{"invalid price", tgBoris, map[string]any{"price_amount": "-1"}, 422, []string{}},
		{"not the seller", tgClara, map[string]any{"price_amount": "1"}, 403, []string{}},
		{"cheaper", tgBoris, map[string]any{"price_amount": "80"}, 200, []string{"fixed 100 EUR"}},
		{"free", tgBoris, map[string]any{"price_type": "free"}, 200, []string{"fixed 100 EUR", "fixed 80 EUR"}},
		{"paid again", tgBoris, map[string]any{"price_type": "negotiable", "price_amount": "60", "currency": "EUR"}, 200, []string{"fixed 100 EUR", "fixed 80 EUR", "free"}},
	} {
		m.expect(m.edit(step.tg, l.ID, step.body), step.status)
		if diff := cmp.Diff(step.want, history()); diff != "" {
			t.Errorf("%s (-want +got):\n%s", step.name, diff)
		}
	}
}

func TestPublicPriceHistory(t *testing.T) {
	m := newMarket(t)
	l := m.create(tgBoris, map[string]any{"title": "Desk", "price_amount": "200", "currency": "EUR", "price_type": "fixed", "status": "draft", "community_ids": []int64{m.maple}})
	seen := func() string {
		t.Helper()
		var out struct {
			History []struct {
				Type   string  `json:"price_type"`
				Amount *string `json:"price_amount"`
			} `json:"price_history"`
		}
		m.expect(m.do("GET", fmt.Sprintf("/listings/%d", l.ID), m.tok[tgClara], nil), 200).decode(t, &out)
		var s []string
		for _, h := range out.History {
			if h.Amount == nil {
				s = append(s, h.Type)
				continue
			}
			s = append(s, *h.Amount)
		}
		return strings.Join(s, " ")
	}
	for _, step := range []struct {
		name  string
		edits []map[string]any
		want  string
	}{
		{"a price only the draft had", []map[string]any{{"price_amount": "150"}, {"status": "active"}}, ""},
		{"cheaper", []map[string]any{{"price_amount": "100"}}, "150.00"},
		{"changed in a draft and back", []map[string]any{{"status": "draft"}, {"price_amount": "300"}, {"price_amount": "100"}, {"status": "active"}}, "150.00"},
		{"changed in a draft", []map[string]any{{"status": "draft"}, {"title": "Oak desk"}, {"price_amount": "90"}, {"price_amount": "80"}, {"status": "active"}}, "150.00 100.00"},
		{"changed while withdrawing", []map[string]any{{"status": "draft", "price_type": "free"}, {"status": "active"}}, "150.00 100.00 80.00"},
		{"no longer free", []map[string]any{{"price_type": "fixed", "price_amount": "5", "currency": "EUR"}}, "150.00 100.00 80.00 free"},
	} {
		for _, e := range step.edits {
			m.expect(m.edit(tgBoris, l.ID, e), 200)
		}
		if got := seen(); got != step.want {
			t.Errorf("%s: %q, want %q", step.name, got, step.want)
		}
	}
	m.expect(m.do("GET", fmt.Sprintf("/listings/%d", l.ID), m.tok[tgEmma], nil), 404) // not in Maple House
}

func TestPublishedAt(t *testing.T) {
	m := newMarket(t)
	published := func(id int64) *string {
		t.Helper()
		var out struct {
			PublishedAt *string `json:"published_at"`
		}
		m.expect(m.do("GET", fmt.Sprintf("/listings/%d", id), m.tok[tgBoris], nil), 200).decode(t, &out)
		return out.PublishedAt
	}
	if at := published(m.create(tgBoris, map[string]any{"title": "Lamp"}).ID); at == nil {
		t.Error("published at once: no date")
	}
	draft := m.create(tgBoris, map[string]any{"title": "Desk", "status": "draft"}).ID
	m.expect(m.edit(tgBoris, draft, map[string]any{"title": "Oak desk"}), 200)
	if at := published(draft); at != nil {
		t.Errorf("a draft was published at %s", *at)
	}
	m.expect(m.edit(tgBoris, draft, map[string]any{"status": "active"}), 200)
	first := published(draft)
	if first == nil {
		t.Fatal("no date after publishing")
	}
	for _, status := range []string{"draft", "active"} {
		m.expect(m.edit(tgBoris, draft, map[string]any{"status": status}), 200)
		if at := published(draft); at == nil || *at != *first {
			t.Errorf("%s: the first publication moved from %s to %v", status, *first, at)
		}
	}
}

func TestBuyerIsWarnedAboutAnotherPrice(t *testing.T) {
	for _, tc := range []struct {
		name, reserveAt string
		accept, warn    bool
	}{
		{"the agreed price", "80.00", true, false},
		{"a higher one", "95", true, true},
		{"a lower one", "70", true, true},
		{"nothing was agreed", "95", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newMarket(t)
			l := m.create(tgBoris, map[string]any{"title": "Lamp"})
			conv := m.start(tgClara, l.ID, map[string]any{"body": "hi"})
			offer := m.offer(tgClara, conv, "80")
			if tc.accept {
				m.expect(m.accept(tgBoris, conv, offer), 200)
			}
			var d struct {
				ID            int64
				AcceptedPrice *string `json:"accepted_price"`
			}
			m.expect(m.reserve(tgBoris, l.ID, tgClara, map[string]any{"agreed_price": tc.reserveAt}), 201).decode(t, &d)
			if got := d.AcceptedPrice != nil && *d.AcceptedPrice == "80.00"; got != tc.warn {
				t.Errorf("accepted price %v", d.AcceptedPrice)
			}
			text := m.lastFor(tgClara, "deal_reserved_buyer")
			if !strings.Contains(text, "EUR") || strings.Contains(text, "80.00 EUR</b>. If the new price") != tc.warn {
				t.Errorf("notification %q", text)
			}
		})
	}
}

func TestFixedPriceTakesNoOffers(t *testing.T) {
	m := newMarket(t)
	l := m.create(tgBoris, map[string]any{"title": "Lamp", "price_type": "fixed"})
	path := fmt.Sprintf("/listings/%d/conversations", l.ID)
	m.expect(m.do("POST", path, m.tok[tgClara], `{"offer_amount":"80"}`), 422)
	conv := m.start(tgClara, l.ID, map[string]any{"body": "I take it"})
	for _, tg := range []int64{tgClara, tgBoris} {
		m.expect(m.say(tg, conv, `{"offer_amount":"80"}`), 422)
	}
	// The seller fixes the price while an offer waits.
	n := m.create(tgBoris, map[string]any{"title": "Vase", "price_type": "negotiable"})
	conv = m.start(tgClara, n.ID, map[string]any{"body": "hi"})
	offer := m.offer(tgClara, conv, "80")
	m.expect(m.edit(tgBoris, n.ID, map[string]any{"price_type": "fixed"}), 200)
	m.expect(m.accept(tgBoris, conv, offer), 409)
}
