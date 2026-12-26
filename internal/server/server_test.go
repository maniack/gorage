package server

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

func TestValidateDevListen(t *testing.T) {
	for _, tc := range []struct {
		addr    string
		wantErr bool
	}{
		{"127.0.0.1:8080", false},
		{"127.1.2.3:8080", false},
		{"[::1]:8080", false},
		{"localhost:8080", false},
		{":8080", true},
		{"0.0.0.0:8080", true},
		{"[::]:8080", true},
		{"192.168.1.10:8080", true},
		{"example.com:8080", true},
		{"127.0.0.1", true}, // no port
	} {
		t.Run(tc.addr, func(t *testing.T) {
			if err := ValidateDevListen(tc.addr); (err != nil) != tc.wantErr {
				t.Fatalf("ValidateDevListen(%q) = %v, wantErr %v", tc.addr, err, tc.wantErr)
			}
		})
	}
}

func TestRequireLoopback(t *testing.T) {
	for _, tc := range []struct {
		name    string
		addr    net.Addr
		wantErr bool
	}{
		{"ipv4 loopback", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1}, false},
		{"ipv6 loopback", &net.TCPAddr{IP: net.IPv6loopback, Port: 1}, false},
		{"unspecified", &net.TCPAddr{IP: net.IPv6unspecified, Port: 1}, true},
		{"routable", &net.TCPAddr{IP: net.IPv4(10, 0, 0, 1), Port: 1}, true},
		{"unix socket", &net.UnixAddr{Name: "/tmp/x", Net: "unix"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := RequireLoopback(tc.addr); (err != nil) != tc.wantErr {
				t.Fatalf("RequireLoopback(%v) = %v, wantErr %v", tc.addr, err, tc.wantErr)
			}
		})
	}
}

type drainFlag struct{ atomic.Bool }

func (d *drainFlag) SetDraining() { d.Store(true) }

func newTestServer(cfg Config) (*Server, *drainFlag) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") })
	d := &drainFlag{}
	if cfg.ShutdownTimeout == 0 {
		cfg.ShutdownTimeout = 5 * time.Second
	}
	return New(cfg, slog.New(slog.DiscardHandler), ok, ok, d), d
}

func TestDevRefusesNonLoopbackListener(t *testing.T) {
	srv, _ := newTestServer(Config{Listen: ":0", OpsListen: "127.0.0.1:0", Dev: true})
	if err := srv.Listen(t.Context()); err == nil {
		t.Fatal("dev mode accepted a listener on all interfaces")
	}
}

func TestNonDevAllowsAnyListener(t *testing.T) {
	srv, _ := newTestServer(Config{Listen: ":0", OpsListen: "127.0.0.1:0"})
	if err := srv.Listen(t.Context()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := srv.Run(ctx); err != nil {
		t.Fatal(err)
	}
}

func get(t *testing.T, addr net.Addr, path string) int {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+addr.String()+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	return resp.StatusCode
}

func TestRunServesAndShutsDown(t *testing.T) {
	srv, drained := newTestServer(Config{Listen: "127.0.0.1:0", OpsListen: "127.0.0.1:0", Dev: true})
	if err := srv.Listen(t.Context()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- srv.Run(ctx) }()

	if code := get(t, srv.AppAddr(), "/"); code != http.StatusOK {
		t.Errorf("app status = %d", code)
	}
	if code := get(t, srv.OpsAddr(), "/healthz"); code != http.StatusOK {
		t.Errorf("ops status = %d", code)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after cancellation")
	}
	if !drained.Load() {
		t.Error("readiness was not switched to draining")
	}
	var d net.Dialer
	if conn, err := d.DialContext(t.Context(), "tcp", srv.AppAddr().String()); err == nil {
		_ = conn.Close()
		t.Error("app listener still accepts connections after shutdown")
	}
}

func TestRunBeforeListen(t *testing.T) {
	srv, _ := newTestServer(Config{})
	if err := srv.Run(t.Context()); err == nil {
		t.Fatal("Run without Listen succeeded")
	}
}
