package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/maniack/gorage/internal/notify"
	"github.com/maniack/gorage/internal/queue"
	"github.com/maniack/gorage/internal/store"
	tgauth "github.com/maniack/gorage/internal/telegram/auth"
)

// Bot processes stored Telegram updates (DESIGN §8). Only /start in a
// private chat does anything; everything else is recorded and ignored.
type Bot struct {
	db  *store.DB
	now func() time.Time
}

func NewBot(db *store.DB) *Bot {
	return &Bot{db: db, now: func() time.Time { return time.Now().UTC() }}
}

// The parts of an Update the bot reads; the payload keeps everything else.
type tgUpdate struct {
	Message *struct {
		From *struct {
			ID           int64  `json:"id"`
			IsBot        bool   `json:"is_bot"`
			FirstName    string `json:"first_name"`
			LastName     string `json:"last_name"`
			Username     string `json:"username"`
			LanguageCode string `json:"language_code"`
		} `json:"from"`
		Chat struct {
			Type string `json:"type"`
		} `json:"chat"`
		Text string `json:"text"`
	} `json:"message"`
}

// TelegramUpdateKind is the outbox kind that processes a stored update.
const TelegramUpdateKind = "tg_update"

// TelegramUpdateJob is the outbox payload of TelegramUpdateKind.
type TelegramUpdateJob struct {
	UpdateID int64 `json:"update_id"`
}

// Store records an inbound update and schedules its processing in one
// transaction, before Telegram is acknowledged (DESIGN §8). A repeated
// update_id is a no-op.
func (b *Bot) Store(ctx context.Context, updateID int64, payload json.RawMessage) error {
	return b.db.InTx(ctx, func(tx *store.DB) error {
		fresh, err := tx.InsertTelegramUpdate(ctx, updateID, payload)
		if err != nil || !fresh {
			return err
		}
		return queue.Enqueue(ctx, tx.Gorm, queue.Message{Kind: TelegramUpdateKind, Payload: TelegramUpdateJob{UpdateID: updateID},
			DedupeKey: fmt.Sprintf("tg_update:%d", updateID)})
	})
}

// Handler is the outbox handler for TelegramUpdateKind.
func (b *Bot) Handler() queue.Handler {
	return func(ctx context.Context, j queue.Job) error {
		var job TelegramUpdateJob
		if err := json.Unmarshal(j.Payload, &job); err != nil {
			return queue.Permanent(fmt.Errorf("decode job: %w", err))
		}
		err := b.process(ctx, job.UpdateID)
		if markErr := b.db.MarkTelegramUpdate(ctx, job.UpdateID, err, b.now()); markErr != nil && err == nil {
			return markErr
		}
		return err
	}
}

func (b *Bot) process(ctx context.Context, updateID int64) error {
	raw, err := b.db.TelegramUpdate(ctx, updateID)
	if errors.Is(err, store.ErrNotFound) {
		return queue.Permanent(err)
	}
	if err != nil {
		return err
	}
	var u tgUpdate
	if err := json.Unmarshal(raw, &u); err != nil {
		return queue.Permanent(fmt.Errorf("decode update %d: %w", updateID, err))
	}
	m := u.Message
	if m == nil || m.From == nil || m.From.IsBot || m.Chat.Type != "private" {
		return nil
	}
	cmd, arg, _ := strings.Cut(strings.TrimSpace(m.Text), " ")
	if cmd != "/start" {
		return nil
	}
	from := tgauth.User{ID: m.From.ID, FirstName: m.From.FirstName, LastName: m.From.LastName, Username: m.From.Username}
	if banned, err := b.db.ErasedWhileBanned(ctx, from.ID, nil); err != nil || banned {
		return err
	}
	return b.db.InTx(ctx, func(tx *store.DB) error {
		user, err := tx.BotStartedProfile(ctx, store.TelegramProfile{TgID: from.ID, Username: optional(from.Username),
			DisplayName: displayName(from), Language: LanguageFromTag(m.From.LanguageCode)})
		if err != nil {
			return err
		}
		if user.BannedAt != nil {
			return nil
		}
		// t.me/<bot>?start=inv_<code> opens the invite (DESIGN §8); templates
		// require every key, so it is "" without one.
		data := map[string]any{"InviteCode": ""}
		if code, ok := strings.CutPrefix(strings.TrimSpace(arg), "inv_"); ok && ValidInviteCode(code) {
			data["InviteCode"] = code
		}
		return notify.Enqueue(ctx, tx.Gorm, user.ID, notify.BotWelcome, data, fmt.Sprintf("tg_welcome:%d", updateID))
	})
}
