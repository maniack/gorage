package command

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"text/tabwriter"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/maniack/gorage/internal/store"
)

func migrateCommand(cfg *Config, before cli.BeforeFunc, out io.Writer, logger func() *slog.Logger) *cli.Command {
	// withMigrator connects once, failing fast (unlike serve, which waits for
	// the database): an operator running migrate wants an answer now.
	withMigrator := func(ctx context.Context, fn func(*store.Migrator) error) error {
		db, err := store.Open(ctx, cfg.db())
		if err != nil {
			return err
		}
		defer db.Close()
		if err := db.Ping(ctx); err != nil {
			return store.Redact(err, cfg.DBDSN)
		}
		m, err := store.NewMigrator(db, logger())
		if err != nil {
			return err
		}
		return store.Redact(fn(m), cfg.DBDSN)
	}
	return &cli.Command{
		Name:   "migrate",
		Usage:  "manage database migrations",
		Before: before,
		Commands: []*cli.Command{
			{
				Name:  "up",
				Usage: "apply all pending migrations",
				Action: func(ctx context.Context, _ *cli.Command) error {
					return withMigrator(ctx, func(m *store.Migrator) error {
						n, err := m.Up(ctx)
						if err != nil {
							return err
						}
						_, err = fmt.Fprintf(out, "applied %d migration(s)\n", n)
						return err
					})
				},
			},
			{
				Name:  "down",
				Usage: "roll back the most recent migration",
				Action: func(ctx context.Context, _ *cli.Command) error {
					return withMigrator(ctx, func(m *store.Migrator) error { return m.Down(ctx) })
				},
			},
			{
				Name:  "status",
				Usage: "list migrations and when they were applied",
				Action: func(ctx context.Context, _ *cli.Command) error {
					return withMigrator(ctx, func(m *store.Migrator) error {
						st, err := m.Status(ctx)
						if err != nil {
							return err
						}
						return printStatus(out, st)
					})
				},
			},
		},
	}
}

func printStatus(out io.Writer, st []store.MigrationStatus) error {
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	if _, err := fmt.Fprintln(tw, "VERSION\tAPPLIED AT\tFILE"); err != nil {
		return err
	}
	for _, s := range st {
		applied := "pending"
		if !s.AppliedAt.IsZero() {
			applied = s.AppliedAt.UTC().Format(time.RFC3339)
		}
		if _, err := fmt.Fprintf(tw, "%d\t%s\t%s\n", s.Version, applied, s.Name); err != nil {
			return err
		}
	}
	return tw.Flush()
}
