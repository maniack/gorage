//go:build integration

package api

import (
	"bytes"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/maniack/gorage/internal/app"
	"github.com/maniack/gorage/internal/notify"
)

const testWebhookSecret = "test-webhook-secret-0"

// webhook posts an update the way Telegram does.
func (a *testAPI) webhook(body string) int {
	a.t.Helper()
	req, err := http.NewRequestWithContext(a.t.Context(), "POST", strings.TrimSuffix(a.url, "/api/v1")+"/telegram/webhook", bytes.NewBufferString(body))
	if err != nil {
		a.t.Fatal(err)
	}
	req.Header.Set("X-Telegram-Bot-Api-Secret-Token", testWebhookSecret)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

func startUpdate(id, tgID int64, chat, text, lang string) string {
	return fmt.Sprintf(`{"update_id":%d,"message":{"message_id":%d,"date":0,"text":%q,
		"from":{"id":%d,"is_bot":false,"first_name":"Ivan","last_name":"Petrov","username":"ivanp","language_code":%q},
		"chat":{"id":%d,"type":%q}}}`, id, id, text, tgID, lang, tgID, chat)
}

func (a *testAPI) welcomes(tgID int64) []notify.DevNotification {
	a.t.Helper()
	var out []notify.DevNotification
	for _, n := range a.sink.List() {
		if n.Template == notify.BotWelcome && n.UserID == a.userID(tgID) {
			out = append(out, n)
		}
	}
	return out
}

func (a *testAPI) userID(tgID int64) int64 {
	a.t.Helper()
	var id int64
	if err := a.db.Gorm.Raw(`SELECT id FROM users WHERE tg_id = ?`, tgID).Scan(&id).Error; err != nil {
		a.t.Fatal(err)
	}
	return id
}

func TestStartCreatesTheAccountAndWelcomes(t *testing.T) {
	a := newTestAPI(t, app.AuthConfig{DevUsers: devUsers})
	const ivan = 555001
	if s := a.webhook(startUpdate(1, ivan, "private", "/start", "ru-RU")); s != 200 {
		t.Fatalf("status %d", s)
	}
	if s := a.webhook(startUpdate(1, ivan, "private", "/start", "ru-RU")); s != 200 { // Telegram resends
		t.Fatalf("status %d", s)
	}
	a.drain()
	var u struct {
		DisplayName string
		Language    string
		BotStarted  bool
		TgUsername  string
	}
	if err := a.db.Gorm.Raw(`SELECT display_name, language, bot_started, tg_username FROM users WHERE tg_id = ?`, ivan).Scan(&u).Error; err != nil {
		t.Fatal(err)
	}
	if u.DisplayName != "Ivan P." || u.Language != "ru" || !u.BotStarted || u.TgUsername != "ivanp" {
		t.Errorf("user %+v", u)
	}
	w := a.welcomes(ivan)
	if len(w) != 1 || !strings.Contains(w[0].Text, "Добро пожаловать") || w[0].ButtonPath != "/" {
		t.Errorf("welcome %+v", w)
	}
	var processed int
	if err := a.db.Gorm.Raw(`SELECT count(*) FROM tg_updates WHERE processed_at IS NOT NULL AND attempts = 1`).Scan(&processed).Error; err != nil || processed != 1 {
		t.Errorf("processed %d (%v)", processed, err)
	}
}

func TestStartWithAnInvite(t *testing.T) {
	f := newFixture(t, "members")
	code := f.invite(tgAnna, nil).Code
	f.webhook(startUpdate(2, tgBoris, "private", "/start inv_"+code, "en"))
	f.webhook(startUpdate(3, tgBoris, "private", "/start inv_NOT-A-CODE", "en"))
	f.drain()
	w := f.welcomes(tgBoris)
	if len(w) != 2 {
		t.Fatalf("welcomes %+v", w)
	}
	paths := []string{w[0].ButtonPath, w[1].ButtonPath}
	if !strings.Contains(strings.Join(paths, " "), "/join/"+code) || !strings.Contains(w[1].Text+w[0].Text, "invited") {
		t.Errorf("welcomes %+v", w)
	}
	var started bool
	if err := f.db.Gorm.Raw(`SELECT bot_started FROM users WHERE tg_id = ?`, tgBoris).Scan(&started).Error; err != nil || !started {
		t.Errorf("bot_started %v (%v)", started, err)
	}
	// The existing account keeps its name and settings.
	if me := f.do("GET", "/me", f.tok[tgBoris], nil); !strings.Contains(string(me.body), `"display_name":"Boris"`) {
		t.Errorf("me %s", me.body)
	}
}

func TestTheBotIgnoresEverythingElse(t *testing.T) {
	a := newTestAPI(t, app.AuthConfig{DevUsers: devUsers})
	a.webhook(startUpdate(10, 555002, "group", "/start", "en"))  // not a private chat
	a.webhook(startUpdate(11, 555003, "private", "hello", "en")) // not a command
	a.webhook(`{"update_id":12,"edited_message":{"text":"x"}}`)
	a.drain()
	var users, processed int64
	if err := a.db.Gorm.Raw(`SELECT count(*) FROM users WHERE tg_id IN (555002, 555003)`).Scan(&users).Error; err != nil || users != 0 {
		t.Errorf("users %d (%v)", users, err)
	}
	if err := a.db.Gorm.Raw(`SELECT count(*) FROM tg_updates WHERE processed_at IS NOT NULL`).Scan(&processed).Error; err != nil || processed != 3 {
		t.Errorf("processed %d (%v)", processed, err)
	}
	if len(a.sink.List()) != 0 {
		t.Errorf("sent %+v", a.sink.List())
	}
}

func TestBannedUsersGetNoWelcome(t *testing.T) {
	a := newTestAPI(t, app.AuthConfig{DevUsers: devUsers})
	a.devSignIn(tgBoris)
	if err := a.db.Gorm.Exec(`UPDATE users SET banned_at = now() WHERE tg_id = ?`, tgBoris).Error; err != nil {
		t.Fatal(err)
	}
	a.webhook(startUpdate(20, tgBoris, "private", "/start", "en"))
	a.drain()
	if len(a.welcomes(tgBoris)) != 0 {
		t.Error("banned")
	}
	var started bool
	if err := a.db.Gorm.Raw(`SELECT bot_started FROM users WHERE tg_id = ?`, tgBoris).Scan(&started).Error; err != nil || started {
		t.Errorf("bot_started %v (%v)", started, err)
	}
}

func TestPublicConfig(t *testing.T) {
	a := newTestAPI(t, app.AuthConfig{DevUsers: devUsers})
	var c struct {
		Bot string `json:"telegram_bot_username"`
		Dev bool   `json:"dev"`
	}
	a.expect(a.do("GET", "/config", "", nil), 200).decode(t, &c)
	if c.Bot != "gorage_test_bot" || !c.Dev {
		t.Errorf("config %+v", c)
	}
}

func TestOldUpdatesAreDeleted(t *testing.T) {
	a := newTestAPI(t, app.AuthConfig{DevUsers: devUsers})
	for id := range int64(4) {
		a.webhook(startUpdate(id+1, 555001, "private", "hello", "en"))
	}
	if err := a.db.Gorm.Exec(`UPDATE tg_updates SET received_at = now() - interval '40 days' WHERE update_id <> 3`).Error; err != nil {
		t.Fatal(err)
	}
	if err := a.db.DeleteTelegramUpdates(t.Context(), time.Now().Add(-30*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	var left []int64
	if err := a.db.Gorm.Raw(`SELECT update_id FROM tg_updates ORDER BY 1`).Scan(&left).Error; err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]int64{3, 4}, left); diff != "" { // 3 is recent, 4 the polling position
		t.Errorf("left (-want +got):\n%s", diff)
	}
}
