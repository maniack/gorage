//go:build integration

package api

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

type queuedReport struct {
	ID           int64   `json:"id"`
	TargetType   string  `json:"target_type"`
	Status       string  `json:"status"`
	Reason       string  `json:"reason"`
	MemberStatus *string `json:"member_status"`
	PhotoMatches []struct {
		ListingID  int64  `json:"listing_id"`
		SellerName string `json:"seller_name"`
		Distance   int    `json:"distance"`
	} `json:"photo_matches"`
}

func (m *market) report(tg int64, body map[string]any) response {
	m.t.Helper()
	return m.do("POST", "/reports", m.tok[tg], body)
}

func (m *market) queue(tg, community int64, status string) []queuedReport {
	m.t.Helper()
	var out struct{ Reports []queuedReport }
	m.expect(m.do("GET", fmt.Sprintf("/communities/%d/reports?status=%s", community, status), m.tok[tg], nil), 200).decode(m.t, &out)
	return out.Reports
}

func (m *market) resolve(tg, reportID int64, body string) response {
	m.t.Helper()
	return m.do("PATCH", fmt.Sprintf("/reports/%d", reportID), m.tok[tg], body)
}

func TestReporting(t *testing.T) {
	m := newMarket(t)
	l := m.create(tgBoris, map[string]any{"title": "Suspicious iPhone", "visibility": "communities"})

	var rep struct {
		ID          int64 `json:"id"`
		CommunityID int64 `json:"community_id"`
	}
	m.expect(m.report(tgClara, map[string]any{"target_type": "listing", "target_id": l.ID, "reason": "Photos are from a shop website"}), 201).decode(t, &rep)
	if rep.CommunityID != m.maple {
		t.Errorf("report went to community %d, want Maple %d", rep.CommunityID, m.maple)
	}
	for _, tc := range []struct {
		name   string
		tg     int64
		body   map[string]any
		status int
	}{
		{"again while open", tgClara, map[string]any{"target_type": "listing", "target_id": l.ID, "reason": "again"}, 409},
		{"own listing", tgBoris, map[string]any{"target_type": "listing", "target_id": l.ID, "reason": "x"}, 422},
		{"cannot see it", tgEmma, map[string]any{"target_type": "listing", "target_id": l.ID, "reason": "x"}, 404},
		{"empty reason", tgAnna, map[string]any{"target_type": "listing", "target_id": l.ID, "reason": "  "}, 422},
		{"bad type", tgAnna, map[string]any{"target_type": "community", "target_id": 1, "reason": "x"}, 422},
		{"foreign community", tgAnna, map[string]any{"target_type": "listing", "target_id": l.ID, "community_id": m.friends, "reason": "x"}, 422},
		{"oneself", tgClara, map[string]any{"target_type": "user", "target_id": m.uid[tgClara], "reason": "x"}, 422},
		{"no shared community", tgEmma, map[string]any{"target_type": "user", "target_id": m.uid[tgBoris], "reason": "x"}, 404},
		{"user in a shared community", tgClara, map[string]any{"target_type": "user", "target_id": m.uid[tgBoris], "reason": "Rude in chat"}, 201},
	} {
		t.Run(tc.name, func(t *testing.T) { m.expect(m.report(tc.tg, tc.body), tc.status) })
	}
	m.expect(m.report(0, map[string]any{"target_type": "user", "target_id": 1, "reason": "x"}), 401)

	// Moderators are told; the reporter is not.
	if txt := m.lastFor(tgAnna, "report_new"); !strings.Contains(txt, "Maple House") {
		t.Errorf("owner notification %q", txt)
	}

	// The queue belongs to the community's moderators.
	if q := m.queue(tgAnna, m.maple, "open"); len(q) != 2 {
		t.Fatalf("queue %+v", q)
	}
	m.expect(m.do("GET", fmt.Sprintf("/communities/%d/reports", m.maple), m.tok[tgClara], nil), 403)
	m.expect(m.do("GET", fmt.Sprintf("/communities/%d/reports", m.maple), m.tok[tgEmma], nil), 404)
	m.expect(m.do("GET", fmt.Sprintf("/communities/%d/reports?status=all", m.maple), m.tok[tgAnna], nil), 400)
}

func TestHidingAListing(t *testing.T) {
	m := newMarket(t)
	l := m.create(tgBoris, map[string]any{"title": "Fake bike"})
	m.expect(m.report(tgClara, map[string]any{"target_type": "listing", "target_id": l.ID, "reason": "fake"}), 201)
	id := m.queue(tgAnna, m.maple, "open")[0].ID

	m.expect(m.resolve(tgClara, id, `{"action":"hide_listing"}`), 404) // not a moderator
	m.expect(m.resolve(tgAnna, id, `{"action":"ban"}`), 422)
	m.expect(m.resolve(tgAnna, id, `{"action":"hide_listing"}`), 204)
	m.expect(m.resolve(tgAnna, id, `{"action":"dismiss"}`), 409) // already resolved

	if slices.Contains(titles(m.feed(tgClara, "")), "Fake bike") {
		t.Error("a hidden listing stays in other members' feeds")
	}
	m.expect(m.do("GET", fmt.Sprintf("/listings/%d", l.ID), m.tok[tgClara], nil), 404)
	var own listing
	m.expect(m.do("GET", fmt.Sprintf("/listings/%d", l.ID), m.tok[tgBoris], nil), 200).decode(t, &own)
	if own.Status != "hidden" {
		t.Errorf("the seller sees status %q", own.Status)
	}
	m.expect(m.do("GET", fmt.Sprintf("/listings/%d", l.ID), m.tok[tgAnna], nil), 200) // the moderator still sees it
	if txt := m.lastFor(tgBoris, "listing_hidden"); !strings.Contains(txt, "Fake bike") {
		t.Errorf("seller notification %q", txt)
	}
	if closed := m.queue(tgAnna, m.maple, "closed"); len(closed) != 1 || closed[0].Status != "actioned" {
		t.Errorf("closed queue %+v", closed)
	}
}

func TestHiddenReservedListingStaysHidden(t *testing.T) {
	m := newMarket(t)
	l := m.create(tgBoris, map[string]any{"title": "Lamp"})
	m.start(tgClara, l.ID, map[string]any{"body": "me"})
	var d deal
	m.expect(m.reserve(tgBoris, l.ID, tgClara, nil), 201).decode(t, &d)
	m.expect(m.report(tgAnna, map[string]any{"target_type": "listing", "target_id": l.ID, "reason": "stolen goods"}), 201)
	m.expect(m.resolve(tgAnna, m.queue(tgAnna, m.maple, "open")[0].ID, `{"action":"hide_listing"}`), 204)
	m.expect(m.do("POST", fmt.Sprintf("/deals/%d/cancel", d.ID), m.tok[tgBoris], nil), 200)
	if s := m.listingStatus(l.ID); s != "hidden" {
		t.Fatalf("cancelling the reservation un-hid the listing: %q", s)
	}
}

func TestSuspendingThroughAReport(t *testing.T) {
	m := newMarket(t)
	m.invitedBy(tgBoris, tgDmitry) // Dmitry joined Maple through Boris
	m.expect(m.report(tgClara, map[string]any{"target_type": "user", "target_id": m.uid[tgBoris], "reason": "scammer"}), 201)
	q := m.queue(tgAnna, m.maple, "open")
	if q[0].MemberStatus == nil || *q[0].MemberStatus != "active" {
		t.Errorf("queue shows member status %v", q[0].MemberStatus)
	}
	m.expect(m.resolve(tgAnna, q[0].ID, `{"action":"hide_listing"}`), 422) // a user report
	m.expect(m.resolve(tgAnna, q[0].ID, `{"action":"suspend_user","cascade":true}`), 204)
	ms := m.members(tgAnna)
	if ms[m.uid[tgBoris]].Status != "suspended" || ms[m.uid[tgDmitry]].Status != "suspended" {
		t.Errorf("after cascade: Boris %s, Dmitry %s", ms[m.uid[tgBoris]].Status, ms[m.uid[tgDmitry]].Status)
	}

	m.expect(m.report(tgAnna, map[string]any{"target_type": "user", "target_id": m.uid[tgClara], "reason": "meh"}), 201)
	m.expect(m.resolve(tgAnna, m.queue(tgAnna, m.maple, "open")[0].ID, `{"action":"dismiss"}`), 204)
	if m.members(tgAnna)[m.uid[tgClara]].Status != "active" {
		t.Error("dismissing suspended someone")
	}
}

func TestPhotoMatchesInTheQueue(t *testing.T) {
	m := newMarket(t)
	stolen := testJPEG(t, 320, 240, nil)
	other := testJPEG(t, 240, 320, nil)
	original := m.create(tgClara, map[string]any{"title": "Original bike"})
	copyL := m.create(tgBoris, map[string]any{"title": "Copied bike"})
	unrelated := m.create(tgAnna, map[string]any{"title": "Unrelated"})
	hiddenFromAnna := m.create(tgEmma, map[string]any{"title": "Emma's copy", "visibility": "communities"}) // Old Friends only
	for _, x := range []struct {
		tg, id int64
		img    []byte
	}{{tgClara, original.ID, stolen}, {tgBoris, copyL.ID, stolen}, {tgAnna, unrelated.ID, other}, {tgEmma, hiddenFromAnna.ID, stolen}} {
		m.expect(m.upload(x.tg, x.id, "photo", x.img), 201)
	}
	m.expect(m.report(tgClara, map[string]any{"target_type": "listing", "target_id": copyL.ID, "reason": "these are my photos"}), 201)
	got := m.queue(tgAnna, m.maple, "open")[0].PhotoMatches
	if len(got) != 1 || got[0].ListingID != original.ID || got[0].SellerName != "Clara" || got[0].Distance > 2 {
		t.Errorf("photo matches %+v (want only Clara's original; Emma's listing is invisible to Anna)", got)
	}
}

func TestGlobalBan(t *testing.T) {
	m := newMarket(t)
	l := m.create(tgBoris, map[string]any{"title": "Bike"})
	ban := fmt.Sprintf("/users/%d/ban", m.uid[tgBoris])
	m.expect(m.do("PUT", ban, m.tok[tgClara], `{"reason":"x"}`), 403)
	m.expect(m.do("PUT", fmt.Sprintf("/users/%d/ban", m.uid[tgAnna]), m.tok[tgAnna], `{"reason":"x"}`), 422)   // oneself
	m.expect(m.do("PUT", fmt.Sprintf("/users/%d/ban", m.uid[tgFyodor]), m.tok[tgAnna], `{"reason":"x"}`), 422) // another admin
	m.expect(m.do("PUT", "/users/999999/ban", m.tok[tgAnna], `{"reason":"x"}`), 404)

	m.expect(m.do("PUT", ban, m.tok[tgAnna], `{"reason":"  "}`), 422) // a ban must be explained

	m.expect(m.do("PUT", ban, m.tok[tgAnna], `{"reason":"asked for prepayment"}`), 204)
	m.expect(m.do("PUT", ban, m.tok[tgAnna], `{"reason":"twice"}`), 204) // changes nothing
	if text := m.lastFor(tgBoris, "account_banned"); !strings.Contains(text, "asked for prepayment") {
		t.Errorf("last notification %q", text)
	}
	if code := m.expect(m.do("GET", "/me", m.tok[tgBoris], nil), 401).errorCode(t); code != CodeUnauthorized {
		t.Errorf("a banned user's sessions must be revoked: %q", code)
	}
	// They can sign in, but only to their account.
	m.tok[tgBoris] = m.devSignIn(tgBoris).Token
	var me struct{ Banned *struct{ Reason string } }
	m.expect(m.do("GET", "/me", m.tok[tgBoris], nil), 200).decode(t, &me)
	if me.Banned == nil || me.Banned.Reason != "asked for prepayment" {
		t.Errorf("banned: %+v", me.Banned)
	}
	m.expect(m.do("GET", "/me/export", m.tok[tgBoris], nil), 200)
	for _, call := range [][2]string{{"GET", "/listings"}, {"GET", "/conversations"}, {"GET", "/communities"}, {"PATCH", "/me"}, {"POST", "/listings"}, {"POST", "/reports"}, {"GET", "/events"}, {"PUT", "/me/deletion"}, {"DELETE", "/me/deletion"}} {
		if code := m.expect(m.do(call[0], call[1], m.tok[tgBoris], `{"days":7}`), 403).errorCode(t); code != CodeBanned {
			t.Errorf("%v: %q", call, code)
		}
	}
	m.expect(m.do("GET", fmt.Sprintf("/listings/%d", l.ID), m.tok[tgClara], nil), 404)
	var p struct{ Banned bool }
	m.expect(m.do("GET", fmt.Sprintf("/users/%d", m.uid[tgBoris]), m.tok[tgAnna], nil), 200).decode(t, &p)
	if !p.Banned {
		t.Error("profile does not show the ban")
	}
	// Admins can look up anyone, even without a shared community.
	m.expect(m.do("GET", fmt.Sprintf("/users/%d", m.uid[tgGleb]), m.tok[tgAnna], nil), 200)

	m.expect(m.do("DELETE", ban, m.tok[tgAnna], nil), 204)
	m.lastFor(tgBoris, "account_unbanned")
	var j struct {
		Verified bool
		Entries  []struct{ Action, Reason string }
	}
	m.expect(m.do("GET", fmt.Sprintf("/communities/%d/journal", m.maple), m.tok[tgClara], nil), 200).decode(t, &j)
	if !j.Verified || len(j.Entries) != 2 || j.Entries[0].Action != "member_unbanned" || j.Entries[1].Action != "member_banned" || j.Entries[1].Reason != "asked for prepayment" {
		t.Errorf("journal %+v", j)
	}
	if n := m.count("mod_journal WHERE community_id = $1", m.friends); n != 0 {
		t.Error("a community Boris is not in tells of his ban")
	}
	m.expect(m.do("POST", "/auth/dev", "", map[string]int64{"tg_id": tgBoris}), 200)
	m.expect(m.do("GET", fmt.Sprintf("/listings/%d", l.ID), m.tok[tgClara], nil), 200)
}
