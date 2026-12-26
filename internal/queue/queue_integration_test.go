//go:build integration

package queue

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/maniack/gorage/internal/store"
	"github.com/maniack/gorage/internal/testutil/pgtest"
)

func openDB(t *testing.T) *store.DB {
	t.Helper()
	db, err := store.Open(t.Context(), store.Config{DSN: pgtest.NewDatabase(t), MaxConns: 16})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	m, err := store.NewMigrator(db, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
	return db
}

func enqueue(t *testing.T, db *store.DB, msgs ...Message) {
	t.Helper()
	if err := db.InTx(t.Context(), func(tx *store.DB) error { return Enqueue(t.Context(), tx.Gorm, msgs...) }); err != nil {
		t.Fatal(err)
	}
}

func newWorker(db *store.DB, h map[string]Handler, cfg WorkerConfig) *Worker {
	return NewWorker(db.Pool, h, cfg, NewMetrics(prometheus.NewRegistry()), slog.New(slog.DiscardHandler))
}

type row struct {
	Attempts  int
	Done      bool
	LastError *string
}

func outboxRow(t *testing.T, db *store.DB, id int64) row {
	t.Helper()
	var r row
	err := db.Pool.QueryRow(t.Context(), `SELECT attempts, done_at IS NOT NULL, last_error FROM outbox WHERE id = $1`, id).Scan(&r.Attempts, &r.Done, &r.LastError)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestEnqueueIsTransactional(t *testing.T) {
	db := openDB(t)
	_ = db.InTx(t.Context(), func(tx *store.DB) error {
		if err := Enqueue(t.Context(), tx.Gorm, Message{Kind: "k", Payload: map[string]int{"n": 1}}); err != nil {
			t.Fatal(err)
		}
		return errors.New("business change failed")
	})
	enqueue(t, db, Message{Kind: "k", Payload: 1, DedupeKey: "once"}, Message{Kind: "k", Payload: 2, DedupeKey: "once"})
	enqueue(t, db, Message{Kind: "k", Payload: 3, DedupeKey: "once"})
	var n int
	if err := db.Pool.QueryRow(t.Context(), `SELECT count(*) FROM outbox`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("%d rows; a rolled-back enqueue or a repeated dedupe key slipped through", n)
	}
}

func TestTwoWorkersNeverDeliverTheSameRow(t *testing.T) {
	db := openDB(t)
	const n = 200
	msgs := make([]Message, n)
	for i := range msgs {
		msgs[i] = Message{Kind: "count", Payload: i}
	}
	enqueue(t, db, msgs...)

	var mu sync.Mutex
	seen := map[int64]int{}
	h := map[string]Handler{"count": func(_ context.Context, j Job) error {
		mu.Lock()
		seen[j.ID]++
		mu.Unlock()
		time.Sleep(time.Millisecond)
		return nil
	}}
	cfg := WorkerConfig{Concurrency: 8}
	workers := []*Worker{newWorker(db, h, cfg), newWorker(db, h, cfg), newWorker(db, h, cfg)}
	var wg sync.WaitGroup
	for _, w := range workers {
		wg.Go(func() {
			for {
				k, err := w.RunOnce(t.Context())
				if err != nil {
					t.Error(err)
					return
				}
				if k == 0 {
					return
				}
			}
		})
	}
	wg.Wait()
	if len(seen) != n {
		t.Fatalf("delivered %d distinct rows, want %d", len(seen), n)
	}
	for id, c := range seen {
		if c != 1 {
			t.Errorf("row %d delivered %d times", id, c)
		}
	}
}

func TestExpiredLeaseIsReclaimedAndStaleWorkerCannotFinish(t *testing.T) {
	db := openDB(t)
	enqueue(t, db, Message{Kind: "slow", Payload: nil})

	release := make(chan struct{})
	var calls atomic.Int32
	slow := newWorker(db, map[string]Handler{"slow": func(context.Context, Job) error {
		if calls.Add(1) == 1 {
			<-release // the first worker hangs past its lease
		}
		return nil
	}}, WorkerConfig{Lease: 200 * time.Millisecond})

	done := make(chan struct{})
	go func() { _, _ = slow.RunOnce(t.Context()); close(done) }()
	time.Sleep(400 * time.Millisecond) // lease expired

	// A second worker re-claims the row and delivers it.
	fast := newWorker(db, map[string]Handler{"slow": func(context.Context, Job) error { calls.Add(1); return nil }}, WorkerConfig{})
	if k, err := fast.RunOnce(t.Context()); err != nil || k != 1 {
		t.Fatalf("re-claim: %d, %v", k, err)
	}
	var id int64
	if err := db.Pool.QueryRow(t.Context(), `SELECT id FROM outbox`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if r := outboxRow(t, db, id); !r.Done || r.Attempts != 2 {
		t.Fatalf("after re-claim: %+v", r)
	}
	// Make the row look open again so that a stale finish would be visible.
	if _, err := db.Pool.Exec(t.Context(), `UPDATE outbox SET done_at = NULL, last_error = 'owned by the second worker'`); err != nil {
		t.Fatal(err)
	}
	close(release)
	<-done
	r := outboxRow(t, db, id)
	if r.Done || r.LastError == nil || *r.LastError != "owned by the second worker" {
		t.Fatalf("the stale worker finished a row it no longer owns: %+v", r)
	}
}

func TestRetriesBackoffAndGivingUp(t *testing.T) {
	db := openDB(t)
	enqueue(t, db, Message{Kind: "flaky", Payload: nil}, Message{Kind: "blocked", Payload: nil},
		Message{Kind: "ratelimited", Payload: nil}, Message{Kind: "panics", Payload: nil}, Message{Kind: "unknown", Payload: nil})
	h := map[string]Handler{
		"flaky":       func(context.Context, Job) error { return errors.New("temporary") },
		"blocked":     func(context.Context, Job) error { return Permanent(errors.New("bot was blocked")) },
		"ratelimited": func(context.Context, Job) error { return &RetryAfter{After: 42 * time.Second, Err: errors.New("429")} },
		"panics":      func(context.Context, Job) error { panic("boom") },
	}
	w := newWorker(db, h, WorkerConfig{Concurrency: 8, BackoffBase: time.Second, MaxAttempts: 3})
	if _, err := w.RunOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	type state struct {
		Kind  string
		Done  bool
		Delay float64
	}
	rows, err := db.Pool.Query(t.Context(), `SELECT kind, done_at IS NOT NULL, extract(epoch FROM next_attempt_at - now()) FROM outbox ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]state{}
	for rows.Next() {
		var s state
		if err := rows.Scan(&s.Kind, &s.Done, &s.Delay); err != nil {
			t.Fatal(err)
		}
		got[s.Kind] = s
	}
	rows.Close()
	if s := got["flaky"]; s.Done || s.Delay < 0.5 || s.Delay > 1.5 {
		t.Errorf("flaky: %+v (want a ~1 s retry)", s)
	}
	if s := got["ratelimited"]; s.Done || s.Delay < 40 || s.Delay > 43 {
		t.Errorf("ratelimited: %+v (want retry_after honoured)", s)
	}
	if !got["blocked"].Done || !got["unknown"].Done {
		t.Errorf("permanent failures must stop: %+v %+v", got["blocked"], got["unknown"])
	}
	if s := got["panics"]; s.Done {
		t.Errorf("a panic is retried like an error: %+v", s)
	}

	// Attempts run out.
	for range 2 {
		if _, err := db.Pool.Exec(t.Context(), `UPDATE outbox SET next_attempt_at = now() WHERE kind = 'flaky'`); err != nil {
			t.Fatal(err)
		}
		if _, err := w.RunOnce(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	var done bool
	var attempts int
	if err := db.Pool.QueryRow(t.Context(), `SELECT done_at IS NOT NULL, attempts FROM outbox WHERE kind = 'flaky'`).Scan(&done, &attempts); err != nil {
		t.Fatal(err)
	}
	if !done || attempts != 3 {
		t.Errorf("flaky after max attempts: done=%v attempts=%d", done, attempts)
	}
}

func TestBackoffIsExponentialAndCapped(t *testing.T) {
	w := &Worker{cfg: WorkerConfig{BackoffBase: time.Second, BackoffCap: 10 * time.Second}}
	for attempt, want := range map[int]time.Duration{1: time.Second, 2: 2 * time.Second, 3: 4 * time.Second, 4: 8 * time.Second, 5: 10 * time.Second, 30: 10 * time.Second} {
		if got := w.backoff(attempt); got != want {
			t.Errorf("attempt %d: %v, want %v", attempt, got, want)
		}
	}
}

func TestIntervalJobs(t *testing.T) {
	db := openDB(t)
	var runs atomic.Int32
	job := IntervalJob{Name: "tick", Every: time.Hour, Run: func(context.Context) error { runs.Add(1); return nil }}
	at := time.Date(2026, 12, 20, 10, 15, 0, 0, time.UTC)
	newSched := func(name string) *Scheduler {
		s := NewScheduler(db.Pool, name, []IntervalJob{job}, slog.New(slog.DiscardHandler))
		s.SetClock(func() time.Time { return at })
		return s
	}
	a, b := newSched("a"), newSched("b")

	var wg sync.WaitGroup
	for _, s := range []*Scheduler{a, b, a, b} {
		wg.Go(func() { s.RunDue(t.Context()) })
	}
	wg.Wait()
	if runs.Load() != 1 {
		t.Fatalf("one fire time ran %d times across replicas", runs.Load())
	}

	// Later in the same hour: nothing to do.
	at = at.Add(30 * time.Minute)
	a.RunDue(t.Context())
	// A five-hour outage: only the latest missed fire time runs, once.
	at = at.Add(5 * time.Hour)
	a.RunDue(t.Context())
	b.RunDue(t.Context())
	if runs.Load() != 2 {
		t.Fatalf("after an outage: %d runs, want 2", runs.Load())
	}
}

func TestIntervalJobPanicIsContained(t *testing.T) {
	db := openDB(t)
	var after atomic.Bool
	s := NewScheduler(db.Pool, "x", []IntervalJob{
		{Name: "bad", Every: time.Hour, Run: func(context.Context) error { panic("boom") }},
		{Name: "good", Every: time.Hour, Run: func(context.Context) error { after.Store(true); return nil }},
	}, slog.New(slog.DiscardHandler))
	if ran := s.RunDue(t.Context()); len(ran) != 2 || !after.Load() {
		t.Fatalf("ran %v, good job ran: %v", ran, after.Load())
	}
}
