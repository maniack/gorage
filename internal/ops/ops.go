// Package ops serves the operational endpoints of the ops listener:
// liveness, readiness and Prometheus metrics.
package ops

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// DefaultCheckTimeout bounds a single readiness check so that one hung
// dependency cannot make /readyz itself hang past the probe timeout.
const DefaultCheckTimeout = 2 * time.Second

// Check reports whether a dependency is usable. It must honour ctx.
type Check func(ctx context.Context) error

// Readiness aggregates named readiness checks. The zero value is not usable;
// use NewReadiness.
type Readiness struct {
	logger  *slog.Logger
	timeout time.Duration

	mu     sync.RWMutex
	checks map[string]Check

	draining atomic.Bool
}

func NewReadiness(logger *slog.Logger, timeout time.Duration) *Readiness {
	if timeout <= 0 {
		timeout = DefaultCheckTimeout
	}
	return &Readiness{logger: logger, timeout: timeout, checks: map[string]Check{}}
}

// Register adds or replaces a named check.
func (r *Readiness) Register(name string, check Check) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.checks[name] = check
}

// SetDraining makes the instance report not-ready regardless of the checks,
// so the load balancer stops routing to it before the listeners close.
func (r *Readiness) SetDraining() { r.draining.Store(true) }

// Failing runs every check concurrently and returns the sorted names of the
// failing ones. Error details are logged, never returned: they may contain
// connection strings or hostnames.
func (r *Readiness) Failing(ctx context.Context) []string {
	if r.draining.Load() {
		return []string{"draining"}
	}
	r.mu.RLock()
	checks := make(map[string]Check, len(r.checks))
	for name, check := range r.checks {
		checks[name] = check
	}
	r.mu.RUnlock()

	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	var (
		mu      sync.Mutex
		failing []string
		wg      sync.WaitGroup
	)
	for name, check := range checks {
		wg.Go(func() {
			if err := runCheck(ctx, check); err != nil {
				r.logger.WarnContext(ctx, "readiness check failed", "check", name, "error", err)
				mu.Lock()
				failing = append(failing, name)
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	slices.Sort(failing)
	return failing
}

// runCheck returns as soon as ctx expires even if the check ignores it.
func runCheck(ctx context.Context, check Check) error {
	done := make(chan error, 1)
	go func() { done <- check(ctx) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Handler returns the ops mux: /healthz, /readyz, /metrics.
func Handler(readiness *Readiness, gatherer prometheus.Gatherer) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if failing := readiness.Failing(r.Context()); len(failing) > 0 {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"status": "unavailable", "failing": failing})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.Handle("GET /metrics", promhttp.HandlerFor(gatherer, promhttp.HandlerOpts{}))
	return mux
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Debug("write ops response", "error", err)
	}
}
