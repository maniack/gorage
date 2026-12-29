//go:build integration

package store

import (
	"context"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/maniack/gorage/internal/testutil/pgtest"
)

// allTables is every application table after all migrations.
var allTables = []string{"backup_consents", "backup_items", "backup_links", "backup_sent", "communities", "conversations", "deals", "deletion_requests", "erased_bans", "erased_bans_key", "favorites", "fx_rates", "invites", "job_runs", "kept_people", "lead_claims", "listing_communities", "listing_photos", "listing_price_history", "listings", "memberships", "messages", "mod_journal", "outbox", "ownership_transfers", "recovery_requests", "reports", "rescue_sessions", "rescuers", "reviews", "server_addresses", "server_identity", "server_uptime", "servers", "sessions", "tg_updates", "users", "waitlist", "warnings"}

func open(t *testing.T, dsn string) *DB {
	t.Helper()
	db, err := Open(t.Context(), Config{DSN: dsn, MaxConns: DefaultMaxConns})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return db
}

func migrator(t *testing.T, db *DB) *Migrator {
	t.Helper()
	m, err := NewMigrator(db, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func tables(t *testing.T, db *DB) []string {
	t.Helper()
	var names []string
	err := db.Gorm.WithContext(t.Context()).Raw(
		`SELECT tablename FROM pg_tables WHERE schemaname = 'public' AND tablename <> 'goose_db_version' ORDER BY tablename`,
	).Scan(&names).Error
	if err != nil {
		t.Fatal(err)
	}
	return names
}

func TestMigrationsApplyAndAreIdempotent(t *testing.T) {
	db := open(t, pgtest.NewDatabase(t))
	m := migrator(t, db)

	applied, err := m.Up(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if applied == 0 {
		t.Fatal("no migrations applied to an empty database")
	}
	if diff := cmp.Diff(allTables, tables(t, db)); diff != "" {
		t.Errorf("tables (-want +got):\n%s", diff)
	}

	again, err := m.Up(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if again != 0 {
		t.Errorf("second Up applied %d migrations", again)
	}

	st, err := m.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range st {
		if s.AppliedAt.IsZero() {
			t.Errorf("migration %d is pending after Up", s.Version)
		}
	}
}

func TestMigrationsRollBackAndReapply(t *testing.T) {
	db := open(t, pgtest.NewDatabase(t))
	m := migrator(t, db)
	if _, err := m.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
	st, err := m.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for range st {
		if err := m.Down(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if got := tables(t, db); len(got) != 0 {
		t.Fatalf("tables left after rolling everything back: %v", got)
	}
	if _, err := m.Up(t.Context()); err != nil {
		t.Fatalf("re-apply after rollback: %v", err)
	}
}

func TestConcurrentMigrateUp(t *testing.T) {
	dsn := pgtest.NewDatabase(t)
	const replicas = 4
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		total int
		errs  []error
	)
	for range replicas {
		// Separate pools, as separate replicas would have.
		m := migrator(t, open(t, dsn))
		wg.Go(func() {
			n, err := m.Up(t.Context())
			mu.Lock()
			defer mu.Unlock()
			total += n
			if err != nil {
				errs = append(errs, err)
			}
		})
	}
	wg.Wait()
	if len(errs) > 0 {
		t.Fatalf("concurrent Up failed: %v", errs)
	}
	st, err := migrator(t, open(t, dsn)).Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if total != len(st) {
		t.Errorf("migrations applied %d times in total, want exactly %d", total, len(st))
	}
}

func TestUpUntilDoneWaitsForDatabase(t *testing.T) {
	dsn, create := pgtest.ReserveDatabase(t)
	db := open(t, dsn)
	m := migrator(t, db)

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- m.UpUntilDone(ctx, 10*time.Millisecond, 50*time.Millisecond) }()

	// The database appears only after the first attempts have failed.
	time.Sleep(200 * time.Millisecond)
	select {
	case err := <-done:
		t.Fatalf("UpUntilDone returned before the database existed: %v", err)
	default:
	}
	create()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(allTables, tables(t, db)); diff != "" {
		t.Errorf("tables (-want +got):\n%s", diff)
	}
}

func TestUpUntilDoneStopsOnCancel(t *testing.T) {
	db := open(t, "postgres://u:hunter2@127.0.0.1:1/db?connect_timeout=1")
	m := migrator(t, db)
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := m.UpUntilDone(ctx, 10*time.Millisecond, 50*time.Millisecond); err == nil {
		t.Fatal("UpUntilDone succeeded without a database")
	}
	if time.Since(start) > 5*time.Second {
		t.Fatal("UpUntilDone ignored cancellation")
	}
}

// Rolling back must not quietly delete deals with nameless people.
func TestPortableRollbackKeepsDeals(t *testing.T) {
	db := open(t, pgtest.NewDatabase(t))
	m := migrator(t, db)
	if _, err := m.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(t.Context(), `INSERT INTO users (display_name, language) VALUES ('Member', 'en')`); err != nil {
		t.Fatal(err)
	}
	st, err := m.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for range len(st) - 14 {
		if err := m.Down(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.Down(t.Context()); err == nil {
		t.Fatal("migration 14 was rolled back with a nameless user present")
	}
	var n int
	if err := db.Pool.QueryRow(t.Context(), `SELECT count(*) FROM users`).Scan(&n); err != nil || n != 1 {
		t.Errorf("%d users, %v", n, err)
	}
}

// Members who joined before migration 22 get their invite only where there
// is no doubt about it.
func TestInviteOfEarlierMembers(t *testing.T) {
	db := open(t, pgtest.NewDatabase(t))
	m := migrator(t, db)
	if _, err := m.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
	st, err := m.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range st {
		if s.Version >= 22 {
			if err := m.Down(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
	}
	// Day n of January; user 1 invites the others.
	if _, err := db.Pool.Exec(t.Context(), `
		INSERT INTO users (tg_id, display_name, language) SELECT n, 'U' || n, 'en' FROM generate_series(1, 6) n;
		INSERT INTO communities (slug, title, created_by) VALUES ('here', 'Here', 1), ('gone', 'Gone', 1);
		INSERT INTO invites (code, community_id, created_by, created_at, expires_at, max_uses, uses, revoked_at) VALUES
			('first',   1, 1, '2026-01-01', '2026-01-08', 10, 2, NULL),
			('second',  1, 1, '2026-01-05', '2026-01-12', 10, 1, NULL),
			('unused',  1, 1, '2026-01-01', '2026-01-30', 10, 0, NULL),
			('revoked', 1, 1, '2026-01-14', '2026-01-30', 10, 1, '2026-01-16'),
			('moved',   2, 1, '2026-01-01', '2026-01-08', 10, 1, NULL);
		INSERT INTO memberships (community_id, user_id, role, invited_by, joined_at) VALUES
			(1, 1, 'owner',  NULL, '2026-01-01'),
			(1, 2, 'member', 1, '2026-01-02'),
			(1, 3, 'member', 1, '2026-01-06'),
			(1, 4, 'member', 1, '2026-01-10'),
			(1, 5, 'member', 1, '2026-01-15'),
			(1, 6, 'member', 1, '2026-01-20'),
			(2, 2, 'member', 1, '2026-01-02');
		INSERT INTO servers (key, name, url, card_version, card) VALUES (decode(repeat('01', 32), 'hex'), 'Other', 'https://other.example', 1, '{}');
		UPDATE communities SET moved_to = decode(repeat('01', 32), 'hex'), moved_at = now(), term = term + 1 WHERE id = 2;`); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
	var got []string
	if err := db.Gorm.WithContext(t.Context()).Raw(`
		SELECT m.community_id || ':' || m.user_id || ' ' || coalesce(i.code, '-')
		FROM memberships m LEFT JOIN invites i ON i.uid = m.invite_uid ORDER BY m.community_id, m.user_id`).Scan(&got).Error; err != nil {
		t.Fatal(err)
	}
	want := []string{"1:1 -", "1:2 first", "1:3 -", "1:4 second", "1:5 revoked", "1:6 -", "2:2 -"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("invites of earlier members (-want +got):\n%s", diff)
	}
}

// Listings from before migration 25 get the latest date their first
// publication can have had, also in a community that moved away.
func TestPublicationOfEarlierListings(t *testing.T) {
	db := open(t, pgtest.NewDatabase(t))
	m := migrator(t, db)
	if _, err := m.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
	st, err := m.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range st {
		if s.Version >= 25 {
			if err := m.Down(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := db.Pool.Exec(t.Context(), `
		INSERT INTO users (tg_id, display_name, language) VALUES (1, 'U', 'en');
		INSERT INTO communities (slug, title, created_by) VALUES ('gone', 'Gone', 1);
		INSERT INTO listings (seller_id, title, category, condition, price_type, status, created_at, bumped_at) VALUES
			(1, 'a draft', 'other', 'good', 'free', 'draft',  '2026-01-01', '2026-01-01'),
			(1, 'active',  'other', 'good', 'free', 'active', '2026-01-01', '2026-01-05'),
			(1, 'again',   'other', 'good', 'free', 'active', '2026-01-01', '2026-01-09'),
			(1, 'moved',   'other', 'good', 'free', 'sold',   '2026-01-01', '2026-01-03');
		INSERT INTO listing_price_history (listing_id, price_type, replaced_at, shown) VALUES
			(3, 'free', '2026-01-02', false), (3, 'free', '2026-01-06', true), (3, 'free', '2026-01-07', true);
		INSERT INTO listing_communities (listing_id, community_id) VALUES (4, 1);
		INSERT INTO servers (key, name, url, card_version, card) VALUES (decode(repeat('01', 32), 'hex'), 'Other', 'https://other.example', 1, '{}');
		UPDATE communities SET moved_to = decode(repeat('01', 32), 'hex'), moved_at = now(), term = term + 1 WHERE id = 1;`); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
	var got []string
	if err := db.Gorm.WithContext(t.Context()).Raw(`
		SELECT title || ' ' || coalesce(to_char(published_at, 'DD'), '-') FROM listings ORDER BY id`).Scan(&got).Error; err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]string{"a draft -", "active 05", "again 06", "moved 03"}, got); diff != "" {
		t.Errorf("publication dates (-want +got):\n%s", diff)
	}
}
