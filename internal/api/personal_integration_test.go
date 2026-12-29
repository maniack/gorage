//go:build integration

package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"
)

func (m *market) remove(tg, id int64) response {
	m.t.Helper()
	return m.do("DELETE", fmt.Sprintf("/listings/%d", id), m.tok[tg], nil)
}

func (m *market) count(sql string, args ...any) int {
	m.t.Helper()
	var n int
	if err := m.db.Pool.QueryRow(m.t.Context(), `SELECT count(*) FROM `+sql, args...).Scan(&n); err != nil {
		m.t.Fatal(err)
	}
	return n
}

func TestDeleteListing(t *testing.T) {
	m := newMarket(t)
	l := m.create(tgBoris, map[string]any{"title": "Lamp", "description": "secret words"})
	m.expect(m.upload(tgBoris, l.ID, "photo", testJPEG(t, 400, 300, nil)), 201)
	url := m.photosOf(tgBoris, l.ID)[0].FullURL
	m.expect(m.edit(tgBoris, l.ID, map[string]any{"price_amount": "90"}), 200)
	conv := m.start(tgClara, l.ID, map[string]any{"body": "hi"})
	m.expect(m.do("PUT", fmt.Sprintf("/listings/%d/favorite", l.ID), m.tok[tgClara], nil), 204)

	m.expect(m.do("DELETE", fmt.Sprintf("/listings/%d", l.ID), "", nil), 401)
	m.expect(m.remove(tgClara, l.ID), 403)
	m.expect(m.remove(tgEmma, l.ID), 404)
	m.expect(m.report(tgClara, map[string]any{"target_type": "listing", "target_id": l.ID, "reason": "a scam"}), 201)
	m.expect(m.remove(tgBoris, l.ID), 409) // the evidence stays until somebody looks
	m.sql(`UPDATE reports SET status = 'dismissed'`)

	m.expect(m.remove(tgBoris, l.ID), 204)
	m.expect(m.remove(tgBoris, l.ID), 404)
	m.expect(m.do("GET", fmt.Sprintf("/conversations/%d", conv), m.tok[tgClara], nil), 404)
	if resp, _ := m.fetch(url); resp.StatusCode != 404 {
		t.Errorf("the photo is still served: %d", resp.StatusCode)
	}
	for _, table := range []string{"listings", "listing_photos", "listing_price_history", "listing_communities", "favorites", "conversations", "messages"} {
		if n := m.count(table); n != 0 {
			t.Errorf("%s: %d rows left", table, n)
		}
	}
}

func TestDeleteListingWithDeals(t *testing.T) {
	m := newMarket(t)
	l := m.create(tgBoris, map[string]any{"title": "Lamp", "description": "secret words"})
	m.expect(m.upload(tgBoris, l.ID, "photo", testJPEG(t, 400, 300, nil)), 201)
	conv := m.start(tgClara, l.ID, map[string]any{"body": "mine"})
	other := m.start(tgAnna, l.ID, map[string]any{"body": "me too"})
	var d deal
	m.expect(m.reserve(tgBoris, l.ID, tgClara, nil), 201).decode(t, &d)
	m.expect(m.remove(tgBoris, l.ID), 409)
	m.complete(d.ID, tgBoris, tgClara)
	m.expect(m.remove(tgBoris, l.ID), 204)

	for _, tg := range []int64{tgBoris, tgClara, tgAnna} {
		m.expect(m.do("GET", fmt.Sprintf("/listings/%d", l.ID), m.tok[tg], nil), 404)
		if got := titles(m.feed(tg, "mine=true&status=sold,archived")); len(got) != 0 {
			t.Errorf("listed: %v", got)
		}
	}
	for _, tg := range []int64{tgBoris, tgClara} {
		m.deal(tg, d.ID) // both still have the deal and its chat
		if got := m.read(tg, conv, ""); len(got) != 1 {
			t.Errorf("chat of the deal: %v", got)
		}
	}
	m.expect(m.do("GET", fmt.Sprintf("/conversations/%d", other), m.tok[tgAnna], nil), 404)
	if n := m.count(`listings WHERE description <> ''`) + m.count("listing_photos") + m.count("conversations WHERE id = $1", other); n != 0 {
		t.Errorf("%d rows left", n)
	}
	if n := m.trust(tgClara, tgBoris).Deals; n != 1 {
		t.Errorf("the seller has %d deals", n)
	}
}

func TestDeletedHiddenListingStaysAViolation(t *testing.T) {
	m := newMarket(t)
	l := m.create(tgBoris, map[string]any{"title": "Fake"})
	m.setStatus(l.ID, "hidden")
	m.expect(m.remove(tgBoris, l.ID), 204)
	if n := m.count(`listings WHERE status = 'hidden' AND deleted_at IS NOT NULL`); n != 1 {
		t.Error("deleting a hidden listing cleared the record")
	}
	m.expect(m.do("GET", fmt.Sprintf("/listings/%d", l.ID), m.tok[tgAnna], nil), 404) // a moderator
}

func TestExportMyData(t *testing.T) {
	m := newMarket(t)
	l := m.create(tgBoris, map[string]any{"title": "Lamp", "description": "with a shade"})
	m.expect(m.upload(tgBoris, l.ID, "photo", testJPEG(t, 400, 300, nil)), 201)
	m.start(tgClara, l.ID, map[string]any{"body": "is it bright?", "offer_amount": "80"})
	m.expect(m.report(tgClara, map[string]any{"target_type": "user", "target_id": m.uid[tgBoris], "reason": "rude"}), 201)

	export := func(tg int64) (string, map[string]int) {
		t.Helper()
		r := m.expect(m.do("GET", "/me/export", m.tok[tg], nil), 200)
		z, err := zip.NewReader(bytes.NewReader(r.body), int64(len(r.body)))
		if err != nil {
			t.Fatal(err)
		}
		files, data := map[string]int{}, ""
		for _, f := range z.File {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			b, err := io.ReadAll(rc)
			if err != nil {
				t.Fatal(err)
			}
			files[f.Name] = len(b)
			if f.Name == "data.json" {
				data = string(b)
			}
		}
		return data, files
	}
	m.expect(m.do("GET", "/me/export", "", nil), 401)

	data, files := export(tgBoris)
	if !json.Valid([]byte(data)) || len(files) != 2 || files[fmt.Sprintf("photos/%d/1.jpg", l.ID)] == 0 {
		t.Fatalf("archive %v", files)
	}
	for _, want := range []string{"with a shade", "is it bright?", `"offer": "80"`, "Maple House", `"kind": "new_offer"`, fmt.Sprint(tgBoris)} {
		if !strings.Contains(data, want) {
			t.Errorf("no %q in the export", want)
		}
	}
	for _, no := range []string{"Clara", "rude", fmt.Sprint(tgClara)} { // no deal yet
		if strings.Contains(data, no) {
			t.Errorf("%q in the export of somebody else", no)
		}
	}
	if data, _ := export(tgClara); !strings.Contains(data, "rude") || strings.Contains(data, "with a shade") || strings.Contains(data, "Boris") {
		t.Error("the buyer's export has the wrong data")
	}

	m.expect(m.reserve(tgBoris, l.ID, tgClara, nil), 201)
	if data, _ := export(tgBoris); !strings.Contains(data, "Clara") {
		t.Error("the other side of a deal is named in the app but not in the export")
	}
}
