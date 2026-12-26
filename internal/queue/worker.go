package queue

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/maniack/gorage/internal/tracing"
)

// WorkerConfig tunes delivery; zero values take the defaults.
type WorkerConfig struct {
	Concurrency int           // jobs processed at once (default 4)
	Lease       time.Duration // how long a claim is exclusive (default 1 min)
	Poll        time.Duration // fallback polling when no NOTIFY arrives (default 5 s)
	BackoffBase time.Duration // first retry delay (default 5 s), doubled per attempt
	BackoffCap  time.Duration // longest retry delay (default 1 h)
	MaxAttempts int           // give up after this many (default 12)
}

func (c *WorkerConfig) defaults() {
	if c.Concurrency <= 0 {
		c.Concurrency = 4
	}
	if c.Lease <= 0 {
		c.Lease = time.Minute
	}
	if c.Poll <= 0 {
		c.Poll = 5 * time.Second
	}
	if c.BackoffBase <= 0 {
		c.BackoffBase = 5 * time.Second
	}
	if c.BackoffCap <= 0 {
		c.BackoffCap = time.Hour
	}
	if c.MaxAttempts <= 0 {
		c.MaxAttempts = 12
	}
}

// Metrics are the outbox instruments.
type Metrics struct {
	claimed, delivered, retried, failed *prometheus.CounterVec
}

func NewMetrics(reg prometheus.Registerer) *Metrics {
	c := func(name, help string) *prometheus.CounterVec {
		v := prometheus.NewCounterVec(prometheus.CounterOpts{Name: "gorage_outbox_" + name + "_total", Help: help}, []string{"kind"})
		reg.MustRegister(v)
		return v
	}
	return &Metrics{
		claimed:   c("claimed", "Outbox jobs claimed for delivery."),
		delivered: c("delivered", "Outbox jobs delivered."),
		retried:   c("retried", "Outbox deliveries that failed and were rescheduled."),
		failed:    c("failed", "Outbox jobs given up on (permanent error or attempts exhausted)."),
	}
}

// Worker claims due outbox rows and runs their handlers.
type Worker struct {
	pool     *pgxpool.Pool
	handlers map[string]Handler
	cfg      WorkerConfig
	metrics  *Metrics
	logger   *slog.Logger
	wake     chan struct{}
}

func NewWorker(pool *pgxpool.Pool, handlers map[string]Handler, cfg WorkerConfig, metrics *Metrics, logger *slog.Logger) *Worker {
	cfg.defaults()
	return &Worker{pool: pool, handlers: handlers, cfg: cfg, metrics: metrics, logger: logger, wake: make(chan struct{}, 1)}
}

// Wake makes the worker look for work now (called on NOTIFY).
func (w *Worker) Wake() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// Run processes jobs until ctx ends.
func (w *Worker) Run(ctx context.Context) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-w.wake:
		}
		n, err := w.RunOnce(ctx)
		if err != nil && ctx.Err() == nil {
			w.logger.WarnContext(ctx, "outbox claim failed", "error", err)
		}
		next := w.cfg.Poll
		if n == w.cfg.Concurrency {
			next = 0 // a full batch: there may be more
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(next)
	}
}

// claimed is a leased row.
type claimed struct {
	Job
	token string
}

// RunOnce claims one batch, delivers it and returns how many were claimed.
func (w *Worker) RunOnce(ctx context.Context) (int, error) {
	jobs, err := w.claim(ctx)
	if err != nil {
		return 0, err
	}
	var wg sync.WaitGroup
	for _, j := range jobs {
		wg.Go(func() { w.deliver(ctx, j) })
	}
	wg.Wait()
	return len(jobs), nil
}

// claim leases due rows. SKIP LOCKED lets concurrent workers take disjoint
// rows; an expired lease makes a row claimable again (crashed worker).
func (w *Worker) claim(ctx context.Context) ([]claimed, error) {
	rows, err := w.pool.Query(ctx, `
		WITH due AS (
			SELECT id FROM outbox
			WHERE done_at IS NULL AND next_attempt_at <= now() AND (lease_until IS NULL OR lease_until < now())
			ORDER BY next_attempt_at, id
			LIMIT $1
			FOR UPDATE SKIP LOCKED
		)
		UPDATE outbox o SET lease_until = now() + $2::interval, lease_token = gen_random_uuid(), attempts = o.attempts + 1
		FROM due WHERE o.id = due.id
		RETURNING o.id, o.kind, o.payload, o.attempts, o.lease_token::text`,
		w.cfg.Concurrency, w.cfg.Lease.String())
	if err != nil {
		return nil, fmt.Errorf("claim outbox: %w", err)
	}
	defer rows.Close()
	var out []claimed
	for rows.Next() {
		var c claimed
		if err := rows.Scan(&c.ID, &c.Kind, &c.Payload, &c.Attempt, &c.token); err != nil {
			return nil, fmt.Errorf("scan outbox: %w", err)
		}
		out = append(out, c)
		w.metrics.claimed.WithLabelValues(c.Kind).Inc()
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("claim outbox: %w", err)
	}
	return out, nil
}

func (w *Worker) deliver(ctx context.Context, c claimed) {
	err := w.call(ctx, c.Job)
	// Finishing must not be skipped because a shutdown cancelled ctx after
	// the side effect happened.
	fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	log := w.logger.With("job", c.ID, "kind", c.Kind, "attempt", c.Attempt)
	switch {
	case err == nil:
		if w.finish(fctx, c, nil, nil) {
			w.metrics.delivered.WithLabelValues(c.Kind).Inc()
		}
	case IsPermanent(err) || c.Attempt >= w.cfg.MaxAttempts:
		log.WarnContext(ctx, "outbox job failed for good", "error", err)
		if w.finish(fctx, c, err, nil) {
			w.metrics.failed.WithLabelValues(c.Kind).Inc()
		}
	default:
		delay := w.backoff(c.Attempt)
		var ra *RetryAfter
		if errors.As(err, &ra) && ra.After > 0 {
			delay = ra.After
		}
		log.InfoContext(ctx, "outbox job will be retried", "error", err, "retry_in", delay.String())
		next := time.Now().Add(delay)
		if w.finish(fctx, c, err, &next) {
			w.metrics.retried.WithLabelValues(c.Kind).Inc()
		}
	}
}

// call runs the handler, turning a panic into an error so one bad job does
// not stop the worker.
func (w *Worker) call(ctx context.Context, j Job) (err error) {
	h, ok := w.handlers[j.Kind]
	if !ok {
		return Permanent(fmt.Errorf("no handler for kind %q", j.Kind))
	}
	defer func() {
		if r := recover(); r != nil {
			w.logger.ErrorContext(ctx, "outbox handler panic", "kind", j.Kind, "job", j.ID, "panic", r, "stack", string(debug.Stack()))
			err = fmt.Errorf("handler panic: %v", r)
		}
	}()
	ctx, span := tracing.Start(ctx, "outbox "+j.Kind, trace.SpanKindConsumer, attribute.Int("gorage.attempt", j.Attempt))
	defer func() { tracing.End(span, err) }()
	return h(ctx, j)
}

func (w *Worker) backoff(attempt int) time.Duration {
	d := w.cfg.BackoffBase
	for i := 1; i < attempt && d < w.cfg.BackoffCap; i++ {
		d *= 2
	}
	return min(d, w.cfg.BackoffCap)
}

// finish records the outcome if this worker still holds the lease: a worker
// whose lease expired and was re-claimed must not overwrite the new owner.
// next == nil finishes the row; otherwise it is rescheduled.
func (w *Worker) finish(ctx context.Context, c claimed, jobErr error, next *time.Time) bool {
	var lastErr *string
	if jobErr != nil {
		s := jobErr.Error()
		if len(s) > 1000 {
			s = s[:1000]
		}
		lastErr = &s
	}
	var q string
	var args []any
	if next == nil {
		q = `UPDATE outbox SET done_at = now(), lease_until = NULL, last_error = $3 WHERE id = $1 AND lease_token = $2::uuid AND done_at IS NULL`
		args = []any{c.ID, c.token, lastErr}
	} else {
		q = `UPDATE outbox SET next_attempt_at = $4, lease_until = NULL, last_error = $3 WHERE id = $1 AND lease_token = $2::uuid AND done_at IS NULL`
		args = []any{c.ID, c.token, lastErr, *next}
	}
	tag, err := w.pool.Exec(ctx, q, args...)
	if err != nil {
		w.logger.ErrorContext(ctx, "outbox finish failed", "job", c.ID, "error", err)
		return false
	}
	if tag.RowsAffected() == 0 {
		w.logger.WarnContext(ctx, "outbox lease lost; another worker owns the job", "job", c.ID)
		return false
	}
	return true
}
