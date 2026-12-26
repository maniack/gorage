//go:build integration

package api

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/maniack/gorage/internal/app"
)

func TestReadBurstIsRateLimited(t *testing.T) {
	m := newMarket(t)
	l := m.create(tgBoris, map[string]any{"title": "Chair"})
	m.guard.SetConfig(app.GuardConfig{ReadsPerMinute: 60, Burst: 3})

	for range 3 {
		m.expect(m.do("GET", fmt.Sprintf("/listings/%d", l.ID), m.tok[tgClara], nil), 200)
	}
	resp := m.do("GET", "/listings", m.tok[tgClara], nil)
	m.expect(resp, 429)
	if code := resp.errorCode(t); code != CodeRateLimited {
		t.Errorf("code %q", code)
	}
	if resp.header.Get("Retry-After") != "1" {
		t.Errorf("Retry-After %q, want 1 (one token per second)", resp.header.Get("Retry-After"))
	}
	// The budget is per user: Emma is unaffected; writes are not limited.
	m.expect(m.do("GET", "/listings", m.tok[tgEmma], nil), 200)
	m.expect(m.do("GET", "/me", m.tok[tgClara], nil), 200)
	// A refused request does not eat the next token.
	m.clock.Advance(time.Second)
	m.expect(m.do("GET", "/listings", m.tok[tgClara], nil), 200)
	m.expect(m.do("GET", "/listings", m.tok[tgClara], nil), 429)
	for _, path := range []string{fmt.Sprintf("/users/%d", m.uid[tgBoris]), fmt.Sprintf("/communities/%d/members", m.maple)} {
		m.expect(m.do("GET", path, m.tok[tgClara], nil), 429)
	}
	// Admins are exempt (Anna is an instance admin in the fixture).
	for range 5 {
		m.expect(m.do("GET", "/listings", m.tok[tgAnna], nil), 200)
	}
}

func TestScrapingAlertsModerators(t *testing.T) {
	m := newMarket(t)
	var ids []int64
	for i := range 3 {
		ids = append(ids, m.create(tgBoris, map[string]any{"title": fmt.Sprintf("Item %d", i)}).ID)
	}
	m.guard.SetConfig(app.GuardConfig{ScrapeThreshold: 4})

	// Clara opens Boris's listings repeatedly: repeats do not count.
	for range 3 {
		m.expect(m.do("GET", fmt.Sprintf("/listings/%d", ids[0]), m.tok[tgClara], nil), 200)
	}
	m.expect(m.do("GET", fmt.Sprintf("/listings/%d", ids[1]), m.tok[tgClara], nil), 200)
	m.expect(m.do("GET", fmt.Sprintf("/listings/%d", ids[2]), m.tok[tgClara], nil), 200)
	if txt := m.lastFor(tgAnna, "suspicious_activity"); txt != "" {
		t.Fatalf("alert below the threshold: %q", txt)
	}
	m.expect(m.do("GET", fmt.Sprintf("/users/%d", m.uid[tgBoris]), m.tok[tgClara], nil), 200) // the 4th distinct item
	txt := m.lastFor(tgAnna, "suspicious_activity")
	if !strings.Contains(txt, "Clara") || !strings.Contains(txt, "Maple House") {
		t.Errorf("Maple's owner: %q", txt)
	}
	// Clara is also in Old Friends: Fyodor, its owner, hears about it too.
	if txt := m.lastFor(tgFyodor, "suspicious_activity"); !strings.Contains(txt, "Old Friends") {
		t.Errorf("Old Friends owner: %q", txt)
	}
	// Once per window: more reads do not repeat the alert.
	before := len(m.sink.List())
	m.expect(m.do("GET", fmt.Sprintf("/users/%d", m.uid[tgAnna]), m.tok[tgClara], nil), 200)
	m.drain()
	if after := len(m.sink.List()); after != before {
		t.Errorf("alert repeated: %d → %d notifications", before, after)
	}
	// Own listings do not count; a seller browsing their own items is not a scraper.
	for _, id := range ids {
		m.expect(m.do("GET", fmt.Sprintf("/listings/%d", id), m.tok[tgBoris], nil), 200)
	}
	m.expect(m.do("GET", fmt.Sprintf("/users/%d", m.uid[tgBoris]), m.tok[tgBoris], nil), 200)
	if txt := m.lastFor(tgAnna, "suspicious_activity"); strings.Contains(txt, "Boris") {
		t.Errorf("own reads counted: %q", txt)
	}
}
