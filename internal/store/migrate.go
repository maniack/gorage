package store

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"

	"github.com/maniack/gorage/internal/store/migrations"
)

// Migrator applies the embedded migrations. Up and Down run under a
// session-level pg_advisory_lock, so concurrent replicas never race.
type Migrator struct {
	provider *goose.Provider
	logger   *slog.Logger
}

func NewMigrator(db *DB, logger *slog.Logger) (*Migrator, error) {
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return nil, fmt.Errorf("migration locker: %w", err)
	}
	p, err := goose.NewProvider(goose.DialectPostgres, db.SQL, migrations.FS,
		goose.WithSessionLocker(locker),
		goose.WithDisableGlobalRegistry(true),
	)
	if err != nil {
		return nil, fmt.Errorf("migration provider: %w", err)
	}
	return &Migrator{provider: p, logger: logger}, nil
}

// Up applies all pending migrations and returns how many were applied.
func (m *Migrator) Up(ctx context.Context) (int, error) {
	res, err := m.provider.Up(ctx)
	for _, r := range res {
		m.log(ctx, r)
	}
	if err != nil {
		return len(res), fmt.Errorf("migrate up: %w", err)
	}
	return len(res), nil
}

// Down rolls back the most recent migration.
func (m *Migrator) Down(ctx context.Context) error {
	r, err := m.provider.Down(ctx)
	if r != nil {
		m.log(ctx, r)
	}
	if err != nil {
		return fmt.Errorf("migrate down: %w", err)
	}
	return nil
}

// MigrationStatus is one row of Status.
type MigrationStatus struct {
	Version   int64
	Name      string
	AppliedAt time.Time // zero when pending
}

func (m *Migrator) Status(ctx context.Context) ([]MigrationStatus, error) {
	st, err := m.provider.Status(ctx)
	if err != nil {
		return nil, fmt.Errorf("migrate status: %w", err)
	}
	out := make([]MigrationStatus, 0, len(st))
	for _, s := range st {
		out = append(out, MigrationStatus{Version: s.Source.Version, Name: s.Source.Path, AppliedAt: s.AppliedAt})
	}
	return out, nil
}

func (m *Migrator) log(ctx context.Context, r *goose.MigrationResult) {
	m.logger.InfoContext(ctx, "migration", "version", r.Source.Version, "file", r.Source.Path,
		"direction", r.Direction, "duration_ms", r.Duration.Milliseconds(), "error", r.Error)
}

// UpUntilDone retries Up with capped exponential backoff until it succeeds or
// ctx ends. serve uses it so that a database outage at startup delays
// readiness instead of failing the process.
func (m *Migrator) UpUntilDone(ctx context.Context, initial, maxDelay time.Duration) error {
	delay := initial
	for {
		_, err := m.Up(ctx)
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		m.logger.WarnContext(ctx, "migrations failed, retrying", "error", err, "retry_in", delay.String())
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
		delay = min(delay*2, maxDelay)
	}
}
