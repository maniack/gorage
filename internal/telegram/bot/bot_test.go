package bot

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/maniack/gorage/internal/notify"
	"github.com/maniack/gorage/internal/queue"
	"github.com/maniack/gorage/internal/store"
)

const token = "123456:secret-token-value"

// fakeAPI is a Bot API server: it records calls and answers per method.
type fakeAPI struct {
	mu      sync.Mutex
	calls   []call
	answers map[string]func(n int) (int, string) // method → (status, JSON) for the n-th call
	srv     *httptest.Server
}

type call struct {
	Method string
	Form   map[string]string
}

func newFakeAPI(t *testing.T, answers map[string]func(n int) (int, string)) *fakeAPI {
	t.Helper()
	f := &fakeAPI{answers: answers}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, ok := strings.CutPrefix(r.URL.Path, "/bot"+token+"/")
		if !ok {
			http.Error(w, "bad token", http.StatusNotFound)
			return
		}
		form := map[string]string{}
		if err := r.ParseMultipartForm(1 << 20); err == nil {
			for k, v := range r.MultipartForm.Value {
				form[k] = v[0]
			}
		}
		f.mu.Lock()
		f.calls = append(f.calls, call{Method: method, Form: form})
		n := 0
		for _, c := range f.calls {
			if c.Method == method {
				n++
			}
		}
		answer := f.answers[method]
		f.mu.Unlock()
		status, body := http.StatusOK, `{"ok":true,"result":true}`
		if method == "sendMessage" {
			body = `{"ok":true,"result":{"message_id":1,"date":0,"chat":{"id":1,"type":"private"}}}`
		}
		if answer != nil {
			status, body = answer(n)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeAPI) callsOf(method string) []call {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []call
	for _, c := range f.calls {
		if c.Method == method {
			out = append(out, c)
		}
	}
	return out
}

func newClient(t *testing.T, f *fakeAPI, publicURL string) *Client {
	t.Helper()
	c, err := New(Config{Token: token, PublicURL: publicURL, ServerURL: f.srv.URL, Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func delivery(started bool) notify.Delivery {
	return notify.Delivery{User: store.User{ID: 7, TgID: 4242, BotStarted: started}, Template: "new_message",
		Rendered: notify.Rendered{Text: "<b>Clara</b> about «Lamp»: hi &amp; bye", ButtonText: "Open the chat", ButtonPath: "/conversations/3"}}
}

func TestSendRendersHTMLWithAMiniAppButton(t *testing.T) {
	f := newFakeAPI(t, nil)
	n := newClient(t, f, "https://market.example.org/").Notifier(nil)
	if err := n.Send(t.Context(), delivery(true)); err != nil {
		t.Fatal(err)
	}
	got := f.callsOf("sendMessage")
	if len(got) != 1 {
		t.Fatalf("calls %+v", got)
	}
	form := got[0].Form
	if form["chat_id"] != "4242" || form["parse_mode"] != "HTML" || form["text"] != "<b>Clara</b> about «Lamp»: hi &amp; bye" {
		t.Errorf("form %+v", form)
	}
	var markup struct {
		InlineKeyboard [][]struct {
			Text   string `json:"text"`
			WebApp struct {
				URL string `json:"url"`
			} `json:"web_app"`
		} `json:"inline_keyboard"`
	}
	if err := json.Unmarshal([]byte(form["reply_markup"]), &markup); err != nil {
		t.Fatalf("reply_markup %q: %v", form["reply_markup"], err)
	}
	b := markup.InlineKeyboard[0][0]
	if b.Text != "Open the chat" || b.WebApp.URL != "https://market.example.org/conversations/3" {
		t.Errorf("button %+v", b)
	}
}

func TestSendWithoutHTTPSHasNoButton(t *testing.T) {
	f := newFakeAPI(t, nil)
	n := newClient(t, f, "http://localhost:8080").Notifier(nil)
	if err := n.Send(t.Context(), delivery(true)); err != nil {
		t.Fatal(err)
	}
	if m := f.callsOf("sendMessage")[0].Form["reply_markup"]; m != "" {
		t.Errorf("Telegram rejects http buttons; got %s", m)
	}
}

func TestSendSkipsUsersWhoDidNotStartTheBot(t *testing.T) {
	f := newFakeAPI(t, nil)
	if err := newClient(t, f, "").Notifier(nil).Send(t.Context(), delivery(false)); err != nil {
		t.Fatal(err)
	}
	if len(f.callsOf("sendMessage")) != 0 {
		t.Error("the bot cannot write first")
	}
}

func TestSendErrors(t *testing.T) {
	for _, tc := range []struct {
		name          string
		status        int
		body          string
		wantPermanent bool
		wantRetry     time.Duration
		wantBlocked   bool
	}{
		{"rate limited", 429, `{"ok":false,"error_code":429,"description":"Too Many Requests: retry after 17","parameters":{"retry_after":17}}`, false, 17 * time.Second, false},
		{"blocked by the user", 403, `{"ok":false,"error_code":403,"description":"Forbidden: bot was blocked by the user"}`, true, 0, true},
		{"bad request", 400, `{"ok":false,"error_code":400,"description":"Bad Request: can't parse entities"}`, true, 0, false},
		{"server error", 502, `{"ok":false,"error_code":502,"description":"Bad Gateway"}`, false, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeAPI(t, map[string]func(int) (int, string){"sendMessage": func(int) (int, string) { return tc.status, tc.body }})
			var blocked []int64
			n := newClient(t, f, "").Notifier(func(_ context.Context, id int64) error { blocked = append(blocked, id); return nil })
			err := n.Send(t.Context(), delivery(true))
			if err == nil {
				t.Fatal("no error")
			}
			if strings.Contains(err.Error(), token) {
				t.Errorf("the token leaks: %v", err)
			}
			var ra *queue.RetryAfter
			if got := errors.As(err, &ra); got != (tc.wantRetry > 0) || (got && ra.After != tc.wantRetry) {
				t.Errorf("retry after: %v", err)
			}
			if got := queue.IsPermanent(err); got != tc.wantPermanent {
				t.Errorf("permanent %v: %v", got, err)
			}
			if (len(blocked) == 1) != tc.wantBlocked {
				t.Errorf("blocked %v", blocked)
			}
		})
	}
}

func TestTransportErrorsHideTheToken(t *testing.T) {
	f := newFakeAPI(t, nil)
	c := newClient(t, f, "")
	f.srv.Close() // connection refused: the error carries the request URL
	err := c.Notifier(nil).Send(t.Context(), delivery(true))
	if err == nil || strings.Contains(err.Error(), token) || strings.Contains(err.Error(), "secret-token-value") {
		t.Errorf("error %v", err)
	}
}

func TestWebhookHandler(t *testing.T) {
	const secret = "0123456789abcdef"
	var saved []int64
	save := func(_ context.Context, id int64, raw json.RawMessage) error {
		if id == 13 {
			return errors.New("database down")
		}
		if !json.Valid(raw) {
			t.Errorf("payload %s", raw)
		}
		saved = append(saved, id)
		return nil
	}
	h := WebhookHandler(secret, save, slog.New(slog.DiscardHandler))
	for _, tc := range []struct {
		name   string
		secret string
		body   string
		want   int
	}{
		{"no secret", "", `{"update_id":1}`, 401},
		{"wrong secret", "0123456789abcdeF", `{"update_id":1}`, 401},
		{"malformed", secret, `{"update_id":`, 400},
		{"no update id", secret, `{"message":{}}`, 400},
		{"storage fails: Telegram retries", secret, `{"update_id":13}`, 503},
		{"stored", secret, `{"update_id":12,"message":{"text":"/start"}}`, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/telegram/webhook", strings.NewReader(tc.body))
			if tc.secret != "" {
				r.Header.Set("X-Telegram-Bot-Api-Secret-Token", tc.secret)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tc.want {
				t.Errorf("status %d, want %d", w.Code, tc.want)
			}
		})
	}
	if diff := cmp.Diff([]int64{12}, saved); diff != "" {
		t.Errorf("saved (-want +got):\n%s", diff)
	}
	if secretOK("", "") {
		t.Error("an empty configured secret must never match")
	}
}

func TestPollSavesUpdatesAndResumes(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	f := newFakeAPI(t, map[string]func(int) (int, string){
		"getUpdates": func(n int) (int, string) {
			if n == 1 {
				return 200, `{"ok":true,"result":[{"update_id":41,"message":{"message_id":1,"date":0,"chat":{"id":5,"type":"private"},"text":"/start"}},{"update_id":42,"message":{"message_id":2,"date":0,"chat":{"id":5,"type":"private"},"text":"hi"}}]}`
			}
			time.Sleep(20 * time.Millisecond)
			return 200, `{"ok":true,"result":[]}`
		},
	})
	var mu sync.Mutex
	var saved []int64
	done := make(chan struct{})
	go func() {
		defer close(done)
		err := Poll(ctx, Config{Token: token, ServerURL: f.srv.URL, Logger: slog.New(slog.DiscardHandler)}, 40, func(_ context.Context, id int64, raw json.RawMessage) error {
			mu.Lock()
			defer mu.Unlock()
			if !strings.Contains(string(raw), `"update_id":`) {
				t.Errorf("payload %s", raw)
			}
			saved = append(saved, id)
			return nil
		})
		if err != nil {
			t.Error(err)
		}
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if gets := f.callsOf("getUpdates"); len(gets) >= 2 {
			if gets[0].Form["offset"] != "41" || gets[1].Form["offset"] != "43" {
				t.Errorf("offsets %q, %q", gets[0].Form["offset"], gets[1].Form["offset"])
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("polling did not continue")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
	mu.Lock()
	defer mu.Unlock()
	if diff := cmp.Diff([]int64{41, 42}, saved); diff != "" {
		t.Errorf("saved (-want +got):\n%s", diff)
	}
	if len(f.callsOf("deleteWebhook")) != 1 {
		t.Error("polling clears a leftover webhook first")
	}
}

func TestSetWebhook(t *testing.T) {
	f := newFakeAPI(t, nil)
	if err := newClient(t, f, "").SetWebhook(t.Context(), "https://m.example.org/telegram/webhook", "0123456789abcdef"); err != nil {
		t.Fatal(err)
	}
	form := f.callsOf("setWebhook")[0].Form
	if form["url"] != "https://m.example.org/telegram/webhook" || form["secret_token"] != "0123456789abcdef" || form["allowed_updates"] != `["message"]` {
		t.Errorf("form %+v", form)
	}
}
