//go:build integration

package api

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"filippo.io/age"

	"github.com/maniack/gorage/internal/app"
	"github.com/maniack/gorage/internal/federation"
	"github.com/maniack/gorage/internal/portable"
	"github.com/maniack/gorage/internal/store"
)

// Everything in the community that the backup must not be able to read.
var secrets = []string{"Oak table", "a scratch on the left", "meet at the back door", "wonderful buyer", "43217.89", "Clara", "Boris", "clara", "rude in the chat", "JPEG-OF-A-TABLE"}

func (a *testAPI) sql(query string, args ...any) {
	a.t.Helper()
	if _, err := a.db.Pool.Exec(a.t.Context(), query, args...); err != nil {
		a.t.Fatalf("%s: %v", query, err)
	}
}

// lived fills Boris's community: a sale to Clara, with everything around it.
func (s *twoServers) lived() {
	m := s.main
	m.t.Helper()
	boris, clara := m.uid[tgBoris], m.uid[tgClara]
	m.sql(`INSERT INTO listings (seller_id, title, description, category, condition, price_type, price_amount, currency, visibility, status) VALUES ($1, 'Oak table', 'a scratch on the left', 'furniture', 'good', 'fixed', 43217.89, 'EUR', 'communities', 'sold')`, boris)
	m.sql(`INSERT INTO listing_communities (listing_id, community_id) SELECT id, $1 FROM listings`, m.cid)
	m.sql(`INSERT INTO listing_photos (listing_id, position, blob_key, width, height, phash, had_exif) SELECT id, 0, 'photos/table', 10, 10, 1, false FROM listings`)
	m.sql(`INSERT INTO conversations (listing_id, buyer_id) SELECT id, $1 FROM listings`, clara)
	m.sql(`INSERT INTO messages (conversation_id, author_id, body) SELECT id, $1, 'meet at the back door' FROM conversations`, clara)
	m.sql(`INSERT INTO deals (listing_id, buyer_id, agreed_price, currency, status, closed_at, seller_confirmed_at, buyer_confirmed_at) SELECT id, $1, 43217.89, 'EUR', 'completed', now(), now(), now() FROM listings`, clara)
	m.sql(`INSERT INTO reviews (deal_id, author_id, target_id, positive, text) SELECT id, $1, $2, true, 'wonderful buyer' FROM deals`, boris, clara)
	m.sql(`INSERT INTO reports (reporter_id, target_type, target_id, community_id, reason) VALUES ($1, 'user', $2, $3, 'rude in the chat')`, clara, m.uid[tgAnna], m.cid)
	for _, size := range []string{"full", "thumb"} {
		if err := m.blobs.Put(m.t.Context(), "photos/table/"+size+".jpg", []byte("JPEG-OF-A-TABLE")); err != nil {
			m.t.Fatal(err)
		}
	}
}

func (s *twoServers) rescueKey(tg int64) *age.HybridIdentity {
	s.main.t.Helper()
	k, err := age.GenerateHybridIdentity()
	if err != nil {
		s.main.t.Fatal(err)
	}
	s.main.expect(s.main.do("PUT", s.main.path("/rescue-key"), s.main.tok[tg], map[string]string{"public_key": k.Recipient().String()}), 204)
	return k
}

func (s *twoServers) copy() {
	s.main.t.Helper()
	if err := s.main.backups.CopyAll(s.main.t.Context()); err != nil {
		s.main.t.Fatal(err)
	}
}

func (s *twoServers) problem() string {
	s.main.t.Helper()
	for _, b := range s.list(tgBoris) {
		if b.Status == "connected" {
			if b.CopyProblem != nil {
				return *b.CopyProblem
			}
			if b.CopiedAt == nil {
				return "never copied"
			}
			return ""
		}
	}
	return "not connected"
}

func column[T any](a *testAPI, query string, args ...any) []T {
	a.t.Helper()
	var out []T
	if err := a.db.Gorm.WithContext(a.t.Context()).Raw(query, args...).Scan(&out).Error; err != nil {
		a.t.Fatal(err)
	}
	return out
}

func (s *twoServers) item(name string) []byte {
	b := s.backup
	b.t.Helper()
	keys := column[string](b.testAPI, `SELECT blob_key FROM backup_items WHERE name = ? AND replaced_at IS NULL`, name)
	if len(keys) != 1 {
		b.t.Fatalf("%d current versions of %s", len(keys), name)
	}
	r, _, err := b.blobs.Open(b.t.Context(), keys[0])
	if err != nil {
		b.t.Fatal(err)
	}
	defer r.Close()
	data, err := io.ReadAll(r)
	if err != nil {
		b.t.Fatal(err)
	}
	return data
}

// unseal opens an item the way the owner would, on their own computer.
func (s *twoServers) unseal(name string, k *age.HybridIdentity, dst any) {
	s.main.t.Helper()
	key, _, err := s.main.backups.Self(s.main.t.Context())
	if err != nil {
		s.main.t.Fatal(err)
	}
	community := column[string](s.main.testAPI, `SELECT uid::text FROM communities WHERE id = ?`, s.main.cid)[0]
	opened, err := portable.OpenItem(name, s.item(name), k)
	if err != nil {
		s.main.t.Fatal(err)
	}
	data, _, err := portable.CheckOpened(community, name, opened, key.Public().(ed25519.PublicKey))
	if err != nil {
		s.main.t.Fatal(err)
	}
	if b, ok := dst.(*[]byte); ok {
		*b = data
	} else if err := json.Unmarshal(data, dst); err != nil {
		s.main.t.Fatal(err)
	}
}

func (s *twoServers) personUID(tg int64) string {
	return column[string](s.main.testAPI, `SELECT uid::text FROM users WHERE tg_id = ?`, tg)[0]
}

func (s *twoServers) versions() int {
	return int(column[int64](s.backup.testAPI, `SELECT count(*) FROM backup_items`)[0])
}

func TestBackupCopyIsLockedAndComplete(t *testing.T) {
	s := newTwoServers(t)
	s.lived()
	s.connect()
	s.copy()
	eq(t, "without a rescue key", s.problem(), "no_keys")
	eq(t, "items without a key", s.versions(), 0)

	k := s.rescueKey(tgBoris)
	s.copy()
	eq(t, "problem", s.problem(), "")

	// What the backup's admin can find: every row of every table, and every file.
	var seen strings.Builder
	for _, table := range column[string](s.backup.testAPI, `SELECT table_name FROM information_schema.tables WHERE table_schema = 'public' AND table_name <> 'users'`) {
		for _, row := range column[string](s.backup.testAPI, fmt.Sprintf(`SELECT t::text FROM %q t`, table)) {
			seen.WriteString(row + "\n")
		}
	}
	names := column[string](s.backup.testAPI, `SELECT name FROM backup_items ORDER BY name`)
	for _, n := range names {
		seen.Write(s.item(n))
	}
	for _, secret := range secrets {
		if at := strings.Index(seen.String(), secret); at >= 0 {
			t.Errorf("the backup can read %q: %q", secret, seen.String()[max(0, at-40):min(seen.Len(), at+40)])
		}
	}

	var index portable.Index
	if err := json.Unmarshal(s.item("index"), &index); err != nil {
		t.Fatal(err)
	}
	eq(t, "community", index.Community.Title, "Book Club")
	roles := map[int64]string{}
	for _, p := range index.People {
		for _, m := range index.Members {
			if m.User == p.UID {
				roles[*p.TgID] = m.Role
			}
		}
	}
	eq(t, "members", roles, map[int64]string{tgAnna: "member", tgBoris: "owner", tgClara: "member"})

	var boris, clara portable.Person
	s.unseal("person:"+s.personUID(tgBoris), k, &boris)
	s.unseal("person:"+s.personUID(tgClara), k, &clara)
	eq(t, "seller", []any{boris.User.DisplayName, boris.Listings[0].Description, len(boris.Photos), len(boris.Deals), len(boris.Bought), boris.Reviews[0].Text},
		[]any{"Boris", "a scratch on the left", 1, 1, 0, "wonderful buyer"})
	eq(t, "buyer", []any{clara.User.DisplayName, len(clara.Listings), clara.Bought[0].Title, clara.Bought[0].Description, len(clara.Deals), clara.Reports[0].Reason},
		[]any{"Clara", 0, "Oak table", "", 1, "rude in the chat"})
	eq(t, "both have the chat", boris.Chats, clara.Chats)
	var chat portable.Chat
	s.unseal("chat:"+clara.Chats[0], k, &chat)
	eq(t, "chat", chat.Messages[0].Body, "meet at the back door")
	var photo []byte
	s.unseal("photo:"+boris.Photos[0].UID, k, &photo)
	eq(t, "photo", string(photo), "JPEG-OF-A-TABLE")
}

func TestBackupCopyFollowsChanges(t *testing.T) {
	s := newTwoServers(t)
	s.lived()
	s.connect()
	k := s.rescueKey(tgBoris)
	s.copy()
	first := s.versions()

	s.copy() // not due yet
	later := func(d time.Duration) { s.main.clock.Advance(d); s.backup.clock.Advance(d) }
	later(2 * time.Hour)
	s.copy()
	eq(t, "versions when nothing changed", s.versions(), first)

	later(2 * time.Hour)
	s.main.sql(`UPDATE listings SET description = 'now with two scratches'`)
	s.copy()
	eq(t, "versions after an edit", s.versions(), first+1)
	var boris portable.Person
	s.unseal("person:"+s.personUID(tgBoris), k, &boris)
	eq(t, "edited", boris.Listings[0].Description, "now with two scratches")

	// More edits on the same day do not pile up.
	for i := range 3 {
		later(2 * time.Hour)
		s.main.sql(`UPDATE listings SET description = $1`, fmt.Sprint("edit ", i))
		s.copy()
	}
	eq(t, "versions after a day of edits", s.versions(), first+1)

	// A deletion hides the photo at once and removes it a week later.
	later(2 * time.Hour)
	photo := "photo:" + boris.Photos[0].UID
	s.main.sql(`DELETE FROM listing_photos`)
	s.copy()
	count := func(where string) int {
		return int(column[int64](s.backup.testAPI, `SELECT count(*) FROM backup_items WHERE name = ? AND `+where, photo)[0])
	}
	eq(t, "current photo", count("replaced_at IS NULL"), 0)
	files, err := s.backup.blobs.Count(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "one file per version", files, s.versions())
	clean := func() {
		t.Helper()
		if err := s.backup.backups.Cleanup(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	later(6 * 24 * time.Hour)
	clean()
	eq(t, "photo after 6 days", count("true"), 1)
	later(2 * 24 * time.Hour)
	clean()
	eq(t, "photo after 8 days", count("true"), 0)
	if files, err = s.backup.blobs.Count(t.Context()); err != nil {
		t.Fatal(err)
	}
	eq(t, "files after the cleanup", files, s.versions())
}

func TestBackupCopyRescuers(t *testing.T) {
	s := newTwoServers(t)
	m := s.main
	s.lived()
	s.connect()
	s.rescueKey(tgBoris)
	key := map[string]string{"public_key": "x"}
	rescuer := func(tg int64) string { return m.path("/rescuers/%d", m.uid[tg]) }

	m.expect(m.do("PUT", m.path("/rescue-key"), m.tok[tgBoris], key), 422)
	secret := m.expect(m.do("PUT", m.path("/rescue-key"), m.tok[tgBoris], map[string]string{"public_key": "AGE-SECRET-KEY-PQ-1QQQ"}), 422)
	if strings.Contains(string(secret.body), "1QQQ") {
		t.Error("the answer repeats a secret key")
	}
	fresh, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	valid := map[string]string{"public_key": fresh.Recipient().String()}
	m.expect(m.do("PUT", m.path("/rescue-key"), m.tok[tgClara], valid), 403) // not a rescuer
	m.expect(m.do("PUT", m.path("/rescue-key"), m.tok[tgEmma], valid), 404)
	m.expect(m.do("PUT", rescuer(tgClara), m.tok[tgClara], nil), 403)
	m.expect(m.do("PUT", rescuer(tgClara), m.tok[tgAnna], nil), 403) // the admin does not choose
	m.expect(m.do("PUT", rescuer(tgEmma), m.tok[tgBoris], nil), 404)
	m.expect(m.do("DELETE", rescuer(tgBoris), m.tok[tgBoris], nil), 409)
	m.expect(m.do("GET", m.path("/rescuers"), m.tok[tgEmma], nil), 404)

	m.expect(m.do("PUT", rescuer(tgClara), m.tok[tgBoris], nil), 204)
	s.copy()
	k := s.rescueKey(tgClara)
	var out struct{ Rescuers []rescuerJSON }
	m.expect(m.do("GET", m.path("/rescuers"), m.tok[tgAnna], nil), 200).decode(t, &out)
	if len(out.Rescuers) != 2 || out.Rescuers[0].Role != "owner" || out.Rescuers[1].DisplayName != "Clara" || out.Rescuers[1].KeyAddedAt == nil {
		t.Errorf("rescuers %+v", out.Rescuers)
	}

	// The next copy is locked anew, for her too.
	m.clock.Advance(2 * time.Hour)
	s.copy()
	var p portable.Person
	s.unseal("person:"+s.personUID(tgBoris), k, &p)
	eq(t, "opened by the rescuer", p.User.DisplayName, "Boris")

	// Nor after she has left the job.
	m.expect(m.do("DELETE", rescuer(tgClara), m.tok[tgClara], nil), 204)
	m.clock.Advance(2 * time.Hour)
	s.copy()
	if _, err := age.Decrypt(bytes.NewReader(s.item("person:"+s.personUID(tgBoris))), k); err == nil {
		t.Error("a former rescuer opens new copies")
	}
}

func TestBackupCopyProblems(t *testing.T) {
	s := newTwoServers(t)
	s.lived()
	s.connect()
	s.rescueKey(tgBoris)
	b := s.backup

	// The backup has no room.
	setMax := func(n int64) {
		small := app.NewBackups(b.db, b.blobs, federation.NewClient(true), app.ServerConfig{URL: b.origin, MaxCopySize: n}, b.deps.Logger)
		small.SetClock(b.clock.Now)
		*b.backups = *small
	}
	setMax(3000)
	s.copy()
	eq(t, "no room", s.problem(), "full")
	setMax(0)
	s.copy()
	eq(t, "room again", s.problem(), "")

	// The backup lost some of what it had: it is sent again.
	total := s.versions()
	b.sql(`DELETE FROM backup_items WHERE name LIKE 'person:%'`)
	s.main.clock.Advance(2 * time.Hour)
	s.copy()
	eq(t, "lost items are noticed", s.problem(), "failed")
	s.copy()
	eq(t, "and sent again", []any{s.problem(), s.versions()}, []any{"", total})

	// Direct requests, signed by the main server and by somebody else.
	key, _, err := s.main.backups.Self(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	to, _, err := b.backups.Self(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	community := column[string](s.main.testAPI, `SELECT uid::text FROM communities WHERE id = ?`, s.main.cid)[0]
	send := func(key ed25519.PrivateKey, community, name, data string) string {
		var out any
		err := federation.NewClient(true).Post(t.Context(), key, b.origin, to.Public().(ed25519.PublicKey), app.PathCopy,
			map[string]any{"community": community, "items": []any{map[string]any{"name": name, "data": []byte(data)}}}, &out)
		return fmt.Sprint(err)
	}
	_, stranger, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	person := "person:" + s.personUID(tgBoris)
	for _, c := range []struct{ what, got, want string }{
		{"a stranger", send(stranger, community, "index", "{}"), "403"},
		{"another community", send(key, "00000000-0000-0000-0000-000000000000", "index", "{}"), "403"},
		{"a readable person", send(key, community, person, `{"user":{}}`), "422"},
		{"a strange name", send(key, community, "../../etc/passwd", "age-encryption.org/v1\n"), "422"},
	} {
		if !strings.Contains(c.got, c.want) {
			t.Errorf("%s: %s, want %s", c.what, c.got, c.want)
		}
	}

	// After disconnecting nothing more arrives, and the admin may delete it.
	link := column[int64](b.testAPI, `SELECT id FROM backup_links`)[0]
	b.expect(b.do("DELETE", fmt.Sprintf("/backups/%d/copy", link), b.tok[tgFyodor], nil), 409)
	b.expect(b.do("DELETE", fmt.Sprintf("/backups/%d", link), b.tok[tgFyodor], nil), 204)
	if got := send(key, community, "index", "{}"); !strings.Contains(got, "403") {
		t.Errorf("after disconnecting: %s", got)
	}
	eq(t, "still there", s.versions(), total)
	b.expect(b.do("DELETE", fmt.Sprintf("/backups/%d/copy", link), b.tok[tgBoris], nil), 404)
	b.expect(b.do("DELETE", fmt.Sprintf("/backups/%d/copy", link), b.tok[tgFyodor], nil), 204)
	files, err := b.blobs.Count(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	// The three persons' files were orphaned by the test's own DELETE above.
	eq(t, "deleted", []int{s.versions(), files}, []int{0, 3})
}

func TestBackupUnreachable(t *testing.T) {
	s := newTwoServers(t)
	s.lived()
	s.connect()
	s.rescueKey(tgBoris)
	s.main.sql(`UPDATE servers SET url = 'http://127.0.0.1:1'`)
	s.copy()
	eq(t, "problem", s.problem(), "unreachable")
	eq(t, "nothing sent", len(column[store.BackupLink](s.main.testAPI, `SELECT * FROM backup_links WHERE copied_at IS NOT NULL`)), 0)
	if !slices.Contains(s.kept(), "Book Club connected") {
		t.Error("a lost connection must not disconnect")
	}
}
