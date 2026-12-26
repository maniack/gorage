// Package queue runs background work inside serve (DESIGN §10.3): the
// transactional outbox and interval jobs. Any number of replicas is safe.
package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// Channel is the NOTIFY channel that wakes workers after an enqueue commits.
const Channel = "gorage_outbox"

// Message is one unit of work for a handler of its Kind.
type Message struct {
	Kind      string
	Payload   any    // marshalled to JSON
	DedupeKey string // optional; a repeated key is ignored
}

// Enqueue writes messages in the caller's transaction, so they exist if and
// only if the business change commits, and wakes the workers on commit.
func Enqueue(ctx context.Context, tx *gorm.DB, msgs ...Message) error {
	if len(msgs) == 0 {
		return nil
	}
	for _, m := range msgs {
		payload, err := json.Marshal(m.Payload)
		if err != nil {
			return fmt.Errorf("enqueue %s: %w", m.Kind, err)
		}
		var key *string
		if m.DedupeKey != "" {
			key = &m.DedupeKey
		}
		err = tx.WithContext(ctx).Exec(
			`INSERT INTO outbox (kind, payload, dedupe_key) VALUES (?, ?, ?) ON CONFLICT (dedupe_key) DO NOTHING`,
			m.Kind, payload, key).Error
		if err != nil {
			return fmt.Errorf("enqueue %s: %w", m.Kind, err)
		}
	}
	// Delivered only when the transaction commits; harmless if nobody listens.
	if err := tx.WithContext(ctx).Exec(`SELECT pg_notify(?, '')`, Channel).Error; err != nil {
		return fmt.Errorf("notify workers: %w", err)
	}
	return nil
}

// Job is a claimed outbox row as seen by a handler.
type Job struct {
	ID      int64
	Kind    string
	Payload json.RawMessage
	Attempt int // 1 on the first delivery
}

// Handler delivers one job. Returning nil marks it done; an error schedules
// a retry (RetryAfter sets the delay, Permanent stops retrying).
type Handler func(ctx context.Context, j Job) error

// RetryAfter asks for a retry after a specific delay (e.g. Telegram's
// retry_after) instead of the exponential backoff.
type RetryAfter struct {
	After time.Duration
	Err   error
}

func (e *RetryAfter) Error() string { return fmt.Sprintf("retry after %s: %v", e.After, e.Err) }
func (e *RetryAfter) Unwrap() error { return e.Err }

// Permanent marks a failure that retrying cannot fix (e.g. the user blocked
// the bot); the job is finished with the error recorded.
type permanent struct{ err error }

func (e permanent) Error() string { return "permanent: " + e.err.Error() }
func (e permanent) Unwrap() error { return e.err }

func Permanent(err error) error { return permanent{err: err} }

// IsPermanent reports whether err was marked with Permanent.
func IsPermanent(err error) bool {
	var p permanent
	return errors.As(err, &p)
}
