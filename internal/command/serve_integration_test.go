//go:build integration

package command

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/maniack/gorage/internal/store"
	"github.com/maniack/gorage/internal/store/migrations"
	"github.com/maniack/gorage/internal/testutil/pgtest"
)

func TestServeMigratesAndBecomesReady(t *testing.T) {
	unsetEnv(t)
	dsn, create := pgtest.ReserveDatabase(t)
	t.Setenv("GORAGE_DB_DSN", dsn)
	app, ops := freeAddr(t), freeAddr(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var out, errOut syncBuffer
	done := make(chan error, 1)
	go func() {
		done <- New("test", &out, &errOut).Run(ctx, []string{"gorage", "--dev", "--listen", app, "--ops-listen", ops, "--fx-provider", "none", "serve"})
	}()

	// Database missing at startup: not ready, but serving.
	waitStatus(t, "http://"+ops+"/readyz", http.StatusServiceUnavailable)
	create()
	waitStatus(t, "http://"+ops+"/readyz", http.StatusOK)

	cancel()
	if err := <-done; err != nil {
		t.Fatalf("serve: %v\n%s", err, errOut.String())
	}
	if !strings.Contains(errOut.String(), "database schema is up to date") {
		t.Errorf("log:\n%s", errOut.String())
	}
}

func TestMigrateCommands(t *testing.T) {
	files, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	applied := fmt.Sprintf("applied %d migration(s)", len(files))
	unsetEnv(t)
	t.Setenv("GORAGE_DB_DSN", pgtest.NewDatabase(t))
	for _, step := range []struct {
		args []string
		want string
	}{
		{[]string{"migrate", "status"}, "pending"},
		{[]string{"migrate", "up"}, applied},
		{[]string{"migrate", "up"}, "applied 0 migration(s)"},
		{[]string{"migrate", "status"}, "00001_users_sessions.sql"},
		{[]string{"migrate", "down"}, ""},
		{[]string{"migrate", "status"}, "pending"},
	} {
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		var out, errOut syncBuffer
		err := New("test", &out, &errOut).Run(ctx, append([]string{"gorage"}, step.args...))
		cancel()
		if err != nil {
			t.Fatalf("%v: %v\n%s", step.args, err, errOut.String())
		}
		if !strings.Contains(out.String(), step.want) {
			t.Errorf("%v: output %q does not contain %q", step.args, out.String(), step.want)
		}
	}
}

func TestJournalVerifier(t *testing.T) {
	dsn := pgtest.NewDatabase(t)
	db, err := store.Open(t.Context(), store.Config{DSN: dsn, MaxConns: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m, err := store.NewMigrator(db, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
	var owner, community int64
	if err := db.Gorm.Raw(`INSERT INTO users (tg_id, display_name, language) VALUES (1, 'O', 'en') RETURNING id`).Scan(&owner).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Gorm.Raw(`INSERT INTO communities (slug, title, created_by) VALUES ('ccc', 'C', ?) RETURNING id`, owner).Scan(&community).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, reason := range []string{"one", "two", "three"} {
		if err := db.InTx(t.Context(), func(tx *store.DB) error {
			return tx.AppendJournal(t.Context(), community, store.JournalReportDismissed, reason, store.JournalTarget{Kind: "member", Since: now}, now)
		}); err != nil {
			t.Fatal(err)
		}
	}
	v := newJournalVerifier(db, prometheus.NewRegistry(), slog.New(slog.DiscardHandler))
	if bad, err := v.run(t.Context()); err != nil || bad != 0 || testutil.ToFloat64(v.broken) != 0 {
		t.Fatalf("intact chain: broken %d, gauge %v, %v", bad, testutil.ToFloat64(v.broken), err)
	}

	// Deleting an entry from the middle breaks the chain as much as editing one.
	if err := db.Gorm.Exec(`DELETE FROM mod_journal WHERE reason = 'two'`).Error; err != nil {
		t.Fatal(err)
	}
	if bad, err := v.run(t.Context()); err != nil || bad != 1 || testutil.ToFloat64(v.broken) != 1 {
		t.Errorf("tampered chain: broken %d, gauge %v, %v", bad, testutil.ToFloat64(v.broken), err)
	}
}
