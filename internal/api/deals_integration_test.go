//go:build integration

package api

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

type deal struct {
	ID          int64   `json:"id"`
	Status      string  `json:"status"`
	Role        string  `json:"role"`
	AgreedPrice *string `json:"agreed_price"`
	Currency    *string `json:"currency"`
	Contact     *struct {
		Name     string  `json:"name"`
		Username *string `json:"username"`
		Link     string  `json:"link"`
	} `json:"contact"`
	Counterpart struct {
		DisplayName string `json:"display_name"` // "" when hidden (null)
	} `json:"counterpart"`
	ConversationID    *int64     `json:"conversation_id"`
	SellerConfirmedAt *time.Time `json:"seller_confirmed_at"`
	BuyerConfirmedAt  *time.Time `json:"buyer_confirmed_at"`
	AutoCompleted     bool       `json:"auto_completed"`
	AutoConfirmAt     *time.Time `json:"autoconfirm_at"`
	CancelledByMe     bool       `json:"cancelled_by_me"`
	Reviews           []struct {
		Positive bool
		Text     string
	}
}

func (m *market) reserve(seller, listingID, buyer int64, body map[string]any) response {
	m.t.Helper()
	if body == nil {
		body = map[string]any{}
	}
	body["buyer_id"] = m.uid[buyer]
	return m.do("POST", fmt.Sprintf("/listings/%d/deals", listingID), m.tok[seller], body)
}

func (m *market) deal(tg, id int64) deal {
	m.t.Helper()
	var d deal
	m.expect(m.do("GET", fmt.Sprintf("/deals/%d", id), m.tok[tg], nil), 200).decode(m.t, &d)
	return d
}

// complete confirms the hand-over from both sides, seller first.
func (m *market) complete(id, seller, buyer int64) {
	m.t.Helper()
	m.expect(m.do("POST", fmt.Sprintf("/deals/%d/confirm", id), m.tok[seller], nil), 200)
	m.expect(m.do("POST", fmt.Sprintf("/deals/%d/confirm", id), m.tok[buyer], nil), 200)
}

func (m *market) listingStatus(id int64) string {
	m.t.Helper()
	var s string
	if err := m.db.Gorm.Raw(`SELECT status FROM listings WHERE id = ?`, id).Scan(&s).Error; err != nil {
		m.t.Fatal(err)
	}
	return s
}

// lastFor returns the newest dev notification of a template for tg.
func (m *market) lastFor(tg int64, template string) string {
	m.t.Helper()
	m.drain()
	for _, n := range m.sink.List() {
		if n.UserID == m.uid[tg] && n.Template == template {
			return n.Text
		}
	}
	return ""
}

func TestReserveAndContactExchange(t *testing.T) {
	m := newMarket(t)
	l := m.create(tgBoris, map[string]any{"title": "Chairs", "price_amount": "4000", "currency": "RUB"})
	m.start(tgClara, l.ID, map[string]any{"body": "mine?"})

	m.expect(m.reserve(tgClara, l.ID, tgClara, nil), 403) // only the seller reserves
	m.expect(m.reserve(tgEmma, l.ID, tgClara, nil), 404)  // and others cannot see it
	m.expect(m.reserve(tgBoris, l.ID, tgAnna, nil), 422)  // Anna never wrote
	m.expect(m.reserve(tgBoris, l.ID, tgClara, map[string]any{"agreed_price": "10.555"}), 422)

	var d deal
	m.expect(m.reserve(tgBoris, l.ID, tgClara, map[string]any{"agreed_price": "3800"}), 201).decode(t, &d)
	if d.Status != "reserved" || d.Role != "seller" || *d.AgreedPrice != "3800.00" || *d.Currency != "RUB" {
		t.Fatalf("deal %+v", d)
	}
	if m.listingStatus(l.ID) != "reserved" {
		t.Error("listing not reserved")
	}
	m.expect(m.reserve(tgBoris, l.ID, tgClara, nil), 409) // already reserved

	// Contacts: Clara has a username, Boris (in this fixture) does not.
	if d.Contact == nil || d.Contact.Link != "https://t.me/clara" || d.Contact.Name != "@clara" {
		t.Errorf("seller sees contact %+v", d.Contact)
	}
	buyerView := m.deal(tgClara, d.ID)
	if buyerView.Contact == nil || buyerView.Contact.Link != "tg://user?id=100002" || buyerView.Role != "buyer" || buyerView.ConversationID == nil {
		t.Errorf("buyer sees %+v", buyerView)
	}
	if txt := m.lastFor(tgClara, "deal_reserved_buyer"); !strings.Contains(txt, `href="tg://user?id=100002"`) || !strings.Contains(txt, "Boris") {
		t.Errorf("buyer notification %q", txt)
	}
	if txt := m.lastFor(tgBoris, "deal_reserved_seller"); !strings.Contains(txt, `href="https://t.me/clara"`) {
		t.Errorf("seller notification %q", txt)
	}
	m.expect(m.do("GET", fmt.Sprintf("/deals/%d", d.ID), m.tok[tgAnna], nil), 404) // not a party

	var detail struct {
		DealID *int64 `json:"deal_id"`
	}
	m.expect(m.do("GET", fmt.Sprintf("/listings/%d", l.ID), m.tok[tgClara], nil), 200).decode(t, &detail)
	if detail.DealID == nil || *detail.DealID != d.ID {
		t.Errorf("listing deal_id for the buyer: %v", detail.DealID)
	}

	// Cancel: contacts are hidden again, the listing is back.
	m.expect(m.do("POST", fmt.Sprintf("/deals/%d/cancel", d.ID), m.tok[tgClara], nil), 200)
	if after := m.deal(tgBoris, d.ID); after.Status != "cancelled" || after.Contact != nil {
		t.Errorf("after cancel %+v", after)
	}
	if m.listingStatus(l.ID) != "active" {
		t.Error("listing not active after cancel")
	}
	if txt := m.lastFor(tgBoris, "deal_cancelled"); !strings.Contains(txt, "Clara") {
		t.Errorf("cancel notice %q", txt)
	}
	m.expect(m.do("POST", fmt.Sprintf("/deals/%d/cancel", d.ID), m.tok[tgBoris], nil), 409)
}

func TestConcurrentReservations(t *testing.T) {
	for range 5 {
		m := newMarket(t)
		l := m.create(tgBoris, map[string]any{"title": "Lamp"})
		m.start(tgClara, l.ID, map[string]any{"body": "me"})
		m.start(tgAnna, l.ID, map[string]any{"body": "me too"})
		statuses := make([]int, 2)
		var wg sync.WaitGroup
		for i, buyer := range []int64{tgClara, tgAnna} {
			wg.Go(func() { statuses[i] = m.reserve(tgBoris, l.ID, buyer, nil).status })
		}
		wg.Wait()
		ok := 0
		for _, s := range statuses {
			if s == 201 {
				ok++
			} else if s != 409 {
				t.Fatalf("unexpected status %d", s)
			}
		}
		if ok != 1 {
			t.Fatalf("statuses %v: want exactly one reservation", statuses)
		}
		var n int64
		if err := m.db.Gorm.Raw(`SELECT count(*) FROM deals WHERE listing_id = ? AND status = 'reserved'`, l.ID).Scan(&n).Error; err != nil || n != 1 {
			t.Fatalf("reserved deals %d (%v)", n, err)
		}
	}
}

func TestWaitlist(t *testing.T) {
	m := newMarket(t)
	l := m.create(tgBoris, map[string]any{"title": "Bike"})
	wait := fmt.Sprintf("/listings/%d/waitlist", l.ID)
	m.expect(m.do("PUT", wait, m.tok[tgAnna], nil), 409) // not reserved yet
	m.start(tgClara, l.ID, map[string]any{"body": "me"})
	var d deal
	m.expect(m.reserve(tgBoris, l.ID, tgClara, nil), 201).decode(t, &d)

	m.expect(m.do("PUT", wait, m.tok[tgAnna], nil), 204)
	m.expect(m.do("PUT", wait, m.tok[tgAnna], nil), 204)  // idempotent
	m.expect(m.do("PUT", wait, m.tok[tgBoris], nil), 403) // the seller
	m.expect(m.do("PUT", wait, m.tok[tgClara], nil), 409) // reserved for her already
	m.expect(m.do("PUT", wait, m.tok[tgEmma], nil), 404)  // cannot see it
	var detail struct {
		Waitlisted bool `json:"waitlisted"`
	}
	m.expect(m.do("GET", fmt.Sprintf("/listings/%d", l.ID), m.tok[tgAnna], nil), 200).decode(t, &detail)
	if !detail.Waitlisted {
		t.Error("waitlisted flag")
	}

	m.expect(m.do("POST", fmt.Sprintf("/deals/%d/cancel", d.ID), m.tok[tgBoris], nil), 200)
	if txt := m.lastFor(tgAnna, "listing_available"); !strings.Contains(txt, "Bike") {
		t.Errorf("waitlist notice %q", txt)
	}
	detail.Waitlisted = false // omitted from JSON when false
	m.expect(m.do("GET", fmt.Sprintf("/listings/%d", l.ID), m.tok[tgAnna], nil), 200).decode(t, &detail)
	if detail.Waitlisted {
		t.Error("the waitlist is cleared once notified")
	}
}

func TestCompleteReviewsAndProfile(t *testing.T) {
	m := newMarket(t)
	l := m.create(tgBoris, map[string]any{"title": "Desk"})
	m.start(tgClara, l.ID, map[string]any{"body": "me"})
	var d deal
	m.expect(m.reserve(tgBoris, l.ID, tgClara, nil), 201).decode(t, &d)
	path := fmt.Sprintf("/deals/%d", d.ID)

	m.expect(m.do("POST", path+"/review", m.tok[tgClara], `{"positive":true}`), 409) // not completed yet
	m.expect(m.do("POST", path+"/confirm", m.tok[tgAnna], nil), 404)                 // not a party
	m.complete(d.ID, tgBoris, tgClara)
	if m.listingStatus(l.ID) != "sold" {
		t.Error("listing not sold")
	}
	m.expect(m.do("POST", path+"/confirm", m.tok[tgBoris], nil), 409)
	m.expect(m.do("POST", path+"/cancel", m.tok[tgBoris], nil), 409)
	if after := m.deal(tgClara, d.ID); after.Status != "completed" || after.Contact == nil {
		t.Errorf("completed deal keeps the contact: %+v", after)
	}
	for _, tg := range []int64{tgBoris, tgClara} {
		if m.lastFor(tg, "review_request") == "" {
			t.Errorf("%d was not asked for a review", tg)
		}
	}

	m.expect(m.do("POST", path+"/review", m.tok[tgClara], `{"text":"no verdict"}`), 422)
	m.expect(m.do("POST", path+"/review", m.tok[tgClara], `{"positive":true,"text":"Great seller, quick pickup"}`), 201)
	m.expect(m.do("POST", path+"/review", m.tok[tgClara], `{"positive":false}`), 409) // one per side
	m.expect(m.do("POST", path+"/review", m.tok[tgAnna], `{"positive":false}`), 404)  // not a party
	m.expect(m.do("POST", path+"/review", m.tok[tgBoris], `{"positive":false,"text":"Late"}`), 201)

	var p struct {
		DisplayName   string `json:"display_name"`
		DealsAsSeller int64  `json:"deals_as_seller"`
		DealsAsBuyer  int64  `json:"deals_as_buyer"`
		Positive      int64
		Negative      int64
		Reviews       []struct {
			Author struct {
				DisplayName string `json:"display_name"`
			}
			AuthorWas string `json:"author_was"`
			Text      string
		}
	}
	m.expect(m.do("GET", fmt.Sprintf("/users/%d", m.uid[tgBoris]), m.tok[tgAnna], nil), 200).decode(t, &p)
	if p.DealsAsSeller != 1 || p.Positive != 1 || len(p.Reviews) != 1 || p.Reviews[0].Author.DisplayName != "Clara" || p.Reviews[0].AuthorWas != "buyer" {
		t.Errorf("Boris's profile %+v", p)
	}
	m.expect(m.do("GET", fmt.Sprintf("/users/%d", m.uid[tgClara]), m.tok[tgBoris], nil), 200).decode(t, &p)
	if p.DealsAsBuyer != 1 || p.Negative != 1 {
		t.Errorf("Clara's profile %+v", p)
	}
	raw := m.do("GET", fmt.Sprintf("/users/%d", m.uid[tgClara]), m.tok[tgBoris], nil)
	if strings.Contains(string(raw.body), "tg_id") || strings.Contains(string(raw.body), "clara\"") {
		t.Errorf("profile leaks contacts: %s", raw.body)
	}
	m.expect(m.do("GET", fmt.Sprintf("/users/%d", m.uid[tgBoris]), m.tok[tgEmma], nil), 404) // no shared community
	m.expect(m.do("GET", fmt.Sprintf("/users/%d", m.uid[tgGleb]), m.tok[tgGleb], nil), 200)  // oneself
	m.expect(m.do("GET", "/users/999999", m.tok[tgBoris], nil), 404)
}
