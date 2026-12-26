package tracing

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"
)

func TestExport(t *testing.T) {
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })
	var got atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got.Store(r.URL.Path + " " + string(body))
	}))
	defer srv.Close()

	stop, err := Setup(t.Context(), Config{Endpoint: srv.URL + "/v1/traces", SampleRatio: 1, Version: "v9"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, span := Start(t.Context(), "job test", trace.SpanKindInternal)
	if len(ID(ctx)) != 32 {
		t.Errorf("trace id %q", ID(ctx))
	}
	End(span, errors.New("quotes private text"))
	if err := stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	sent, _ := got.Load().(string)
	for _, want := range []string{"/v1/traces ", "job test", "gorage", "v9"} {
		if !strings.Contains(sent, want) {
			t.Errorf("the export lacks %q", want)
		}
	}
	if strings.Contains(sent, "private") {
		t.Error("error texts must not be exported")
	}
}

func TestDisabled(t *testing.T) {
	stop, err := Setup(t.Context(), Config{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, span := Start(t.Context(), "x", trace.SpanKindInternal)
	End(span, nil)
	if id := ID(ctx); id != "" {
		t.Errorf("trace id %q without tracing", id)
	}
	if err := stop(t.Context()); err != nil {
		t.Error(err)
	}
}

func TestValidate(t *testing.T) {
	for _, tc := range []struct {
		cfg Config
		ok  bool
	}{
		{Config{}, true},
		{Config{Endpoint: "http://collector:4318/v1/traces", SampleRatio: 0.1}, true},
		{Config{Endpoint: "collector:4318"}, false},
		{Config{Endpoint: "ftp://x"}, false},
		{Config{SampleRatio: 1.5}, false},
		{Config{SampleRatio: -1}, false},
	} {
		if err := tc.cfg.Validate(); (err == nil) != tc.ok {
			t.Errorf("%+v: %v", tc.cfg, err)
		}
	}
}
