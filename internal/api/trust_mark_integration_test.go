//go:build integration

package api

import (
	"fmt"
	"strings"
	"testing"

	"github.com/maniack/gorage/internal/app"
)

// bond completes a deal at which both met, with good reviews of each other.
func (m *market) bond(seller, buyer int64) {
	m.t.Helper()
	// Straight into the tables: they need not share a community.
	m.sql(`WITH l AS (INSERT INTO listings (seller_id, title, category, condition, price_type, status, created_at, updated_at, bumped_at)
			VALUES ($1, 'Thing', 'other', 'good', 'free', 'sold', $3, $3, $3) RETURNING id),
		d AS (INSERT INTO deals (listing_id, buyer_id, status, met, created_at, closed_at, seller_confirmed_at, buyer_confirmed_at)
			SELECT id, $2, 'completed', true, $3, $3, $3, $3 FROM l RETURNING id)
		INSERT INTO reviews (deal_id, author_id, target_id, positive, created_at)
			SELECT id, $1::bigint, $2::bigint, true, $3::timestamptz FROM d UNION ALL SELECT id, $2, $1, true, $3 FROM d`, m.uid[seller], m.uid[buyer], m.clock.Now())
}

func (m *market) marks() *app.TrustMarks {
	s := app.NewTrustMarks(m.db, app.DefaultTrustRules())
	s.SetClock(m.clock.Now)
	return s
}

// settle runs the daily job until every change of a mark has happened.
func (m *market) settle() {
	m.t.Helper()
	s := m.marks()
	for range 26 { // two weeks as a newcomer, then the delay
		if err := s.Update(m.t.Context()); err != nil {
			m.t.Fatal(err)
		}
		m.clock.Advance(day)
	}
	for _, tg := range []int64{tgAnna, tgBoris, tgClara, tgEmma, tgFyodor} { // sessions last 30 days
		m.tok[tg] = m.devSignIn(tg).Token
	}
}

func (m *market) marked(tg int64) bool {
	m.t.Helper()
	ok, err := m.db.MarkShown(m.t.Context(), m.uid[tg], 0)
	if err != nil {
		m.t.Fatal(err)
	}
	return ok
}

// strangers removes the invitations, so that everybody counts for everybody.
func strangers(m *market) { m.sql(`UPDATE memberships SET invited_by = NULL`) }

func experienced(t *testing.T) *market {
	m := newMarket(t)
	strangers(m)
	for _, tg := range []int64{tgAnna, tgClara, tgEmma, tgDmitry} {
		m.bond(tgBoris, tg) // Boris sells; the buyers have one deal each
	}
	m.settle()
	if !m.marked(tgBoris) || m.marked(tgClara) {
		t.Fatalf("marks: Boris %v, Clara %v", m.marked(tgBoris), m.marked(tgClara))
	}
	return m
}

func TestExperiencedMark(t *testing.T) {
	t.Run("buyers earn it, too", func(t *testing.T) {
		m := newMarket(t)
		strangers(m)
		for _, tg := range []int64{tgAnna, tgClara, tgEmma, tgDmitry} {
			m.bond(tg, tgBoris)
		}
		m.settle()
		if !m.marked(tgBoris) {
			t.Error("a buyer with four good deals has no mark")
		}
	})
	t.Run("two friends cannot trade it", func(t *testing.T) {
		m := newMarket(t)
		strangers(m)
		for range 12 {
			m.bond(tgBoris, tgClara)
		}
		m.settle()
		if m.marked(tgBoris) || m.marked(tgClara) {
			t.Error("deals with one person made a mark")
		}
	})
	t.Run("invited people do not count", func(t *testing.T) {
		m := newMarket(t)
		m.sql(`UPDATE memberships SET invited_by = NULL`)
		m.sql(`UPDATE memberships SET invited_by = $1 WHERE user_id <> $1`, m.uid[tgBoris])
		for _, tg := range []int64{tgAnna, tgClara, tgEmma, tgDmitry} {
			m.bond(tgBoris, tg)
		}
		m.settle()
		if m.marked(tgBoris) {
			t.Error("a circle of one's own invitees made a mark")
		}
	})
	t.Run("comes late and at an unknown moment", func(t *testing.T) {
		m := newMarket(t)
		strangers(m)
		for _, tg := range []int64{tgAnna, tgClara, tgEmma, tgDmitry} {
			m.bond(tgBoris, tg)
		}
		if err := m.marks().Update(t.Context()); err != nil {
			t.Fatal(err)
		}
		m.clock.Advance(2 * day)
		if err := m.marks().Update(t.Context()); err != nil {
			t.Fatal(err)
		}
		if m.marked(tgBoris) {
			t.Error("the mark came at once")
		}
	})
	t.Run("a ban and a suspension take it at once, and for good", func(t *testing.T) {
		m := experienced(t)
		m.expect(m.setMember(tgAnna, tgBoris, `{"status":"suspended","reason":"rude"}`, false), 200)
		if m.marked(tgBoris) {
			t.Error("a suspended member has the mark")
		}
		if err := m.marks().Update(t.Context()); err != nil {
			t.Fatal(err)
		}
		m.expect(m.setMember(tgAnna, tgBoris, `{"status":"active"}`, false), 200)
		if m.marked(tgBoris) {
			t.Error("the mark came back with the membership")
		}
		m.settle()
		m.expect(m.do("PUT", fmt.Sprintf("/users/%d/ban", m.uid[tgBoris]), m.tok[tgAnna], `{"reason":"fraud"}`), 204)
		if m.marked(tgBoris) {
			t.Error("a banned person has the mark")
		}
	})
	t.Run("warnings take it, and fade", func(t *testing.T) {
		m := experienced(t)
		for range 3 {
			m.expect(m.do("POST", fmt.Sprintf("/users/%d/warnings", m.uid[tgBoris]), m.tok[tgAnna], map[string]any{"community_id": m.maple, "reason": "late again"}), 204)
		}
		m.settle()
		if m.marked(tgBoris) {
			t.Error("three warnings changed nothing")
		}
		m.clock.Advance(2 * 365 * day)
		m.settle()
		if !m.marked(tgBoris) {
			t.Error("warnings of two years ago still weigh")
		}
	})
}

func TestExperiencedMarkIsShownToPartnersOnly(t *testing.T) {
	m := experienced(t)
	l := m.create(tgBoris, map[string]any{"title": "Lamp"})
	conv := m.start(tgClara, l.ID, map[string]any{"body": "hi"})
	var d deal
	m.expect(m.reserve(tgBoris, l.ID, tgClara, nil), 201).decode(t, &d)
	m.expect(m.do("POST", fmt.Sprintf("/users/%d/warnings", m.uid[tgBoris]), m.tok[tgAnna], map[string]any{"reason": "x"}), 204)
	shown := func(tg int64, path string) bool {
		t.Helper()
		return strings.Contains(string(m.expect(m.do("GET", path, m.tok[tg], nil), 200).body), `experienced":true`)
	}
	for _, path := range []string{fmt.Sprintf("/listings/%d", l.ID), "/listings", fmt.Sprintf("/conversations/%d", conv), fmt.Sprintf("/deals/%d", d.ID)} {
		if !shown(tgClara, path) {
			t.Errorf("the buyer does not see the mark at %s", path)
		}
		if shown(tgBoris, path) {
			t.Errorf("Boris learns of his mark at %s", path)
		}
	}
	for _, path := range []string{"/me", "/listings?mine=true", "/communities", fmt.Sprintf("/users/%d", m.uid[tgBoris]), fmt.Sprintf("/users/%d/warnings", m.uid[tgBoris])} {
		if shown(tgBoris, path) {
			t.Errorf("Boris learns of his mark at %s", path)
		}
	}
	if shown(tgClara, fmt.Sprintf("/users/%d", m.uid[tgBoris])) {
		t.Error("the profile shows the mark")
	}
}

func TestWarnings(t *testing.T) {
	m := newMarket(t)
	path := fmt.Sprintf("/users/%d/warnings", m.uid[tgBoris])
	type view struct {
		Warnings []struct {
			ID           int64
			Reason       string
			Community    *string
			Withdrawable bool
		}
		In     []struct{ ID int64 } `json:"can_warn_in"`
		Server bool                 `json:"can_warn_on_server"`
	}
	look := func(tg int64) (v view) {
		t.Helper()
		m.expect(m.do("GET", path, m.tok[tg], nil), 200).decode(t, &v)
		return v
	}
	warn := func(tg int64, in any, reason string) response {
		t.Helper()
		body := map[string]any{"reason": reason}
		if in != nil {
			body["community_id"] = in
		}
		return m.do("POST", path, m.tok[tg], body)
	}
	m.sql(`UPDATE memberships SET role = 'moderator' WHERE user_id = $1 AND community_id = $2`, m.uid[tgClara], m.maple) // a moderator, no admin

	if v := look(tgClara); len(v.In) != 1 || v.In[0].ID != m.maple || v.Server {
		t.Errorf("a moderator may warn in %+v", v)
	}
	m.expect(m.do("POST", path, "", `{}`), 401)
	m.expect(warn(tgClara, m.maple, " "), 422)
	m.expect(warn(tgClara, nil, "x"), 403)                                                                                                                // on the whole server: admins only
	m.expect(warn(tgClara, m.friends, "x"), 403)                                                                                                          // not a moderator there
	m.expect(warn(tgEmma, m.maple, "x"), 403)                                                                                                             // a stranger
	m.expect(warn(tgBoris, m.maple, "x"), 403)                                                                                                            // oneself
	m.expect(m.do("POST", fmt.Sprintf("/users/%d/warnings", m.uid[tgAnna]), m.tok[tgClara], map[string]any{"community_id": m.maple, "reason": "x"}), 403) // the owner

	m.expect(warn(tgClara, m.maple, "did not show up"), 204)
	m.lastFor(tgBoris, "member_warned") // delivers it before the next one
	m.expect(warn(tgAnna, nil, "asked for prepayment"), 204)
	if text := m.lastFor(tgBoris, "member_warned"); !strings.Contains(text, "prepayment") {
		t.Errorf("notification %q", text)
	}
	own, mod, admin, other := look(tgBoris), look(tgClara), look(tgAnna), look(tgEmma)
	if len(own.Warnings) != 2 || own.Warnings[0].Withdrawable || len(own.In) != 0 || own.Server {
		t.Errorf("Boris sees %+v", own)
	}
	if len(mod.Warnings) != 1 || mod.Warnings[0].Reason != "did not show up" || !mod.Warnings[0].Withdrawable {
		t.Errorf("the moderator sees %+v", mod)
	}
	if len(admin.Warnings) != 2 || len(other.Warnings) != 0 {
		t.Errorf("the admin sees %d, a stranger %d", len(admin.Warnings), len(other.Warnings))
	}
	if n := m.count(`mod_journal WHERE action = 'member_warned' AND community_id = $1`, m.maple); n != 2 {
		t.Errorf("%d journal entries", n)
	}
	m.expect(m.do("GET", "/listings", m.tok[tgBoris], nil), 200) // nothing is blocked

	remove := func(tg, id int64) response { return m.do("DELETE", fmt.Sprintf("/warnings/%d", id), m.tok[tg], nil) }
	m.expect(remove(tgBoris, own.Warnings[1].ID), 404)
	m.expect(remove(tgClara, own.Warnings[0].ID), 404) // the admin's
	m.expect(remove(tgClara, own.Warnings[1].ID), 204)
	m.lastFor(tgBoris, "warning_withdrawn")
	if left := look(tgBoris).Warnings; len(left) != 1 || left[0].Reason != "asked for prepayment" {
		t.Errorf("left %+v", left)
	}
}

func TestReportEndsWithAWarning(t *testing.T) {
	m := newMarket(t)
	var rep struct{ ID int64 }
	m.expect(m.report(tgClara, map[string]any{"target_type": "user", "target_id": m.uid[tgBoris], "reason": "rude"}), 201).decode(t, &rep)
	m.expect(m.resolve(tgAnna, rep.ID, `{"action":"warn_user"}`), 422)
	if r := m.resolve(tgAnna, rep.ID, `{"action":"warn_user","reason":"be polite"}`); r.status/100 != 2 {
		t.Fatalf("status %d %s", r.status, r.body)
	}
	if n := m.count(`warnings WHERE reason = 'be polite' AND community_id = $1`, m.maple); n != 1 {
		t.Errorf("%d warnings", n)
	}
	if n := m.count(`reports WHERE status = 'actioned'`); n != 1 {
		t.Error("the report is still open")
	}
}

func TestMarkCanBeSwitchedOffAndExplained(t *testing.T) {
	m := experienced(t)
	type view struct {
		Marked   bool
		OptedOut bool `json:"opted_out"`
		Total    float64
		Points   map[string]float64
	}
	path := fmt.Sprintf("/users/%d/mark", m.uid[tgBoris])
	explain := func() (v view) {
		t.Helper()
		m.expect(m.do("GET", path, m.tok[tgAnna], nil), 200).decode(t, &v)
		return v
	}
	m.expect(m.do("GET", path, "", nil), 401)
	for _, tg := range []int64{tgClara, tgBoris} { // not even the person themselves
		m.expect(m.do("GET", path, m.tok[tg], nil), 403)
	}
	m.expect(m.do("GET", fmt.Sprintf("/users/%d/mark", m.uid[tgAnna]), m.tok[tgAnna], nil), 403) // an admin about themselves
	m.expect(m.do("GET", "/users/999999/mark", m.tok[tgAnna], nil), 404)

	m.expect(m.do("POST", fmt.Sprintf("/users/%d/warnings", m.uid[tgBoris]), m.tok[tgAnna], map[string]any{"reason": "late"}), 204)
	v := explain()
	sum := 0.0
	for _, p := range v.Points {
		sum += p
	}
	if !v.Marked || v.Points["deals"] != 40 || v.Points["met"] != 20 || v.Points["good_reviews"] != 20 || v.Points["warnings"] < -15 || v.Points["warnings"] > -13 || // it fades
		sum-v.Total > 0.3 || v.Total-sum > 0.3 {
		t.Errorf("explained as %+v (sum %v)", v, sum)
	}

	l := m.create(tgBoris, map[string]any{"title": "Lamp"})
	shown := func() bool {
		t.Helper()
		return strings.Contains(string(m.expect(m.do("GET", fmt.Sprintf("/listings/%d", l.ID), m.tok[tgClara], nil), 200).body), `experienced":true`)
	}
	if !shown() {
		t.Fatal("no mark to switch off")
	}
	m.expect(m.do("PATCH", "/me", m.tok[tgBoris], `{"mark_opt_out":true}`), 200)
	if shown() {
		t.Error("the mark is still shown after the objection")
	}
	if v := explain(); !v.OptedOut || v.Marked || len(v.Points) != 0 || v.Total != 0 {
		t.Errorf("still calculated: %+v", v)
	}
	m.settle()
	m.expect(m.do("PATCH", "/me", m.tok[tgBoris], `{"mark_opt_out":false}`), 200)
	if shown() {
		t.Error("the mark came back at once: switching it would reveal it")
	}
}

func TestWhoHidesTheirMarkSeesNoOthers(t *testing.T) {
	m := experienced(t)
	l := m.create(tgBoris, map[string]any{"title": "Lamp"})
	conv := m.start(tgClara, l.ID, map[string]any{"body": "hi"})
	var d deal
	m.expect(m.reserve(tgBoris, l.ID, tgClara, nil), 201).decode(t, &d)
	paths := []string{fmt.Sprintf("/listings/%d", l.ID), "/listings", fmt.Sprintf("/conversations/%d", conv), fmt.Sprintf("/deals/%d", d.ID)}
	check := func(want bool) {
		t.Helper()
		for _, path := range paths {
			if got := strings.Contains(string(m.expect(m.do("GET", path, m.tok[tgClara], nil), 200).body), `experienced":true`); got != want {
				t.Errorf("%s: the mark is shown: %v, want %v", path, got, want)
			}
		}
	}
	check(true)
	m.expect(m.do("PATCH", "/me", m.tok[tgClara], `{"mark_opt_out":true}`), 200)
	check(false)
	m.expect(m.do("PATCH", "/me", m.tok[tgClara], `{"mark_opt_out":false}`), 200)
	check(true)
}
