package ops

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/prometheus/client_golang/prometheus"
)

func ok(context.Context) error { return nil }

func fail(context.Context) error { return errors.New("postgres://user:secret@db/x unreachable") }

func hang(ctx context.Context) error {
	<-ctx.Done()
	return ctx.Err()
}

// ignoresContext never returns on its own; the aggregator must not wait for it.
func ignoresContext(context.Context) error {
	select {}
}

func TestReadyz(t *testing.T) {
	for _, tc := range []struct {
		name        string
		checks      map[string]Check
		draining    bool
		wantStatus  int
		wantFailing []string
	}{
		{name: "no checks", wantStatus: http.StatusOK},
		{name: "all pass", checks: map[string]Check{"db": ok, "blob": ok}, wantStatus: http.StatusOK},
		{name: "one fails", checks: map[string]Check{"db": fail, "blob": ok}, wantStatus: http.StatusServiceUnavailable, wantFailing: []string{"db"}},
		{name: "sorted", checks: map[string]Check{"z": fail, "a": fail, "m": ok}, wantStatus: http.StatusServiceUnavailable, wantFailing: []string{"a", "z"}},
		{name: "timeout", checks: map[string]Check{"slow": hang, "db": ok}, wantStatus: http.StatusServiceUnavailable, wantFailing: []string{"slow"}},
		{name: "check ignores context", checks: map[string]Check{"stuck": ignoresContext}, wantStatus: http.StatusServiceUnavailable, wantFailing: []string{"stuck"}},
		{name: "draining", checks: map[string]Check{"db": ok}, draining: true, wantStatus: http.StatusServiceUnavailable, wantFailing: []string{"draining"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := NewReadiness(slog.New(slog.DiscardHandler), 50*time.Millisecond)
			for name, check := range tc.checks {
				r.Register(name, check)
			}
			if tc.draining {
				r.SetDraining()
			}
			rec := httptest.NewRecorder()
			Handler(r, prometheus.NewRegistry()).ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/readyz", nil))
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			var body struct {
				Failing []string `json:"failing"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tc.wantFailing, body.Failing); diff != "" {
				t.Errorf("failing (-want +got):\n%s", diff)
			}
			if strings.Contains(rec.Body.String(), "secret") {
				t.Error("check error details leaked into the response")
			}
		})
	}
}

func TestHealthzAndMetrics(t *testing.T) {
	reg := prometheus.NewRegistry()
	reg.MustRegister(prometheus.NewCounter(prometheus.CounterOpts{Name: "gorage_test_total"}))
	r := NewReadiness(slog.New(slog.DiscardHandler), 0)
	r.Register("db", fail) // liveness must not depend on readiness
	srv := httptest.NewServer(Handler(r, reg))
	t.Cleanup(srv.Close)

	for _, tc := range []struct {
		path       string
		wantStatus int
		wantBody   string
	}{
		{"/healthz", http.StatusOK, `"ok"`},
		{"/metrics", http.StatusOK, "gorage_test_total"},
		{"/unknown", http.StatusNotFound, ""},
	} {
		t.Run(tc.path, func(t *testing.T) {
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+tc.path, nil)
			if err != nil {
				t.Fatal(err)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != tc.wantStatus {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tc.wantStatus)
			}
			if !strings.Contains(string(body), tc.wantBody) {
				t.Errorf("body %q does not contain %q", body, tc.wantBody)
			}
		})
	}
}
