// Package command is the composition root: CLI, configuration and wiring.
package command

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/maniack/gorage/internal/app"
	"github.com/maniack/gorage/internal/fx"
	"github.com/maniack/gorage/internal/store"
)

// New builds the root command. Logs go to errOut; command output to out.
func New(version string, out, errOut io.Writer) *cli.Command {
	var (
		cfg    Config
		logger *slog.Logger
	)
	s := &settings{path: &cfg.Path}
	flags := []cli.Flag{
		&cli.StringFlag{Name: "config", Usage: "YAML config file (keys are flag names with _ instead of -)", Destination: &cfg.Path, Sources: cli.EnvVars(envPrefix + "CONFIG")},
		s.str("log-format", "log format: json or text (--dev forces text)", "json", &cfg.LogFormat),
		s.str("log-level", "log level: debug, info, warn or error", "info", &cfg.LogLevel),
		s.str("listen", "app listener address (API and SPA)", ":8080", &cfg.Listen),
		s.str("ops-listen", "ops listener address (/healthz, /readyz, /metrics)", ":9090", &cfg.OpsListen),
		s.boolean("dev", "local development mode; requires a loopback --listen", false, &cfg.Dev),
		s.duration("shutdown-timeout", "how long to wait for in-flight requests on shutdown", 15*time.Second, &cfg.ShutdownTimeout),
		s.str("db-dsn", "PostgreSQL DSN (secret: prefer GORAGE_DB_DSN)", "", &cfg.DBDSN),
		s.integer("db-max-conns", "maximum connections in the database pool", store.DefaultMaxConns, &cfg.DBMaxConns),
		s.boolean("migrate", "serve: apply pending migrations at startup", true, &cfg.Migrate),
		s.str("telegram-token", "Telegram bot token; enables Telegram sign-in (secret: prefer GORAGE_TELEGRAM_TOKEN)", "", &cfg.TelegramToken),
		s.str("telegram-mode", "off | polling (local runs: long polling, one process) | webhook (production)", "off", &cfg.TelegramMode),
		s.str("telegram-bot-username", "the bot's username without @: Login Widget, start links", "", &cfg.TelegramBot),
		s.str("telegram-webhook-secret", "secret Telegram sends with webhook updates (secret: prefer GORAGE_TELEGRAM_WEBHOOK_SECRET)", "", &cfg.WebhookSecret),
		s.str("public-url", "public origin of the app, e.g. https://market.example.org: webhook and Mini App buttons", "", &cfg.PublicURL),
		s.str("server-name", "name other gorage servers and members of shared communities see; default: the host of --public-url", "", &cfg.ServerName),
		s.duration("backup-interval", "how often copies on backup servers are renewed", app.DefaultCopyEvery, &cfg.BackupInterval),
		s.integer("backup-max-size", "MiB one community of another server may take here", app.DefaultMaxCopySize>>20, &cfg.BackupMaxSizeMB),
		s.duration("telegram-auth-ttl", "maximum age of Telegram sign-in data (auth_date)", 24*time.Hour, &cfg.TelegramAuthTTL),
		s.int64s("admin-tg-ids", "Telegram user ids of instance admins (comma-separated in env)", &cfg.AdminTgIDs),
		s.str("dev-users-file", "YAML file with dev sign-in identities (requires --dev)", "", &cfg.DevUsersFile),
		s.str("dev-seed-file", "YAML file with dev seed data for `dev seed` (requires --dev)", "", &cfg.DevSeedFile),
		s.str("blob-url", "photo storage, file:// URL (relative paths allowed)", "file://./var/blobs", &cfg.BlobURL),
		s.integer("read-rate", "reads of listings, profiles and member lists per user per minute; 0 = unlimited", 120, &cfg.ReadRate),
		s.integer("read-burst", "burst allowance on top of --read-rate", 60, &cfg.ReadBurst),
		s.integer("scrape-threshold", "distinct listings and profiles opened within an hour that alert moderators; 0 = off", 150, &cfg.ScrapeThreshold),
		s.integer("invite-quota-base", "invites per window a member gets when a community limits them", 3, &cfg.InviteQuota.Base),
		s.integer("invite-quota-cap", "the most invites per window, bonuses included", 10, &cfg.InviteQuota.Cap),
		s.duration("invite-quota-window", "rolling window of the invite quota and its review bonus", 30*24*time.Hour, &cfg.InviteQuota.Window),
		s.integer("invite-quota-free-members", "active members below which a community's invite quota does not apply", 50, &cfg.InviteQuota.FreeMembers),
		s.duration("invite-penalty", "how long a member's quota is 0 after an invitee is banned or suspended", 30*24*time.Hour, &cfg.InviteQuota.Penalty),
		s.duration("deal-autoconfirm", "how long a deal confirmed by one side waits for the other before it completes on its own", 7*24*time.Hour, &cfg.DealAutoConfirm),
		s.str("admin-name", "who runs this server and answers for its data; shown on the privacy page", "", &cfg.AdminName),
		s.str("admin-contact", "how to reach them: an e-mail address or an https link", "", &cfg.AdminContact),
		s.duration("chat-retention", "how long chats are kept after their listing was closed", 365*24*time.Hour, &cfg.ChatRetention),
		s.duration("ban-retention", "how long a ban outlives a deleted account, as a keyed hash of the Telegram id", 365*24*time.Hour, &cfg.BanRetention),
		s.str("trust-weights", "what makes a member experienced, e.g. deal=10,met=5,good_review=5,month=1,invitee=3,bad_review=-15,cancelled=-5,hidden=-20,warning=-15,bad_invitee=-10 (the defaults; set your own, these are public)", "", &cfg.TrustWeights),
		s.float("trust-threshold", "score from which a member is marked as experienced", app.DefaultTrustRules().Threshold, &cfg.TrustThreshold),
		s.str("fx-provider", "exchange rates: erapi (with frankfurter as a fallback) | frankfurter | none (no requests)", fx.ModeERAPI, &cfg.FXProvider),
		s.str("otlp-endpoint", "OTLP/HTTP traces URL, e.g. http://collector:4318/v1/traces; empty disables tracing", "", &cfg.OTLPEndpoint),
		s.float("trace-sample-ratio", "share of new traces to record, 0..1; a caller's decision (traceparent) wins", 0.1, &cfg.TraceSample),
		s.str("photo-url-secret", "secret for signed photo URLs, ≥ 32 chars; random per process if empty (secret: prefer GORAGE_PHOTO_URL_SECRET)", "", &cfg.PhotoURLSecret),
	}
	requireDB := func(ctx context.Context, _ *cli.Command) (context.Context, error) {
		return ctx, cfg.requireDB()
	}
	s.envs = append(s.envs, envPrefix+"CONFIG")

	return &cli.Command{
		Name:      "gorage",
		Usage:     "garage-sale marketplace for closed communities",
		Version:   version,
		Writer:    out,
		ErrWriter: errOut,
		Flags:     flags,
		Before: func(ctx context.Context, _ *cli.Command) (context.Context, error) {
			if err := s.checkEnv(os.Environ()); err != nil {
				return ctx, err
			}
			if err := s.checkFile(); err != nil {
				return ctx, err
			}
			if err := cfg.validate(); err != nil {
				return ctx, err
			}
			logger = newLogger(errOut, &cfg)
			slog.SetDefault(logger)
			return ctx, nil
		},
		Commands: []*cli.Command{
			{
				Name:   "serve",
				Usage:  "run the HTTP server",
				Before: requireDB,
				Action: func(ctx context.Context, _ *cli.Command) error {
					return serve(ctx, &cfg, version, logger)
				},
			},
			migrateCommand(&cfg, requireDB, out, func() *slog.Logger { return logger }),
			communityCommand(&cfg, requireDB, os.Stdin, out, func() *slog.Logger { return logger }),
			rescueKeyCommand(out),
			rescueCommand(os.Stdin, out),
			devCommand(&cfg, requireDB, func() *slog.Logger { return logger }),
			{
				Name:   "config-check",
				Usage:  "validate the configuration for serve and print the effective values (secrets redacted)",
				Before: requireDB,
				Action: func(_ context.Context, _ *cli.Command) error {
					enc := json.NewEncoder(out)
					enc.SetIndent("", "  ")
					return enc.Encode(cfg.snapshot())
				},
			},
		},
	}
}

// Run executes the CLI and reports a failure on errOut.
func Run(ctx context.Context, version string, args []string, out, errOut io.Writer) error {
	if err := New(version, out, errOut).Run(ctx, args); err != nil {
		_, _ = fmt.Fprintf(errOut, "gorage: %v\n", err)
		return err
	}
	return nil
}

func newLogger(w io.Writer, cfg *Config) *slog.Logger {
	var level slog.Level
	// validate() has already restricted the value to known levels.
	_ = level.UnmarshalText([]byte(cfg.LogLevel))
	opts := &slog.HandlerOptions{Level: level}
	if cfg.Dev || cfg.LogFormat == "text" {
		return slog.New(slog.NewTextHandler(w, opts))
	}
	return slog.New(slog.NewJSONHandler(w, opts))
}
