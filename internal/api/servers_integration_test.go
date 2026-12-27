//go:build integration

package api

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/maniack/gorage/internal/app"
	"github.com/maniack/gorage/internal/federation"
)

func (f *fixture) servers(tg int64) []knownServerJSON {
	f.t.Helper()
	var out struct{ Servers []knownServerJSON }
	f.expect(f.do("GET", "/servers", f.tok[tg], nil), 200).decode(f.t, &out)
	return out.Servers
}

func (f *fixture) urls(tg int64) []string {
	f.t.Helper()
	urls := []string{}
	for _, s := range f.servers(tg) {
		urls = append(urls, s.URL)
	}
	return urls
}

func (f *fixture) introduce(admin int64, on bool) {
	f.t.Helper()
	f.expect(f.do("PUT", "/server/introduce", f.tok[admin], map[string]bool{"introduce": on}), 204)
}

func (f *fixture) announce() {
	f.t.Helper()
	if err := f.backups.Announce(f.t.Context()); err != nil {
		f.t.Fatal(err)
	}
}

// movesTo puts a server's database behind a new address.
func (f *fixture) movesTo(name string) {
	f.t.Helper()
	srv := httptest.NewUnstartedServer(nil)
	f.t.Cleanup(srv.Close)
	f.origin = "http://" + srv.Listener.Addr().String()
	f.backups = app.NewBackups(f.db, f.blobs, federation.NewClient(true), app.ServerConfig{Name: name, URL: f.origin}, f.deps.Logger)
	f.backups.SetClock(f.clock.Now)
	f.deps.Backups = f.backups
	srv.Config.Handler = NewRouter(f.deps)
	srv.Start()
	f.url = srv.URL + "/api/v1"
}

// threeServers: Bob's and Carol's servers are both connected with Alice's and
// do not know each other.
func threeServers(t *testing.T) (alice, bob, carol *fixture) {
	t.Helper()
	s := newTwoServers(t)
	s.connect()
	carol = newFixture(t, "members")
	(&twoServers{main: s.main, backup: carol}).connect()
	return s.main, s.backup, carol
}

// The case of FEDERATION §6: Alice's server is gone, Bob's has moved, and
// Dave finds it through Carol's.
func TestFindAMovedServerThroughAnother(t *testing.T) {
	alice, bob, carol := threeServers(t)
	eq(t, "nobody has agreed yet", carol.urls(tgEmma), []string{})
	for _, f := range []*fixture{bob, carol} {
		f.introduce(tgFyodor, true)
		f.announce()
	}
	carol.greet()
	bob.greet()
	eq(t, "introduced by Alice's", carol.urls(tgEmma), []string{bob.origin})
	eq(t, "and the other way round", bob.urls(tgEmma), []string{carol.origin})
	if s := carol.servers(tgFyodor); len(s) != 2 {
		t.Errorf("the admin sees %+v", s)
	}
	if s := carol.servers(tgEmma)[0]; s.Key != "" || s.IntroducedBy != "" {
		t.Errorf("a member sees admin's details: %+v", s)
	}

	for _, f := range []*fixture{bob, carol} {
		f.sql(`UPDATE servers SET url = 'http://127.0.0.1:1' WHERE url = $1`, alice.origin) // it is down
	}
	before := bob.origin
	bob.movesTo("Bob's server")
	bob.announce()
	got := carol.servers(tgEmma)
	if len(got) != 1 {
		t.Fatalf("known servers: %+v", got)
	}
	eq(t, "Dave finds it", []any{got[0].Name, got[0].URL, got[0].Former}, []any{"Bob's server", bob.origin, []string{before}})
}

func TestIntroductionsNeedConsent(t *testing.T) {
	alice, bob, carol := threeServers(t)
	yes := map[string]bool{"introduce": true}
	bob.expect(bob.do("PUT", "/server/introduce", bob.tok[tgEmma], yes), 403)
	bob.expect(bob.do("PUT", "/server/introduce", "", yes), 401)
	bob.expect(bob.do("PUT", "/server/introduce", bob.tok[tgFyodor], map[string]any{}), 422)
	bob.expect(bob.do("GET", "/servers", "", nil), 401)

	carol.introduce(tgFyodor, true)
	carol.announce()
	bob.greet()
	carol.greet()
	eq(t, "Bob's did not agree", carol.urls(tgEmma), []string{})
	eq(t, "but learns of Carol's", bob.urls(tgEmma), []string{carol.origin})
	bob.greet() // does not show itself to Carol's
	eq(t, "Carol's admin", len(carol.servers(tgFyodor)), 1)

	bob.introduce(tgFyodor, true)
	bob.announce()
	carol.greet()
	eq(t, "Bob's agreed", carol.urls(tgEmma), []string{bob.origin})
	bob.introduce(tgFyodor, false)
	bob.announce()
	eq(t, "and changed their mind", [][]string{carol.urls(tgEmma), alice.urls(tgEmma)}, [][]string{{}, {carol.origin}})
}

func TestBlockAndForgetServers(t *testing.T) {
	alice, bob, carol := threeServers(t)
	for _, f := range []*fixture{bob, carol} {
		f.introduce(tgFyodor, true)
		f.announce()
	}
	carol.greet()
	keys := map[string]string{}
	for _, s := range carol.servers(tgFyodor) {
		keys[s.URL] = s.Key
	}
	bobs := keys[bob.origin]
	block := func(key string) string { return "/servers/" + key + "/block" }
	carol.expect(carol.do("PUT", block(keys[bob.origin]), carol.tok[tgEmma], nil), 403)
	carol.expect(carol.do("PUT", block("ff"), carol.tok[tgFyodor], nil), 404)
	carol.expect(carol.do("PUT", block("zz"), carol.tok[tgFyodor], nil), 404)
	carol.expect(carol.do("PUT", block(keys[alice.origin]), carol.tok[tgFyodor], nil), 409) // connected
	carol.expect(carol.do("PUT", block(keys[bob.origin]), carol.tok[tgFyodor], nil), 204)
	eq(t, "hidden", carol.urls(tgEmma), []string{})

	bob.greet()
	bob.movesTo("Bob again")
	bob.announce()
	carol.greet()
	eq(t, "does not come back", carol.urls(tgEmma), []string{})
	carol.expect(carol.do("DELETE", block(bobs), carol.tok[tgFyodor], nil), 204)
	carol.greet()
	eq(t, "unblocked", carol.urls(tgEmma), []string{bob.origin})

	carol.clock.Advance(91 * 24 * time.Hour)
	if err := carol.backups.Cleanup(t.Context()); err != nil {
		t.Fatal(err)
	}
	// The sessions have expired by now, so look in the table: only the
	// connected server is left.
	eq(t, "after 90 days of silence", column[string](carol.testAPI, `SELECT url FROM servers`), []string{alice.origin})
}

// A card that somebody passes on must be answered for by its own server.
func TestIntroductionsAreChecked(t *testing.T) {
	alice, bob, carol := threeServers(t)
	carol.introduce(tgFyodor, true)
	carol.announce()
	// Alice's server hands out Carol's card with an address of its own choice.
	alice.sql(`UPDATE servers SET card = jsonb_set(card, '{signature}', '"AAAA"') WHERE url = $1`, carol.origin)
	bob.greet()
	eq(t, "a forged card", bob.urls(tgEmma), []string{})
}
