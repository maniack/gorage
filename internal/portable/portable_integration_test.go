//go:build integration

package portable

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/google/go-cmp/cmp"

	"github.com/maniack/gorage/internal/devmode"
	"github.com/maniack/gorage/internal/media"
	"github.com/maniack/gorage/internal/store"
	"github.com/maniack/gorage/internal/testutil/pgtest"
)

const anna, boris, clara, dmitry, emma = 100001, 100002, 100003, 100004, 100005

type server struct {
	t     *testing.T
	db    *store.DB
	blobs *media.Store
}

func empty(t *testing.T) *server {
	t.Helper()
	db, err := store.Open(t.Context(), store.Config{DSN: pgtest.NewDatabase(t), MaxConns: 4})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	m, err := store.NewMigrator(db, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
	blobs, err := media.OpenStore("file://" + t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return &server{t, db, blobs}
}

func (s *server) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.db.Pool.Exec(s.t.Context(), sql, args...); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
}

func scalar[T any](s *server, sql string, args ...any) T {
	s.t.Helper()
	var v T
	if err := s.db.Pool.QueryRow(s.t.Context(), sql, args...).Scan(&v); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return v
}

func (s *server) community(slug string) int64 {
	return scalar[int64](s, `SELECT id FROM communities WHERE slug = $1`, slug)
}

// lived is a server with the dev seed and a bit of everything in Maple House.
func lived(t *testing.T) *server {
	t.Helper()
	s := empty(t)
	dir := filepath.Join("..", "..", "deploy", "dev")
	users, err := devmode.LoadUsers(filepath.Join(dir, "users.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	seed, err := devmode.LoadSeed(filepath.Join(dir, "seed.yaml"), users)
	if err != nil {
		t.Fatal(err)
	}
	// Local ids must differ from those of the server it is restored on.
	s.exec(`ALTER TABLE communities ALTER COLUMN id RESTART WITH 500`)
	s.exec(`ALTER TABLE users ALTER COLUMN id RESTART WITH 700`)
	if err := devmode.Apply(t.Context(), s.db, s.blobs, users, seed); err != nil {
		t.Fatal(err)
	}
	s.deal("Дрель Bosch ударная", clara, "completed")
	s.deal("Coffee machine De'Longhi", emma, "completed") // for the whole server; Emma is not in Maple House
	s.exec(`INSERT INTO waitlist (listing_id, user_id) SELECT l.id, u.id FROM listings l, users u WHERE l.title LIKE 'Стулья%' AND u.tg_id = $1`, dmitry)
	s.exec(`INSERT INTO listing_price_history (listing_id, price_type, price_amount, currency, replaced_at, shown)
		SELECT id, 'fixed', 4500.50, 'RUB', now(), true FROM listings WHERE title = 'Дрель Bosch ударная'
		UNION ALL SELECT id, 'free', NULL, NULL, now() + interval '1 second', false FROM listings WHERE title = 'Дрель Bosch ударная'`)
	s.exec(`UPDATE listings SET price_was_shown = true, deleted_at = now() WHERE title = 'Дрель Bosch ударная'`)
	maple := s.community("maple-house")
	s.exec(`INSERT INTO reports (reporter_id, target_type, target_id, community_id, reason)
		SELECT r.id, 'user', t.id, $1, 'rude' FROM users r, users t WHERE r.tg_id = $2 AND t.tg_id = $3`, maple, clara, dmitry)
	for _, reason := range []string{"spam", "a duplicate"} {
		err := s.db.InTx(t.Context(), func(tx *store.DB) error {
			return tx.AppendJournal(t.Context(), maple, store.JournalReportDismissed, reason, store.JournalTarget{Kind: "member", Deals: 2, Since: time.Now()}, time.Now())
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func (s *server) deal(title string, buyer int64, status string) {
	s.t.Helper()
	s.exec(`WITH l AS (UPDATE listings SET status = 'sold' WHERE title = $1 RETURNING id, seller_id),
		b AS (SELECT id FROM users WHERE tg_id = $2),
		c AS (INSERT INTO conversations (listing_id, buyer_id) SELECT l.id, b.id FROM l, b RETURNING id),
		m AS (INSERT INTO messages (conversation_id, author_id, body, offer_amount, accepted_at) SELECT c.id, b.id, 'secret words', 12.50, now() FROM c, b),
		d AS (INSERT INTO deals (listing_id, buyer_id, agreed_price, accepted_price, consent_price, cancelled_for_price, met, currency, status, closed_at, seller_confirmed_at, buyer_confirmed_at)
			SELECT l.id, b.id, 3000.50, 2900, 2950, true, true, 'RUB', $3, now(), now(), now() FROM l, b RETURNING id)
		INSERT INTO reviews (deal_id, author_id, target_id, positive, text) SELECT d.id, b.id, l.seller_id, true, 'thanks' FROM d, b, l`, title, buyer, status)
}

func key(t *testing.T) *age.HybridIdentity {
	t.Helper()
	k, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func (s *server) export(slug string, k *age.HybridIdentity) []byte {
	s.t.Helper()
	var buf bytes.Buffer
	if _, err := Export(s.t.Context(), s.db, s.blobs, s.community(slug), []age.Recipient{k.Recipient()}, &buf, time.Now()); err != nil {
		s.t.Fatal(err)
	}
	return buf.Bytes()
}

func (s *server) restore(data []byte, k *age.HybridIdentity) Summary {
	s.t.Helper()
	sum, err := Restore(s.t.Context(), s.db, s.blobs, []age.Identity{k}, bytes.NewReader(data))
	if err != nil {
		s.t.Fatal(err)
	}
	return sum
}

// open decrypts an export into its document and files.
func open(t *testing.T, data []byte, k *age.HybridIdentity) (Document, map[string][]byte) {
	t.Helper()
	dec, err := age.Decrypt(bytes.NewReader(data), k)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for tr := tar.NewReader(dec); ; {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if files[h.Name], err = io.ReadAll(tr); err != nil {
			t.Fatal(err)
		}
	}
	var doc Document
	if err := json.Unmarshal(files[documentName], &doc); err != nil {
		t.Fatal(err)
	}
	doc.ExportedAt = time.Time{}
	delete(files, documentName)
	return doc, files
}

// pack is the reverse of open, for files the exporter would not make.
func pack(t *testing.T, doc Document, files map[string][]byte, k *age.HybridIdentity) []byte {
	t.Helper()
	var buf bytes.Buffer
	enc, err := age.Encrypt(&buf, k.Recipient())
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(enc)
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeEntry(tw, documentName, data, time.Now()); err != nil {
		t.Fatal(err)
	}
	for name, data := range files {
		if err := writeEntry(tw, name, data, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(tw.Close(), enc.Close()); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func (s *server) blobCount() int {
	s.t.Helper()
	n, err := s.blobs.Count(s.t.Context())
	if err != nil {
		s.t.Fatal(err)
	}
	return n
}

func TestRestoredCommunityIsTheSame(t *testing.T) {
	src, dst, k := lived(t), empty(t), key(t)
	data := src.export("maple-house", k)
	if bytes.Contains(data, []byte("secret words")) || bytes.Contains(data, []byte("Maple")) {
		t.Error("the export is readable without the key")
	}
	sum := dst.restore(data, k)
	if sum.Members != 4 || sum.Listings == 0 || sum.Photos == 0 || sum.Conversations != 1 || sum.Deals != 2 || sum.MissingPhotos != 0 {
		t.Errorf("summary %+v", sum)
	}

	want, wantFiles := open(t, data, k)
	got, gotFiles := open(t, dst.export("maple-house", k), k)
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("document (-source +restored):\n%s", diff)
	}
	if diff := cmp.Diff(wantFiles, gotFiles); diff != "" {
		t.Error("photo files differ")
	}
	if len(want.Journal) != 2 || len(want.Reports) != 1 || len(want.Waitlist) != 1 || len(want.Reviews) != 2 {
		t.Errorf("the fixture lacks something: %d journal, %d reports, %d waiting, %d reviews", len(want.Journal), len(want.Reports), len(want.Waitlist), len(want.Reviews))
	}

	past, accepted := 0, 0
	for _, l := range got.Listings {
		past += len(l.PastPrices)
	}
	for _, m := range got.Messages {
		if m.AcceptedAt != nil {
			accepted++
		}
	}
	if past != 2 || accepted != 1 {
		t.Errorf("restored %d past prices and %d accepted offers", past, accepted)
	}

	// The journal still verifies and can be continued.
	id := dst.community("maple-house")
	if id == src.community("maple-house") {
		t.Fatal("local ids must differ for this test to mean anything")
	}
	err := dst.db.InTx(t.Context(), func(tx *store.DB) error {
		return tx.AppendJournal(t.Context(), id, store.JournalReportDismissed, "new", store.JournalTarget{Kind: "member", Since: time.Now()}, time.Now())
	})
	if err != nil {
		t.Fatal(err)
	}
	if broken, err := dst.db.VerifyJournal(t.Context(), id); err != nil || broken != 0 {
		t.Errorf("journal broken at %d, %v", broken, err)
	}

	// Again: nothing changes, no files are left behind.
	blobs, listings := dst.blobCount(), scalar[int64](dst, `SELECT count(*) FROM listings`)
	if sum := dst.restore(data, k); !sum.AlreadyPresent {
		t.Errorf("second restore: %+v", sum)
	}
	if n := scalar[int64](dst, `SELECT count(*) FROM listings`); n != listings || dst.blobCount() != blobs {
		t.Error("the second restore changed something")
	}
}

func TestOutsidersStayNameless(t *testing.T) {
	src, dst, k := lived(t), empty(t), key(t)
	data := src.export("maple-house", k)
	doc, _ := open(t, data, k)
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("100005")) || bytes.Contains(raw, []byte("Emma")) {
		t.Error("the export identifies a buyer from another community")
	}
	if len(doc.Conversations) != 1 {
		t.Errorf("%d conversations, want only the one between members", len(doc.Conversations))
	}
	dst.restore(data, k)
	if name := scalar[string](dst, `SELECT display_name FROM users WHERE tg_id IS NULL`); name != AnonymousName {
		t.Errorf("name %q", name)
	}

	// Emma's own community arrives later: her account takes the deal over,
	// and the listing both communities share is not doubled.
	before := dst.blobCount()
	friends := src.export("old-friends", k)
	sum := dst.restore(friends, k)
	if n := scalar[int64](dst, `SELECT count(*) FROM users WHERE tg_id IS NULL`); n != 0 {
		t.Errorf("%d nameless users left", n)
	}
	if n := scalar[int64](dst, `SELECT count(*) FROM deals d JOIN users u ON u.id = d.buyer_id WHERE u.tg_id = $1`, emma); n != 1 {
		t.Errorf("Emma has %d deals", n)
	}
	if n := scalar[int64](dst, `SELECT count(*) FROM listing_communities lc JOIN listings l ON l.id = lc.listing_id WHERE l.title LIKE 'Coffee%'`); n != 2 {
		t.Errorf("the shared listing is in %d communities", n)
	}
	if n := scalar[int64](dst, `SELECT count(*) FROM conversations c JOIN listings l ON l.id = c.listing_id WHERE l.title LIKE 'Coffee%'`); n != 1 {
		t.Errorf("%d conversations: the one with Emma belongs to both of its sides' community", n)
	}
	if n := dst.blobCount(); n != before+2*sum.Photos {
		t.Errorf("%d files, want %d: photos of the shared listing must not be stored twice", n, before+2*sum.Photos)
	}
}

func TestRestoreRespectsWhatIsHere(t *testing.T) {
	src, dst, k := lived(t), empty(t), key(t)
	src.exec(`UPDATE users SET banned_at = now() WHERE tg_id = $1`, dmitry)
	dst.exec(`INSERT INTO users (tg_id, display_name, language, bot_started) VALUES ($1, 'My own name', 'en', true)`, clara)
	dst.exec(`INSERT INTO communities (slug, title, created_by) SELECT 'maple-house', 'Another one', id FROM users`)
	dst.restore(src.export("maple-house", k), k)

	if name := scalar[string](dst, `SELECT display_name FROM users WHERE tg_id = $1`, clara); name != "My own name" {
		t.Errorf("an existing account was changed: %q", name)
	}
	if !scalar[bool](dst, `SELECT bot_started FROM users WHERE tg_id = $1`, clara) || scalar[bool](dst, `SELECT bool_or(bot_started) FROM users WHERE tg_id <> $1`, clara) {
		t.Error("bot_started must describe this server's bot only")
	}
	status := `SELECT m.status FROM memberships m JOIN users u ON u.id = m.user_id WHERE u.tg_id = $1`
	if s := scalar[string](dst, status, dmitry); s != "suspended" {
		t.Errorf("a banned member is %s", s)
	}
	if s := scalar[string](dst, `SELECT string_agg(slug, ',' ORDER BY slug) FROM communities`); s != "maple-house,maple-house-2" {
		t.Errorf("slugs %s", s)
	}
	// Those of the other community here must not see listings meant for the
	// whole old server.
	if n := scalar[int64](dst, `SELECT count(*) FROM listings WHERE visibility = 'instance'`); n != 0 {
		t.Errorf("%d listings are visible to the whole new server", n)
	}
}

func TestBadFilesChangeNothing(t *testing.T) {
	src, k := lived(t), key(t)
	good := src.export("maple-house", k)
	doc, files := open(t, good, k)
	edit := func(fn func(*Document, map[string][]byte)) []byte {
		var d Document
		raw, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &d); err != nil {
			t.Fatal(err)
		}
		f := map[string][]byte{}
		for name, data := range files {
			f[name] = data
		}
		fn(&d, f)
		return pack(t, d, f, k)
	}
	flipped := slices.Clone(good)
	flipped[len(flipped)/2] ^= 1
	cases := map[string]struct {
		data []byte
		key  *age.HybridIdentity
		want error
	}{
		"another key":         {good, key(t), nil},
		"cut short":           {good[:len(good)-100], k, ErrBadFile},
		"cut in the photos":   {good[:len(good)*3/4], k, ErrBadFile},
		"damaged":             {flipped, k, ErrBadFile},
		"empty":               {nil, k, nil},
		"newer format":        {edit(func(d *Document, _ map[string][]byte) { d.Format = Format + 1 }), k, ErrNewerFormat},
		"unknown reference":   {edit(func(d *Document, _ map[string][]byte) { d.Listings[0].Seller = "nobody" }), k, ErrBadFile},
		"file outside":        {edit(func(_ *Document, f map[string][]byte) { f["../../evil.jpg"] = []byte("x") }), k, ErrBadFile},
		"not an image":        {edit(func(d *Document, f map[string][]byte) { f[photoFiles(d.Photos[0].UID)[0]] = []byte("<script>") }), k, ErrBadFile},
		"invalid value":       {edit(func(d *Document, _ map[string][]byte) { d.Members[0].Role = "god" }), k, nil},
		"no community":        {edit(func(d *Document, _ map[string][]byte) { d.Community = Community{} }), k, ErrBadFile},
		"duplicate community": {edit(func(d *Document, _ map[string][]byte) { d.Members = append(d.Members, d.Members[0]) }), k, nil},
	}
	dst := empty(t)
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Restore(t.Context(), dst.db, dst.blobs, []age.Identity{c.key}, bytes.NewReader(c.data))
			if err == nil || (c.want != nil && !errors.Is(err, c.want)) {
				t.Errorf("error %v, want %v", err, c.want)
			}
			if n := scalar[int64](dst, `SELECT (SELECT count(*) FROM users) + (SELECT count(*) FROM communities)`); n != 0 {
				t.Errorf("%d rows left behind", n)
			}
			if n := dst.blobCount(); n != 0 {
				t.Errorf("%d files left behind", n)
			}
		})
	}
}

func TestForgedListingCannotTakeOver(t *testing.T) {
	src, dst, k := lived(t), empty(t), key(t)
	doc, files := open(t, src.export("maple-house", k), k)
	dst.restore(pack(t, doc, files, k), k)
	uid := func(tg int64) string {
		i := slices.IndexFunc(doc.Users, func(u User) bool { return u.TgID != nil && *u.TgID == tg })
		return doc.Users[i].UID
	}
	// Another "community" claims that Anna's listing is Boris's.
	doc.Community.UID = "00000000-0000-4000-8000-000000000001"
	i := slices.IndexFunc(doc.Listings, func(l Listing) bool { return l.Seller == uid(anna) })
	doc.Listings[i].Seller = uid(boris)
	if _, err := Restore(t.Context(), dst.db, dst.blobs, []age.Identity{k}, bytes.NewReader(pack(t, doc, files, k))); !errors.Is(err, ErrBadFile) {
		t.Errorf("error %v", err)
	}
}

func TestMissingPhotoFileDoesNotBlockExport(t *testing.T) {
	src, dst, k := lived(t), empty(t), key(t)
	blob := scalar[string](src, `SELECT blob_key FROM listing_photos p JOIN listings l ON l.id = p.listing_id WHERE l.title LIKE 'Стулья%' ORDER BY p.id LIMIT 1`)
	if err := src.blobs.Delete(t.Context(), blob+"/full.jpg"); err != nil {
		t.Fatal(err)
	}
	before := scalar[int64](src, `SELECT count(*) FROM listing_photos p JOIN listings l ON l.id = p.listing_id WHERE l.title LIKE 'Стулья%'`)
	if sum := dst.restore(src.export("maple-house", k), k); sum.MissingPhotos != 1 {
		t.Errorf("summary %+v", sum)
	}
	if n := scalar[int64](dst, `SELECT count(*) FROM listing_photos p JOIN listings l ON l.id = p.listing_id WHERE l.title LIKE 'Стулья%'`); n != before-1 {
		t.Errorf("%d photos restored of %d", n, before)
	}
	if n, want := dst.blobCount(), 2*scalar[int](dst, `SELECT count(*)::int FROM listing_photos`); n != want {
		t.Errorf("%d files for %d expected", n, want)
	}
}

func TestExportOfUnknownCommunity(t *testing.T) {
	s := empty(t)
	_, err := Export(context.Background(), s.db, s.blobs, 1, []age.Recipient{key(t).Recipient()}, io.Discard, time.Now())
	if !errors.Is(err, store.ErrNotFound) {
		t.Errorf("error %v", err)
	}
}

// notExported are columns that stay behind on purpose. A new column fails
// this test until somebody decides whether people would miss it.
var notExported = map[string]string{
	"users":                 "id tg_photo_url bot_started banned_at ban_reason delete_at delete_held_until trusted trusted_due mark_opt_out avatar_consent avatar_key", // the last two travel as the avatar
	"communities":           "id term lead lead_by_owner moved_to moved_at",
	"memberships":           "community_id invite_uid", // invites are not copied
	"listings":              "id search search_text visibility",
	"listing_communities":   "listing_id community_id",
	"listing_photos":        "id blob_key",
	"listing_price_history": "id listing_id",
	"waitlist":              "",
	"conversations":         "id",
	"messages":              "id",
	"deals":                 "id handover_code handover_attempts",
	"reviews":               "",
	"reports":               "id community_id target_id",
	"mod_journal":           "id community_id",
}

var notExportedTables = "sessions invites favorites outbox job_runs tg_updates fx_rates goose_db_version server_identity servers backup_links backup_sent backup_items rescuers kept_people lead_claims server_uptime recovery_requests rescue_sessions backup_consents server_addresses ownership_transfers erased_bans erased_bans_key deletion_requests warnings"

func TestEveryColumnIsAccountedFor(t *testing.T) {
	s := empty(t)
	exported := map[string]any{"users": User{}, "communities": Community{}, "memberships": Member{}, "listings": Listing{}, "listing_photos": Photo{}, "listing_price_history": PastPrice{},
		"waitlist": Waiting{}, "conversations": Conversation{}, "messages": Message{}, "deals": Deal{}, "reviews": Review{}, "reports": Report{}, "mod_journal": JournalEntry{}}
	r, err := s.db.Pool.Query(t.Context(), `SELECT table_name, column_name FROM information_schema.columns WHERE table_schema = 'public'`)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	for r.Next() {
		var table, column string
		if err := r.Scan(&table, &column); err != nil {
			t.Fatal(err)
		}
		if slices.Contains(strings.Fields(notExportedTables), table) {
			continue
		}
		skipped, known := notExported[table]
		if !known {
			t.Errorf("table %s is neither exported nor listed as staying behind", table)
			continue
		}
		if !slices.Contains(strings.Fields(skipped), column) && !hasColumn(exported[table], column) {
			t.Errorf("%s.%s is neither exported nor listed as staying behind", table, column)
		}
	}
	if err := r.Err(); err != nil {
		t.Fatal(err)
	}
}
