//go:build integration

package api

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

type trustCard struct {
	Deals        int64 `json:"deals"`
	AutoDeals    int64 `json:"auto_deals"`
	Cancelled    int64 `json:"cancelled"`
	Reservations int64 `json:"reservations"`
	Tenure       *struct {
		Community string    `json:"community"`
		Since     time.Time `json:"since"`
	} `json:"tenure"`
}

func (m *market) trust(viewer, subject int64) trustCard {
	m.t.Helper()
	var p struct {
		Trust trustCard `json:"trust"`
	}
	m.expect(m.do("GET", fmt.Sprintf("/users/%d", m.uid[subject]), m.tok[viewer], nil), 200).decode(m.t, &p)
	return p.Trust
}

// reserved: Boris's fresh Maple listing reserved for Clara.
func (m *market) reserved(title string) (listing, deal) {
	m.t.Helper()
	l := m.create(tgBoris, map[string]any{"title": title})
	m.start(tgClara, l.ID, map[string]any{"body": "mine"})
	var d deal
	m.expect(m.reserve(tgBoris, l.ID, tgClara, nil), 201).decode(m.t, &d)
	return l, d
}

func TestConfirmationInEitherOrder(t *testing.T) {
	for _, tc := range []struct {
		name          string
		first, second int64
		asked         int64 // who gets the request to confirm
		template      string
	}{
		{"seller first", tgBoris, tgClara, tgClara, "deal_confirm_seller"},
		{"buyer first", tgClara, tgBoris, tgBoris, "deal_confirm_buyer"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newMarket(t)
			l, d := m.reserved("Lamp")
			path := fmt.Sprintf("/deals/%d/confirm", d.ID)
			m.expect(m.do("POST", path, m.tok[tc.first], nil), 200)
			m.expect(m.do("POST", path, m.tok[tc.first], nil), 409) // once per side
			if got := m.deal(tc.first, d.ID); got.Status != "reserved" || m.listingStatus(l.ID) != "reserved" {
				t.Fatalf("one confirmation must not complete the deal: %+v", got)
			}
			if at := m.deal(tc.asked, d.ID).AutoConfirmAt; at == nil || at.Sub(m.clock.Now()) != 7*24*time.Hour {
				t.Errorf("autoconfirm_at %v", at)
			}
			if !strings.Contains(m.lastFor(tc.asked, tc.template), "Lamp") {
				t.Errorf("%d was not asked to confirm", tc.asked)
			}
			m.expect(m.do("POST", path, m.tok[tc.second], nil), 200)
			got := m.deal(tc.second, d.ID)
			if got.Status != "completed" || got.AutoCompleted || got.SellerConfirmedAt == nil || got.BuyerConfirmedAt == nil {
				t.Errorf("deal after both confirmations %+v", got)
			}
			if m.listingStatus(l.ID) != "sold" {
				t.Error("listing not sold")
			}
			if c := m.trust(tgAnna, tgBoris); c.Deals != 1 || c.AutoDeals != 0 {
				t.Errorf("Boris's card %+v", c)
			}
		})
	}
}

func TestAutoCompletion(t *testing.T) {
	m := newMarket(t)
	l, d := m.reserved("Kettle")
	m.expect(m.do("POST", fmt.Sprintf("/deals/%d/confirm", d.ID), m.tok[tgBoris], nil), 200)
	_, untouched := m.reserved("Toaster") // nobody confirmed: it stays reserved

	m.clock.Advance(6 * 24 * time.Hour)
	if n, err := m.dealSvc.AutoComplete(t.Context(), 7*24*time.Hour); err != nil || n != 0 {
		t.Fatalf("too early: %d, %v", n, err)
	}
	m.clock.Advance(2 * 24 * time.Hour)
	if n, err := m.dealSvc.AutoComplete(t.Context(), 7*24*time.Hour); err != nil || n != 1 {
		t.Fatalf("auto-completed %d, %v", n, err)
	}
	m.relogin(tgBoris)
	m.relogin(tgClara)
	m.relogin(tgAnna)
	got := m.deal(tgClara, d.ID)
	if got.Status != "completed" || !got.AutoCompleted || got.BuyerConfirmedAt != nil {
		t.Errorf("auto-completed deal %+v", got)
	}
	if m.listingStatus(l.ID) != "sold" {
		t.Error("listing not sold")
	}
	if m.deal(tgClara, untouched.ID).Status != "reserved" {
		t.Error("an unconfirmed deal must not complete")
	}
	if c := m.trust(tgAnna, tgBoris); c.Deals != 0 || c.AutoDeals != 1 {
		t.Errorf("an auto-completed deal counts apart: %+v", c)
	}
	if m.lastFor(tgClara, "review_request") == "" {
		t.Error("reviews are still asked for")
	}
	m.expect(m.do("POST", fmt.Sprintf("/deals/%d/confirm", d.ID), m.tok[tgClara], nil), 409) // too late
}

func TestCancelAttribution(t *testing.T) {
	m := newMarket(t)
	_, d := m.reserved("Rug")
	m.expect(m.do("POST", fmt.Sprintf("/deals/%d/cancel", d.ID), m.tok[tgClara], nil), 200)
	if !m.deal(tgClara, d.ID).CancelledByMe || m.deal(tgBoris, d.ID).CancelledByMe {
		t.Error("cancelled_by_me")
	}
	if c := m.trust(tgAnna, tgClara); c.Cancelled != 1 || c.Reservations != 1 {
		t.Errorf("Clara's card %+v", c)
	}
	if c := m.trust(tgAnna, tgBoris); c.Cancelled != 0 || c.Reservations != 1 {
		t.Errorf("Boris's card %+v", c)
	}
}

func TestEditLockWhileReserved(t *testing.T) {
	m := newMarket(t)
	l := m.create(tgBoris, map[string]any{"title": "Sofa"})
	m.expect(m.upload(tgBoris, l.ID, "photo", testJPEG(t, 64, 48, nil)), 201)
	m.start(tgClara, l.ID, map[string]any{"body": "mine"})
	var d deal
	m.expect(m.reserve(tgBoris, l.ID, tgClara, nil), 201).decode(t, &d)
	path := fmt.Sprintf("/listings/%d", l.ID)
	ps := m.photosOf(tgBoris, l.ID)

	m.expect(m.do("PATCH", path, m.tok[tgBoris], `{"price_type":"fixed","price_amount":"1","currency":"EUR"}`), 409)
	m.expect(m.do("PATCH", path, m.tok[tgBoris], `{"visibility":"instance"}`), 409)
	m.expect(m.upload(tgBoris, l.ID, "photo", testJPEG(t, 64, 48, nil)), 409)
	m.expect(m.do("DELETE", fmt.Sprintf("%s/photos/%d", path, ps[0].ID), m.tok[tgBoris], nil), 409)
	m.expect(m.do("PATCH", path+"/photos", m.tok[tgBoris], map[string]any{"photo_ids": []int64{ps[0].ID}}), 409)

	m.expect(m.do("POST", fmt.Sprintf("/deals/%d/cancel", d.ID), m.tok[tgBoris], nil), 200)
	m.expect(m.do("PATCH", path, m.tok[tgBoris], `{"title":"Sofa, cheaper"}`), 200)
	m.expect(m.upload(tgBoris, l.ID, "photo", testJPEG(t, 64, 48, nil)), 201)
}

type journalPage struct {
	Verified bool `json:"verified"`
	Entries  []struct {
		Action string `json:"action"`
		Reason string `json:"reason"`
		Target struct {
			Kind     string `json:"kind"`
			Deals    int64  `json:"deals"`
			Invitees int    `json:"invitees"`
		} `json:"target"`
	} `json:"entries"`
}

func (m *market) journal(tg, community int64) (journalPage, string) {
	m.t.Helper()
	var j journalPage
	r := m.expect(m.do("GET", fmt.Sprintf("/communities/%d/journal", community), m.tok[tg], nil), 200)
	r.decode(m.t, &j)
	return j, string(r.body)
}

func TestModerationJournal(t *testing.T) {
	m := newMarket(t)
	m.invitedBy(tgClara, tgDmitry) // Dmitry joins Maple through Clara
	l := m.create(tgBoris, map[string]any{"title": "Suspicious iPhone"})
	reportOn := func(body map[string]any) int64 {
		var r struct{ ID int64 }
		m.expect(m.report(tgClara, body), 201).decode(t, &r)
		return r.ID
	}
	// A hidden listing, a dismissed report, a suspension with the invitee, a reinstatement.
	m.expect(m.resolve(tgAnna, reportOn(map[string]any{"target_type": "listing", "target_id": l.ID, "reason": "scam"}),
		`{"action":"hide_listing","reason":"photos from the internet"}`), 204)
	m.expect(m.resolve(tgAnna, reportOn(map[string]any{"target_type": "user", "target_id": m.uid[tgBoris], "reason": "rude"}),
		`{"action":"dismiss","reason":"no evidence"}`), 204)
	m.expect(m.setMember(tgAnna, tgClara, `{"status":"suspended","reason":"prepayment requests"}`, true), 200)
	m.expect(m.setMember(tgAnna, tgClara, `{"status":"active","reason":"appeal accepted"}`, false), 200)
	m.expect(m.setMember(tgAnna, tgDmitry, `{"status":"active"}`, false), 200)

	j, raw := m.journal(tgBoris, m.maple)
	var got []string
	for _, e := range j.Entries {
		got = append(got, e.Action+":"+e.Reason)
	}
	want := []string{"member_reinstated:", "member_reinstated:appeal accepted", "member_suspended:prepayment requests",
		"report_dismissed:no evidence", "listing_hidden:photos from the internet"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("journal %v, want %v", got, want)
	}
	if !j.Verified {
		t.Error("an untouched chain must verify")
	}
	if s := j.Entries[2]; s.Target.Kind != "member" || s.Target.Invitees != 1 {
		t.Errorf("suspension target %+v", s.Target)
	}
	if j.Entries[4].Target.Kind != "listing" {
		t.Error("listing target")
	}
	for _, name := range []string{"Boris", "Clara", "Dmitry", "Anna", "iPhone", "tg_id", "username"} {
		if strings.Contains(raw, name) {
			t.Errorf("the journal leaks %q: %s", name, raw)
		}
	}

	// Members read it; outsiders and pending members do not.
	m.expect(m.do("GET", fmt.Sprintf("/communities/%d/journal", m.maple), m.tok[tgEmma], nil), 404)
	m.expect(m.do("GET", fmt.Sprintf("/communities/%d/journal", m.friends), m.tok[tgDmitry], nil), 403) // pending there
	m.expect(m.do("GET", fmt.Sprintf("/communities/%d/journal", m.friends), m.tok[tgFyodor], nil), 200)

	// Rewriting history is detected.
	if err := m.db.Gorm.Exec(`UPDATE mod_journal SET reason = 'nothing happened' WHERE action = 'listing_hidden'`).Error; err != nil {
		t.Fatal(err)
	}
	if j, _ := m.journal(tgBoris, m.maple); j.Verified {
		t.Error("a tampered chain must not verify")
	}
	broken, err := m.db.VerifyJournal(t.Context(), m.maple)
	if err != nil || broken == 0 {
		t.Errorf("VerifyJournal %d, %v", broken, err)
	}
}

func TestOwnPhotosBadge(t *testing.T) {
	m := newMarket(t)
	addPhoto := func(listingID int64, exif bool, camera any, phash int64) {
		t.Helper()
		err := m.db.Gorm.Exec(`INSERT INTO listing_photos (listing_id, position, blob_key, width, height, phash, had_exif, camera)
			VALUES (?, (SELECT count(*) FROM listing_photos WHERE listing_id = ?), ?, 10, 10, ?, ?, ?)`,
			listingID, listingID, fmt.Sprintf("k/%d/%d", listingID, phash), phash, exif, camera).Error
		if err != nil {
			t.Fatal(err)
		}
	}
	badge := func(id int64) bool {
		t.Helper()
		var l struct {
			OwnPhotos bool `json:"own_photos"`
		}
		m.expect(m.do("GET", fmt.Sprintf("/listings/%d", id), m.tok[tgClara], nil), 200).decode(t, &l)
		return l.OwnPhotos
	}
	listingWith := func(seller int64, photos ...func(id int64)) int64 {
		t.Helper()
		m.deals++
		l := m.create(seller, map[string]any{"title": fmt.Sprintf("Item %d", m.deals)})
		for _, p := range photos {
			p(l.ID)
		}
		return l.ID
	}
	photo := func(exif bool, camera any, phash int64) func(int64) {
		return func(id int64) { addPhoto(id, exif, camera, phash) }
	}
	const a, b, c = 0x0F0F0F0F0F0F0F0F, 0x00FF00FF00FF00FF, 0x3333333333333333
	for _, tc := range []struct {
		name   string
		id     int64
		badged bool
	}{
		{"own camera", listingWith(tgBoris, photo(true, "Apple iPhone 15", a), photo(true, "Apple iPhone 15", b)), true},
		{"no photos", listingWith(tgBoris), false},
		{"a photo without EXIF", listingWith(tgBoris, photo(true, "Apple iPhone 15", 0x1111), photo(false, nil, 0x2222)), false},
		{"two cameras", listingWith(tgBoris, photo(true, "Apple iPhone 15", 0x4444), photo(true, "Canon EOS", 0x5555)), false},
		{"EXIF without a camera", listingWith(tgBoris, photo(true, nil, 0x6666)), false},
		{"same picture as another seller's", listingWith(tgAnna, photo(true, "Pixel 8", c)), false},
	} {
		if tc.name == "same picture as another seller's" {
			listingWith(tgBoris, photo(true, "Pixel 8", c^0b111)) // 3 bits away
		}
		if got := badge(tc.id); got != tc.badged {
			t.Errorf("%s: badge %v, want %v", tc.name, got, tc.badged)
		}
	}
}

func TestTenureOnTheTrustCard(t *testing.T) {
	m := newMarket(t)
	c := m.trust(tgEmma, tgClara) // they share only Old Friends
	if c.Tenure == nil || c.Tenure.Community != "Old Friends" {
		t.Errorf("tenure %+v", c.Tenure)
	}
	c = m.trust(tgBoris, tgClara) // they share Maple, which Clara joined first
	if c.Tenure == nil || c.Tenure.Community != "Maple House" {
		t.Errorf("tenure %+v", c.Tenure)
	}
}
