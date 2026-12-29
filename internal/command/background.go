package command

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/maniack/gorage/internal/app"
	"github.com/maniack/gorage/internal/events"
	"github.com/maniack/gorage/internal/notify"
	"github.com/maniack/gorage/internal/queue"
	"github.com/maniack/gorage/internal/store"
	tgbot "github.com/maniack/gorage/internal/telegram/bot"
)

// tgUpdatesKeep: updates hold what people wrote to the bot, so they are kept
// only as long as they help to debug; Telegram redelivers for a day at most.
const tgUpdatesKeep = 30 * 24 * time.Hour

// background is the work serve runs besides HTTP (DESIGN §10.3).
type background struct {
	hub     *events.Hub
	worker  *queue.Worker
	sched   *queue.Scheduler
	peers   *queue.Scheduler
	devSink *notify.DevSink
	tg      func(ctx context.Context) // polling, or webhook registration
	wg      sync.WaitGroup
}

func newBackground(cfg *Config, db *store.DB, deals *app.Deals, rates *app.FX, backups *app.Backups, accounts *app.Accounts, marks *app.TrustMarks, reg prometheus.Registerer, logger *slog.Logger) (*background, error) {
	b := &background{}
	var notifiers notify.Tee
	if cfg.TelegramMode != "off" {
		tgCfg := tgbot.Config{Token: cfg.TelegramToken, PublicURL: cfg.PublicURL, Logger: logger}
		client, err := tgbot.New(tgCfg)
		if err != nil {
			return nil, err
		}
		notifiers = append(notifiers, client.Notifier(tgbot.Blocked(db)))
		switch cfg.TelegramMode {
		case "polling":
			// Poll returns early only when it cannot start (database or
			// network down, bad token); retry instead of going deaf.
			b.tg = func(ctx context.Context) {
				retry(ctx, logger, "telegram polling", func(ctx context.Context) error {
					last, err := db.LastTelegramUpdateID(ctx)
					if err != nil {
						return err
					}
					return tgbot.Poll(ctx, tgCfg, last, app.NewBot(db).Store)
				})
			}
		case "webhook":
			// Every replica registers the webhook when it starts (DESIGN §8):
			// setWebhook is idempotent, and after a secret rotation the new
			// pods register the new secret while old ones do not re-register.
			b.tg = registerWebhook(client, cfg.PublicURL, cfg.WebhookSecret, logger)
		}
	}
	if cfg.Dev {
		// Dev mode records what the bot sends (or would send without one), DESIGN §8.
		// Last, so a Telegram failure retried by the outbox is recorded once.
		b.devSink = notify.NewDevSink(200)
		notifiers = append(notifiers, b.devSink)
	}
	publish := func(ctx context.Context, userID int64, typ string, data any) error {
		return events.Publish(ctx, db.Gorm, []int64{userID}, typ, data)
	}
	b.worker = queue.NewWorker(db.Pool, map[string]queue.Handler{
		notify.Kind:            notify.Handler(db, notifiers, publish, logger),
		app.TelegramUpdateKind: app.NewBot(db).Handler(),
	}, queue.WorkerConfig{}, queue.NewMetrics(reg), logger)
	b.hub = events.NewHub(db.Pool.Config().ConnConfig, map[string]func(){queue.Channel: b.worker.Wake}, logger)
	journals := newJournalVerifier(db, reg, logger)
	b.sched = queue.NewScheduler(db.Pool, instanceID(), []queue.IntervalJob{
		{Name: "session-cleanup", Every: time.Hour, Run: func(ctx context.Context) error {
			_, err := db.Pool.Exec(ctx, `DELETE FROM sessions WHERE expires_at < now()`)
			return err
		}},
		// Whether this server was running when another one took the lead.
		{Name: "uptime", Every: time.Minute, Run: func(ctx context.Context) error { return db.Beat(ctx, time.Now().UTC()) }},
		{Name: "deal-autoconfirm", Every: 15 * time.Minute, Run: func(ctx context.Context) error {
			n, err := deals.AutoCompleteDue(ctx)
			if n > 0 {
				logger.InfoContext(ctx, "deals completed automatically", "count", n)
			}
			return err
		}},
		// Hourly, but it fetches only when the rates are 12 h old: a provider
		// outage is then retried within the hour.
		{Name: "fx-refresh", Every: time.Hour, Run: rates.Refresh},
		{Name: "journal-verify", Every: 24 * time.Hour, Run: func(ctx context.Context) error {
			_, err := journals.run(ctx)
			return err
		}},
		{Name: "account-erasure", Every: time.Hour, Run: accounts.EraseDue},
		{Name: "trust-marks", Every: 24 * time.Hour, Run: marks.Update},
		{Name: "retention", Every: 24 * time.Hour, Run: accounts.DropOld},
		{Name: "outbox-cleanup", Every: 6 * time.Hour, Run: func(ctx context.Context) error {
			if err := db.DeleteTelegramUpdates(ctx, time.Now().Add(-tgUpdatesKeep)); err != nil {
				return err
			}
			if _, err := db.Pool.Exec(ctx, `DELETE FROM outbox WHERE done_at < now() - interval '7 days'`); err != nil {
				return err
			}
			_, err := db.Pool.Exec(ctx, `DELETE FROM job_runs WHERE fire_time < now() - interval '30 days'`)
			return err
		}},
	}, logger)
	// Apart from the others: a first copy may take long, and other servers may
	// be slow to answer, but deals must still complete on time.
	b.peers = queue.NewScheduler(db.Pool, instanceID(), []queue.IntervalJob{
		// Tells connected servers our address and which backups are live.
		{Name: "server-greetings", Every: time.Hour, Run: backups.GreetAll},
		{Name: "server-announcement", Every: time.Minute, Run: backups.Announce},
		{Name: "backup-questions", Every: 5 * time.Minute, Run: backups.AskMembers},
		{Name: "backup-merge", Every: time.Minute, Run: backups.MergeAll},
		{Name: "backup-copies", Every: 5 * time.Minute, Run: backups.CopyAll},
		{Name: "backup-cleanup", Every: time.Hour, Run: backups.Cleanup},
	}, logger)
	return b, nil
}

// start runs everything once the schema is ready (the tables must exist).
func (b *background) start(ctx context.Context, ready <-chan struct{}) {
	b.wg.Go(func() {
		select {
		case <-ctx.Done():
			return
		case <-ready:
		}
		var inner sync.WaitGroup
		inner.Go(func() { b.hub.Run(ctx) })
		inner.Go(func() { b.worker.Run(ctx) })
		inner.Go(func() { b.sched.Run(ctx) })
		inner.Go(func() { b.peers.Run(ctx) })
		if b.tg != nil {
			inner.Go(func() { b.tg(ctx) })
		}
		inner.Wait()
	})
}

// wait blocks until the background goroutines have stopped, at most d.
func (b *background) wait(d time.Duration) bool {
	done := make(chan struct{})
	go func() { b.wg.Wait(); close(done) }()
	select {
	case <-done:
		return true
	case <-time.After(d):
		return false
	}
}

// registerWebhook points the bot at <publicURL>/telegram/webhook, retrying
// until Telegram accepts.
func registerWebhook(client *tgbot.Client, publicURL, secret string, logger *slog.Logger) func(context.Context) {
	url := strings.TrimRight(publicURL, "/") + "/telegram/webhook"
	return func(ctx context.Context) {
		retry(ctx, logger, "telegram setWebhook", func(ctx context.Context) error {
			if err := client.SetWebhook(ctx, url, secret); err != nil {
				return err
			}
			logger.InfoContext(ctx, "telegram webhook registered", "url", url)
			return nil
		})
	}
}

// retryBase is the first pause of retry; tests shorten it.
var retryBase = 5 * time.Second

// retry runs fn until it returns nil or ctx ends, backing off from
// retryBase to 5 min between failures.
func retry(ctx context.Context, logger *slog.Logger, what string, fn func(context.Context) error) {
	for delay := retryBase; ctx.Err() == nil; delay = min(2*delay, 5*time.Minute) {
		err := fn(ctx)
		if err == nil || ctx.Err() != nil {
			return
		}
		logger.ErrorContext(ctx, what+" failed; retrying", "error", err, "in", delay)
		select {
		case <-ctx.Done():
		case <-time.After(delay):
		}
	}
}

// instanceID names this process in job_runs: host plus a random suffix,
// since several replicas may share a hostname pattern.
func instanceID() string {
	host, _ := os.Hostname()
	var b [3]byte
	_, _ = rand.Read(b[:]) // crypto/rand.Read never returns an error
	return host + "-" + hex.EncodeToString(b[:])
}
