//go:build integration

package api

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

const day = 24 * time.Hour

func (f *fixture) deletion(tg int64, days int) response {
	f.t.Helper()
	return f.do("PUT", "/me/deletion", f.tok[tg], map[string]int{"days": days})
}

func (f *fixture) erase() {
	f.t.Helper()
	if err := f.accounts.EraseDue(f.t.Context()); err != nil {
		f.t.Fatal(err)
	}
}

func TestAccountDeletionCanBeCancelled(t *testing.T) {
	m := newMarket(t)
	l := m.create(tgBoris, map[string]any{"title": "Lamp"})
	conv := m.start(tgClara, l.ID, map[string]any{"body": "hi"})
	annas := m.create(tgAnna, map[string]any{"title": "Chair"})
	m.start(tgBoris, annas.ID, map[string]any{"body": "mine?"})
	invite := m.invite(tgBoris, nil).Code

	m.expect(m.do("PUT", "/me/deletion", "", `{"days":7}`), 401)
	for _, days := range []int{0, 1, 8, 31} {
		m.expect(m.deletion(tgBoris, days), 422)
	}
	var me struct {
		DeleteAt *time.Time `json:"delete_at"`
	}
	m.expect(m.deletion(tgBoris, 14), 200).decode(t, &me)
	if me.DeleteAt == nil || !me.DeleteAt.Equal(m.clock.Now().AddDate(0, 0, 14)) {
		t.Errorf("delete at %v", me.DeleteAt)
	}
	if text := m.lastFor(tgBoris, "account_closing"); !strings.Contains(text, me.DeleteAt.UTC().Format(time.DateOnly)) {
		t.Errorf("notification %q", text)
	}

	// Hidden at once, and inert.
	m.expect(m.do("GET", fmt.Sprintf("/listings/%d", l.ID), m.tok[tgClara], nil), 404)
	m.expect(m.do("GET", fmt.Sprintf("/conversations/%d", conv), m.tok[tgClara], nil), 404)
	m.expect(m.reserve(tgAnna, annas.ID, tgBoris, nil), 409)
	m.expect(m.do("GET", "/invites/"+invite, "", nil), 410)
	if code := m.expect(m.do("GET", "/listings", m.tok[tgBoris], nil), 403).errorCode(t); code != CodeAccountClosing {
		t.Errorf("code %q", code)
	}
	m.expect(m.do("GET", "/me", m.tok[tgBoris], nil), 200)
	m.expect(m.do("GET", "/me/export", m.tok[tgBoris], nil), 200)

	m.clock.Advance(13 * day)
	m.erase()
	m.tok[tgBoris] = m.devSignIn(tgBoris).Token
	m.expect(m.do("DELETE", "/me/deletion", m.tok[tgBoris], nil), 200)
	m.clock.Advance(2 * day)
	m.erase()
	m.expect(m.do("GET", fmt.Sprintf("/listings/%d", l.ID), m.tok[tgClara], nil), 200)
}

func TestAccountDeletionWaitsForObligations(t *testing.T) {
	m := newMarket(t)
	if code := m.expect(m.deletion(tgAnna, 7), 409).errorCode(t); code != CodeOwnsCommunity {
		t.Errorf("owner: %q", code)
	}
	l := m.create(tgBoris, map[string]any{"title": "Lamp"})
	m.start(tgClara, l.ID, map[string]any{"body": "hi"})
	var d deal
	m.expect(m.reserve(tgBoris, l.ID, tgClara, nil), 201).decode(t, &d)
	for _, tg := range []int64{tgBoris, tgClara} {
		if code := m.expect(m.deletion(tg, 7), 409).errorCode(t); code != CodeOpenDeals {
			t.Errorf("open deal: %q", code)
		}
		m.expect(m.do("GET", "/communities", m.tok[tg], nil), 200) // a refusal changes nothing
	}
}

func TestErasedAccountLeavesNothing(t *testing.T) {
	m := newMarket(t)
	m.sql(`UPDATE users SET display_name = 'Zebediah Q.', tg_username = 'zebediah_q', tg_photo_url = 'https://t.me/zebediah.jpg', avatar_key = 'avatars/zebediah.jpg', avatar_consent = true WHERE tg_id = $1`, tgClara)
	if err := m.blobs.Put(t.Context(), "avatars/zebediah.jpg", []byte("face")); err != nil {
		t.Fatal(err)
	}
	// Clara buys from Boris, sells to Anna, talks, reports and is reviewed.
	lamp := m.create(tgBoris, map[string]any{"title": "Lamp"})
	bought := m.start(tgClara, lamp.ID, map[string]any{"body": "call zebediah at 555", "offer_amount": "80"})
	var d, sold deal
	m.expect(m.reserve(tgBoris, lamp.ID, tgClara, nil), 201).decode(t, &d)
	m.complete(d.ID, tgBoris, tgClara)
	m.review(d.ID, tgBoris, true)
	m.review(d.ID, tgClara, true)
	vase := m.create(tgClara, map[string]any{"title": "Vase", "description": "from zebediah"})
	m.expect(m.upload(tgClara, vase.ID, "photo", testJPEG(t, 400, 300, nil)), 201)
	m.start(tgAnna, vase.ID, map[string]any{"body": "mine"})
	m.expect(m.reserve(tgClara, vase.ID, tgAnna, nil), 201).decode(t, &sold)
	m.complete(sold.ID, tgClara, tgAnna)
	other := m.create(tgClara, map[string]any{"title": "Cup"})
	m.expect(m.report(tgClara, map[string]any{"target_type": "user", "target_id": m.uid[tgBoris], "reason": "rude"}), 201)
	m.expect(m.report(tgBoris, map[string]any{"target_type": "user", "target_id": m.uid[tgClara], "reason": "zebediah is late"}), 201)
	m.sql(`INSERT INTO tg_updates (update_id, payload) VALUES (1, jsonb_build_object('message', jsonb_build_object('from', jsonb_build_object('id', $1::bigint), 'text', 'zebediah')))`, tgClara)
	m.sql(`UPDATE reports SET status = 'dismissed' WHERE target_id = $1`, m.uid[tgClara]) // an open one would hold the erasure
	m.invite(tgClara, nil)
	m.drain()

	m.expect(m.deletion(tgClara, 7), 200)
	m.clock.Advance(7 * day)
	m.erase()

	var tables []string
	if err := m.db.Gorm.Raw(`SELECT table_name FROM information_schema.tables WHERE table_schema = 'public'`).Scan(&tables).Error; err != nil {
		t.Fatal(err)
	}
	for _, table := range tables {
		if table == "outbox" { // others' notifications go with the weekly cleanup, before any erasure is due
			continue
		}
		if n := m.count(table+` t WHERE t::text ILIKE '%zebediah%' OR t::text LIKE '%' || $1::text || '%'`, fmt.Sprint(tgClara)); n != 0 {
			t.Errorf("%s: %d rows still tell who it was", table, n)
		}
	}
	if n, err := m.blobs.Count(t.Context()); err != nil || n != 0 {
		t.Errorf("%d files left, %v", n, err)
	}
	m.expect(m.do("GET", "/me", m.tok[tgClara], nil), 401)
	m.expect(m.do("GET", fmt.Sprintf("/listings/%d", other.ID), m.tok[tgBoris], nil), 404)

	// The others keep their deals; nobody is there to answer.
	m.deal(tgBoris, d.ID)
	m.deal(tgAnna, sold.ID)
	if n := m.trust(tgAnna, tgBoris).Deals; n != 1 {
		t.Errorf("Boris has %d deals", n)
	}
	msgs := m.read(tgBoris, bought, "")
	if len(msgs) != 1 || msgs[0].Body != "" || msgs[0].OfferAmount == nil {
		t.Errorf("chat %+v", msgs)
	}
	m.expect(m.say(tgBoris, bought, `{"body":"hello?"}`), 409)

	// Coming back means starting anew.
	s := m.devSignIn(tgClara)
	if s.User.ID == m.uid[tgClara] {
		t.Error("the old account is back")
	}
}

func TestErasureDoesNotLiftABan(t *testing.T) {
	m := newMarket(t)
	m.expect(m.setMember(tgAnna, tgClara, `{"status":"suspended"}`, false), 200)
	m.expect(m.deletion(tgClara, 7), 200)
	m.expect(m.deletion(tgBoris, 7), 200)
	m.expect(m.do("PUT", fmt.Sprintf("/users/%d/ban", m.uid[tgBoris]), m.tok[tgAnna], `{"reason":"fraud"}`), 204)
	m.clock.Advance(7 * day)
	m.erase()
	m.tok[tgAnna] = m.devSignIn(tgAnna).Token
	if n := m.count("users WHERE tg_id = $1", tgBoris); n != 1 {
		t.Fatal("an erasure scheduled before the ban removed the traces")
	}
	m.expect(m.answer(tgAnna, tgBoris, `{"approve":true}`), 204) // it became a request
	m.erase()
	code := m.invite(tgAnna, nil).Code

	if c := m.expect(m.do("POST", "/auth/dev", "", map[string]int64{"tg_id": tgBoris}), 403).errorCode(t); c != CodeBanned {
		t.Errorf("banned: %q", c)
	}
	m.tok[tgClara] = m.devSignIn(tgClara).Token // the server lets her in, the community does not
	m.expect(m.do("POST", "/invites/"+code+"/accept", m.tok[tgClara], nil), 403)

	m.clock.Advance(366 * day)
	if err := m.accounts.DropOld(t.Context()); err != nil {
		t.Fatal(err)
	}
	m.devSignIn(tgBoris)
	if n := m.count("erased_bans"); n != 0 {
		t.Errorf("%d marks left after the retention period", n)
	}
}

func TestLonelyOwnerCanLeave(t *testing.T) {
	m := newMarket(t)
	var c community
	m.expect(m.do("POST", "/communities", m.tok[tgFyodor], `{"slug":"just-me","title":"Just Me","invite_policy":"members"}`), 201).decode(t, &c)
	m.sql(`UPDATE memberships SET role = CASE WHEN user_id = $1 THEN 'owner' ELSE 'member' END WHERE community_id = $2`, m.uid[tgEmma], m.friends) // Fyodor owns only his empty one
	m.expect(m.deletion(tgFyodor, 7), 200)
	m.clock.Advance(7 * day)
	m.erase()
	if n := m.count("communities WHERE id = $1", c.ID); n != 0 {
		t.Error("a community without people is left")
	}
	if n := m.count("communities WHERE id = $1", m.friends); n != 1 {
		t.Error("a community of others is gone")
	}
}

func TestOldChatsAreErased(t *testing.T) {
	m := newMarket(t)
	talk := func(title, status string) int64 {
		l := m.create(tgBoris, map[string]any{"title": title})
		conv := m.start(tgClara, l.ID, map[string]any{"body": "hi"})
		m.sql(`UPDATE listings SET status = $2 WHERE id = $1`, l.ID, status)
		return conv
	}
	sold, active, lively := talk("Sold", "sold"), talk("Active", "active"), talk("Lively", "sold")
	left := func() string {
		t.Helper()
		if err := m.accounts.DropOld(t.Context()); err != nil {
			t.Fatal(err)
		}
		var out []string
		for name, id := range map[string]int64{"sold": sold, "active": active, "lively": lively} {
			if m.count("conversations WHERE id = $1", id) == 0 {
				out = append(out, name)
			}
		}
		return strings.Join(out, ",")
	}
	m.clock.Advance(364 * day)
	m.sql(`UPDATE conversations SET last_message_at = $2 WHERE id = $1`, lively, m.clock.Now())
	if got := left(); got != "" {
		t.Errorf("erased too early: %s", got)
	}
	m.clock.Advance(2 * day)
	if got := left(); got != "sold" {
		t.Errorf("erased %q, want only the old chat of the sold listing", got)
	}
}

func TestErasureReachesTheBackup(t *testing.T) {
	for name, keyLost := range map[string]bool{"with a rescue key": false, "without one": true} {
		t.Run(name, func(t *testing.T) {
			s := newTwoServers(t)
			s.lived()
			s.main.sql(`DELETE FROM reports`)
			s.connect()
			s.rescueKey(tgBoris)
			s.copy()
			people := func() int { return s.main.keptBy(s.backup, tgClara) }
			if people() != 1 {
				t.Fatal("Clara is not in the copy")
			}
			var preview struct{ Backups []string }
			s.main.expect(s.main.do("GET", "/invites/"+s.main.invite(tgBoris, nil).Code, "", nil), 200).decode(t, &preview)
			if len(preview.Backups) != 1 {
				t.Errorf("people who join are not told about %v", preview.Backups)
			}
			if keyLost {
				s.main.sql(`UPDATE rescuers SET recipient = NULL, key_added_at = NULL`)
			}
			s.main.expect(s.main.deletion(tgClara, 7), 200)
			s.main.clock.Advance(7 * day)
			s.backup.clock.Advance(7 * day)
			s.main.erase()
			s.copy()
			if people() != 0 {
				t.Error("Clara is still in the member list there")
			}
			if n := s.backup.countAll(`backup_items WHERE name LIKE 'person:%' AND replaced_at IS NULL`); n != 2 { // Anna and Boris
				t.Errorf("%d people in the copy", n)
			}
			// Old versions go a week later.
			s.backup.clock.Advance(8 * day)
			if err := s.backup.backups.Cleanup(t.Context()); err != nil {
				t.Fatal(err)
			}
			if n := s.backup.countAll(`backup_items WHERE replaced_at IS NOT NULL`); n != 0 {
				t.Errorf("%d old versions left", n)
			}
		})
	}
}

func TestEverybodyInTheListIsToldAboutABackup(t *testing.T) {
	s := newTwoServers(t)
	s.main.sql(`UPDATE memberships SET status = 'suspended' WHERE user_id = $1`, s.main.uid[tgClara])
	s.connect()
	for range 2 {
		if err := s.main.backups.AskMembers(t.Context()); err != nil {
			t.Fatal(err)
		}
		s.main.clock.Advance(4 * day)
	}
	told := map[string]int{}
	for _, tpl := range column[string](s.main.testAPI, `SELECT payload->>'template' FROM outbox WHERE payload->>'template' LIKE 'backup_%'`) {
		told[tpl]++
	}
	eq(t, "notifications", told, map[string]int{"backup_ask": 4, "backup_notice": 1}) // Anna and Boris twice, Clara once
}

func (a *testAPI) countAll(sql string) int {
	a.t.Helper()
	return int(column[int64](a, `SELECT count(*) FROM `+sql)[0])
}

// keptBy counts tg in the member list the backup keeps.
func (f *fixture) keptBy(backup *fixture, tg int64) int {
	f.t.Helper()
	return int(column[int64](backup.testAPI, `SELECT count(*) FROM kept_people WHERE tg_id = ?`, tg)[0])
}

func (f *fixture) answer(by, about int64, body string) response {
	f.t.Helper()
	return f.do("PATCH", fmt.Sprintf("/deletion-requests/%d", f.uid[about]), f.tok[by], body)
}

func TestBannedPersonAsksForDeletion(t *testing.T) {
	m := newMarket(t)
	l := m.create(tgBoris, map[string]any{"title": "Lamp"})
	m.start(tgClara, l.ID, map[string]any{"body": "hi"})
	m.expect(m.report(tgClara, map[string]any{"target_type": "listing", "target_id": l.ID, "reason": "a scam"}), 201)
	m.expect(m.do("PUT", "/me/deletion-request", m.tok[tgBoris], `{}`), 409) // not banned: PUT /me/deletion
	m.expect(m.do("PUT", fmt.Sprintf("/users/%d/ban", m.uid[tgBoris]), m.tok[tgAnna], `{"reason":"fraud"}`), 204)
	m.tok[tgBoris] = m.devSignIn(tgBoris).Token
	ask := func(message string) {
		t.Helper()
		m.expect(m.do("PUT", "/me/deletion-request", m.tok[tgBoris], map[string]string{"message": message}), 204)
	}
	waiting := func() (out struct {
		Requests []struct {
			UserID      int64  `json:"user_id"`
			Message     string `json:"message"`
			BanReason   string `json:"ban_reason"`
			OpenReports int    `json:"open_reports"`
		}
	}) {
		t.Helper()
		m.expect(m.do("GET", "/deletion-requests", m.tok[tgAnna], nil), 200).decode(t, &out)
		return out
	}
	mine := func() (refusal string, asked bool) {
		t.Helper()
		var out struct{ Request *struct{ Refusal string } }
		m.expect(m.do("GET", "/me/deletion-request", m.tok[tgBoris], nil), 200).decode(t, &out)
		if out.Request == nil {
			return "", false
		}
		return out.Request.Refusal, true
	}
	if _, asked := mine(); asked {
		t.Error("asked already")
	}
	m.expect(m.do("PUT", "/me/deletion-request", m.tok[tgBoris], map[string]string{"message": strings.Repeat("x", 1001)}), 422)
	m.expect(m.answer(tgAnna, tgBoris, `{"approve":true}`), 404) // nothing asked yet
	ask("please")
	if text := m.lastFor(tgAnna, "deletion_request"); !strings.Contains(text, "Boris") {
		t.Errorf("notification %q", text)
	}
	if w := waiting().Requests; len(w) != 1 || w[0].UserID != m.uid[tgBoris] || w[0].Message != "please" || w[0].BanReason != "fraud" || w[0].OpenReports != 1 {
		t.Errorf("waiting %+v", w)
	}

	// Nobody else decides, the person least of all.
	m.expect(m.do("GET", "/deletion-requests", m.tok[tgClara], nil), 403)
	m.expect(m.answer(tgClara, tgBoris, `{"approve":true}`), 403)
	m.expect(m.answer(tgBoris, tgBoris, `{"approve":true}`), 403)
	m.clock.Advance(29 * day)
	m.erase()
	m.tok[tgAnna], m.tok[tgBoris] = m.devSignIn(tgAnna).Token, m.devSignIn(tgBoris).Token
	if n := m.count("listings WHERE id = $1", l.ID); n != 1 {
		t.Fatal("erased without an answer")
	}

	m.expect(m.answer(tgAnna, tgBoris, `{}`), 422)
	m.expect(m.answer(tgAnna, tgBoris, `{"approve":false}`), 422) // a refusal must be explained
	m.expect(m.answer(tgAnna, tgBoris, `{"approve":false,"reason":"the police asked to keep it"}`), 204)
	if refusal, _ := mine(); refusal != "the police asked to keep it" || len(waiting().Requests) != 0 {
		t.Errorf("refusal %q", refusal)
	}
	m.expect(m.answer(tgAnna, tgBoris, `{"approve":true}`), 404) // answered
	ask("again")
	m.expect(m.answer(tgAnna, tgBoris, `{"approve":true}`), 204)
	m.expect(m.do("DELETE", "/me/deletion-request", m.tok[tgBoris], nil), 409) // too late
	m.erase()
	if n := m.count("listings WHERE id = $1", l.ID) + m.count("users WHERE tg_id = $1", tgBoris) + m.count("deletion_requests"); n != 0 {
		t.Errorf("%d rows left", n)
	}
	m.expect(m.do("POST", "/auth/dev", "", map[string]int64{"tg_id": tgBoris}), 403) // the ban stays
}

func TestLiftedBanDropsTheRequest(t *testing.T) {
	m := newMarket(t)
	ban := fmt.Sprintf("/users/%d/ban", m.uid[tgBoris])
	m.expect(m.do("PUT", ban, m.tok[tgAnna], `{"reason":"fraud"}`), 204)
	m.tok[tgBoris] = m.devSignIn(tgBoris).Token
	m.expect(m.do("PUT", "/me/deletion-request", m.tok[tgBoris], `{}`), 204)
	m.expect(m.do("DELETE", ban, m.tok[tgAnna], nil), 204)
	m.expect(m.answer(tgAnna, tgBoris, `{"approve":true}`), 404)
	m.expect(m.do("GET", "/listings", m.tok[tgBoris], nil), 200)
}
