//go:build integration

package events

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/maniack/gorage/internal/store"
	"github.com/maniack/gorage/internal/testutil/pgtest"
)

func TestPublishReachesSubscribersAfterCommit(t *testing.T) {
	db, err := store.Open(t.Context(), store.Config{DSN: pgtest.NewDatabase(t), MaxConns: 4})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)

	var woken atomic.Int32
	hub := NewHub(db.Pool.Config().ConnConfig, map[string]func(){"gorage_outbox": func() { woken.Add(1) }}, slog.New(slog.DiscardHandler))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go hub.Run(ctx)

	alice, cancelAlice := hub.Subscribe(1)
	defer cancelAlice()
	bob, cancelBob := hub.Subscribe(2)
	defer cancelBob()
	// Wait until the listener is up (it fires the outbox callback once on connect).
	deadline := time.Now().Add(10 * time.Second)
	for woken.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}

	// Rolled back: never delivered.
	_ = db.InTx(t.Context(), func(tx *store.DB) error {
		if err := Publish(t.Context(), tx.Gorm, []int64{1}, "rolled_back", nil); err != nil {
			t.Fatal(err)
		}
		return errors.New("rollback")
	})
	if err := db.InTx(t.Context(), func(tx *store.DB) error {
		return Publish(t.Context(), tx.Gorm, []int64{1}, "hello", map[string]int{"n": 7})
	}); err != nil {
		t.Fatal(err)
	}

	select {
	case m := <-alice:
		var d map[string]int
		_ = json.Unmarshal(m.Data, &d)
		if m.Type != "hello" || d["n"] != 7 {
			t.Fatalf("alice got %+v", m)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("alice got nothing")
	}
	select {
	case m := <-bob:
		t.Fatalf("bob got someone else's event: %+v", m)
	case <-time.After(200 * time.Millisecond):
	}

	before := woken.Load()
	if err := db.Gorm.Exec(`SELECT pg_notify('gorage_outbox', '')`).Error; err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(5 * time.Second)
	for woken.Load() == before && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if woken.Load() == before {
		t.Error("the outbox channel callback did not fire")
	}

	hub.Close()
	if _, ok := <-alice; ok {
		t.Error("Close must end subscriber streams")
	}
}

func TestPublishRejectsHugePayloads(t *testing.T) {
	db, err := store.Open(t.Context(), store.Config{DSN: pgtest.NewDatabase(t), MaxConns: 2})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	err = Publish(t.Context(), db.Gorm, []int64{1}, "big", strings.Repeat("x", 9000))
	if err == nil || !strings.Contains(err.Error(), "NOTIFY limit") {
		t.Fatalf("err = %v", err)
	}
}
