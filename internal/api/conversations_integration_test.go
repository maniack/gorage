//go:build integration

package api

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

type convMessage struct {
	ID          int64   `json:"id"`
	Mine        bool    `json:"mine"`
	Body        string  `json:"body"`
	OfferAmount *string `json:"offer_amount"`
	ReadAt      *string `json:"read_at"`
	AcceptedAt  *string `json:"accepted_at"`
}

type inboxItem struct {
	ID      int64 `json:"id"`
	Role    string
	Unread  int64
	Listing struct {
		Title string
	}
	Counterpart struct {
		DisplayName *string `json:"display_name"`
		Trust       *struct {
			Deals int64 `json:"deals"`
		} `json:"trust"`
	}
	LastMessage struct {
		Body string
		Mine bool
	} `json:"last_message"`
}

func (m *market) start(tg, listingID int64, body any) int64 {
	m.t.Helper()
	var out struct {
		ConversationID int64 `json:"conversation_id"`
	}
	m.expect(m.do("POST", fmt.Sprintf("/listings/%d/conversations", listingID), m.tok[tg], body), 201).decode(m.t, &out)
	return out.ConversationID
}

func (m *market) say(tg, conv int64, body any) response {
	m.t.Helper()
	return m.do("POST", fmt.Sprintf("/conversations/%d/messages", conv), m.tok[tg], body)
}

func (m *market) read(tg, conv int64, query string) []convMessage {
	m.t.Helper()
	var out struct{ Messages []convMessage }
	m.expect(m.do("GET", fmt.Sprintf("/conversations/%d/messages%s", conv, query), m.tok[tg], nil), 200).decode(m.t, &out)
	return out.Messages
}

func (m *market) inbox(tg int64) []inboxItem {
	m.t.Helper()
	var out struct{ Conversations []inboxItem }
	m.expect(m.do("GET", "/conversations", m.tok[tg], nil), 200).decode(m.t, &out)
	return out.Conversations
}

// templates lists tg's message notifications, newest first.
func (m *market) templates(tg int64) []string {
	m.t.Helper()
	m.drain()
	var out []string
	for _, n := range m.sink.List() {
		if n.UserID == m.uid[tg] && strings.HasPrefix(n.Template, "new_") { // skip the fixture's membership notices
			out = append(out, n.Template)
		}
	}
	return out
}

func TestConversationAccess(t *testing.T) {
	m := newMarket(t)
	chair := m.create(tgBoris, map[string]any{"title": "Chair", "visibility": "communities"})

	conv := m.start(tgClara, chair.ID, map[string]any{"body": "I want it!"})
	if again := m.start(tgClara, chair.ID, map[string]any{"body": "Still want it"}); again != conv {
		t.Fatalf("a second 'I want it' opened another conversation: %d vs %d", again, conv)
	}
	var l struct {
		ConversationID *int64 `json:"conversation_id"`
	}
	m.expect(m.do("GET", fmt.Sprintf("/listings/%d", chair.ID), m.tok[tgClara], nil), 200).decode(t, &l)
	if l.ConversationID == nil || *l.ConversationID != conv {
		t.Errorf("listing conversation_id %v", l.ConversationID)
	}

	for name, tc := range map[string]struct {
		tg     int64
		status int
	}{
		"seller on own listing":  {tgBoris, 403},
		"cannot see the listing": {tgEmma, 404},
		"member nowhere":         {tgGleb, 404},
	} {
		t.Run(name, func(t *testing.T) {
			m.expect(m.do("POST", fmt.Sprintf("/listings/%d/conversations", chair.ID), m.tok[tc.tg], `{"body":"hi"}`), tc.status)
		})
	}
	draft := m.create(tgBoris, map[string]any{"title": "Draft", "status": "draft"})
	m.expect(m.do("POST", fmt.Sprintf("/listings/%d/conversations", draft.ID), m.tok[tgClara], `{"body":"hi"}`), 404)
	sold := m.create(tgBoris, map[string]any{"title": "Sold"})
	m.setStatus(sold.ID, "sold")
	m.expect(m.do("POST", fmt.Sprintf("/listings/%d/conversations", sold.ID), m.tok[tgClara], `{"body":"hi"}`), 409)

	// Anna can see the listing but not someone else's conversation.
	m.expect(m.do("GET", fmt.Sprintf("/conversations/%d/messages", conv), m.tok[tgAnna], nil), 404)
	m.expect(m.do("GET", fmt.Sprintf("/conversations/%d", conv), m.tok[tgAnna], nil), 404)
	m.expect(m.say(tgAnna, conv, `{"body":"me too"}`), 404)
	if got := m.inbox(tgAnna); len(got) != 0 {
		t.Errorf("Anna's inbox %+v", got)
	}
	m.expect(m.do("GET", "/conversations/999999/messages", m.tok[tgClara], nil), 404)
	m.expect(m.do("GET", "/conversations", "", nil), 401)

	// Both sides see it, each from their side — without each other's names
	// before a deal (DESIGN §2), but with the trust card.
	if in := m.inbox(tgBoris); len(in) != 1 || in[0].Role != "seller" || in[0].Counterpart.DisplayName != nil || in[0].Counterpart.Trust == nil || in[0].Unread != 2 {
		t.Errorf("seller inbox %+v", in)
	}
	if in := m.inbox(tgClara); len(in) != 1 || in[0].Role != "buyer" || in[0].Counterpart.DisplayName != nil || !in[0].LastMessage.Mine {
		t.Errorf("buyer inbox %+v", in)
	}

	t.Run("a suspended buyer loses the conversation", func(t *testing.T) {
		m.expect(m.setMember(tgAnna, tgClara, `{"status":"suspended"}`, false), 200)
		defer func() { m.expect(m.setMember(tgAnna, tgClara, `{"status":"active"}`, false), 200) }()
		m.expect(m.do("GET", fmt.Sprintf("/conversations/%d/messages", conv), m.tok[tgClara], nil), 404)
		if len(m.inbox(tgClara)) != 0 {
			t.Error("still in the inbox")
		}
	})
}

func TestMessagesOffersAndReadMarkers(t *testing.T) {
	m := newMarket(t)
	chair := m.create(tgBoris, map[string]any{"title": "Oak chairs", "price_amount": "4000", "currency": "RUB", "price_type": "negotiable"})
	free := m.create(tgBoris, map[string]any{"title": "Free pram", "price_type": "free"})

	conv := m.start(tgClara, chair.ID, map[string]any{"body": "Would you take 3500?", "offer_amount": "3500"})
	for _, tc := range []struct{ name, body string }{
		{"empty", `{"body":"   "}`},
		{"negative offer", `{"offer_amount":"-1"}`},
		{"kopecks", `{"offer_amount":"10.555"}`},
		{"not a number", `{"offer_amount":"lots"}`},
		{"too long", `{"body":"` + strings.Repeat("я", 2001) + `"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if code := m.expect(m.say(tgClara, conv, tc.body), 422).errorCode(t); code != CodeValidation {
				t.Errorf("code %q", code)
			}
		})
	}
	m.expect(m.do("POST", fmt.Sprintf("/listings/%d/conversations", free.ID), m.tok[tgClara], `{"offer_amount":"5"}`), 422)

	// The seller counter-offers and chats; the buyer is notified once per unread batch.
	m.expect(m.say(tgBoris, conv, `{"body":"3800 and it's yours","offer_amount":"3800"}`), 201)
	m.expect(m.say(tgBoris, conv, `{"body":"pick up on Saturday?"}`), 201)
	m.expect(m.say(tgBoris, conv, `{"body":"after 10"}`), 201)
	if got := m.templates(tgClara); strings.Join(got, ",") != "new_offer" {
		t.Errorf("Clara's notifications %v (offers always notify; plain messages only the first unread)", got)
	}
	if got := m.templates(tgBoris); strings.Join(got, ",") != "new_offer" {
		t.Errorf("Boris's notifications %v", got)
	}
	n := m.sink.List()[0]
	if n.UserID == m.uid[tgClara] && !strings.Contains(n.Text, "3800.00 RUB") {
		t.Errorf("offer text %q", n.Text)
	}

	if in := m.inbox(tgClara); in[0].Unread != 3 || in[0].LastMessage.Body != "after 10" {
		t.Errorf("before reading: %+v", in[0])
	}
	msgs := m.read(tgClara, conv, "")
	if len(msgs) != 4 || msgs[0].Body != "after 10" || msgs[3].Mine != true || *msgs[3].OfferAmount != "3500" {
		t.Fatalf("messages newest first: %+v", msgs)
	}
	if in := m.inbox(tgClara); in[0].Unread != 0 {
		t.Errorf("after reading: unread %d", in[0].Unread)
	}
	if seller := m.read(tgBoris, conv, ""); seller[0].ReadAt == nil || seller[3].ReadAt != nil {
		t.Errorf("read markers from the seller's side: %+v", seller)
	}

	// Once read, the next message notifies again.
	m.expect(m.say(tgBoris, conv, `{"body":"ok?"}`), 201)
	if got := m.templates(tgClara); strings.Join(got, ",") != "new_message,new_offer" {
		t.Errorf("after reading, a new message notifies again: %v", got)
	}
}

func TestMessagePagination(t *testing.T) {
	m := newMarket(t)
	l := m.create(tgBoris, map[string]any{"title": "Lamp"})
	conv := m.start(tgClara, l.ID, map[string]any{"body": "m0"})
	for i := 1; i < 60; i++ {
		m.expect(m.say(tgClara, conv, map[string]string{"body": fmt.Sprintf("m%d", i)}), 201)
	}
	var page struct {
		Messages   []convMessage
		NextCursor *string `json:"next_cursor"`
	}
	m.expect(m.do("GET", fmt.Sprintf("/conversations/%d/messages", conv), m.tok[tgBoris], nil), 200).decode(t, &page)
	if len(page.Messages) != 50 || page.Messages[0].Body != "m59" || page.NextCursor == nil {
		t.Fatalf("first page: %d, first %q", len(page.Messages), page.Messages[0].Body)
	}
	older := m.read(tgBoris, conv, "?cursor="+*page.NextCursor)
	if len(older) != 10 || older[0].Body != "m9" || older[9].Body != "m0" {
		t.Fatalf("second page: %d %+v", len(older), older)
	}
	m.expect(m.do("GET", fmt.Sprintf("/conversations/%d/messages?cursor=x", conv), m.tok[tgBoris], nil), 400)
}

func TestNewMessageIsPushedLive(t *testing.T) {
	m := newMarket(t)
	l := m.create(tgBoris, map[string]any{"title": "Bike"})
	stream, stop := m.sse(m.tok[tgBoris])
	defer stop()
	time.Sleep(300 * time.Millisecond)
	conv := m.start(tgClara, l.ID, map[string]any{"body": "hello"})
	select {
	case ev := <-stream:
		if !strings.HasPrefix(ev, "message ") || !strings.Contains(ev, fmt.Sprintf(`"conversation_id":%d`, conv)) {
			t.Errorf("event %q", ev)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the seller got no live event")
	}
}
