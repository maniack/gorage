package command

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"

	"github.com/maniack/gorage/internal/api"
	"github.com/maniack/gorage/internal/app"
	"github.com/maniack/gorage/internal/devmode"
	"github.com/maniack/gorage/internal/federation"
	"github.com/maniack/gorage/internal/fx"
	"github.com/maniack/gorage/internal/media"
	"github.com/maniack/gorage/internal/ops"
	"github.com/maniack/gorage/internal/server"
	"github.com/maniack/gorage/internal/store"
	tgbot "github.com/maniack/gorage/internal/telegram/bot"
	"github.com/maniack/gorage/internal/tracing"
	"github.com/maniack/gorage/internal/webui"
)

func serve(ctx context.Context, cfg *Config, version string, logger *slog.Logger) error {
	stopTracing, err := tracing.Setup(ctx, cfg.tracing(version))
	if err != nil {
		return fmt.Errorf("serve: %w", err)
	}
	defer func() {
		flushCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := stopTracing(flushCtx); err != nil {
			logger.WarnContext(ctx, "flush traces", "error", err)
		}
	}()
	reg := prometheus.NewRegistry()
	reg.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		buildInfo(version),
	)
	readiness := ops.NewReadiness(logger, ops.DefaultCheckTimeout)

	db, err := store.Open(ctx, cfg.db())
	if err != nil {
		return fmt.Errorf("serve: %w", err)
	}
	defer db.Close()
	readiness.Register("database", db.Ping)
	migrationsDone, schemaReady := startMigrations(ctx, cfg, db, logger, readiness)
	deals := app.NewDeals(db)
	deals.SetAutoConfirm(cfg.DealAutoConfirm)
	provider, err := fx.New(cfg.FXProvider)
	if err != nil {
		return fmt.Errorf("serve: %w", err)
	}
	rates := app.NewFX(db, provider, logger)
	blobs, err := media.OpenStore(cfg.BlobURL)
	if err != nil {
		return fmt.Errorf("serve: %w", err)
	}
	defer blobs.Close()
	backups := app.NewBackups(db, blobs, federation.NewClient(cfg.Dev), app.ServerConfig{Name: cfg.ServerName, URL: cfg.PublicURL,
		CopyEvery: cfg.BackupInterval, MaxCopySize: int64(cfg.BackupMaxSizeMB) << 20, BotID: botID(cfg.TelegramToken), BotName: cfg.TelegramBot}, logger)
	accounts := app.NewAccounts(db, blobs, app.Retention{Chats: cfg.ChatRetention, Bans: cfg.BanRetention}, cfg.AdminTgIDs, logger)
	if !cfg.Dev && (cfg.AdminName == "" || cfg.AdminContact == "") {
		logger.WarnContext(ctx, "admin-name and admin-contact are not set: the privacy page cannot say who answers for the data")
	}
	rules, err := cfg.trustRules()
	if err != nil {
		return fmt.Errorf("serve: %w", err)
	}
	marks := app.NewTrustMarks(db, rules)
	bg, err := newBackground(cfg, db, deals, rates, backups, accounts, marks, reg, logger)
	if err != nil {
		return fmt.Errorf("serve: %w", err)
	}

	authCfg := app.AuthConfig{BotToken: cfg.TelegramToken, AuthDateTTL: cfg.TelegramAuthTTL, AdminTgIDs: cfg.AdminTgIDs}
	if cfg.Dev {
		authCfg.DevUsers = devmode.Users{}
		if cfg.DevUsersFile != "" {
			if authCfg.DevUsers, err = devmode.LoadUsers(cfg.DevUsersFile); err != nil {
				return fmt.Errorf("serve: %w", err)
			}
		}
	}
	listings := app.NewListings(db)
	communities := app.NewCommunities(db)
	communities.SetInviteQuota(cfg.InviteQuota)
	signer := app.NewPhotoSigner(photoSecret(ctx, cfg, logger))
	photos := app.NewPhotos(db, listings, blobs, signer, logger)
	deps := api.Deps{Logger: logger, Metrics: api.NewMetrics(reg), Web: webui.Dist(),
		Auth: app.NewAuth(db, authCfg), Communities: communities, Moderation: app.NewModeration(db, communities, cfg.AdminTgIDs),
		Avatars: app.NewAvatars(db, blobs, signer, logger), FX: rates, Backups: backups, Accounts: accounts, Marks: marks,
		Guard: app.NewGuard(db, app.GuardConfig{ReadsPerMinute: cfg.ReadRate, Burst: cfg.ReadBurst, ScrapeThreshold: cfg.ScrapeThreshold}, logger), Listings: listings, Photos: photos, Conversations: app.NewConversations(db), Deals: deals,
		Hub: bg.hub, DevSink: bg.devSink, Public: api.PublicConfig{TelegramBot: cfg.TelegramBot, Dev: cfg.Dev, Version: version, Federation: backups.Enabled(),
			AdminName: cfg.AdminName, AdminContact: cfg.AdminContact, ChatRetentionDays: days(cfg.ChatRetention), BanRetentionDays: days(cfg.BanRetention)}}
	if cfg.TelegramMode == "webhook" {
		deps.TelegramWebhook = tgbot.WebhookHandler(cfg.WebhookSecret, app.NewBot(db).Store, logger)
	}
	router := api.NewRouter(deps)

	srv := server.New(cfg.server(), logger, router, ops.Handler(readiness, reg), readiness)
	if err := srv.Listen(ctx); err != nil {
		return fmt.Errorf("serve: %w", err)
	}
	srv.OnShutdown(bg.hub.Close) // end SSE streams so shutdown does not wait for its timeout
	bg.start(ctx, schemaReady)
	logger.InfoContext(ctx, "starting gorage", "version", version, "dev", cfg.Dev)
	if cfg.Dev {
		logger.WarnContext(ctx, "dev mode is on: never expose this instance")
	}
	runErr := srv.Run(ctx)
	// Shutdown must not hang on a blocked startup step; the migration
	// goroutine honours ctx, this only bounds a misbehaving one.
	select {
	case <-migrationsDone:
	case <-time.After(5 * time.Second):
		logger.WarnContext(ctx, "migrations did not stop in time")
	}
	if !bg.wait(10 * time.Second) {
		logger.WarnContext(ctx, "background work did not stop in time")
	}
	if runErr != nil {
		return fmt.Errorf("serve: %w", runErr)
	}
	logger.InfoContext(ctx, "stopped")
	return nil
}

// days rounds up: the page must not promise less than the server keeps.
func days(d time.Duration) int { return int((d + 24*time.Hour - 1) / (24 * time.Hour)) }

var errMigrationsPending = errors.New("migrations not applied yet")

// startMigrations applies migrations in the background, retrying while the
// database is unreachable; readiness fails until they are done. done closes
// when the goroutine exits; ready closes once the schema is up to date.
func startMigrations(ctx context.Context, cfg *Config, db *store.DB, logger *slog.Logger, readiness *ops.Readiness) (done, ready <-chan struct{}) {
	doneCh, readyCh := make(chan struct{}), make(chan struct{})
	if !cfg.Migrate {
		close(doneCh)
		close(readyCh)
		return doneCh, readyCh
	}
	var applied atomic.Bool
	readiness.Register("migrations", func(context.Context) error {
		if applied.Load() {
			return nil
		}
		return errMigrationsPending
	})
	go func() {
		defer close(doneCh)
		m, err := store.NewMigrator(db, logger)
		if err != nil {
			logger.ErrorContext(ctx, "migrations disabled", "error", err)
			return
		}
		if err := m.UpUntilDone(ctx, time.Second, 30*time.Second); err != nil {
			return // ctx ended
		}
		applied.Store(true)
		close(readyCh)
		logger.InfoContext(ctx, "database schema is up to date")
	}()
	return doneCh, readyCh
}

// photoSecret returns the configured secret or a random one. A random secret
// is fine for one local process but breaks photo URLs on restart and across
// replicas, hence the warning outside dev mode.
func photoSecret(ctx context.Context, cfg *Config, logger *slog.Logger) []byte {
	if cfg.PhotoURLSecret != "" {
		return []byte(cfg.PhotoURLSecret)
	}
	if !cfg.Dev {
		logger.WarnContext(ctx, "photo-url-secret is not set: photo URLs break on restart and across replicas")
	}
	secret := make([]byte, 32)
	_, _ = rand.Read(secret) // crypto/rand.Read never returns an error
	return secret
}

func buildInfo(version string) prometheus.Collector {
	g := prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "gorage_build_info",
		Help: "Build information; the value is always 1.",
	}, []string{"version"})
	g.WithLabelValues(version).Set(1)
	return g
}

// botID is the public part of a bot token; 0 if there is none.
func botID(token string) int64 {
	number, _, _ := strings.Cut(token, ":")
	id, err := strconv.ParseInt(number, 10, 64)
	if err != nil {
		return 0
	}
	return id
}
