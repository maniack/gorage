package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/go-chi/chi/v5"
	"github.com/google/go-cmp/cmp"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/maniack/gorage/internal/webui"
)

type logLine struct {
	Level     string `json:"level"`
	Msg       string `json:"msg"`
	Method    string `json:"method"`
	Route     string `json:"route"`
	Status    int    `json:"status"`
	RequestID string `json:"request_id"`
}

// testRouter mounts probe routes behind the production middleware chain.
func testRouter(t *testing.T) (http.Handler, *bytes.Buffer, *prometheus.Registry) {
	t.Helper()
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	reg := prometheus.NewRegistry()
	r := chi.NewRouter()
	r.Use(requestID, traceRequests, accessLog(logger, NewMetrics(reg)), recoverPanic(logger))
	r.NotFound(notFound)
	r.Get("/items/{code}", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	r.Get("/boom", func(http.ResponseWriter, *http.Request) { panic("boom") })
	r.Get("/silent", func(http.ResponseWriter, *http.Request) {})
	r.Get("/gone/{id}", notFound)
	return r, &logs, reg
}

func serve(t *testing.T, h http.Handler, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, target, nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	req.Header.Set(RequestIDHeader, "attacker-controlled")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func lastLogLine(t *testing.T, logs *bytes.Buffer) logLine {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(logs.String()), "\n")
	var l logLine
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &l); err != nil {
		t.Fatalf("parse log line %q: %v", lines[len(lines)-1], err)
	}
	return l
}

func TestAccessLog(t *testing.T) {
	for _, tc := range []struct {
		name   string
		target string
		want   logLine
	}{
		{"route pattern, no path values or query", "/items/inv_SECRETCODE?token=secret-token", logLine{Level: "INFO", Msg: "http request", Method: "GET", Route: "/items/{code}", Status: http.StatusNoContent}},
		{"implicit 200", "/silent", logLine{Level: "INFO", Msg: "http request", Method: "GET", Route: "/silent", Status: http.StatusOK}},
		{"matched route answering 404 keeps its pattern", "/gone/42", logLine{Level: "INFO", Msg: "http request", Method: "GET", Route: "/gone/{id}", Status: http.StatusNotFound}},
		{"unmatched path is not logged", "/no/such/secret-path", logLine{Level: "INFO", Msg: "http request", Method: "GET", Route: unmatchedRoute, Status: http.StatusNotFound}},
		{"panic is a 500 at error level", "/boom", logLine{Level: "ERROR", Msg: "http request", Method: "GET", Route: "/boom", Status: http.StatusInternalServerError}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, logs, _ := testRouter(t)
			rec := serve(t, h, http.MethodGet, tc.target)
			got := lastLogLine(t, logs)
			if got.RequestID != rec.Header().Get(RequestIDHeader) {
				t.Errorf("log request_id %q != response header %q", got.RequestID, rec.Header().Get(RequestIDHeader))
			}
			got.RequestID = ""
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("log line (-want +got):\n%s", diff)
			}
			for _, leak := range []string{"secret-token", "SECRETCODE", "secret-path", "attacker-controlled"} {
				if strings.Contains(logs.String(), leak) {
					t.Errorf("log contains %q:\n%s", leak, logs.String())
				}
			}
		})
	}
}

func TestTracesCarryNoPersonalData(t *testing.T) {
	spans := tracetest.NewInMemoryExporter()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSyncer(spans)))
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })
	h, logs, _ := testRouter(t)
	serve(t, h, http.MethodGet, "/items/inv_SECRETCODE?token=secret-token")
	serve(t, h, http.MethodGet, "/no/such/secret-path")
	serve(t, h, http.MethodGet, "/boom")

	var names []string
	for _, s := range spans.GetSpans() {
		names = append(names, s.Name)
		dump := fmt.Sprintf("%+v", s)
		for _, leak := range []string{"secret-token", "SECRETCODE", "secret-path", "192.0.2.1", "boom:"} { // 192.0.2.1: httptest's client
			if strings.Contains(dump, leak) {
				t.Errorf("span %s contains %q", s.Name, leak)
			}
		}
	}
	if diff := cmp.Diff([]string{"GET /items/{code}", "GET unmatched", "GET /boom"}, names); diff != "" {
		t.Errorf("spans (-want +got):\n%s", diff)
	}
	if last := spans.GetSpans()[2]; last.Status.Code != codes.Error || !strings.Contains(logs.String(), last.SpanContext.TraceID().String()) {
		t.Errorf("a 500 must mark the span and link the log to it: %+v", last.Status)
	}
}

func TestMadeUpMethodsShareOneLabel(t *testing.T) {
	h, _, reg := testRouter(t)
	for _, m := range []string{"FOO", "BAR", "BAZ"} {
		serve(t, h, m, "/silent")
	}
	if n := testutil.CollectAndCount(reg, "gorage_http_request_duration_seconds"); n != 1 {
		t.Errorf("series = %d, want 1", n)
	}
}

func TestRequestIDIsGenerated(t *testing.T) {
	h, _, _ := testRouter(t)
	first := serve(t, h, http.MethodGet, "/silent").Header().Get(RequestIDHeader)
	second := serve(t, h, http.MethodGet, "/silent").Header().Get(RequestIDHeader)
	if !regexp.MustCompile(`^[0-9a-f]{16}$`).MatchString(first) {
		t.Fatalf("request id %q is not 16 hex chars", first)
	}
	if first == second {
		t.Fatal("request ids repeat")
	}
}

func TestPanicRecovery(t *testing.T) {
	h, logs, _ := testRouter(t)
	rec := serve(t, h, http.MethodGet, "/boom")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	wantBody := `{"error":{"code":"internal","message":"internal error"}}`
	if got := strings.TrimSpace(rec.Body.String()); got != wantBody {
		t.Errorf("body = %s, want %s", got, wantBody)
	}
	if !strings.Contains(logs.String(), `"msg":"handler panic"`) {
		t.Errorf("panic not logged:\n%s", logs.String())
	}
}

func TestAbortHandlerPropagates(t *testing.T) {
	logger := slog.New(slog.DiscardHandler)
	h := recoverPanic(logger)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }))
	defer func() {
		if rec := recover(); rec != http.ErrAbortHandler { //nolint:errorlint // identity is the contract here
			t.Fatalf("recovered %v, want http.ErrAbortHandler", rec)
		}
	}()
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil))
}

func TestMetricsUseRoutePattern(t *testing.T) {
	h, _, reg := testRouter(t)
	serve(t, h, http.MethodGet, "/items/a")
	serve(t, h, http.MethodGet, "/items/b")
	serve(t, h, http.MethodGet, "/random/1")
	serve(t, h, http.MethodGet, "/random/2")
	// Two series: one per route pattern, not one per path.
	if n := testutil.CollectAndCount(reg, "gorage_http_request_duration_seconds"); n != 2 {
		t.Fatalf("series = %d, want 2", n)
	}
}

func TestRouterErrors(t *testing.T) {
	h := NewRouter(Deps{Logger: slog.New(slog.DiscardHandler), Metrics: NewMetrics(prometheus.NewRegistry())})
	for _, tc := range []struct {
		target   string
		wantCode int
		wantBody string
	}{
		{"/api/v1/nope", http.StatusNotFound, `{"error":{"code":"not_found","message":"not found"}}`},
		{"/nope", http.StatusNotFound, `{"error":{"code":"not_found","message":"not found"}}`},
	} {
		t.Run(tc.target, func(t *testing.T) {
			rec := serve(t, h, http.MethodGet, tc.target)
			if rec.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantCode)
			}
			if got := rec.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
				t.Errorf("content-type = %q", got)
			}
			for name, want := range map[string]string{"X-Content-Type-Options": "nosniff", "Referrer-Policy": "same-origin", "Cache-Control": "no-store"} {
				if got := rec.Header().Get(name); got != want {
					t.Errorf("%s = %q, want %q", name, got, want)
				}
			}
			if got := strings.TrimSpace(rec.Body.String()); got != tc.wantBody {
				t.Errorf("body = %s, want %s", got, tc.wantBody)
			}
		})
	}
}

func TestRouterServesSPA(t *testing.T) {
	web := fstest.MapFS{"index.html": {Data: []byte("<!doctype html>spa")}}
	h := NewRouter(Deps{Logger: slog.New(slog.DiscardHandler), Metrics: NewMetrics(prometheus.NewRegistry()), Web: web})
	for _, tc := range []struct {
		target   string
		wantCode int
		wantBody string
	}{
		{"/", http.StatusOK, "spa"},
		{"/listings/123", http.StatusOK, "spa"},
		{"/api/v1/nope", http.StatusNotFound, `"not_found"`},
		{"/api/other", http.StatusNotFound, `"not_found"`},
	} {
		t.Run(tc.target, func(t *testing.T) {
			rec := serve(t, h, http.MethodGet, tc.target)
			if rec.Code != tc.wantCode || !strings.Contains(rec.Body.String(), tc.wantBody) {
				t.Fatalf("got %d %q, want %d containing %q", rec.Code, rec.Body.String(), tc.wantCode, tc.wantBody)
			}
		})
	}
}

func TestWebPagesHaveTheirOwnRouteLabels(t *testing.T) {
	var logs bytes.Buffer
	h := NewRouter(Deps{
		Logger:  slog.New(slog.NewJSONHandler(&logs, nil)),
		Metrics: NewMetrics(prometheus.NewRegistry()),
		Web:     fstest.MapFS{"index.html": {Data: []byte("<html>")}, "assets/a.js": {Data: []byte("1")}},
	})
	for _, tc := range []struct{ target, want string }{
		{"/", webui.PageRoute},
		{"/join/inv_SECRETCODE", webui.PageRoute},
		{"/assets/a.js", webui.FileRoute},
		{"/assets/gone.js", unmatchedRoute},
		{"/api/v1/no-such", "/api/v1/*"},
		{"/api/v1/config", "/api/v1/config"},
	} {
		serve(t, h, http.MethodGet, tc.target)
		if got := lastLogLine(t, &logs).Route; got != tc.want {
			t.Errorf("%s: route %q, want %q", tc.target, got, tc.want)
		}
	}
	if strings.Contains(logs.String(), "SECRETCODE") {
		t.Error("the log contains an invite code")
	}
}
