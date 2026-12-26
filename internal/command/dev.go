package command

import (
	"context"
	"errors"
	"log/slog"

	"github.com/urfave/cli/v3"

	"github.com/maniack/gorage/internal/devmode"
	"github.com/maniack/gorage/internal/media"
	"github.com/maniack/gorage/internal/store"
)

func devCommand(cfg *Config, requireDB cli.BeforeFunc, logger func() *slog.Logger) *cli.Command {
	return &cli.Command{
		Name:  "dev",
		Usage: "local development helpers (require --dev)",
		Before: func(ctx context.Context, cmd *cli.Command) (context.Context, error) {
			if !cfg.Dev {
				return ctx, errors.New("dev commands require --dev")
			}
			return requireDB(ctx, cmd)
		},
		Commands: []*cli.Command{{
			Name:  "seed",
			Usage: "apply migrations and load the dev users and seed files (idempotent)",
			Action: func(ctx context.Context, _ *cli.Command) error {
				if cfg.DevUsersFile == "" || cfg.DevSeedFile == "" {
					return errors.New("dev seed needs --dev-users-file and --dev-seed-file")
				}
				users, err := devmode.LoadUsers(cfg.DevUsersFile)
				if err != nil {
					return err
				}
				seed, err := devmode.LoadSeed(cfg.DevSeedFile, users)
				if err != nil {
					return err
				}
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
				if _, err := m.Up(ctx); err != nil {
					return store.Redact(err, cfg.DBDSN)
				}
				blobs, err := media.OpenStore(cfg.BlobURL)
				if err != nil {
					return err
				}
				defer blobs.Close()
				if err := devmode.Apply(ctx, db, blobs, users, seed); err != nil {
					return store.Redact(err, cfg.DBDSN)
				}
				logger().InfoContext(ctx, "dev seed applied", "users", len(users), "communities", len(seed.Communities))
				return nil
			},
		}},
	}
}
