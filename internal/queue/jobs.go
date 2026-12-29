package queue

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/trace"

	"github.com/maniack/gorage/internal/tracing"
)

// IntervalJob runs every Every on a grid shared by all replicas.
type IntervalJob struct {
	Name  string
	Every time.Duration
	Run   func(ctx context.Context) error
}

// Scheduler fires interval jobs. Fire times are now.Truncate(Every), so all
// replicas agree on them; the first replica to insert (job, fire_time) into
// job_runs runs it. After an outage only the latest missed fire time is
// considered, so a long outage costs one run, not a burst.
type Scheduler struct {
	pool     *pgxpool.Pool
	jobs     []IntervalJob
	instance string
	tick     time.Duration
	logger   *slog.Logger
	now      func() time.Time
}

func NewScheduler(pool *pgxpool.Pool, instance string, jobs []IntervalJob, logger *slog.Logger) *Scheduler {
	return &Scheduler{pool: pool, jobs: jobs, instance: instance, tick: 30 * time.Second, logger: logger,
		now: func() time.Time { return time.Now().UTC() }}
}

// SetClock replaces the clock; for tests.
func (s *Scheduler) SetClock(now func() time.Time) { s.now = now }

// Run checks the jobs at once and then every tick until ctx ends.
func (s *Scheduler) Run(ctx context.Context) {
	t := time.NewTicker(s.tick)
	defer t.Stop()
	for {
		s.RunDue(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// RunDue runs every job whose current fire time nobody has claimed yet and
// returns the names of the jobs it ran.
func (s *Scheduler) RunDue(ctx context.Context) []string {
	var ran []string
	for _, j := range s.jobs {
		fire := s.now().Truncate(j.Every)
		tag, err := s.pool.Exec(ctx,
			`INSERT INTO job_runs (job, fire_time, claimed_by) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`,
			j.Name, fire, s.instance)
		if err != nil {
			if ctx.Err() == nil {
				s.logger.WarnContext(ctx, "job claim failed", "job", j.Name, "error", err)
			}
			continue
		}
		if tag.RowsAffected() == 0 {
			continue // already run (or running) for this fire time
		}
		start := time.Now()
		if err := s.run(ctx, j); err != nil {
			s.logger.ErrorContext(ctx, "job failed", "job", j.Name, "fire_time", fire, "error", err)
		} else {
			// Routine, several times a minute; failures are logged above.
			s.logger.DebugContext(ctx, "job done", "job", j.Name, "fire_time", fire, "duration_ms", time.Since(start).Milliseconds())
		}
		ran = append(ran, j.Name)
	}
	return ran
}

func (s *Scheduler) run(ctx context.Context, j IntervalJob) (err error) {
	defer func() {
		if r := recover(); r != nil {
			s.logger.ErrorContext(ctx, "job panic", "job", j.Name, "panic", r, "stack", string(debug.Stack()))
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	ctx, span := tracing.Start(ctx, "job "+j.Name, trace.SpanKindInternal)
	defer func() { tracing.End(span, err) }()
	return j.Run(ctx)
}
