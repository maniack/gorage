// Package tracing exports OpenTelemetry traces over OTLP/HTTP (DESIGN §10.1).
//
// Spans are created by hand instead of with otelhttp: its server spans carry
// the URL path and the client address, and its client spans the full URL,
// which here means invite codes, members' IP addresses and the bot token.
package tracing

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

const scope = "github.com/maniack/gorage"

// Config configures the exporter.
type Config struct {
	Endpoint    string  // full URL of the traces endpoint; empty disables tracing
	SampleRatio float64 // share of new traces recorded, 0..1
	Version     string
}

// Validate checks the settings.
func (c Config) Validate() error {
	var errs []error
	if c.Endpoint != "" {
		u, err := url.Parse(c.Endpoint)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			// Not echoed: the URL may carry credentials.
			errs = append(errs, errors.New("otlp-endpoint must be an http(s) URL like http://collector:4318/v1/traces"))
		}
	}
	if c.SampleRatio < 0 || c.SampleRatio > 1 {
		errs = append(errs, errors.New("trace-sample-ratio must be between 0 and 1"))
	}
	return errors.Join(errs...)
}

// Setup installs the global tracer provider. The returned function flushes
// and stops it; without an endpoint both do nothing.
func Setup(ctx context.Context, cfg Config) (func(context.Context) error, error) {
	if cfg.Endpoint == "" {
		return func(context.Context) error { return nil }, nil
	}
	exp, err := otlptracehttp.New(ctx, otlptracehttp.WithEndpointURL(cfg.Endpoint), otlptracehttp.WithTimeout(5*time.Second))
	if err != nil {
		return nil, fmt.Errorf("tracing: %w", err)
	}
	tp := provider(cfg, sdktrace.WithBatcher(exp))
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.TraceContext{}) // no baggage: clients could put anything into it
	return tp.Shutdown, nil
}

func provider(cfg Config, opts ...sdktrace.TracerProviderOption) *sdktrace.TracerProvider {
	return sdktrace.NewTracerProvider(append(opts,
		sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.TraceIDRatioBased(cfg.SampleRatio))),
		sdktrace.WithResource(resource.NewSchemaless(
			attribute.String("service.name", "gorage"),
			attribute.String("service.version", cfg.Version),
		)))...)
}

// Start begins a span. Attributes must not carry personal data or secrets.
func Start(ctx context.Context, name string, kind trace.SpanKind, attrs ...attribute.KeyValue) (context.Context, trace.Span) {
	return otel.Tracer(scope).Start(ctx, name, trace.WithSpanKind(kind), trace.WithAttributes(attrs...))
}

// End finishes a span. Only the fact of a failure is exported: error texts
// may quote user content, and they are in the log, which has the trace ID.
func End(span trace.Span, err error) {
	if err != nil {
		span.SetStatus(codes.Error, "")
	}
	span.End()
}

// ID returns the ID of the recorded trace in ctx, or "".
func ID(ctx context.Context) string {
	if sc := trace.SpanContextFromContext(ctx); sc.IsSampled() {
		return sc.TraceID().String()
	}
	return ""
}
