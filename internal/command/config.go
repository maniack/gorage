package command

import (
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	altsrc "github.com/urfave/cli-altsrc/v3"
	altyaml "github.com/urfave/cli-altsrc/v3/yaml"
	"github.com/urfave/cli/v3"
	"go.yaml.in/yaml/v3"

	"github.com/maniack/gorage/internal/app"
	"github.com/maniack/gorage/internal/federation"
	"github.com/maniack/gorage/internal/fx"
	"github.com/maniack/gorage/internal/server"
	"github.com/maniack/gorage/internal/store"
	"github.com/maniack/gorage/internal/tracing"
)

const envPrefix = "GORAGE_"

// Config is the effective configuration after flag > env > YAML > default
// resolution.
type Config struct {
	Path            string
	LogFormat       string
	LogLevel        string
	Listen          string
	OpsListen       string
	Dev             bool
	ShutdownTimeout time.Duration
	DBDSN           string
	DBMaxConns      int
	Migrate         bool
	TelegramToken   string
	TelegramAuthTTL time.Duration
	TelegramMode    string // off, polling, webhook
	TelegramBot     string // bot username, without @
	WebhookSecret   string
	PublicURL       string
	ServerName      string
	BackupInterval  time.Duration
	BackupMaxSizeMB int
	AdminTgIDs      []int64
	DevUsersFile    string
	DevSeedFile     string
	BlobURL         string
	PhotoURLSecret  string
	ReadRate        int
	ReadBurst       int
	ScrapeThreshold int
	InviteQuota     app.QuotaConfig
	DealAutoConfirm time.Duration
	AdminName       string
	AdminContact    string // an e-mail address or a link
	ChatRetention   time.Duration
	BanRetention    time.Duration
	TrustWeights    string
	TrustThreshold  float64
	FXProvider      string // erapi, frankfurter, none
	OTLPEndpoint    string
	TraceSample     float64
}

// snapshot is what config-check prints: only non-secret values, keyed by
// their YAML names.
type snapshot struct {
	LogFormat       string  `json:"log_format"`
	LogLevel        string  `json:"log_level"`
	Listen          string  `json:"listen"`
	OpsListen       string  `json:"ops_listen"`
	Dev             bool    `json:"dev"`
	ShutdownTimeout string  `json:"shutdown_timeout"`
	DBDSN           string  `json:"db_dsn"`
	DBMaxConns      int     `json:"db_max_conns"`
	Migrate         bool    `json:"migrate"`
	TelegramToken   string  `json:"telegram_token"`
	TelegramAuthTTL string  `json:"telegram_auth_ttl"`
	TelegramMode    string  `json:"telegram_mode"`
	TelegramBot     string  `json:"telegram_bot_username"`
	WebhookSecret   string  `json:"telegram_webhook_secret"`
	PublicURL       string  `json:"public_url"`
	ServerName      string  `json:"server_name"`
	BackupInterval  string  `json:"backup_interval"`
	BackupMaxSizeMB int     `json:"backup_max_size_mb"`
	AdminTgIDs      []int64 `json:"admin_tg_ids"`
	DevUsersFile    string  `json:"dev_users_file"`
	DevSeedFile     string  `json:"dev_seed_file"`
	BlobURL         string  `json:"blob_url"`
	PhotoURLSecret  string  `json:"photo_url_secret"`
	ReadRate        int     `json:"read_rate"`
	ReadBurst       int     `json:"read_burst"`
	ScrapeThreshold int     `json:"scrape_threshold"`

	InviteQuotaBase        int     `json:"invite_quota_base"`
	InviteQuotaCap         int     `json:"invite_quota_cap"`
	InviteQuotaWindow      string  `json:"invite_quota_window"`
	InviteQuotaFreeMembers int     `json:"invite_quota_free_members"`
	InvitePenalty          string  `json:"invite_penalty"`
	DealAutoConfirm        string  `json:"deal_autoconfirm"`
	AdminName              string  `json:"admin_name"`
	AdminContact           string  `json:"admin_contact"`
	ChatRetention          string  `json:"chat_retention"`
	BanRetention           string  `json:"ban_retention"`
	TrustWeights           string  `json:"trust_weights"`
	TrustThreshold         float64 `json:"trust_threshold"`
	FXProvider             string  `json:"fx_provider"`
	OTLPEndpoint           string  `json:"otlp_endpoint"`
	TraceSampleRatio       float64 `json:"trace_sample_ratio"`
}

// redacted stands in for a secret that is set.
const redacted = "[redacted]"

func redact(secret string) string {
	if secret == "" {
		return ""
	}
	return redacted
}

func (c *Config) snapshot() snapshot {
	return snapshot{
		LogFormat:       c.LogFormat,
		LogLevel:        c.LogLevel,
		Listen:          c.Listen,
		OpsListen:       c.OpsListen,
		Dev:             c.Dev,
		ShutdownTimeout: c.ShutdownTimeout.String(),
		DBDSN:           redact(c.DBDSN),
		DBMaxConns:      c.DBMaxConns,
		Migrate:         c.Migrate,
		TelegramToken:   redact(c.TelegramToken),
		TelegramAuthTTL: c.TelegramAuthTTL.String(),
		TelegramMode:    c.TelegramMode,
		TelegramBot:     c.TelegramBot,
		WebhookSecret:   redact(c.WebhookSecret),
		PublicURL:       c.PublicURL,
		ServerName:      c.ServerName,
		BackupInterval:  c.BackupInterval.String(),
		BackupMaxSizeMB: c.BackupMaxSizeMB,
		AdminTgIDs:      c.AdminTgIDs,
		DevUsersFile:    c.DevUsersFile,
		DevSeedFile:     c.DevSeedFile,
		BlobURL:         c.BlobURL,
		PhotoURLSecret:  redact(c.PhotoURLSecret),
		ReadRate:        c.ReadRate,
		ReadBurst:       c.ReadBurst,
		ScrapeThreshold: c.ScrapeThreshold,

		InviteQuotaBase:        c.InviteQuota.Base,
		InviteQuotaCap:         c.InviteQuota.Cap,
		InviteQuotaWindow:      c.InviteQuota.Window.String(),
		InviteQuotaFreeMembers: c.InviteQuota.FreeMembers,
		InvitePenalty:          c.InviteQuota.Penalty.String(),
		DealAutoConfirm:        c.DealAutoConfirm.String(),
		AdminName:              c.AdminName,
		AdminContact:           c.AdminContact,
		ChatRetention:          c.ChatRetention.String(),
		BanRetention:           c.BanRetention.String(),
		TrustWeights:           c.TrustWeights,
		TrustThreshold:         c.TrustThreshold,
		FXProvider:             c.FXProvider,
		OTLPEndpoint:           redact(c.OTLPEndpoint), // may carry credentials
		TraceSampleRatio:       c.TraceSample,
	}
}

func (c *Config) db() store.Config {
	return store.Config{DSN: c.DBDSN, MaxConns: c.DBMaxConns}
}

func (c *Config) tracing(version string) tracing.Config {
	return tracing.Config{Endpoint: c.OTLPEndpoint, SampleRatio: c.TraceSample, Version: version}
}

// requireDB validates the database settings for commands that need them.
func (c *Config) requireDB() error {
	if c.DBDSN == "" {
		return errors.New("db-dsn is required (prefer the GORAGE_DB_DSN environment variable: flags are visible in the process list)")
	}
	if _, err := store.ParseConfig(c.db()); err != nil {
		return fmt.Errorf("db-dsn: %w", err)
	}
	return nil
}

func (c *Config) server() server.Config {
	return server.Config{Listen: c.Listen, OpsListen: c.OpsListen, Dev: c.Dev, ShutdownTimeout: c.ShutdownTimeout}
}

func (c *Config) validate() error {
	var errs []error
	if !slices.Contains([]string{"json", "text"}, c.LogFormat) {
		errs = append(errs, fmt.Errorf("log-format must be json or text, got %q", c.LogFormat))
	}
	if !slices.Contains([]string{"debug", "info", "warn", "error"}, c.LogLevel) {
		errs = append(errs, fmt.Errorf("log-level must be debug, info, warn or error, got %q", c.LogLevel))
	}
	for name, addr := range map[string]string{"listen": c.Listen, "ops-listen": c.OpsListen} {
		if _, _, err := net.SplitHostPort(addr); err != nil {
			errs = append(errs, fmt.Errorf("%s: invalid address %q", name, addr))
		}
	}
	if c.Dev {
		if err := server.ValidateDevListen(c.Listen); err != nil {
			errs = append(errs, err)
		}
	}
	if c.DBMaxConns < 1 || c.DBMaxConns > 100 {
		errs = append(errs, fmt.Errorf("db-max-conns must be between 1 and 100, got %d", c.DBMaxConns))
	}
	if c.TelegramAuthTTL <= 0 {
		errs = append(errs, errors.New("telegram-auth-ttl must be positive"))
	}
	errs = append(errs, c.validateTelegram()...)
	for _, id := range c.AdminTgIDs {
		if id <= 0 {
			errs = append(errs, fmt.Errorf("admin-tg-ids: %d is not a Telegram user id", id))
		}
	}
	if c.DevUsersFile != "" && !c.Dev {
		errs = append(errs, errors.New("dev-users-file requires --dev"))
	}
	if c.DevSeedFile != "" && !c.Dev {
		errs = append(errs, errors.New("dev-seed-file requires --dev"))
	}
	if c.PhotoURLSecret != "" && len(c.PhotoURLSecret) < 32 {
		errs = append(errs, errors.New("photo-url-secret must be at least 32 characters"))
	}
	if !strings.HasPrefix(c.BlobURL, "file://") || len(c.BlobURL) == len("file://") {
		errs = append(errs, errors.New("blob-url must be a file:// URL (object storage comes later)"))
	}
	if c.ReadRate < 0 || c.ReadBurst < 1 || c.ScrapeThreshold < 0 {
		errs = append(errs, errors.New("read-rate and scrape-threshold must be ≥ 0, read-burst ≥ 1"))
	}
	if err := c.tracing("").Validate(); err != nil {
		errs = append(errs, err)
	}
	if !slices.Contains(fx.Modes, c.FXProvider) {
		errs = append(errs, fmt.Errorf("fx-provider must be erapi, frankfurter or none, got %q", c.FXProvider))
	}
	if c.DealAutoConfirm < time.Hour {
		errs = append(errs, errors.New("deal-autoconfirm must be at least 1h"))
	}
	if c.ChatRetention < 24*time.Hour || c.BanRetention < 24*time.Hour {
		errs = append(errs, errors.New("chat-retention and ban-retention must be at least 24h"))
	}
	if _, err := c.trustRules(); err != nil {
		errs = append(errs, err)
	}
	if c.AdminContact != "" && !validContact(c.AdminContact) {
		errs = append(errs, errors.New("admin-contact must be an e-mail address or an https link"))
	}
	if q := c.InviteQuota; q.Base < 0 || q.Cap < q.Base || q.Window <= 0 || q.FreeMembers < 0 || q.Penalty < 0 {
		errs = append(errs, errors.New("invite quota: base ≥ 0, cap ≥ base, window > 0, free-members ≥ 0, penalty ≥ 0"))
	}
	if c.BackupInterval < 5*time.Minute {
		errs = append(errs, errors.New("backup-interval must be at least 5m"))
	}
	if c.BackupMaxSizeMB < 1 {
		errs = append(errs, errors.New("backup-max-size must be positive"))
	}
	if c.ServerName != "" {
		if err := federation.ValidName(c.ServerName); err != nil {
			errs = append(errs, fmt.Errorf("server-name: %w", err))
		}
	}
	if c.ShutdownTimeout <= 0 {
		errs = append(errs, errors.New("shutdown-timeout must be positive"))
	}
	return errors.Join(errs...)
}

func (c *Config) trustRules() (store.TrustRules, error) {
	r := app.DefaultTrustRules()
	r.Threshold = c.TrustThreshold
	if err := app.ParseTrustWeights(&r, c.TrustWeights); err != nil {
		return r, fmt.Errorf("trust-weights: %w", err)
	}
	return r, nil
}

// validContact: the page makes a link of it.
func validContact(s string) bool {
	if u, err := url.Parse(s); err == nil && u.Scheme == "https" && u.Host != "" {
		return true
	}
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s
}

// settings builds flags whose values come from flag > GORAGE_* env > YAML key
// > default, and remembers every env name and YAML key so that typos in
// either are rejected instead of silently ignored.
type settings struct {
	path *string
	envs []string
	keys []string
}

func envName(flag string) string {
	return envPrefix + strings.ToUpper(strings.ReplaceAll(flag, "-", "_"))
}

func (s *settings) sources(flag string) cli.ValueSourceChain {
	key := strings.ReplaceAll(flag, "-", "_")
	env := envName(flag)
	s.envs = append(s.envs, env)
	s.keys = append(s.keys, key)
	return cli.NewValueSourceChain(cli.EnvVar(env), altyaml.YAML(key, altsrc.NewStringPtrSourcer(s.path)))
}

func (s *settings) str(name, usage, value string, dst *string) cli.Flag {
	return &cli.StringFlag{Name: name, Usage: usage, Value: value, Destination: dst, Sources: s.sources(name)}
}

func (s *settings) boolean(name, usage string, value bool, dst *bool) cli.Flag {
	return &cli.BoolFlag{Name: name, Usage: usage, Value: value, Destination: dst, Sources: s.sources(name)}
}

func (s *settings) integer(name, usage string, value int, dst *int) cli.Flag {
	return &cli.IntFlag{Name: name, Usage: usage, Value: value, Destination: dst, Sources: s.sources(name)}
}

func (s *settings) float(name, usage string, value float64, dst *float64) cli.Flag {
	return &cli.FloatFlag{Name: name, Usage: usage, Value: value, Destination: dst, Sources: s.sources(name)}
}

func (s *settings) int64s(name, usage string, dst *[]int64) cli.Flag {
	return &cli.Int64SliceFlag{Name: name, Usage: usage, Destination: dst, Sources: s.sources(name)}
}

func (s *settings) duration(name, usage string, value time.Duration, dst *time.Duration) cli.Flag {
	return &cli.DurationFlag{Name: name, Usage: usage, Value: value, Destination: dst, Sources: s.sources(name)}
}

// checkEnv rejects unknown GORAGE_* variables (typos would otherwise fall
// back to defaults unnoticed). Values are never echoed.
func (s *settings) checkEnv(environ []string) error {
	var unknown []string
	for _, kv := range environ {
		name, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(name, envPrefix) && !slices.Contains(s.envs, name) {
			unknown = append(unknown, name)
		}
	}
	if len(unknown) > 0 {
		slices.Sort(unknown)
		return fmt.Errorf("unknown environment variables: %s", strings.Join(unknown, ", "))
	}
	return nil
}

// checkFile requires the config file to exist (cli-altsrc ignores a missing
// file) and to contain only known top-level keys with scalar values or lists
// of scalars (for list flags).
func (s *settings) checkFile() error {
	if *s.path == "" {
		return nil
	}
	data, err := os.ReadFile(*s.path)
	if err != nil {
		return fmt.Errorf("read config file: %w", err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("parse config file %s: %w", *s.path, err)
	}
	var errs []error
	for key, value := range doc {
		switch {
		case !slices.Contains(s.keys, key):
			errs = append(errs, fmt.Errorf("config file %s: unknown key %q", *s.path, key))
		case !isScalarOrList(value):
			errs = append(errs, fmt.Errorf("config file %s: key %q must be a scalar or a list of scalars", *s.path, key))
		}
	}
	slices.SortFunc(errs, func(a, b error) int { return strings.Compare(a.Error(), b.Error()) })
	return errors.Join(errs...)
}

func isScalarOrList(v any) bool {
	switch v := v.(type) {
	case map[string]any:
		return false
	case []any:
		for _, item := range v {
			switch item.(type) {
			case map[string]any, []any:
				return false
			}
		}
	}
	return true
}

var botUsernameRE = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{3,31}$`)

// validateTelegram checks the bot settings (DESIGN §8).
func (c *Config) validateTelegram() []error {
	var errs []error
	switch c.TelegramMode {
	case "off":
	case "polling", "webhook":
		if c.TelegramToken == "" {
			errs = append(errs, fmt.Errorf("telegram-mode=%s needs telegram-token", c.TelegramMode))
		}
	default:
		errs = append(errs, fmt.Errorf("telegram-mode must be off, polling or webhook, got %q", c.TelegramMode))
	}
	if c.TelegramMode == "webhook" {
		if len(c.WebhookSecret) < 16 {
			errs = append(errs, errors.New("telegram-mode=webhook needs telegram-webhook-secret of at least 16 characters"))
		}
		if !strings.HasPrefix(c.PublicURL, "https://") {
			errs = append(errs, errors.New("telegram-mode=webhook needs an https public-url"))
		}
	}
	if c.WebhookSecret != "" && !webhookSecretRE.MatchString(c.WebhookSecret) {
		errs = append(errs, errors.New("telegram-webhook-secret: 1-256 characters A-Z, a-z, 0-9, _ and - (Telegram's rule)"))
	}
	if c.TelegramBot != "" && !botUsernameRE.MatchString(c.TelegramBot) {
		errs = append(errs, fmt.Errorf("telegram-bot-username: %q is not a bot username (without @)", c.TelegramBot))
	}
	if c.PublicURL != "" {
		u, err := url.Parse(c.PublicURL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || (u.Path != "" && u.Path != "/") || u.RawQuery != "" {
			errs = append(errs, fmt.Errorf("public-url must be an http(s) origin like https://market.example.org, got %q", c.PublicURL))
		}
	}
	return errs
}

var webhookSecretRE = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)
