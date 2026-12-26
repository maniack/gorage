// Package events delivers live updates to the SPA (DESIGN §10.3): events are
// published with NOTIFY, so they reach clients connected to any replica,
// and fanned out from one dedicated LISTEN connection per process.
package events

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"gorm.io/gorm"
)

// Channel carries events; Postgres limits a payload to 8000 bytes.
const (
	Channel    = "gorage_events"
	maxPayload = 7900
)

// Message is one event for a user's open sessions.
type Message struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

type envelope struct {
	Users []int64 `json:"u"`
	Message
}

// Publish sends an event to users. Inside a transaction (db is a tx) it is
// delivered only if the transaction commits. Payloads stay small: send ids
// and let the client fetch details.
func Publish(ctx context.Context, db *gorm.DB, users []int64, typ string, data any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("publish %s: %w", typ, err)
	}
	body, err := json.Marshal(envelope{Users: users, Message: Message{Type: typ, Data: raw}})
	if err != nil {
		return fmt.Errorf("publish %s: %w", typ, err)
	}
	if len(body) > maxPayload {
		return fmt.Errorf("publish %s: payload of %d bytes exceeds the NOTIFY limit", typ, len(body))
	}
	if err := db.WithContext(ctx).Exec(`SELECT pg_notify(?, ?)`, Channel, string(body)).Error; err != nil {
		return fmt.Errorf("publish %s: %w", typ, err)
	}
	return nil
}

// Hub holds the LISTEN connection and the subscribers of this process.
type Hub struct {
	conn     *pgx.ConnConfig
	channels map[string]func() // extra channels: callback on any notification
	logger   *slog.Logger

	mu     sync.Mutex
	subs   map[int64]map[chan Message]struct{}
	closed bool
}

// NewHub listens on Channel and on the extra channels (e.g. the outbox
// channel, whose callback wakes the queue worker).
func NewHub(conn *pgx.ConnConfig, extra map[string]func(), logger *slog.Logger) *Hub {
	return &Hub{conn: conn, channels: extra, logger: logger, subs: map[int64]map[chan Message]struct{}{}}
}

// Subscribe returns a stream of a user's events and a cancel func. The
// channel is closed on cancel and when the hub closes (shutdown).
func (h *Hub) Subscribe(userID int64) (<-chan Message, func()) {
	ch := make(chan Message, 16)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		close(ch)
		return ch, func() {}
	}
	if h.subs[userID] == nil {
		h.subs[userID] = map[chan Message]struct{}{}
	}
	h.subs[userID][ch] = struct{}{}
	return ch, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if _, ok := h.subs[userID][ch]; ok {
			delete(h.subs[userID], ch)
			if len(h.subs[userID]) == 0 {
				delete(h.subs, userID)
			}
			close(ch)
		}
	}
}

// Close ends every stream so that SSE handlers return and the HTTP server
// can shut down without waiting for its timeout.
func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	for _, set := range h.subs {
		for ch := range set {
			close(ch)
		}
	}
	h.subs = map[int64]map[chan Message]struct{}{}
}

func (h *Hub) dispatch(raw string) {
	var env envelope
	if err := json.Unmarshal([]byte(raw), &env); err != nil {
		h.logger.Warn("malformed event", "error", err)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, uid := range env.Users {
		for ch := range h.subs[uid] {
			select {
			case ch <- env.Message:
			default:
				// A stalled client must not block everyone; it can refetch.
				h.logger.Debug("event dropped for a slow client", "user", uid, "type", env.Type)
			}
		}
	}
}

// Run keeps the LISTEN connection up until ctx ends, reconnecting with
// backoff. Extra-channel callbacks also fire after each reconnect, since
// notifications sent while disconnected are lost.
func (h *Hub) Run(ctx context.Context) {
	delay := time.Second
	for ctx.Err() == nil {
		err := h.listen(ctx)
		if ctx.Err() != nil {
			return
		}
		h.logger.WarnContext(ctx, "event listener disconnected", "error", err, "retry_in", delay.String())
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		delay = min(delay*2, 30*time.Second)
	}
}

func (h *Hub) listen(ctx context.Context) error {
	conn, err := pgx.ConnectConfig(ctx, h.conn)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()
	for _, ch := range append([]string{Channel}, keys(h.channels)...) {
		if _, err := conn.Exec(ctx, "LISTEN "+pgx.Identifier{ch}.Sanitize()); err != nil {
			return fmt.Errorf("listen %s: %w", ch, err)
		}
	}
	for _, fn := range h.channels {
		fn() // catch up on anything sent while we were not listening
	}
	for {
		n, err := conn.WaitForNotification(ctx)
		if err != nil {
			return fmt.Errorf("wait: %w", err)
		}
		if fn, ok := h.channels[n.Channel]; ok {
			fn()
			continue
		}
		h.dispatch(n.Payload)
	}
}

func keys(m map[string]func()) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
