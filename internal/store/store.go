// Package store owns persistence: the connection pool, GORM models and
// queries, and the embedded migrations.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// DefaultMaxConns keeps replicas × pool well below a shared role's
// connection limit (DESIGN §10.2).
const DefaultMaxConns = 8

// PingTimeout bounds the readiness ping.
const PingTimeout = time.Second

// Config holds the database settings.
type Config struct {
	DSN      string
	MaxConns int
}

// DB is the single bounded pool shared by GORM (CRUD) and raw pgx (search,
// queue claims, bulk work).
type DB struct {
	Pool *pgxpool.Pool
	SQL  *sql.DB
	Gorm *gorm.DB
}

// ErrInvalidDSN is returned for an unparsable DSN; the parser's message is
// dropped because it quotes the DSN.
var ErrInvalidDSN = errors.New("database DSN is invalid")

// ParseConfig validates the DSN and builds the pool config without touching
// the network.
func ParseConfig(cfg Config) (*pgxpool.Config, error) {
	pc, err := pgxpool.ParseConfig(cfg.DSN)
	if err != nil {
		return nil, ErrInvalidDSN
	}
	if cfg.MaxConns > 0 {
		pc.MaxConns = int32(min(cfg.MaxConns, 1000)) //nolint:gosec // bounded above
	}
	pc.MinConns = 0
	pc.MaxConnLifetime = time.Hour
	pc.MaxConnIdleTime = 5 * time.Minute
	pc.HealthCheckPeriod = 30 * time.Second
	if pc.ConnConfig.ConnectTimeout == 0 {
		pc.ConnConfig.ConnectTimeout = 5 * time.Second
	}
	return pc, nil
}

// Open creates the pool. It does not connect: the app must start (and report
// not-ready) while the database is down, and pgx connects lazily.
func Open(ctx context.Context, cfg Config) (*DB, error) {
	pc, err := ParseConfig(cfg)
	if err != nil {
		return nil, err
	}
	pool, err := pgxpool.NewWithConfig(ctx, pc)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", Redact(err, cfg.DSN))
	}
	sqlDB := stdlib.OpenDBFromPool(pool)
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{
		// GORM's default logger prints SQL with bound values, which may
		// contain message bodies and tokens.
		Logger:                 logger.Discard,
		TranslateError:         true,
		NowFunc:                func() time.Time { return time.Now().UTC() },
		SkipDefaultTransaction: true,
		// Open must not need the database; readiness reports its state.
		DisableAutomaticPing: true,
	})
	if err != nil {
		_ = sqlDB.Close()
		pool.Close()
		return nil, fmt.Errorf("open gorm: %w", Redact(err, cfg.DSN))
	}
	return &DB{Pool: pool, SQL: sqlDB, Gorm: gdb}, nil
}

// Close releases the pool.
func (db *DB) Close() {
	_ = db.SQL.Close()
	db.Pool.Close()
}

// Ping is the readiness check.
func (db *DB) Ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, PingTimeout)
	defer cancel()
	if err := db.Pool.Ping(ctx); err != nil {
		return fmt.Errorf("ping database: %w", err)
	}
	return nil
}

// Redact removes the DSN and its password from an error message. pgx already
// masks passwords in its own errors; this is a guard for everything else.
func Redact(err error, dsn string) error {
	if err == nil || dsn == "" {
		return err
	}
	msg := err.Error()
	redacted := strings.ReplaceAll(msg, dsn, "[dsn]")
	if pc, perr := pgxpool.ParseConfig(dsn); perr == nil && pc.ConnConfig.Password != "" {
		redacted = strings.ReplaceAll(redacted, pc.ConnConfig.Password, "[password]")
	}
	if redacted == msg {
		return err
	}
	return redactedError{msg: redacted, err: err}
}

// redactedError keeps errors.Is/As working on the original chain while
// printing the redacted text.
type redactedError struct {
	msg string
	err error
}

func (e redactedError) Error() string { return e.msg }
func (e redactedError) Unwrap() error { return e.err }
