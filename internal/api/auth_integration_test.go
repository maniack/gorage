//go:build integration

package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/go-cmp/cmp"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/maniack/gorage/internal/app"
	"github.com/maniack/gorage/internal/devmode"
	"github.com/maniack/gorage/internal/events"
	"github.com/maniack/gorage/internal/federation"
	"github.com/maniack/gorage/internal/media"
	"github.com/maniack/gorage/internal/notify"
	"github.com/maniack/gorage/internal/queue"
	"github.com/maniack/gorage/internal/store"
	tgbot "github.com/maniack/gorage/internal/telegram/bot"
	"github.com/maniack/gorage/internal/testutil/pgtest"
)

const testBotToken = "123456:TEST-token"

var devUsers = devmode.Users{
	{TgID: 100001, DisplayName: "Anna Admin", Username: "anna", Language: "ru"},
	{TgID: 100002, DisplayName: "Boris", Language: "en"},
	{TgID: 100003, DisplayName: "Clara", Username: "clara", Language: "en"},
	{TgID: 100004, DisplayName: "Dmitry", Language: "ru"},
	{TgID: 100005, DisplayName: "Emma", Username: "emma", Language: "en"},
	{TgID: 100006, DisplayName: "Fyodor", Language: "ru"},
	{TgID: 100007, DisplayName: "Gleb", Language: "ru"},
	{TgID: 100008, DisplayName: "Hanna", Language: "en"},
	{TgID: 100009, DisplayName: "Ivan", Language: "ru"},
}

type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type testAPI struct {
	avatars     *app.Avatars
	guard       *app.Guard // unlimited unless a test calls SetConfig
	communities *app.Communities
	dealSvc     *app.Deals
	fx          *app.FX
	t           *testing.T
	url         string
	db          *store.DB
	clock       *clock
	sink        *notify.DevSink
	worker      *queue.Worker
	backups     *app.Backups
	accounts    *app.Accounts
	origin      string
	blobs       *media.Store
	deps        Deps
}

func newTestAPI(t *testing.T, cfg app.AuthConfig) *testAPI {
	t.Helper()
	db, err := store.Open(t.Context(), store.Config{DSN: pgtest.NewDatabase(t), MaxConns: 4})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	m, err := store.NewMigrator(db, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
	if cfg.AuthDateTTL == 0 {
		cfg.AuthDateTTL = 24 * time.Hour
	}
	auth := app.NewAuth(db, cfg)
	communities := app.NewCommunities(db)
	listings := app.NewListings(db)
	blobs, err := media.OpenStore("file://" + t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = blobs.Close() })
	signer := app.NewPhotoSigner([]byte("test-secret-test-secret-test-secret"))
	photos := app.NewPhotos(db, listings, blobs, signer, slog.New(slog.DiscardHandler))
	avatars := app.NewAvatars(db, blobs, signer, slog.New(slog.DiscardHandler))
	c := &clock{now: time.Now().UTC().Truncate(time.Second)}
	auth.SetClock(c.Now)
	communities.SetClock(c.Now)
	listings.SetClock(c.Now)
	photos.SetClock(c.Now)
	conversations := app.NewConversations(db)
	conversations.SetClock(c.Now)
	deals := app.NewDeals(db)
	deals.SetClock(c.Now)
	moderation := app.NewModeration(db, communities, cfg.AdminTgIDs)
	logger := slog.New(slog.DiscardHandler)
	if os.Getenv("TEST_LOG") != "" {
		logger = slog.New(slog.NewTextHandler(os.Stderr, nil))
	}
	sink := notify.NewDevSink(100)
	publish := func(ctx context.Context, userID int64, typ string, data any) error {
		return events.Publish(ctx, db.Gorm, []int64{userID}, typ, data)
	}
	worker := queue.NewWorker(db.Pool, map[string]queue.Handler{notify.Kind: notify.Handler(db, sink, publish, logger), app.TelegramUpdateKind: app.NewBot(db).Handler()},
		queue.WorkerConfig{}, queue.NewMetrics(prometheus.NewRegistry()), logger)
	rates := app.NewFX(db, nil, logger)
	rates.SetClock(c.Now)
	guard := app.NewGuard(db, app.GuardConfig{}, logger)
	guard.SetClock(c.Now)
	hub := events.NewHub(db.Pool.Config().ConnConfig, nil, logger)
	hubCtx, stopHub := context.WithCancel(context.Background())
	go hub.Run(hubCtx)
	deps := Deps{Logger: logger, Metrics: NewMetrics(prometheus.NewRegistry()), Auth: auth, Communities: communities, Listings: listings, Photos: photos, Conversations: conversations, Deals: deals, Moderation: moderation, Avatars: avatars, FX: rates, Guard: guard, Hub: hub,
		TelegramWebhook: tgbot.WebhookHandler(testWebhookSecret, app.NewBot(db).Store, logger), Public: PublicConfig{TelegramBot: "gorage_test_bot", Dev: cfg.DevUsers != nil}}
	if cfg.DevUsers != nil {
		deps.DevSink = sink
	}
	srv := httptest.NewUnstartedServer(nil)
	origin := "http://" + srv.Listener.Addr().String()
	backups := app.NewBackups(db, blobs, federation.NewClient(true), app.ServerConfig{URL: origin}, logger)
	backups.SetClock(c.Now)
	deps.Backups = backups
	accounts := app.NewAccounts(db, blobs, app.Retention{Chats: 365 * 24 * time.Hour, Bans: 365 * 24 * time.Hour}, cfg.AdminTgIDs, logger)
	accounts.SetClock(c.Now)
	deps.Accounts = accounts
	deps.Marks = app.NewTrustMarks(db, app.DefaultTrustRules())
	deps.Marks.SetClock(c.Now)
	srv.Config.Handler = NewRouter(deps)
	srv.Start()
	t.Cleanup(func() {
		hub.Close()
		srv.Close()
		stopHub()
	})
	return &testAPI{t: t, url: srv.URL + "/api/v1", db: db, clock: c, sink: sink, worker: worker, avatars: avatars, guard: guard, communities: communities, dealSvc: deals, fx: rates, backups: backups, accounts: accounts, origin: origin, blobs: blobs, deps: deps}
}

type response struct {
	status int
	body   []byte
	header http.Header
}

func (r response) decode(t *testing.T, dst any) {
	t.Helper()
	if err := json.Unmarshal(r.body, dst); err != nil {
		t.Fatalf("decode %s: %v", r.body, err)
	}
}

func (r response) errorCode(t *testing.T) string {
	t.Helper()
	var e struct {
		Error struct{ Code string } `json:"error"`
	}
	r.decode(t, &e)
	return e.Error.Code
}

func (a *testAPI) do(method, path, token string, body any, headers ...string) response {
	a.t.Helper()
	var rd io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		rd = strings.NewReader(b)
	default:
		data, err := json.Marshal(b)
		if err != nil {
			a.t.Fatal(err)
		}
		rd = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(a.t.Context(), method, a.url+path, rd)
	if err != nil {
		a.t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		a.t.Fatal(err)
	}
	return response{status: resp.StatusCode, body: data, header: resp.Header}
}

func (a *testAPI) expect(r response, status int) response {
	a.t.Helper()
	if r.status != status {
		a.t.Fatalf("status %d, want %d; body %s", r.status, status, r.body)
	}
	return r
}

type sessionResp struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
	User      userJSON  `json:"user"`
}

func (a *testAPI) devSignIn(tgID int64) sessionResp {
	a.t.Helper()
	var s sessionResp
	a.expect(a.do("POST", "/auth/dev", "", map[string]int64{"tg_id": tgID}), 200).decode(a.t, &s)
	return s
}

func strp(s string) *string { return &s }

func TestDevSignInAndMe(t *testing.T) {
	a := newTestAPI(t, app.AuthConfig{DevUsers: devUsers, AdminTgIDs: []int64{100001}})

	var list struct{ Users devmode.Users }
	a.expect(a.do("GET", "/dev/users", "", nil), 200).decode(t, &list)
	if diff := cmp.Diff(devUsers, list.Users); diff != "" {
		t.Errorf("dev users (-want +got):\n%s", diff)
	}

	s := a.devSignIn(100001)
	if len(s.Token) < 40 {
		t.Errorf("token %q is too short", s.Token)
	}
	if want := a.clock.Now().Add(app.SessionTTL); !s.ExpiresAt.Equal(want) {
		t.Errorf("expires_at = %v, want %v", s.ExpiresAt, want)
	}

	var me userJSON
	a.expect(a.do("GET", "/me", s.Token, nil), 200).decode(t, &me)
	// Dev identities have chosen names (name_custom), so Telegram never overwrites them.
	want := userJSON{ID: me.ID, TgID: 100001, TgUsername: strp("anna"), DisplayName: "Anna Admin", NameCustom: true, Language: "ru", IsAdmin: true, CreatedAt: me.CreatedAt}
	if diff := cmp.Diff(want, me); diff != "" {
		t.Errorf("me (-want +got):\n%s", diff)
	}
	if me.PreferredCurrency != nil {
		t.Error("a new user must choose the currency at first sign-in")
	}

	var boris userJSON
	a.expect(a.do("GET", "/me", a.devSignIn(100002).Token, nil), 200).decode(t, &boris)
	if boris.IsAdmin || boris.Language != "en" {
		t.Errorf("boris = %+v", boris)
	}

	a.expect(a.do("POST", "/auth/dev", "", map[string]int64{"tg_id": 999}), 404)
}

func TestDevRoutesAbsentWithoutDev(t *testing.T) {
	a := newTestAPI(t, app.AuthConfig{})
	for _, r := range []response{
		a.do("POST", "/auth/dev", "", map[string]int64{"tg_id": 100001}),
		a.do("GET", "/dev/users", "", nil),
	} {
		if a.expect(r, 404).errorCode(t) != CodeNotFound {
			t.Errorf("body %s", r.body)
		}
	}
}

func TestUnauthorized(t *testing.T) {
	a := newTestAPI(t, app.AuthConfig{DevUsers: devUsers})
	token := a.devSignIn(100002).Token
	for name, header := range map[string]string{
		"missing":      "",
		"garbage":      "Bearer nope",
		"wrong scheme": "Basic " + token,
		"no scheme":    token,
		"token prefix": "Bearer " + token[:len(token)-1],
		"empty bearer": "Bearer ",
	} {
		t.Run(name, func(t *testing.T) {
			r := a.do("GET", "/me", "", nil, "Authorization", header)
			if a.expect(r, 401).errorCode(t) != CodeUnauthorized {
				t.Errorf("body %s", r.body)
			}
		})
	}
	a.expect(a.do("PATCH", "/me", "", `{"language":"en"}`), 401)
	a.expect(a.do("DELETE", "/auth/session", "", nil), 401)
}

func TestSignOut(t *testing.T) {
	a := newTestAPI(t, app.AuthConfig{DevUsers: devUsers})
	first, second := a.devSignIn(100002).Token, a.devSignIn(100002).Token
	a.expect(a.do("DELETE", "/auth/session", first, nil), 204)
	a.expect(a.do("GET", "/me", first, nil), 401)
	a.expect(a.do("GET", "/me", second, nil), 200) // other devices stay signed in
}

func TestSessionExpiryAndLastSeen(t *testing.T) {
	a := newTestAPI(t, app.AuthConfig{DevUsers: devUsers})
	token := a.devSignIn(100002).Token
	lastSeen := func() time.Time {
		var ts time.Time
		if err := a.db.Gorm.Raw(`SELECT last_seen_at FROM sessions`).Scan(&ts).Error; err != nil {
			t.Fatal(err)
		}
		return ts.UTC()
	}
	start := lastSeen()

	a.clock.Advance(10 * time.Minute)
	a.expect(a.do("GET", "/me", token, nil), 200)
	if got := lastSeen(); !got.Equal(start) {
		t.Errorf("last_seen_at written after 10 minutes: %v -> %v", start, got)
	}

	a.clock.Advance(2 * time.Hour)
	a.expect(a.do("GET", "/me", token, nil), 200)
	if got := lastSeen(); !got.Equal(a.clock.Now()) {
		t.Errorf("last_seen_at = %v, want %v", got, a.clock.Now())
	}

	a.clock.Advance(app.SessionTTL)
	a.expect(a.do("GET", "/me", token, nil), 401)
}

func TestTokenIsStoredOnlyAsHash(t *testing.T) {
	a := newTestAPI(t, app.AuthConfig{DevUsers: devUsers})
	token := a.devSignIn(100002).Token
	var stored []byte
	if err := a.db.Gorm.Raw(`SELECT token_hash FROM sessions`).Row().Scan(&stored); err != nil {
		t.Fatal(err)
	}
	want := sha256.Sum256([]byte(token))
	if !bytes.Equal(stored, want[:]) {
		t.Fatal("token_hash is not SHA-256 of the token")
	}
	if bytes.Contains(stored, []byte(token)) {
		t.Fatal("the raw token is stored")
	}
}

// Every route is tried, so that a new one cannot be left open by mistake.
func TestConfinedAccounts(t *testing.T) {
	public := []string{"GET /config", "GET /photos/{pid}/{size}", "GET /avatars/{uid}", "POST /auth/telegram/widget", "POST /auth/telegram/webapp", "POST /auth/dev",
		"GET /dev/users", "GET /dev/notifications"}
	own := []string{"GET /me", "GET /me/export", "DELETE /auth/session", "PUT /me/deletion", "DELETE /me/deletion", "GET /me/deletion-request", "PUT /me/deletion-request", "DELETE /me/deletion-request"}
	for column, code := range map[string]string{"banned_at": CodeBanned, "delete_at": CodeAccountClosing} {
		t.Run(code, func(t *testing.T) {
			a := newTestAPI(t, app.AuthConfig{DevUsers: devUsers})
			token := a.devSignIn(100002).Token
			a.sql(`UPDATE users SET ` + column + ` = now() + interval '7 days' WHERE tg_id = 100002`)
			tried := 0
			err := chi.Walk(NewRouter(a.deps).(chi.Routes), func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
				path, ok := strings.CutPrefix(route, "/api/v1")
				if !ok || slices.Contains(public, method+" "+path) || slices.Contains(own, method+" "+path) || strings.HasPrefix(path, "/rescue") {
					return nil
				}
				tried++
				r := a.do(method, regexp.MustCompile(`\{[^}]+\}`).ReplaceAllString(path, "1"), token, `{}`)
				if r.status != 403 || r.errorCode(t) != code {
					t.Errorf("%s %s is open: %d", method, path, r.status)
				}
				return nil
			})
			if err != nil || tried < 40 {
				t.Errorf("tried %d routes, %v", tried, err)
			}
			a.expect(a.do("GET", "/me", token, nil), 200)
			a.devSignIn(100002)
		})
	}
}

func TestPatchMe(t *testing.T) {
	a := newTestAPI(t, app.AuthConfig{DevUsers: devUsers})
	token := a.devSignIn(100002).Token

	var me userJSON
	a.expect(a.do("PATCH", "/me", token, map[string]string{"preferred_currency": "EUR"}), 200).decode(t, &me)
	if me.PreferredCurrency == nil || *me.PreferredCurrency != "EUR" || me.Language != "en" {
		t.Fatalf("after currency patch: %+v", me)
	}
	a.expect(a.do("PATCH", "/me", token, map[string]string{"language": "ru"}), 200).decode(t, &me)
	if *me.PreferredCurrency != "EUR" || me.Language != "ru" {
		t.Fatalf("after language patch: %+v", me)
	}
	a.expect(a.do("PATCH", "/me", token, `{}`), 200)

	for _, tc := range []struct {
		name, body string
		status     int
		code       string
	}{
		{"lowercase currency", `{"preferred_currency":"eur"}`, 422, CodeValidation},
		{"unknown currency", `{"preferred_currency":"XXX"}`, 422, CodeValidation},
		{"bad language", `{"language":"de"}`, 422, CodeValidation},
		{"unknown field", `{"tg_id":1}`, 400, CodeInvalidRequest},
		{"wrong type", `{"language":1}`, 400, CodeInvalidRequest},
		{"malformed", `{"language":`, 400, CodeInvalidRequest},
		{"trailing data", `{"language":"en"}{}`, 400, CodeInvalidRequest},
		{"not an object", `[]`, 400, CodeInvalidRequest},
		{"too large", `{"language":"` + strings.Repeat("x", maxJSONBody) + `"}`, 413, CodeTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if code := a.expect(a.do("PATCH", "/me", token, tc.body), tc.status).errorCode(t); code != tc.code {
				t.Errorf("code %q, want %q", code, tc.code)
			}
		})
	}
	a.expect(a.do("GET", "/me", token, nil), 200).decode(t, &me)
	if *me.PreferredCurrency != "EUR" || me.Language != "ru" {
		t.Errorf("rejected patches changed the user: %+v", me)
	}
}

// Telegram payloads signed as Telegram would, from the documented algorithm.
func sign(fields map[string]string, secret []byte) string {
	var lines []string
	for k, v := range fields {
		lines = append(lines, k+"="+v)
	}
	sort.Strings(lines)
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(mac.Sum(nil))
}

func widgetPayload(id int64, username string, authDate time.Time) map[string]any {
	fields := map[string]string{"id": strconv.FormatInt(id, 10), "first_name": "Wanda", "username": username, "auth_date": strconv.FormatInt(authDate.Unix(), 10)}
	secret := sha256.Sum256([]byte(testBotToken))
	return map[string]any{"id": id, "first_name": "Wanda", "username": username, "auth_date": authDate.Unix(), "hash": sign(fields, secret[:])}
}

func webAppInitData(id int64, lang string, authDate time.Time) string {
	fields := map[string]string{
		"user":      `{"id":` + strconv.FormatInt(id, 10) + `,"first_name":"Mini","language_code":"` + lang + `"}`,
		"auth_date": strconv.FormatInt(authDate.Unix(), 10),
		"query_id":  "AAH",
	}
	k := hmac.New(sha256.New, []byte("WebAppData"))
	k.Write([]byte(testBotToken))
	fields["hash"] = sign(fields, k.Sum(nil))
	q := url.Values{}
	for key, v := range fields {
		q.Set(key, v)
	}
	return q.Encode()
}

func TestTelegramWidgetSignIn(t *testing.T) {
	a := newTestAPI(t, app.AuthConfig{BotToken: testBotToken})
	now := a.clock.Now()

	var s sessionResp
	a.expect(a.do("POST", "/auth/telegram/widget", "", widgetPayload(555, "wanda", now), "Accept-Language", "de-DE,ru;q=0.8,en;q=0.5"), 200).decode(t, &s)
	if s.User.TgID != 555 || s.User.DisplayName != "Wanda" || *s.User.TgUsername != "wanda" || s.User.Language != "ru" {
		t.Errorf("user %+v", s.User)
	}
	a.expect(a.do("PATCH", "/me", s.Token, map[string]string{"preferred_currency": "GEL"}), 200)

	// A second sign-in refreshes the Telegram profile and keeps the user's settings.
	a.expect(a.do("POST", "/auth/telegram/widget", "", widgetPayload(555, "wanda2", now), "Accept-Language", "en"), 200).decode(t, &s)
	if *s.User.TgUsername != "wanda2" || *s.User.PreferredCurrency != "GEL" || s.User.Language != "ru" {
		t.Errorf("after re-sign-in: %+v", s.User)
	}

	tampered := widgetPayload(555, "wanda", now)
	tampered["username"] = "mallory"
	a.expect(a.do("POST", "/auth/telegram/widget", "", tampered), 401)
	a.expect(a.do("POST", "/auth/telegram/widget", "", widgetPayload(555, "wanda", now.Add(-25*time.Hour))), 401)
	a.expect(a.do("POST", "/auth/telegram/widget", "", `{"id":{"x":1}}`), 400)
}

func TestTelegramWebAppSignIn(t *testing.T) {
	a := newTestAPI(t, app.AuthConfig{BotToken: testBotToken})
	now := a.clock.Now()

	var s sessionResp
	a.expect(a.do("POST", "/auth/telegram/webapp", "", map[string]string{"init_data": webAppInitData(777, "ru-RU", now)}, "Accept-Language", "en"), 200).decode(t, &s)
	if s.User.TgID != 777 || s.User.Language != "ru" || s.User.DisplayName != "Mini" {
		t.Errorf("user %+v", s.User)
	}
	a.expect(a.do("POST", "/auth/telegram/webapp", "", map[string]string{"init_data": webAppInitData(777, "ru", now.Add(-48*time.Hour))}), 401)
	a.expect(a.do("POST", "/auth/telegram/webapp", "", map[string]string{"init_data": webAppInitData(777, "ru", now) + "x"}), 401)
	a.expect(a.do("POST", "/auth/telegram/webapp", "", map[string]string{"initData": "x"}), 400)
}

func TestTelegramSignInDisabledWithoutToken(t *testing.T) {
	a := newTestAPI(t, app.AuthConfig{})
	now := a.clock.Now()
	a.expect(a.do("POST", "/auth/telegram/widget", "", widgetPayload(555, "wanda", now)), 404)
	a.expect(a.do("POST", "/auth/telegram/webapp", "", map[string]string{"init_data": webAppInitData(1, "en", now)}), 404)
}
