package fx

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/shopspring/decimal"
)

const (
	erapiOK       = `{"result":"success","base_code":"USD","rates":{"USD":1,"EUR":0.934596,"RUB":82.168783,"CNH":6.68,"XXX":5,"GBP":0}}`
	frankfurterOK = `{"amount":1.0,"base":"USD","date":"2026-12-24","rates":{"EUR":0.93502,"JPY":161.95}}`
)

func serve(t *testing.T, status int, body string, wantURL string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.String() != wantURL {
			t.Errorf("requested %s, want %s", r.URL, wantURL)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func text(r Rates) map[string]string {
	out := map[string]string{}
	for k, v := range r {
		out[k] = v.String()
	}
	return out
}

func TestProviders(t *testing.T) {
	client := &http.Client{Timeout: 5 * time.Second}
	erapi := func(status int, body string) Provider {
		return &ERAPI{Client: client, URL: serve(t, status, body, "/latest/USD")}
	}
	frankfurter := func(status int, body string) Provider {
		return &Frankfurter{Client: client, URL: serve(t, status, body, "/latest?base=USD")}
	}
	for _, tc := range []struct {
		name    string
		p       Provider
		want    map[string]string
		wantErr string
	}{
		{"erapi keeps known positive rates", erapi(200, erapiOK), map[string]string{"USD": "1", "EUR": "0.934596", "RUB": "82.168783"}, ""},
		{"frankfurter adds the base", frankfurter(200, frankfurterOK), map[string]string{"USD": "1", "EUR": "0.93502", "JPY": "161.95"}, ""},
		{"erapi error result", erapi(200, `{"result":"error","error-type":"unsupported-code"}`), nil, "unsupported-code"},
		{"status", erapi(429, ``), nil, "status 429"},
		{"not json", frankfurter(200, `<html>`), nil, "fx response"},
		{"another base", frankfurter(200, `{"base":"EUR","rates":{"JPY":1}}`), nil, `base "EUR"`},
		{"nothing usable", erapi(200, `{"result":"success","base_code":"USD","rates":{"USD":1}}`), nil, "no usable rates"},
		{"oversized", erapi(200, `{"result":"`+strings.Repeat("x", maxBody)+`"}`), nil, "fx response"},
		{"fallback", Fallback{erapi(500, ``), frankfurter(200, frankfurterOK)}, map[string]string{"USD": "1", "EUR": "0.93502", "JPY": "161.95"}, ""},
		{"all fail", Fallback{erapi(500, ``), frankfurter(503, ``)}, nil, "frankfurter: fx request: status 503"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.p.Fetch(t.Context(), "USD")
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tc.want, text(got)); diff != "" {
				t.Errorf("rates (-want +got):\n%s", diff)
			}
		})
	}
}

func TestFetchHonoursTheContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := (&ERAPI{Client: http.DefaultClient, URL: "http://127.0.0.1:1"}).Fetch(ctx, "USD"); !errors.Is(err, context.Canceled) {
		t.Errorf("error %v", err)
	}
}

func TestCross(t *testing.T) {
	r := Rates{"USD": decimal.NewFromInt(1), "EUR": decimal.RequireFromString("0.8"), "RUB": decimal.RequireFromString("80")}
	for _, tc := range []struct{ from, to, want string }{
		{"USD", "RUB", "80"}, {"EUR", "RUB", "100"}, {"RUB", "EUR", "0.01"}, {"EUR", "EUR", "1"}, {"EUR", "GEL", ""}, {"GEL", "EUR", ""},
	} {
		got, ok := r.Cross(tc.from, tc.to)
		if ok != (tc.want != "") || (ok && !got.Equal(decimal.RequireFromString(tc.want))) {
			t.Errorf("%s→%s = %s %v, want %q", tc.from, tc.to, got, ok, tc.want)
		}
	}
}

func TestNew(t *testing.T) {
	for mode, want := range map[string]string{ModeERAPI: "erapi,frankfurter", ModeFrankfurter: "frankfurter"} {
		p, err := New(mode)
		if err != nil || p.Name() != want {
			t.Errorf("%s: %v %v", mode, p, err)
		}
	}
	if p, err := New(ModeNone); p != nil || err != nil {
		t.Errorf("none: %v %v", p, err)
	}
	if _, err := New("x"); err == nil {
		t.Error("an unknown mode must fail")
	}
}
