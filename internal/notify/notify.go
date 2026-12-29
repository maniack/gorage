package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"gorm.io/gorm"

	"github.com/maniack/gorage/internal/queue"
	"github.com/maniack/gorage/internal/store"
)

// Kind is the outbox kind of notifications.
const Kind = "notify"

// payload is what the outbox stores for a notification.
type payload struct {
	UserID   int64          `json:"user_id"`
	Template string         `json:"template"`
	Data     map[string]any `json:"data"`
}

// Enqueue schedules a notification in the caller's transaction. dedupe, if
// set, makes a repeated enqueue a no-op.
func Enqueue(ctx context.Context, tx *gorm.DB, userID int64, template string, data map[string]any, dedupe string) error {
	if _, ok := Specs[template]; !ok {
		return fmt.Errorf("notify: unknown template %q", template)
	}
	return queue.Enqueue(ctx, tx, queue.Message{Kind: Kind, Payload: payload{UserID: userID, Template: template, Data: data}, DedupeKey: dedupe})
}

// Delivery is a rendered notification for one user.
type Delivery struct {
	User     store.User
	Template string
	Rendered
}

// Notifier sends a delivery. Errors follow queue semantics: wrap with
// queue.Permanent when retrying cannot help, return *queue.RetryAfter for
// rate limits.
type Notifier interface {
	Send(ctx context.Context, d Delivery) error
}

// Publisher pushes a live event to a user's open sessions (SSE).
type Publisher func(ctx context.Context, userID int64, typ string, data any) error

// Handler returns the outbox handler for notifications.
func Handler(db *store.DB, n Notifier, publish Publisher, logger *slog.Logger) queue.Handler {
	return func(ctx context.Context, j queue.Job) error {
		var p payload
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return queue.Permanent(fmt.Errorf("decode payload: %w", err))
		}
		user, err := db.UserByID(ctx, p.UserID)
		if errors.Is(err, store.ErrNotFound) {
			return queue.Permanent(err)
		}
		if err != nil {
			return err
		}
		if user.BannedAt != nil && p.Template != AccountBanned {
			return nil // nothing to deliver to a banned account
		}
		r, err := Render(user.Language, p.Template, p.Data)
		if err != nil {
			return queue.Permanent(err)
		}
		if err := n.Send(ctx, Delivery{User: user, Template: p.Template, Rendered: r}); err != nil {
			return err
		}
		// The in-app toast is best effort: the notification itself is delivered.
		if publish != nil {
			if err := publish(ctx, user.ID, "notification", map[string]string{"text": r.Text, "button_text": r.ButtonText, "path": r.ButtonPath}); err != nil {
				logger.WarnContext(ctx, "live notification not published", "error", err)
			}
		}
		return nil
	}
}

// Tee sends to every notifier in order; the first error stops it (the outbox
// retries the whole delivery). Empty, it drops notifications.
type Tee []Notifier

func (t Tee) Send(ctx context.Context, d Delivery) error {
	for _, n := range t {
		if err := n.Send(ctx, d); err != nil {
			return err
		}
	}
	return nil
}

// Discard drops notifications: Telegram is off and there is no dev sink.
type Discard struct{}

func (Discard) Send(context.Context, Delivery) error { return nil }

// DevNotification is what the dev sink keeps.
type DevNotification struct {
	At         time.Time `json:"at"`
	UserID     int64     `json:"user_id"`
	UserName   string    `json:"user_name"`
	Language   string    `json:"language"`
	Template   string    `json:"template"`
	Text       string    `json:"text"`
	ButtonText string    `json:"button_text"`
	ButtonPath string    `json:"button_path"`
}

// DevSink records what the bot would have sent (dev mode, DESIGN §8). It is
// in memory: a dev instance is a single process.
type DevSink struct {
	mu    sync.Mutex
	items []DevNotification
	limit int
}

func NewDevSink(limit int) *DevSink { return &DevSink{limit: limit} }

func (s *DevSink) Send(_ context.Context, d Delivery) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items = append(s.items, DevNotification{
		At: time.Now().UTC(), UserID: d.User.ID, UserName: d.User.DisplayName, Language: d.User.Language,
		Template: d.Template, Text: d.Text, ButtonText: d.ButtonText, ButtonPath: d.ButtonPath,
	})
	if len(s.items) > s.limit {
		s.items = s.items[len(s.items)-s.limit:]
	}
	return nil
}

// List returns the recorded notifications, newest first.
func (s *DevSink) List() []DevNotification {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]DevNotification, len(s.items))
	for i, n := range s.items {
		out[len(s.items)-1-i] = n
	}
	return out
}
