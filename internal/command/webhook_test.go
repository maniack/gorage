package command

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tgbot "github.com/maniack/gorage/internal/telegram/bot"
)

func TestRegisterWebhookRetriesUntilAccepted(t *testing.T) {
	retryBase = time.Millisecond
	t.Cleanup(func() { retryBase = 5 * time.Second })

	var calls atomic.Int32
	var gotURL, gotSecret atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/setWebhook") {
			t.Errorf("unexpected call %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		if calls.Add(1) < 3 {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = io.WriteString(w, `{"ok":false,"error_code":502,"description":"Bad Gateway"}`)
			return
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("parse form: %v", err)
		}
		gotURL.Store(r.FormValue("url"))
		gotSecret.Store(r.FormValue("secret_token"))
		_, _ = io.WriteString(w, `{"ok":true,"result":true}`)
	}))
	t.Cleanup(srv.Close)

	logger := slog.New(slog.DiscardHandler)
	client, err := tgbot.New(tgbot.Config{Token: "123:ABC", ServerURL: srv.URL, Logger: logger})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	registerWebhook(client, "https://gorage.example/", "0123456789abcdef", logger)(ctx)

	if n := calls.Load(); n != 3 {
		t.Errorf("setWebhook calls = %d, want 3 (two failures, then success)", n)
	}
	if gotURL.Load() != "https://gorage.example/telegram/webhook" || gotSecret.Load() != "0123456789abcdef" {
		t.Errorf("registered url=%v secret=%v", gotURL.Load(), gotSecret.Load())
	}
}

func TestRetryStopsWithTheContext(t *testing.T) {
	retryBase = time.Hour
	t.Cleanup(func() { retryBase = 5 * time.Second })
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		retry(ctx, slog.New(slog.DiscardHandler), "x", func(context.Context) error { return io.EOF })
		close(done)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("retry did not stop")
	}
}
