package store

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestParseConfig(t *testing.T) {
	for _, tc := range []struct {
		name         string
		cfg          Config
		wantMaxConns int32
		wantErr      bool
	}{
		{"default pool size", Config{DSN: "postgres://u:p@localhost/db", MaxConns: DefaultMaxConns}, 8, false},
		{"custom pool size", Config{DSN: "postgres://u:p@localhost/db", MaxConns: 3}, 3, false},
		{"keyword dsn", Config{DSN: "host=localhost user=u password=p dbname=db", MaxConns: 2}, 2, false},
		{"garbage", Config{DSN: "postgres://u:hunter2@local host:x/db"}, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pc, err := ParseConfig(tc.cfg)
			if tc.wantErr {
				if !errors.Is(err, ErrInvalidDSN) {
					t.Fatalf("err = %v, want ErrInvalidDSN", err)
				}
				if strings.Contains(err.Error(), "hunter2") {
					t.Fatal("error leaks the password")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if pc.MaxConns != tc.wantMaxConns {
				t.Errorf("MaxConns = %d, want %d", pc.MaxConns, tc.wantMaxConns)
			}
			if pc.ConnConfig.ConnectTimeout != 5*time.Second {
				t.Errorf("ConnectTimeout = %v", pc.ConnConfig.ConnectTimeout)
			}
		})
	}
}

func TestRedact(t *testing.T) {
	dsn := "postgres://gorage:s3cr3t@db.internal:5432/gorage"
	base := errors.New("boom")
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"whole dsn", errors.Join(base, errors.New("cannot use "+dsn)), "boom\ncannot use [dsn]"},
		{"password only", errors.New("auth failed for s3cr3t"), "auth failed for [password]"},
		{"nothing to redact", base, "boom"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := Redact(tc.err, dsn)
			if got.Error() != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
			if !errors.Is(got, tc.err) {
				t.Error("redaction broke the error chain")
			}
		})
	}
	if Redact(nil, dsn) != nil {
		t.Error("nil error became non-nil")
	}
}

func TestOpenIsLazyAndPingFails(t *testing.T) {
	// Port 1 on loopback: nothing listens, so Open must still succeed and Ping must fail fast.
	db, err := Open(t.Context(), Config{DSN: "postgres://u:hunter2@127.0.0.1:1/db?connect_timeout=1", MaxConns: 2})
	if err != nil {
		t.Fatalf("Open must not touch the network: %v", err)
	}
	defer db.Close()
	err = db.Ping(t.Context())
	if err == nil {
		t.Fatal("ping succeeded against a closed port")
	}
	if strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("ping error leaks the password: %v", err)
	}
}
