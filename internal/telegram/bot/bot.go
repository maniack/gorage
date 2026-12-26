// Package bot talks to the Telegram Bot API (DESIGN §8): it sends
// notifications, polls for updates, registers the webhook and receives it.
// The protocol work is done by github.com/go-telegram/bot.
package bot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	tg "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/maniack/gorage/internal/notify"
	"github.com/maniack/gorage/internal/queue"
	"github.com/maniack/gorage/internal/store"
)

// Config configures the client.
type Config struct {
	Token     string
	PublicURL string // https base of the app; buttons are omitted without it
	ServerURL string // Bot API base; tests point it at a fake server
	Logger    *slog.Logger
}

// Client is a Bot API client.
type Client struct {
	cfg Config
	api *tg.Bot
}

// New creates a client without calling Telegram (no getMe at startup).
func New(cfg Config, extra ...tg.Option) (*Client, error) {
	opts := append([]tg.Option{tg.WithSkipGetMe(), tg.WithNotAsyncHandlers(),
		tg.WithErrorsHandler(func(err error) { cfg.Logger.Warn("telegram", "error", redact(err, cfg.Token)) })}, extra...)
	if cfg.ServerURL != "" {
		opts = append(opts, tg.WithServerURL(cfg.ServerURL))
	}
	api, err := tg.New(cfg.Token, opts...)
	if err != nil {
		return nil, fmt.Errorf("telegram: %w", redact(err, cfg.Token))
	}
	return &Client{cfg: cfg, api: api}, nil
}

// redact removes the token from an error. The library already masks it in
// transport errors; this guards every other path into logs and the outbox.
func redact(err error, token string) error {
	if err == nil || token == "" || !strings.Contains(err.Error(), token) {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), token, "<token>"))
}

// Notifier delivers notifications through the bot. blocked is called when a
// user has blocked the bot, to clear bot_started.
func (c *Client) Notifier(blocked func(ctx context.Context, userID int64) error) notify.Notifier {
	return notifier{c: c, blocked: blocked}
}

type notifier struct {
	c       *Client
	blocked func(ctx context.Context, userID int64) error
}

func (n notifier) Send(ctx context.Context, d notify.Delivery) error {
	if !d.User.BotStarted {
		return nil // the bot cannot write first (DESIGN §8); the UI says so
	}
	params := &tg.SendMessageParams{ChatID: d.User.TgID, Text: d.Text, ParseMode: models.ParseModeHTML,
		LinkPreviewOptions: &models.LinkPreviewOptions{IsDisabled: tg.True()}}
	if b := n.c.button(d.ButtonText, d.ButtonPath); b != nil {
		params.ReplyMarkup = &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{*b}}}
	}
	_, err := n.c.api.SendMessage(ctx, params)
	return n.classify(ctx, d.User.ID, err)
}

// button opens the path in the Mini App. Telegram accepts only https URLs,
// so a local http run sends plain messages.
func (c *Client) button(text, path string) *models.InlineKeyboardButton {
	if text == "" || path == "" || !strings.HasPrefix(c.cfg.PublicURL, "https://") {
		return nil
	}
	return &models.InlineKeyboardButton{Text: text, WebApp: &models.WebAppInfo{URL: strings.TrimRight(c.cfg.PublicURL, "/") + path}}
}

// classify maps Bot API errors to outbox semantics (queue.Permanent,
// *queue.RetryAfter) with the token removed.
func (n notifier) classify(ctx context.Context, userID int64, err error) error {
	if err == nil {
		return nil
	}
	var tooMany *tg.TooManyRequestsError
	switch {
	case errors.As(err, &tooMany):
		return &queue.RetryAfter{After: time.Duration(max(tooMany.RetryAfter, 1)) * time.Second, Err: redact(err, n.c.cfg.Token)}
	case errors.Is(err, tg.ErrorForbidden): // blocked by the user: no retry until they /start again
		if n.blocked != nil {
			if bErr := n.blocked(ctx, userID); bErr != nil {
				return bErr
			}
		}
		return queue.Permanent(redact(err, n.c.cfg.Token))
	case errors.Is(err, tg.ErrorBadRequest), errors.Is(err, tg.ErrorUnauthorized):
		return queue.Permanent(redact(err, n.c.cfg.Token))
	}
	return redact(err, n.c.cfg.Token)
}

// allowedUpdates: the bot only reads messages.
var allowedUpdates = []string{"message"}

// SetWebhook registers url with the secret Telegram must send back.
func (c *Client) SetWebhook(ctx context.Context, url, secret string) error {
	_, err := c.api.SetWebhook(ctx, &tg.SetWebhookParams{URL: url, SecretToken: secret, AllowedUpdates: allowedUpdates})
	return redact(err, c.cfg.Token)
}

// Saver stores an inbound update before it is acknowledged.
type Saver func(ctx context.Context, updateID int64, payload json.RawMessage) error

// Poll long-polls getUpdates until ctx ends (--telegram-mode=polling: one
// process, local runs). Every update is saved before the next getUpdates
// confirms it; polling resumes after the last saved update_id.
func Poll(ctx context.Context, cfg Config, lastID int64, save Saver) error {
	c, err := New(cfg, tg.WithInitialOffset(lastID), tg.WithAllowedUpdates(allowedUpdates),
		tg.WithDefaultHandler(func(ctx context.Context, _ *tg.Bot, u *models.Update) {
			raw, err := json.Marshal(u)
			if err == nil {
				err = save(ctx, u.ID, raw)
			}
			if err != nil {
				cfg.Logger.ErrorContext(ctx, "telegram update not stored", "update_id", u.ID, "error", err)
			}
		}))
	if err != nil {
		return err
	}
	// A webhook left over from another deployment makes getUpdates fail.
	if _, err := c.api.DeleteWebhook(ctx, &tg.DeleteWebhookParams{}); err != nil {
		return fmt.Errorf("telegram: delete webhook: %w", redact(err, cfg.Token))
	}
	c.api.Start(ctx)
	return nil
}

// WebhookHandler receives POST /telegram/webhook: the secret header is
// compared in constant time, and the update is stored before 200 is
// returned, so Telegram retries whatever was not saved.
func WebhookHandler(secret string, save Saver, logger *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !secretOK(r.Header.Get("X-Telegram-Bot-Api-Secret-Token"), secret) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		body := http.MaxBytesReader(w, r.Body, 1<<20)
		var head struct {
			UpdateID int64 `json:"update_id"`
		}
		var raw json.RawMessage
		if err := json.NewDecoder(body).Decode(&raw); err != nil || json.Unmarshal(raw, &head) != nil || head.UpdateID == 0 {
			w.WriteHeader(http.StatusBadRequest) // malformed: retrying will not help, but say so
			return
		}
		if err := save(r.Context(), head.UpdateID, raw); err != nil {
			logger.ErrorContext(r.Context(), "telegram update not stored", "update_id", head.UpdateID, "error", err)
			w.WriteHeader(http.StatusServiceUnavailable) // Telegram retries
			return
		}
		w.WriteHeader(http.StatusOK)
	})
}

// Blocked is the store callback for Notifier.
func Blocked(db *store.DB) func(ctx context.Context, userID int64) error {
	return func(ctx context.Context, userID int64) error { return db.SetBotStarted(ctx, userID, false) }
}
