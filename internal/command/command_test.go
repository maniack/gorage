package command

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gorage.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// unreachableDSN parses but points at a closed loopback port.
const unreachableDSN = "postgres://gorage:hunter2@127.0.0.1:1/gorage?connect_timeout=1"

// clearEnv isolates tests from GORAGE_* variables in the developer's shell and
// supplies the one required setting.
func clearEnv(t *testing.T) {
	t.Helper()
	unsetEnv(t)
	t.Setenv("GORAGE_DB_DSN", unreachableDSN)
}

func unsetEnv(t *testing.T) {
	t.Helper()
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); strings.HasPrefix(name, envPrefix) {
			t.Setenv(name, "")
			if err := os.Unsetenv(name); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out, errOut bytes.Buffer
	err := New("test", &out, &errOut).Run(t.Context(), append([]string{"gorage"}, args...))
	return out.String(), err
}

func configCheck(t *testing.T, args ...string) snapshot {
	t.Helper()
	out, err := run(t, append(args, "config-check")...)
	if err != nil {
		t.Fatalf("config-check: %v", err)
	}
	var got snapshot
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("parse %q: %v", out, err)
	}
	return got
}

func TestDefaults(t *testing.T) {
	clearEnv(t)
	want := snapshot{LogFormat: "json", LogLevel: "info", Listen: ":8080", OpsListen: ":9090", ShutdownTimeout: "15s",
		DBDSN: redacted, DBMaxConns: 8, Migrate: true, TelegramAuthTTL: "24h0m0s", TelegramMode: "off", AdminTgIDs: []int64{}, ChatRetention: "8760h0m0s", BanRetention: "8760h0m0s", TrustThreshold: 60, BlobURL: "file://./var/blobs",
		ReadRate: 120, ReadBurst: 60, ScrapeThreshold: 150,
		BackupInterval: "1h0m0s", BackupMaxSizeMB: 5120, InviteQuotaBase: 3, InviteQuotaCap: 10, InviteQuotaWindow: "720h0m0s", InviteQuotaFreeMembers: 50, InvitePenalty: "720h0m0s", DealAutoConfirm: "168h0m0s", FXProvider: "erapi", TraceSampleRatio: 0.1}
	if diff := cmp.Diff(want, configCheck(t)); diff != "" {
		t.Errorf("defaults (-want +got):\n%s", diff)
	}
}

func TestPrecedence(t *testing.T) {
	file := writeConfig(t, "listen: 127.0.0.1:1001\nlog_level: warn\nshutdown_timeout: 3s\n")
	for _, tc := range []struct {
		name       string
		env        map[string]string
		args       []string
		wantListen string
		wantLevel  string
	}{
		{"default", nil, nil, ":8080", "info"},
		{"yaml over default", nil, []string{"--config", file}, "127.0.0.1:1001", "warn"},
		{"config path from env", map[string]string{"GORAGE_CONFIG": file}, nil, "127.0.0.1:1001", "warn"},
		{"env over yaml", map[string]string{"GORAGE_LISTEN": "127.0.0.1:1002"}, []string{"--config", file}, "127.0.0.1:1002", "warn"},
		{"flag over env", map[string]string{"GORAGE_LISTEN": "127.0.0.1:1002", "GORAGE_LOG_LEVEL": "error"}, []string{"--config", file, "--listen", "127.0.0.1:1003"}, "127.0.0.1:1003", "error"},
		{"flag after subcommand", nil, []string{"--config", file, "config-check", "--log-level", "debug"}, "127.0.0.1:1001", "debug"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clearEnv(t)
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			args := tc.args
			if !slices.Contains(args, "config-check") {
				args = append(args, "config-check")
			}
			out, err := run(t, args...)
			if err != nil {
				t.Fatal(err)
			}
			var got snapshot
			if err := json.Unmarshal([]byte(out), &got); err != nil {
				t.Fatal(err)
			}
			if got.Listen != tc.wantListen || got.LogLevel != tc.wantLevel {
				t.Errorf("listen=%q level=%q, want %q %q", got.Listen, got.LogLevel, tc.wantListen, tc.wantLevel)
			}
		})
	}
}

func TestInvalidConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name    string
		env     map[string]string
		args    []string
		wantErr string
	}{
		{"unknown yaml key", nil, []string{"--config", writeConfig(t, "lisen: :1\n")}, `unknown key "lisen"`},
		{"nested yaml value", nil, []string{"--config", writeConfig(t, "listen:\n  host: x\n")}, `key "listen" must be a scalar`},
		{"nested yaml list", nil, []string{"--config", writeConfig(t, "admin_tg_ids:\n  - {id: 1}\n")}, `admin_tg_ids`},
		{"admin id not a number", map[string]string{"GORAGE_ADMIN_TG_IDS": "1,x"}, nil, ""},
		{"admin id negative", nil, []string{"--admin-tg-ids", "-5"}, "admin-tg-ids"},
		{"dev users file without dev", nil, []string{"--dev-users-file", "users.yaml"}, "requires --dev"},
		{"dev seed file without dev", nil, []string{"--dev-seed-file", "seed.yaml"}, "requires --dev"},
		{"zero auth ttl", nil, []string{"--telegram-auth-ttl", "0s"}, "telegram-auth-ttl"},
		{"short photo secret", map[string]string{"GORAGE_PHOTO_URL_SECRET": "secret-value"}, nil, "photo-url-secret"},
		{"negative read rate", nil, []string{"--read-rate", "-1"}, "read-rate"},
		{"zero read burst", nil, []string{"--read-burst", "0"}, "read-burst"},
		{"short chat retention", nil, []string{"--chat-retention", "1h"}, "chat-retention"},
		{"unknown trust weight", nil, []string{"--trust-weights", "karma=5"}, "karma"},
		{"a penalty that rewards", nil, []string{"--trust-weights", "warning=5"}, "wrong sign"},
		{"short ban retention", nil, []string{"--ban-retention", "0s"}, "ban-retention"},
		{"contact without a scheme", nil, []string{"--admin-contact", "example.org"}, "admin-contact"},
		{"script as a contact", nil, []string{"--admin-contact", "javascript:alert(1)"}, "admin-contact"},
		{"short deal autoconfirm", nil, []string{"--deal-autoconfirm", "10m"}, "deal-autoconfirm"},
		{"otlp endpoint without a scheme", nil, []string{"--otlp-endpoint", "collector:4318"}, "otlp-endpoint"},
		{"trace ratio over 1", nil, []string{"--trace-sample-ratio", "2"}, "trace-sample-ratio"},
		{"unknown fx provider", nil, []string{"--fx-provider", "ecb"}, "fx-provider"},
		{"unknown telegram mode", nil, []string{"--telegram-mode", "push"}, "telegram-mode"},
		{"polling without token", nil, []string{"--telegram-mode", "polling"}, "needs telegram-token"},
		{"webhook without secret", map[string]string{"GORAGE_TELEGRAM_TOKEN": "1:x"}, []string{"--telegram-mode", "webhook", "--public-url", "https://m.example.org"}, "telegram-webhook-secret"},
		{"webhook over http", map[string]string{"GORAGE_TELEGRAM_TOKEN": "1:x", "GORAGE_TELEGRAM_WEBHOOK_SECRET": "0123456789abcdef"}, []string{"--telegram-mode", "webhook", "--public-url", "http://m.example.org"}, "https public-url"},
		{"webhook secret charset", map[string]string{"GORAGE_TELEGRAM_WEBHOOK_SECRET": "with spaces in it!"}, nil, "telegram-webhook-secret"},
		{"bot username with @", nil, []string{"--telegram-bot-username", "@gorage_bot"}, "telegram-bot-username"},
		{"public url with a path", nil, []string{"--public-url", "https://m.example.org/app"}, "public-url"},
		{"quota cap below base", nil, []string{"--invite-quota-base", "5", "--invite-quota-cap", "4"}, "invite quota"},
		{"s3 blob url", nil, []string{"--blob-url", "s3://bucket"}, "blob-url"},
		{"invalid yaml", nil, []string{"--config", writeConfig(t, "listen: [\n")}, "parse config file"},
		{"missing file", nil, []string{"--config", filepath.Join(t.TempDir(), "missing.yaml")}, "read config file"},
		{"unknown env", map[string]string{"GORAGE_LISEN": "secret-value"}, nil, "GORAGE_LISEN"},
		{"log level", nil, []string{"--log-level", "verbose"}, "log-level"},
		{"log format", nil, []string{"--log-format", "xml"}, "log-format"},
		{"listen without port", nil, []string{"--listen", "localhost"}, "listen: invalid address"},
		{"ops listen without port", nil, []string{"--ops-listen", "9090"}, "ops-listen: invalid address"},
		{"zero shutdown timeout", nil, []string{"--shutdown-timeout", "0s"}, "shutdown-timeout"},
		{"dev on all interfaces", nil, []string{"--dev"}, "loopback"},
		{"dev on routable address", nil, []string{"--dev", "--listen", "10.0.0.1:8080"}, "loopback"},
		{"dev from env on all interfaces", map[string]string{"GORAGE_DEV": "true"}, nil, "loopback"},
		{"pool too small", nil, []string{"--db-max-conns", "0"}, "db-max-conns"},
		{"pool too large", nil, []string{"--db-max-conns", "500"}, "db-max-conns"},
		{"invalid dsn", map[string]string{"GORAGE_DB_DSN": "postgres://u:secret-value@local host:x/db"}, nil, "db-dsn: database DSN is invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clearEnv(t)
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			_, err := run(t, append(tc.args, "config-check")...)
			if err == nil {
				t.Fatal("expected an error")
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error %q does not mention %q", err, tc.wantErr)
			}
			if strings.Contains(err.Error(), "secret-value") {
				t.Errorf("error echoes an env value: %v", err)
			}
		})
	}
}

func TestListAndSecretSettings(t *testing.T) {
	clearEnv(t)
	file := writeConfig(t, "admin_tg_ids: [100001, 100002]\n")
	got := configCheck(t, "--config", file)
	if diff := cmp.Diff([]int64{100001, 100002}, got.AdminTgIDs); diff != "" {
		t.Errorf("admin ids from YAML (-want +got):\n%s", diff)
	}
	t.Setenv("GORAGE_ADMIN_TG_IDS", "7,8")
	t.Setenv("GORAGE_TELEGRAM_TOKEN", "123:secret-bot-token")
	out, err := run(t, "--config", file, "config-check")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "7") || strings.Contains(out, "100001") {
		t.Errorf("env must override YAML for admin ids:\n%s", out)
	}
	if strings.Contains(out, "secret-bot-token") || !strings.Contains(out, `"telegram_token": "[redacted]"`) {
		t.Errorf("telegram token not redacted:\n%s", out)
	}
}

func TestDevCommandsRequireDev(t *testing.T) {
	clearEnv(t)
	if _, err := run(t, "dev", "seed"); err == nil || !strings.Contains(err.Error(), "require --dev") {
		t.Fatalf("err = %v", err)
	}
	if _, err := run(t, "--dev", "--listen", "127.0.0.1:0", "dev", "seed"); err == nil || !strings.Contains(err.Error(), "--dev-seed-file") {
		t.Fatalf("err = %v", err)
	}
}

func TestDBDSNRequired(t *testing.T) {
	for _, args := range [][]string{{"serve"}, {"config-check"}, {"migrate", "status"}} {
		t.Run(args[0], func(t *testing.T) {
			unsetEnv(t)
			_, err := run(t, args...)
			if err == nil || !strings.Contains(err.Error(), "db-dsn is required") {
				t.Fatalf("err = %v, want db-dsn is required", err)
			}
		})
	}
}

func TestConfigCheckRedactsDSN(t *testing.T) {
	clearEnv(t)
	out, err := run(t, "config-check")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "hunter2") || strings.Contains(out, "127.0.0.1:1") {
		t.Fatalf("config-check prints the DSN:\n%s", out)
	}
}

func TestMigrateFailsFastWithoutDatabase(t *testing.T) {
	clearEnv(t)
	start := time.Now()
	_, err := run(t, "migrate", "up")
	if err == nil {
		t.Fatal("migrate up succeeded without a database")
	}
	if strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("error leaks the password: %v", err)
	}
	if time.Since(start) > 10*time.Second {
		t.Fatal("migrate up does not fail fast")
	}
}

func TestDevOnLoopback(t *testing.T) {
	for _, listen := range []string{"127.0.0.1:8080", "localhost:8080", "[::1]:8080"} {
		t.Run(listen, func(t *testing.T) {
			clearEnv(t)
			got := configCheck(t, "--dev", "--listen", listen)
			if !got.Dev || got.Listen != listen {
				t.Errorf("got %+v", got)
			}
		})
	}
}

func TestVersion(t *testing.T) {
	unsetEnv(t) // --version needs no configuration
	out, err := run(t, "--version")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "test") {
		t.Errorf("--version printed %q", out)
	}
}

func TestServeWithoutDatabase(t *testing.T) {
	clearEnv(t)
	app, ops := freeAddr(t), freeAddr(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var out, errOut syncBuffer
	done := make(chan error, 1)
	go func() {
		done <- New("test", &out, &errOut).Run(ctx, []string{"gorage", "--dev", "--listen", app, "--ops-listen", ops, "serve"})
	}()

	// The process stays alive and live, but not ready, while the database is down.
	waitStatus(t, "http://"+ops+"/healthz", http.StatusOK)
	body := waitStatus(t, "http://"+ops+"/readyz", http.StatusServiceUnavailable)
	for _, check := range []string{"database", "migrations"} {
		if !strings.Contains(body, check) {
			t.Errorf("readyz %s does not list %q", body, check)
		}
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("serve: %v\n%s", err, errOut.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("serve did not stop while migrations were retrying")
	}
	for _, want := range []string{"listening", "stopped", "dev mode is on", "migrations failed, retrying"} {
		if !strings.Contains(errOut.String(), want) {
			t.Errorf("log does not contain %q:\n%s", want, errOut.String())
		}
	}
	if strings.Contains(errOut.String(), "hunter2") {
		t.Error("log leaks the database password")
	}
}
