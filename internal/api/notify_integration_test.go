//go:build integration

package api

import (
	"bufio"
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/maniack/gorage/internal/app"
)

// drain delivers everything due in the outbox.
func (a *testAPI) drain() {
	a.t.Helper()
	for {
		n, err := a.worker.RunOnce(a.t.Context())
		if err != nil {
			a.t.Fatal(err)
		}
		if n == 0 {
			return
		}
	}
}

// sse opens the caller's event stream and returns received event names and data.
func (a *testAPI) sse(token string) (<-chan string, func()) {
	a.t.Helper()
	ctx, cancel := context.WithCancel(a.t.Context())
	req, err := http.NewRequestWithContext(ctx, "GET", a.url+"/events", nil)
	if err != nil {
		a.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "text/event-stream" {
		a.t.Fatalf("events: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	out := make(chan string, 16)
	go func() {
		defer resp.Body.Close()
		sc := bufio.NewScanner(resp.Body)
		var event string
		for sc.Scan() {
			line := sc.Text()
			switch {
			case strings.HasPrefix(line, "event: "):
				event = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				out <- event + " " + strings.TrimPrefix(line, "data: ")
			}
		}
		close(out)
	}()
	return out, cancel
}

func TestApprovalNotificationsEndToEnd(t *testing.T) {
	f := newFixture(t, "approval") // Anna (ru) owns it
	stream, stop := f.sse(f.tok[tgClara])
	defer stop()
	time.Sleep(300 * time.Millisecond) // let the hub's LISTEN connection come up

	code := f.invite(tgAnna, nil).Code
	if st := f.join(tgClara, code); st != "pending" {
		t.Fatalf("status %q", st)
	}
	f.join(tgClara, code) // a second accept must not notify twice
	f.drain()

	got := f.sink.List()
	if len(got) != 1 || got[0].UserID != f.uid[tgAnna] || got[0].Template != "member_pending" {
		t.Fatalf("after the request: %+v", got)
	}
	if !strings.Contains(got[0].Text, "Clara") || !strings.Contains(got[0].Text, "хочет вступить") || got[0].ButtonPath != "/communities/"+itoa(f.cid)+"?tab=members" {
		t.Errorf("moderator notification (Anna reads Russian): %+v", got[0])
	}

	f.expect(f.setMember(tgAnna, tgClara, `{"status":"active"}`, false), 200)
	f.drain()
	got = f.sink.List()
	if len(got) != 2 || got[0].UserID != f.uid[tgClara] || !strings.Contains(got[0].Text, "You are now a member of <b>Maple House</b>") {
		t.Fatalf("after approval: %+v", got)
	}

	select {
	case ev := <-stream:
		if !strings.HasPrefix(ev, "notification ") || !strings.Contains(ev, "Maple House") {
			t.Errorf("event %q", ev)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Clara's open session got no live event")
	}
}

func TestDevNotificationsEndpoint(t *testing.T) {
	f := newFixture(t, "approval")
	f.join(tgClara, f.invite(tgAnna, nil).Code)
	f.drain()
	var out struct {
		Notifications []struct {
			UserName string `json:"user_name"`
			Template string `json:"template"`
		} `json:"notifications"`
	}
	f.expect(f.do("GET", "/dev/notifications", "", nil), 200).decode(t, &out)
	if len(out.Notifications) != 1 || out.Notifications[0].UserName != "Anna Admin" {
		t.Errorf("dev notifications %+v", out.Notifications)
	}
}

func TestDevNotificationsAbsentWithoutDev(t *testing.T) {
	a := newTestAPI(t, app.AuthConfig{})
	a.expect(a.do("GET", "/dev/notifications", "", nil), 404)
}

func TestEventsNeedAuthentication(t *testing.T) {
	f := newFixture(t, "members")
	f.expect(f.do("GET", "/events", "", nil), 401)
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
