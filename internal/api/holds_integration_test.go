//go:build integration

package api

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// Whose card a cancellation by the buyer goes to, and that neither side can
// turn the rule to their advantage.
func TestCancellingOverARaisedPrice(t *testing.T) {
	for _, tc := range []struct {
		name string
		talk func(m *market, listing, conv int64) // the listing asks for 100 EUR; the buyer has said hello
		at   string
		then func(m *market, deal int64)
		free bool
	}{
		{"above the agreed price", func(m *market, _, c int64) { m.expect(m.accept(tgBoris, c, m.offer(tgClara, c, "80")), 200) }, "95", nil, true},
		{"the agreed price", func(m *market, _, c int64) { m.expect(m.accept(tgBoris, c, m.offer(tgClara, c, "80")), 200) }, "80", nil, false},
		{"below it: no reason to complain", func(m *market, _, c int64) { m.expect(m.accept(tgBoris, c, m.offer(tgClara, c, "80")), 200) }, "70", nil, false},
		{"an unanswered offer does not void the agreement", func(m *market, _, c int64) {
			m.expect(m.accept(tgBoris, c, m.offer(tgClara, c, "80")), 200)
			m.offer(tgBoris, c, "95")
		}, "95", nil, true},
		{"the buyer offered more later", func(m *market, _, c int64) {
			m.expect(m.accept(tgBoris, c, m.offer(tgClara, c, "80")), 200)
			m.offer(tgClara, c, "95")
		}, "95", nil, false},
		{"the asking price, nothing agreed", func(*market, int64, int64) {}, "100", nil, false},
		{"above the asking price", func(*market, int64, int64) {}, "120", nil, true},
		{"the listing was edited just before", func(m *market, l, _ int64) {
			m.clock.Advance(time.Minute)
			m.expect(m.edit(tgBoris, l, map[string]any{"price_amount": "120"}), 200)
		}, "120", nil, true},
		{"the buyer wrote after the edit", func(m *market, l, c int64) {
			m.clock.Advance(time.Minute)
			m.expect(m.edit(tgBoris, l, map[string]any{"price_amount": "120"}), 200)
			m.clock.Advance(time.Minute)
			m.expect(m.say(tgClara, c, `{"body":"still want it"}`), 201)
		}, "120", nil, false},
		{"the seller confirms at once", func(*market, int64, int64) {}, "120", func(m *market, d int64) {
			m.expect(m.do("POST", fmt.Sprintf("/deals/%d/confirm", d), m.tok[tgBoris], nil), 200)
		}, true},
		{"the buyer has confirmed", func(*market, int64, int64) {}, "120", func(m *market, d int64) {
			m.expect(m.do("POST", fmt.Sprintf("/deals/%d/confirm", d), m.tok[tgClara], nil), 200)
		}, false},
		{"three days later", func(*market, int64, int64) {}, "120", func(m *market, _ int64) { m.clock.Advance(3 * day) }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newMarket(t)
			l := m.create(tgBoris, map[string]any{"title": "Lamp"})
			conv := m.start(tgClara, l.ID, map[string]any{"body": "hello"})
			tc.talk(m, l.ID, conv)
			var d deal
			m.expect(m.reserve(tgBoris, l.ID, tgClara, map[string]any{"agreed_price": tc.at}), 201).decode(t, &d)
			if tc.then != nil {
				tc.then(m, d.ID)
			}
			var out struct {
				Until *time.Time `json:"free_cancel_until"`
			}
			m.expect(m.do("GET", fmt.Sprintf("/deals/%d", d.ID), m.tok[tgClara], nil), 200).decode(t, &out)
			if (out.Until != nil) != tc.free {
				t.Errorf("free until %v", out.Until)
			}
			m.expect(m.do("POST", fmt.Sprintf("/deals/%d/cancel", d.ID), m.tok[tgClara], nil), 200)
			buyer, seller := m.trust(tgAnna, tgClara).Cancelled, m.trust(tgAnna, tgBoris).Cancelled
			if want := map[bool][2]int64{true: {0, 1}, false: {1, 0}}[tc.free]; [2]int64{buyer, seller} != want {
				t.Errorf("cancellations of the buyer and the seller: %d, %d; want %v", buyer, seller, want)
			}
		})
	}
	t.Run("the seller cancels", func(t *testing.T) {
		m := newMarket(t)
		l := m.create(tgBoris, map[string]any{"title": "Lamp"})
		m.start(tgClara, l.ID, map[string]any{"body": "hello"})
		var d deal
		m.expect(m.reserve(tgBoris, l.ID, tgClara, map[string]any{"agreed_price": "120"}), 201).decode(t, &d)
		m.expect(m.do("POST", fmt.Sprintf("/deals/%d/cancel", d.ID), m.tok[tgBoris], nil), 200)
		if b, s := m.trust(tgAnna, tgClara).Cancelled, m.trust(tgAnna, tgBoris).Cancelled; b != 0 || s != 1 {
			t.Errorf("cancellations %d, %d", b, s)
		}
	})
}

func TestReportsHoldAnErasure(t *testing.T) {
	m := newMarket(t)
	left := func() bool { t.Helper(); return m.count("users WHERE tg_id = $1", tgBoris) == 1 }
	me := func() (out struct {
		Latest *time.Time `json:"delete_latest_at"`
		Held   *time.Time `json:"delete_held_until"`
	}) {
		t.Helper()
		m.tok[tgBoris] = m.devSignIn(tgBoris).Token
		m.expect(m.do("GET", "/me", m.tok[tgBoris], nil), 200).decode(t, &out)
		return out
	}
	told := func(tg int64, template string) int {
		t.Helper()
		return m.count("outbox WHERE payload->>'user_id' = $1 AND payload->>'template' = $2", fmt.Sprint(m.uid[tg]), template)
	}
	l := m.create(tgBoris, map[string]any{"title": "Lamp"})
	m.expect(m.report(tgClara, map[string]any{"target_type": "listing", "target_id": l.ID, "reason": "a scam"}), 201)

	m.expect(m.deletion(tgBoris, 7), 200)
	due := m.clock.Now().Add(7 * day)
	if got := me(); got.Latest == nil || !got.Latest.Equal(due.Add(30*day)) || got.Held != nil {
		t.Errorf("not warned at once: %+v", got)
	}
	if text := m.lastFor(tgBoris, "account_closing"); !strings.Contains(text, "unresolved reports") {
		t.Errorf("notification %q", text)
	}
	// Anna moderates Maple House and is an admin: told once. Fyodor is an admin only.
	if a, f, c := told(tgAnna, "reported_leaves"), told(tgFyodor, "reported_leaves"), told(tgClara, "reported_leaves"); a != 1 || f != 1 || c != 0 {
		t.Errorf("told: Anna %d, Fyodor %d, Clara %d", a, f, c)
	}
	m.expect(m.report(tgClara, map[string]any{"target_type": "user", "target_id": m.uid[tgBoris], "reason": "and he leaves"}), 201)
	if n := told(tgAnna, "reported_leaves"); n != 2 {
		t.Errorf("a report about somebody who is leaving: %d", n)
	}

	m.clock.Advance(7 * day)
	m.erase()
	m.erase() // hourly: nobody is told again
	if !left() || me().Held == nil {
		t.Fatal("erased despite unresolved reports")
	}
	if h, n := told(tgBoris, "account_held"), told(tgAnna, "reported_leaves"); h != 1 || n != 3 {
		t.Errorf("told of the hold: Boris %d, Anna %d", h, n)
	}

	t.Run("resolved", func(t *testing.T) {
		m.sql(`UPDATE reports SET status = 'dismissed'`)
		defer m.sql(`UPDATE reports SET status = 'open'`)
		if got := me(); got.Latest != nil {
			t.Errorf("latest %v", got.Latest)
		}
	})
	m.clock.Advance(29 * day)
	m.erase()
	if !left() {
		t.Error("erased a day too early")
	}
	m.clock.Advance(day)
	m.erase()
	if left() {
		t.Error("held for more than 30 days")
	}
}

func TestResolvedReportsReleaseAnErasure(t *testing.T) {
	m := newMarket(t)
	m.expect(m.report(tgClara, map[string]any{"target_type": "user", "target_id": m.uid[tgBoris], "reason": "rude"}), 201)
	m.expect(m.deletion(tgBoris, 7), 200)
	m.clock.Advance(7 * day)
	m.erase()
	m.sql(`UPDATE reports SET status = 'dismissed'`)
	m.erase()
	if n := m.count("users WHERE tg_id = $1", tgBoris); n != 0 {
		t.Error("still there after the reports were resolved")
	}
}
