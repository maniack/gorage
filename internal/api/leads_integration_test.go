//go:build integration

package api

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/maniack/gorage/internal/telegram/auth"
)

const proofBot = 777

// telegram stands for Telegram's signing key in these tests.
type telegram struct{ key ed25519.PrivateKey }

func (tg telegram) launch(user int64, param string, at time.Time) string {
	fields := map[string]string{"user": fmt.Sprintf(`{"id":%d,"first_name":"X"}`, user), "auth_date": fmt.Sprint(at.Unix()), "start_param": param}
	msg := fmt.Sprintf("%d:WebAppData\n%s", proofBot, auth.DataCheckString(fields))
	q := url.Values{"hash": {"secret-hash"}, "signature": {base64.RawURLEncoding.EncodeToString(ed25519.Sign(tg.key, []byte(msg)))}}
	for k, v := range fields {
		q.Set(k, v)
	}
	return q.Encode()
}

// withTelegram makes the servers trust the test's key instead of Telegram's.
func withTelegram(t *testing.T, servers ...*fixture) telegram {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range servers {
		f.backups.SetProofKey(pub)
		f.backups.SetBotID(proofBot)
	}
	return telegram{priv}
}

// copied is a community with a sale, copied to the backup, with Clara as the
// rescuer.
func copied(t *testing.T) (*twoServers, telegram) {
	t.Helper()
	s := newTwoServers(t)
	s.lived()
	s.connect()
	s.rescueKey(tgBoris)
	s.main.expect(s.main.do("PUT", s.main.path("/rescuers/%d", s.main.uid[tgClara]), s.main.tok[tgBoris], nil), 204)
	s.copy()
	eq(t, "copied", s.problem(), "")
	return s, withTelegram(t, s.main, s.backup)
}

func keptBy(f *fixture, tg int64) []keptJSON {
	f.t.Helper()
	var out struct{ Kept []keptJSON }
	f.expect(f.do("GET", "/kept", f.tok[tg], nil), 200).decode(f.t, &out)
	return out.Kept
}

func (s *twoServers) lead(tg telegram, f *fixture, who int64) int64 {
	s.main.t.Helper()
	k := keptBy(f, who)[0]
	var out struct {
		CommunityID int64 `json:"community_id"`
	}
	f.expect(f.do("POST", fmt.Sprintf("/kept/%d/lead", k.ID), f.tok[who], map[string]string{"init_data": tg.launch(who, k.LeadParam, f.clock.Now())}), 200).decode(s.main.t, &out)
	return out.CommunityID
}

// outage: the main server was last seen three hours ago.
func (s *twoServers) outage() {
	now := s.main.clock.Now()
	s.main.sql(`INSERT INTO server_uptime (started_at, seen_at) VALUES ($1, $2)`, now.Add(-24*time.Hour), now.Add(-3*time.Hour))
}

func (f *fixture) greet() {
	f.t.Helper()
	if err := f.backups.GreetAll(f.t.Context()); err != nil {
		f.t.Fatal(err)
	}
}

type movedResp struct {
	Server   *serverJSON
	Uncopied []uncopiedJSON
}

func (s *twoServers) movedTo(who int64) movedResp {
	s.main.t.Helper()
	var m movedResp
	s.main.expect(s.main.do("GET", s.main.path("/moved"), s.main.tok[who], nil), 200).decode(s.main.t, &m)
	return m
}

func TestSwitchAfterAnOutage(t *testing.T) {
	s, tg := copied(t)
	m, b := s.main, s.backup

	// Written after the last copy.
	m.clock.Advance(time.Minute)
	m.sql(`UPDATE listings SET updated_at = now() + interval '1 hour'`)
	m.sql(`UPDATE deals SET created_at = now() - interval '1 hour', closed_at = now() - interval '1 hour', seller_confirmed_at = NULL, buyer_confirmed_at = NULL`)
	s.outage()
	b.sql(`UPDATE servers SET url = 'http://127.0.0.1:1'`) // the main server is down

	eq(t, "what others see", len(keptBy(b, tgEmma)), 0)
	member := keptBy(b, tgAnna)[0]
	eq(t, "a member", []any{member.Community, member.CanLead}, []any{"Book Club", false})
	id := s.lead(tg, b, tgBoris)

	var c community
	b.expect(b.do("GET", fmt.Sprintf("/communities/%d", id), b.tok[tgBoris], nil), 200).decode(t, &c)
	eq(t, "community on the new server", []any{c.Title, c.MemberCount, c.Membership.Role}, []any{"Book Club", 3, "owner"})
	var j struct{ Intact bool }
	b.expect(b.do("GET", fmt.Sprintf("/communities/%d/journal", id), b.tok[tgClara], nil), 200).decode(t, &j)
	var rs struct{ Rescuers []rescuerJSON }
	b.expect(b.do("GET", fmt.Sprintf("/communities/%d/rescuers", id), b.tok[tgClara], nil), 200).decode(t, &rs)
	eq(t, "rescuers came along", len(rs.Rescuers), 2)
	b.expect(b.do("POST", fmt.Sprintf("/communities/%d/invites", id), b.tok[tgBoris], map[string]any{}), 201)

	// The old one returns, hears about it from the backup, and gives way.
	eq(t, "before it hears", s.movedTo(tgBoris).Server, (*serverJSON)(nil))
	m.greet()
	moved := s.movedTo(tgBoris)
	if moved.Server == nil || moved.Server.URL != b.origin {
		t.Fatalf("moved to %+v", moved.Server)
	}
	eq(t, "changes to repeat", moved.Uncopied, []uncopiedJSON{{Kind: "listing", ID: moved.Uncopied[0].ID, Title: "Oak table", Count: 1}})
	eq(t, "somebody else's", len(s.movedTo(tgAnna).Uncopied), 0)

	// Read-only, whichever way one tries.
	listing := moved.Uncopied[0].ID
	conv := column[int64](m.testAPI, `SELECT id FROM conversations`)[0]
	deal := column[int64](m.testAPI, `SELECT id FROM deals`)[0]
	for _, w := range []struct {
		method, path string
		who          int64
		body         any
	}{
		{"PATCH", m.path(""), tgBoris, map[string]string{"title": "New"}},
		{"POST", m.path("/invites"), tgBoris, map[string]any{}},
		{"PATCH", m.path("/members/%d", m.uid[tgAnna]), tgBoris, map[string]string{"role": "moderator"}},
		{"POST", fmt.Sprintf("/conversations/%d/messages", conv), tgClara, map[string]string{"body": "hello"}},
		{"POST", fmt.Sprintf("/deals/%d/review", deal), tgClara, map[string]any{"positive": true, "text": "ok"}},
	} {
		if r := m.do(w.method, w.path, m.tok[w.who], w.body); r.status != 409 || r.errorCode(t) != CodeMoved {
			t.Errorf("%s %s: %d %s", w.method, w.path, r.status, r.body)
		}
	}
	if _, err := m.db.Pool.Exec(t.Context(), `UPDATE listings SET title = 'x' WHERE id = $1`, listing); err == nil {
		t.Error("a listing of a moved community can be changed")
	}
	m.expect(m.do("GET", fmt.Sprintf("/conversations/%d/messages", conv), m.tok[tgBoris], nil), 200)
	if err := m.backups.CopyAll(t.Context()); err != nil {
		t.Fatal(err)
	}

	// Nobody can sign in to the backup with what it passed on.
	for _, raw := range column[string](m.testAPI, `SELECT lead::text FROM communities WHERE lead IS NOT NULL`) {
		if strings.Contains(raw, "secret-hash") {
			t.Error("the proof contains the sign-in hash")
		}
	}
}

func TestSwitchOfALiveServerNeedsConsent(t *testing.T) {
	for _, accept := range []bool{false, true} {
		t.Run(fmt.Sprint("accept ", accept), func(t *testing.T) {
			s, tg := copied(t)
			m, b := s.main, s.backup
			// Running all along; a restart just now does not count as an outage.
			now := m.clock.Now()
			m.sql(`INSERT INTO server_uptime (started_at, seen_at) VALUES ($1, $2)`, now.Add(-24*time.Hour), now.Add(-2*time.Minute))

			id := s.lead(tg, b, tgClara) // the rescuer
			eq(t, "still here", s.movedTo(tgBoris).Server, (*serverJSON)(nil))
			claim := m.path("/lead-claim")
			var c struct {
				Server  serverJSON
				By      string
				ByOwner bool `json:"by_owner"`
			}
			m.expect(m.do("GET", claim, m.tok[tgBoris], nil), 200).decode(t, &c)
			eq(t, "claim", []any{c.Server.URL, c.By, c.ByOwner}, []any{b.origin, "Clara", false})
			m.greet()
			b.greet()
			eq(t, "the owner is asked once", column[int64](m.testAPI, `SELECT count(*) FROM outbox WHERE payload->>'template' = 'lead_claim'`)[0], int64(1))

			yes := map[string]bool{"accept": accept}
			m.expect(m.do("GET", claim, m.tok[tgClara], nil), 403)
			m.expect(m.do("POST", claim, m.tok[tgClara], yes), 403)
			m.expect(m.do("POST", claim, m.tok[tgAnna], yes), 403) // the instance admin
			m.expect(m.do("POST", claim, m.tok[tgEmma], yes), 404)
			m.expect(m.do("POST", claim, m.tok[tgBoris], map[string]any{}), 422)
			m.expect(m.do("POST", claim, m.tok[tgBoris], yes), 204)
			m.expect(m.do("POST", claim, m.tok[tgBoris], yes), 404)
			m.expect(m.do("GET", claim, m.tok[tgBoris], nil), 204)
			m.expect(m.do("GET", claim, m.tok[tgClara], nil), 403)
			m.expect(m.do("GET", claim, m.tok[tgEmma], nil), 404) // not a member
			b.greet()
			m.greet()

			var onBackup community
			b.expect(b.do("GET", fmt.Sprintf("/communities/%d", id), b.tok[tgBoris], nil), 200).decode(t, &onBackup)
			eq(t, "main moved, backup stepped down", []bool{s.movedTo(tgBoris).Server != nil, onBackup.Moved}, []bool{accept, !accept})
			if !accept {
				eq(t, "no longer a backup", len(s.list(tgClara)), 0)
				m.expect(m.do("POST", m.path("/invites"), m.tok[tgBoris], map[string]any{}), 201)
			}
		})
	}
}

func TestSwitchNeedsTheRightProof(t *testing.T) {
	s, tg := copied(t)
	b := s.backup
	k := keptBy(b, tgBoris)[0]
	path := fmt.Sprintf("/kept/%d/lead", k.ID)
	now := b.clock.Now()
	_, forger, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		what string
		who  int64
		data string
		want int
	}{
		{"a member", tgAnna, tg.launch(tgAnna, k.LeadParam, now), 403},
		{"the backup's admin, not a member", tgFyodor, tg.launch(tgFyodor, k.LeadParam, now), 404},
		{"the owner's launch used by somebody else", tgClara, tg.launch(tgBoris, k.LeadParam, now), 422},
		{"an ordinary launch", tgBoris, tg.launch(tgBoris, "", now), 422},
		{"an old launch", tgBoris, tg.launch(tgBoris, k.LeadParam, now.Add(-11*time.Minute)), 422},
		{"a forged signature", tgBoris, telegram{forger}.launch(tgBoris, k.LeadParam, now), 422},
		{"nothing", tgBoris, "", 422},
	} {
		if r := b.do("POST", path, b.tok[c.who], map[string]string{"init_data": c.data}); r.status != c.want {
			t.Errorf("%s: %d %s, want %d", c.what, r.status, r.body, c.want)
		}
	}
	b.expect(b.do("POST", path, "", map[string]string{}), 401)

	// The backup's admin edits their own database: others still do not believe it.
	s.outage()
	_, card, err := b.backups.Self(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	uid := column[string](s.main.testAPI, `SELECT uid::text FROM communities WHERE id = ?`, s.main.cid)[0]
	for what, data := range map[string]string{
		"a member's launch":            tg.launch(tgAnna, k.LeadParam, now),
		"a forged one":                 telegram{forger}.launch(tgBoris, k.LeadParam, now),
		"the owner's for another term": tg.launch(tgBoris, "lead_something", now),
	} {
		lead, err := json.Marshal(map[string]any{"community": uid, "term": 1, "server": card, "bot_id": proofBot, "init_data": data})
		if err != nil {
			t.Fatal(err)
		}
		b.sql(`UPDATE backup_links SET lead = $1, term = 1`, string(lead))
		b.greet()
		if s.movedTo(tgBoris).Server != nil {
			t.Fatalf("the main server believed %s", what)
		}
	}
}

func TestOwnersSwitchOutranksARescuers(t *testing.T) {
	s, tg := copied(t)
	m, b := s.main, s.backup
	third := newFixture(t, "members")
	third.backups.SetProofKey(tg.key.Public().(ed25519.PublicKey))
	third.backups.SetBotID(proofBot)
	other := &twoServers{main: m, backup: third}
	other.connect()
	m.clock.Advance(2 * time.Hour)
	b.clock.Advance(2 * time.Hour)
	third.clock.Advance(2 * time.Hour)
	s.copy()
	s.outage()

	s.lead(tg, b, tgClara)
	if to := s.movedTo(tgBoris).Server; to == nil || to.URL != b.origin {
		t.Fatalf("after the rescuer's: %+v", to)
	}
	// The third server had not heard of it.
	other.lead(tg, third, tgBoris)
	if to := s.movedTo(tgBoris).Server; to == nil || to.URL != third.origin {
		t.Fatalf("after the owner's: %+v", to)
	}
	b.greet() // hears from the old main server, and was alive, so it asks
	b.expect(b.do("GET", fmt.Sprintf("/communities/%d/lead-claim", column[int64](b.testAPI, `SELECT id FROM communities WHERE slug = 'book-club'`)[0]), b.tok[tgBoris], nil), 200)
}
