package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/prometheus/client_golang/prometheus"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"github.com/maniack/gorage/internal/tracing"
	"github.com/maniack/gorage/internal/webui"
)

// RequestIDHeader carries the server-generated request ID back to the client.
const RequestIDHeader = "X-Request-Id"

type requestIDKey struct{}

// RequestID returns the request ID stored in ctx, or "".
func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

// requestID always generates a fresh ID: an inbound header is attacker
// controlled and would end up verbatim in logs.
func requestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b [8]byte
		_, _ = rand.Read(b[:]) // crypto/rand.Read never returns an error
		id := hex.EncodeToString(b[:])
		w.Header().Set(RequestIDHeader, id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestIDKey{}, id)))
	})
}

// securityHeaders apply to every response of the app listener; the SPA adds
// its Content-Security-Policy.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin") // paths carry invite codes
		next.ServeHTTP(w, r)
	})
}

// Metrics holds the HTTP instruments of the app listener.
type Metrics struct {
	duration *prometheus.HistogramVec
}

func NewMetrics(reg prometheus.Registerer) *Metrics {
	m := &Metrics{
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "gorage_http_request_duration_seconds",
			Help:    "Duration of HTTP requests on the app listener by route pattern.",
			Buckets: prometheus.DefBuckets,
		}, []string{"method", "route", "status"}),
	}
	reg.MustRegister(m.duration)
	return m
}

// unmatchedRoute labels requests that matched no route, keeping metric and log
// cardinality bounded regardless of what paths clients send.
const unmatchedRoute = "unmatched"

// traceRequests records a server span per request. Like the access log it
// names only the route pattern. An SSE stream is one long span.
func traceRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := otel.GetTextMapPropagator().Extract(r.Context(), propagation.HeaderCarrier(r.Header))
		ctx, span := tracing.Start(ctx, r.Method, trace.SpanKindServer, attribute.String("http.request.method", methodLabel(r.Method)))
		defer span.End()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		r = r.WithContext(webui.Track(ctx))
		next.ServeHTTP(ww, r)
		route := routePattern(r)
		span.SetName(methodLabel(r.Method) + " " + route)
		span.SetAttributes(attribute.String("http.route", route), attribute.Int("http.response.status_code", statusOf(ww)))
		if statusOf(ww) >= http.StatusInternalServerError {
			span.SetStatus(codes.Error, "")
		}
	})
}

// methodLabel bounds the values a client can create with made-up methods.
func methodLabel(m string) string {
	switch m {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions:
		return m
	}
	return "other"
}

func routePattern(r *http.Request) string {
	if kind := webui.Served(r.Context()); kind != "" {
		return kind
	}
	if rctx := chi.RouteContext(r.Context()); rctx != nil && rctx.RoutePattern() != "" {
		return rctx.RoutePattern()
	}
	return unmatchedRoute
}

// statusOf: a handler that wrote nothing answers 200 through net/http.
func statusOf(ww middleware.WrapResponseWriter) int {
	if s := ww.Status(); s != 0 {
		return s
	}
	return http.StatusOK
}

// accessLog logs one line per request and records its duration. Only the
// route pattern is logged: paths may carry invite codes, and query strings
// and headers may carry tokens.
func accessLog(logger *slog.Logger, metrics *Metrics) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			next.ServeHTTP(ww, r)

			status, route := statusOf(ww), routePattern(r)
			elapsed := time.Since(start)
			metrics.duration.WithLabelValues(methodLabel(r.Method), route, strconv.Itoa(status)).Observe(elapsed.Seconds())

			level := slog.LevelInfo
			if status >= http.StatusInternalServerError {
				level = slog.LevelError
			}
			attrs := []slog.Attr{
				slog.String("method", r.Method),
				slog.String("route", route),
				slog.Int("status", status),
				slog.Int64("duration_ms", elapsed.Milliseconds()),
				slog.Int("bytes", ww.BytesWritten()),
				slog.String("request_id", RequestID(r.Context())),
			}
			if id := tracing.ID(r.Context()); id != "" {
				attrs = append(attrs, slog.String("trace_id", id))
			}
			logger.LogAttrs(r.Context(), level, "http request", attrs...)
		})
	}
}

// recoverPanic turns a handler panic into a 500 with the uniform error body,
// so one bad request cannot take the process down.
func recoverPanic(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer handlePanic(logger, w, r)
			next.ServeHTTP(w, r)
		})
	}
}

// handlePanic must be deferred directly: recover only works in the deferred call itself.
func handlePanic(logger *slog.Logger, w http.ResponseWriter, r *http.Request) {
	rec := recover()
	if rec == nil {
		return
	}
	if err, ok := rec.(error); ok && errors.Is(err, http.ErrAbortHandler) {
		// Deliberate abort: let net/http drop the connection.
		panic(rec)
	}
	logger.ErrorContext(r.Context(), "handler panic",
		"panic", rec,
		"stack", string(debug.Stack()),
		"request_id", RequestID(r.Context()),
	)
	writeError(w, r, http.StatusInternalServerError, CodeInternal, "internal error")
}
