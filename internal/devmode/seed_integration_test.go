//go:build integration

package devmode

import (
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/maniack/gorage/internal/media"
	"github.com/maniack/gorage/internal/store"
	"github.com/maniack/gorage/internal/testutil/pgtest"
)

func TestApplySeedIsIdempotent(t *testing.T) {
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
	dir := filepath.Join("..", "..", "deploy", "dev")
	users, err := LoadUsers(filepath.Join(dir, "users.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	seed, err := LoadSeed(filepath.Join(dir, "seed.yaml"), users)
	if err != nil {
		t.Fatal(err)
	}

	counts := func() [4]int64 {
		var c [4]int64
		for i, table := range []string{"users", "communities", "memberships", "listings"} {
			if err := db.Gorm.Table(table).Count(&c[i]).Error; err != nil {
				t.Fatal(err)
			}
		}
		return c
	}
	blobs, err := media.OpenStore("file://" + t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := Apply(t.Context(), db, blobs, users, seed); err != nil {
			t.Fatal(err)
		}
	}
	want := [4]int64{int64(len(users)), 2, 7, int64(len(seed.Listings))} // 2 owners + 5 members
	var photos int64
	if err := db.Gorm.Table("listing_photos").Count(&photos).Error; err != nil {
		t.Fatal(err)
	}
	wantPhotos := 0
	for _, l := range seed.Listings {
		if l.Photos == nil {
			wantPhotos++
		} else {
			wantPhotos += *l.Photos
		}
	}
	if photos != int64(wantPhotos) {
		t.Errorf("photos = %d, want %d (re-running must not add more)", photos, wantPhotos)
	}
	if got := counts(); got != want {
		t.Errorf("users/communities/memberships/listings = %v, want %v", got, want)
	}

	var pending int64
	if err := db.Gorm.Table("memberships").Where("status = 'pending'").Count(&pending).Error; err != nil {
		t.Fatal(err)
	}
	if pending != 1 {
		t.Errorf("pending = %d", pending)
	}
	fyodor, err := db.UserByTgID(t.Context(), 100006)
	if err != nil {
		t.Fatal(err)
	}
	if fyodor.PreferredCurrency != nil {
		t.Error("Fyodor must choose a currency at first sign-in")
	}
}

func TestSeedListingsHaveRealTimes(t *testing.T) {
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
	dir := filepath.Join("..", "..", "deploy", "dev")
	users, err := LoadUsers(filepath.Join(dir, "users.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	seed, err := LoadSeed(filepath.Join(dir, "seed.yaml"), users)
	if err != nil {
		t.Fatal(err)
	}
	blobs, err := media.OpenStore("file://" + t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := Apply(t.Context(), db, blobs, users, seed); err != nil {
		t.Fatal(err)
	}
	var zero int64
	if err := db.Gorm.Table("listings").Where("bumped_at < '2000-01-01' OR created_at < '2000-01-01'").Count(&zero).Error; err != nil {
		t.Fatal(err)
	}
	if zero != 0 {
		t.Errorf("%d seeded listings have zero timestamps", zero)
	}
}
