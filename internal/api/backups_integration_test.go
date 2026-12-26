//go:build integration

package api

import (
	"crypto/ed25519"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/maniack/gorage/internal/app"
	"github.com/maniack/gorage/internal/federation"
)

// twoServers: Boris owns a community on the main server, where Anna is the
// admin; on the backup server Fyodor is the admin.
type twoServers struct {
	main, backup *fixture
	maple        int64 // another community on main, Anna's own
}

func newTwoServers(t *testing.T) *twoServers {
	t.Helper()
	s := &twoServers{main: newFixture(t, "members"), backup: newFixture(t, "members")}
	// Admins create communities; this one's owner is no admin (any more).
	var c community
	s.main.expect(s.main.do("POST", "/communities", s.main.tok[tgAnna], map[string]string{"slug": "book-club", "title": "Book Club", "invite_policy": "members"}), 201).decode(t, &c)
	s.maple, s.main.cid = s.main.cid, c.ID
	s.main.invitedBy(tgAnna, tgBoris)
	if err := s.main.db.Gorm.WithContext(t.Context()).Exec(`UPDATE memberships SET role = CASE WHEN user_id = ? THEN 'owner' ELSE 'member' END, invited_by = NULL WHERE community_id = ?`,
		s.main.uid[tgBoris], c.ID).Error; err != nil {
		t.Fatal(err)
	}
	s.main.invitedBy(tgBoris, tgClara)
	return s
}

func (s *twoServers) list(tg int64) []backupJSON {
	s.main.t.Helper()
	var out struct{ Backups []backupJSON }
	s.main.expect(s.main.do("GET", s.main.path("/backups"), s.main.tok[tg], nil), 200).decode(s.main.t, &out)
	return out.Backups
}

func (s *twoServers) kept() []string {
	s.main.t.Helper()
	var out struct{ Kept []backupJSON }
	s.backup.expect(s.backup.do("GET", "/server/backups", s.backup.tok[tgFyodor], nil), 200).decode(s.main.t, &out)
	var st []string
	for _, b := range out.Kept {
		st = append(st, b.Community+" "+b.Status)
	}
	return st
}

// approved makes a request that the admin has allowed.
func (s *twoServers) approved() int64 {
	s.main.t.Helper()
	var b backupJSON
	s.main.expect(s.main.do("POST", s.main.path("/backups"), s.main.tok[tgBoris], nil), 201).decode(s.main.t, &b)
	s.main.expect(s.main.do("POST", fmt.Sprintf("/backups/%d/approve", b.ID), s.main.tok[tgAnna], nil), 200)
	return b.ID
}

func (s *twoServers) code(id int64) string {
	s.main.t.Helper()
	var out struct{ Code string }
	s.main.expect(s.main.do("POST", fmt.Sprintf("/backups/%d/code", id), s.main.tok[tgBoris], nil), 201).decode(s.main.t, &out)
	return out.Code
}

func (s *twoServers) accept(code string, accept bool) response {
	s.main.t.Helper()
	return s.backup.do("POST", "/server/backups", s.backup.tok[tgFyodor], map[string]any{"code": code, "accept": accept})
}

func (s *twoServers) confirm(id int64, reply string) response {
	s.main.t.Helper()
	return s.main.do("POST", fmt.Sprintf("/backups/%d/confirm", id), s.main.tok[tgBoris], map[string]string{"reply_code": reply})
}

func (s *twoServers) connect() int64 {
	s.main.t.Helper()
	id := s.approved()
	var o struct {
		ReplyCode string `json:"reply_code"`
	}
	s.backup.expect(s.accept(s.code(id), true), 200).decode(s.main.t, &o)
	s.main.expect(s.confirm(id, o.ReplyCode), 200)
	return id
}

func eq(t *testing.T, what string, got, want any) {
	t.Helper()
	if d := cmp.Diff(want, got); d != "" {
		t.Errorf("%s (-want +got):\n%s", what, d)
	}
}

func TestConnectBackupServer(t *testing.T) {
	s := newTwoServers(t)
	m, b := s.main, s.backup

	var req backupJSON
	m.expect(m.do("POST", m.path("/backups"), m.tok[tgBoris], nil), 201).decode(t, &req)
	eq(t, "status after asking", req.Status, "requested")
	m.expect(m.do("POST", m.path("/backups"), m.tok[tgBoris], nil), 409)
	// No code before the admin agrees.
	m.expect(m.do("POST", fmt.Sprintf("/backups/%d/code", req.ID), m.tok[tgBoris], nil), 409)
	m.expect(m.do("POST", fmt.Sprintf("/backups/%d/approve", req.ID), m.tok[tgAnna], nil), 200)

	code := s.code(req.ID)
	var o struct {
		Community string     `json:"community"`
		Members   int        `json:"members"`
		Server    serverJSON `json:"server"`
		ReplyCode string     `json:"reply_code"`
	}
	b.expect(s.accept(code, false), 200).decode(t, &o)
	eq(t, "offer", []any{o.Community, o.Members, o.Server.URL, o.ReplyCode}, []any{"Book Club", 3, m.origin, ""})
	eq(t, "looking changes nothing", s.kept(), []string(nil))

	b.expect(s.accept(code, true), 200).decode(t, &o)
	eq(t, "kept after accepting", s.kept(), []string{"Book Club accepted"})
	eq(t, "members do not see it yet", len(s.list(tgClara)), 0)
	// The answer may have been lost on the way: the same server may repeat.
	b.expect(s.accept(code, true), 200)
	eq(t, "kept after repeating", s.kept(), []string{"Book Club accepted"})

	// The hourly greeting before the owner confirms changes nothing.
	if err := b.backups.GreetAll(t.Context()); err != nil {
		t.Fatal(err)
	}
	eq(t, "kept after a greeting", s.kept(), []string{"Book Club accepted"})

	wrong := s.confirm(req.ID, "AAAA-AAAA-AAAA-AAAA")
	m.expect(wrong, 422)
	m.expect(s.confirm(req.ID, " "+strings.ToLower(o.ReplyCode)+" "), 200)
	eq(t, "kept after confirming", s.kept(), []string{"Book Club connected"})
	seen := s.list(tgClara)
	if len(seen) != 1 || seen[0].Status != "connected" || seen[0].Server == nil || seen[0].Server.URL != b.origin {
		t.Errorf("members see %+v", seen)
	}
	// The code is spent.
	eq(t, "used code", s.accept(code, true).errorCode(t), CodeValidation)
}

func TestBackupPermissions(t *testing.T) {
	s := newTwoServers(t)
	m, b := s.main, s.backup
	path := func(id int64, action string) string { return fmt.Sprintf("/backups/%d%s", id, action) }

	m.expect(m.do("POST", m.path("/backups"), "", nil), 401)
	m.expect(m.do("POST", m.path("/backups"), m.tok[tgClara], nil), 403)
	m.expect(m.do("POST", m.path("/backups"), m.tok[tgAnna], nil), 403) // the admin is not the owner
	m.expect(m.do("GET", m.path("/backups"), m.tok[tgEmma], nil), 404)

	// An owner who is the admin has nobody to ask.
	var own backupJSON
	m.expect(m.do("POST", fmt.Sprintf("/communities/%d/backups", s.maple), m.tok[tgAnna], nil), 201).decode(t, &own)
	eq(t, "the admin's own request", own.Status, "approved")

	id := s.approved()
	for _, c := range []struct {
		method, action string
		tg             int64
		want           int
	}{
		{"POST", "/approve", tgClara, 403}, {"POST", "/approve", tgBoris, 403},
		{"POST", "/code", tgClara, 403}, {"POST", "/code", tgAnna, 403},
		{"POST", "/confirm", tgClara, 403}, {"DELETE", "", tgClara, 403},
	} {
		if got := m.do(c.method, path(id, c.action), m.tok[c.tg], map[string]string{}); got.status != c.want {
			t.Errorf("%s %s by %d: status %d, want %d", c.method, c.action, c.tg, got.status, c.want)
		}
	}
	m.expect(m.do("POST", path(999, "/code"), m.tok[tgBoris], nil), 404)
	m.expect(m.do("POST", path(999, "/approve"), m.tok[tgAnna], nil), 404)
	m.expect(m.do("GET", "/server/backups", m.tok[tgBoris], nil), 403)
	b.expect(b.do("POST", "/server/backups", b.tok[tgBoris], map[string]any{"code": s.code(id)}), 403)

	// On the backup server the link is only its admin's business.
	s.backup.expect(s.accept(s.code(id), true), 200)
	b.expect(b.do("DELETE", path(1, ""), b.tok[tgBoris], nil), 404)
}

func TestPairingCodes(t *testing.T) {
	s := newTwoServers(t)
	m := s.main
	id := s.approved()
	refused := func(what string, r response) {
		t.Helper()
		if r.status != 422 || r.errorCode(t) != CodeValidation {
			t.Errorf("%s: %d %s", what, r.status, r.body)
		}
	}
	refused("garbage", s.accept("gorage1.nonsense", true))
	old := s.code(id)
	current := s.code(id)
	refused("replaced code", s.accept(old, true))
	refused("own code", m.do("POST", "/server/backups", m.tok[tgAnna], map[string]any{"code": current, "accept": true}))

	inv, err := federation.ParseInvitation(current)
	if err != nil {
		t.Fatal(err)
	}
	other := inv
	other.Key = make(ed25519.PublicKey, ed25519.PublicKeySize)
	if r := s.accept(other.String(), true); r.status != 502 || r.errorCode(t) != CodeServerUnreachable {
		t.Errorf("a server with another key: %d %s", r.status, r.body)
	}

	m.clock.Advance(app.PairingTTL)
	refused("expired code", s.accept(current, true))
	eq(t, "nothing is kept", s.kept(), []string(nil))

	// Somebody else got the code first: the owner sees that the reply code
	// differs, and a new code locks the stranger out.
	thief := newFixture(t, "members")
	stolen := s.code(id)
	thief.expect(thief.do("POST", "/server/backups", thief.tok[tgFyodor], map[string]any{"code": stolen, "accept": true}), 200)
	refused("code taken by another server", s.accept(stolen, true))
	var o struct {
		ReplyCode string `json:"reply_code"`
	}
	fresh := s.code(id)
	s.backup.expect(s.accept(fresh, true), 200).decode(t, &o)
	m.expect(s.confirm(id, o.ReplyCode), 200)
	if err := thief.backups.GreetAll(t.Context()); err != nil {
		t.Fatal(err)
	}
	var kept struct{ Kept []backupJSON }
	thief.expect(thief.do("GET", "/server/backups", thief.tok[tgFyodor], nil), 200).decode(t, &kept)
	eq(t, "the stranger's link", kept.Kept[0].Status, "disconnected")
}

func TestDisconnectBackup(t *testing.T) {
	s := newTwoServers(t)
	id := s.connect()
	s.main.expect(s.main.do("DELETE", fmt.Sprintf("/backups/%d", id), s.main.tok[tgBoris], nil), 204)
	eq(t, "after the owner disconnects", s.kept(), []string{"Book Club disconnected"})
	eq(t, "members", len(s.list(tgClara)), 0)

	// Again, and now the backup's admin leaves.
	s.connect()
	eq(t, "connected again", s.kept(), []string{"Book Club disconnected", "Book Club connected"})
	s.backup.expect(s.backup.do("DELETE", "/backups/2", s.backup.tok[tgFyodor], nil), 204)
	eq(t, "members after the backup left", len(s.list(tgClara)), 0)
}

func TestBackupServerMoves(t *testing.T) {
	s := newTwoServers(t)
	s.connect()

	// The same database behind a new address.
	srv := httptest.NewUnstartedServer(nil)
	t.Cleanup(srv.Close)
	origin := "http://" + srv.Listener.Addr().String()
	moved := app.NewBackups(s.backup.db, s.backup.blobs, federation.NewClient(true), app.ServerConfig{Name: "Bob's server", URL: origin}, s.backup.deps.Logger)
	deps := s.backup.deps
	deps.Backups = moved
	srv.Config.Handler = NewRouter(deps)

	// It says where it is before it answers there: not believed.
	stopped := httptest.NewUnstartedServer(nil)
	nowhere := "http://" + stopped.Listener.Addr().String()
	stopped.Close()
	liar := app.NewBackups(s.backup.db, s.backup.blobs, federation.NewClient(true), app.ServerConfig{URL: nowhere}, s.backup.deps.Logger)
	if err := liar.GreetAll(t.Context()); err != nil {
		t.Fatal(err)
	}
	eq(t, "address after an unproven move", s.list(tgClara)[0].Server.URL, s.backup.origin)

	srv.Start()
	if err := moved.GreetAll(t.Context()); err != nil {
		t.Fatal(err)
	}
	eq(t, "address after the move", *s.list(tgClara)[0].Server, serverJSON{Name: "Bob's server", URL: origin})
	eq(t, "still connected", s.kept(), []string{"Book Club connected"})
}

func TestServerEndpointsNeedASignature(t *testing.T) {
	s := newTwoServers(t)
	for _, path := range []string{app.PathCard, app.PathPair, app.PathHello, app.PathCopy} {
		req, err := http.NewRequestWithContext(t.Context(), "POST", s.main.origin+path, strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+s.main.tok[tgAnna])
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if err := resp.Body.Close(); err != nil {
			t.Fatal(err)
		}
		eq(t, path, resp.StatusCode, 401)
	}

	// Properly signed, but by a server nobody knows.
	_, stranger, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	key, _, err := s.main.backups.Self(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var out any
	err = federation.NewClient(true).Post(t.Context(), stranger, s.main.origin, key.Public().(ed25519.PublicKey), app.PathHello, map[string]any{}, &out)
	if err == nil || !strings.Contains(err.Error(), "403") {
		t.Errorf("a stranger's hello: %v", err)
	}
}
