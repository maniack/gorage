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
var allTables = []string{"backup_consents", "backup_items", "backup_links", "backup_sent", "communities", "conversations", "deals", "favorites", "fx_rates", "invites", "job_runs", "kept_people", "lead_claims", "listing_communities", "listing_photos", "listings", "memberships", "messages", "mod_journal", "outbox", "ownership_transfers", "recovery_requests", "reports", "rescue_sessions", "rescuers", "reviews", "server_addresses", "server_identity", "server_uptime", "servers", "sessions", "tg_updates", "users", "waitlist"}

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
