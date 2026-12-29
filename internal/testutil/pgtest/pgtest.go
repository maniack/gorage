//go:build integration

// Package pgtest starts one Postgres container per test binary (that is, per
// package) and gives each test a fresh, empty database on it.
package pgtest

import (
	"context"
	"fmt"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
)

// Image matches deploy/compose.
const Image = "postgres:17"

var (
	once     sync.Once
	adminDSN string
	startErr error
	seq      atomic.Int64
)

func start() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	// Ryuk removes the container when the test binary exits.
	c, err := postgres.Run(ctx, Image,
		postgres.WithDatabase("postgres"),
		postgres.WithUsername("postgres"),
		postgres.WithPassword("postgres"),
		postgres.BasicWaitStrategies(),
	)
	if err != nil {
		return "", fmt.Errorf("start postgres container: %w", err)
	}
	dsn, err := c.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		return "", fmt.Errorf("connection string: %w", err)
	}
	return dsn, nil
}

// AdminDSN returns the superuser DSN of the shared container.
func AdminDSN(t testing.TB) string {
	t.Helper()
	once.Do(func() { adminDSN, startErr = start() })
	if startErr != nil {
		t.Fatalf("pgtest: %v", startErr)
	}
	return adminDSN
}

// NewDatabase creates an empty database for this test, drops it at cleanup
// and returns its DSN. The locale is "C", as in the databases that
// CloudNativePG and others create: there Postgres does not know the case of
// non-ASCII letters.
func NewDatabase(t testing.TB) string {
	t.Helper()
	dsn, create := ReserveDatabase(t)
	create()
	return dsn
}

// ReserveDatabase returns the DSN of a database that does not exist yet and a
// function that creates it; for tests of startup against a missing database.
// The database is dropped at cleanup if it was created.
func ReserveDatabase(t testing.TB) (dsn string, create func()) {
	t.Helper()
	admin := AdminDSN(t)
	name := fmt.Sprintf("test_%d_%d", time.Now().UnixNano(), seq.Add(1))
	t.Cleanup(func() {
		exec(t, admin, "DROP DATABASE IF EXISTS "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)")
	})
	u, err := url.Parse(admin)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	return u.String(), func() {
		exec(t, admin, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()+" LOCALE 'C' TEMPLATE template0")
	}
}

func exec(t testing.TB, dsn, sql string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("pgtest connect: %v", err)
	}
	defer conn.Close(context.WithoutCancel(ctx))
	if _, err := conn.Exec(ctx, sql); err != nil {
		t.Fatalf("pgtest %q: %v", sql, err)
	}
}
