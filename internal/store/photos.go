package store

import (
	"context"
	"errors"
	"slices"
	"time"
)

// MaxPhotos per listing (DESIGN §3).
const MaxPhotos = 10

// ErrPhotoLimit is returned when a listing already has MaxPhotos photos.
var ErrPhotoLimit = errors.New("photo limit reached")

// Photo mirrors listing_photos.
type Photo struct {
	ID        int64
	ListingID int64
	Position  int
	BlobKey   string
	Width     int
	Height    int
	Phash     int64
	HadExif   bool
	Camera    *string
	TakenAt   *time.Time
	CreatedAt time.Time
}

func (Photo) TableName() string { return "listing_photos" }

// AddPhoto appends a photo, holding the listing row lock so concurrent
// uploads cannot exceed MaxPhotos or collide on a position.
func (db *DB) AddPhoto(ctx context.Context, p Photo) (Photo, error) {
	err := db.InTx(ctx, func(tx *DB) error {
		if err := tx.lockEditable(ctx, p.ListingID); err != nil {
			return err
		}
		var n int64
		if err := tx.Gorm.Model(&Photo{}).Where("listing_id = ?", p.ListingID).Count(&n).Error; err != nil {
			return translate(err, "count photos")
		}
		if n >= MaxPhotos {
			return ErrPhotoLimit
		}
		p.Position = int(n)
		return translate(tx.Gorm.Create(&p).Error, "add photo")
	})
	return p, err
}

// Photos lists a listing's photos in display order.
func (db *DB) Photos(ctx context.Context, listingID int64) ([]Photo, error) {
	var out []Photo
	err := db.Gorm.WithContext(ctx).Where("listing_id = ?", listingID).Order("position").Find(&out).Error
	return out, translate(err, "list photos")
}

func (db *DB) PhotoByID(ctx context.Context, id int64) (Photo, error) {
	var p Photo
	err := db.Gorm.WithContext(ctx).Take(&p, id).Error
	return p, translate(err, "get photo")
}

// DeletePhoto removes a photo and closes the gap in positions.
func (db *DB) DeletePhoto(ctx context.Context, listingID, photoID int64) (Photo, error) {
	var deleted Photo
	err := db.InTx(ctx, func(tx *DB) error {
		if err := tx.lockEditable(ctx, listingID); err != nil {
			return err
		}
		if err := tx.Gorm.Where("id = ? AND listing_id = ?", photoID, listingID).Take(&deleted).Error; err != nil {
			return translate(err, "get photo")
		}
		if err := tx.Gorm.Delete(&Photo{}, photoID).Error; err != nil {
			return translate(err, "delete photo")
		}
		return translate(tx.Gorm.Exec(`UPDATE listing_photos SET position = position - 1 WHERE listing_id = ? AND position > ?`,
			listingID, deleted.Position).Error, "renumber photos")
	})
	return deleted, err
}

// ErrNotAPermutation: a reorder must list every photo of the listing once.
var ErrNotAPermutation = errors.New("photo ids must list every photo of the listing exactly once")

// ReorderPhotos sets positions to the order of ids.
func (db *DB) ReorderPhotos(ctx context.Context, listingID int64, ids []int64) error {
	return db.InTx(ctx, func(tx *DB) error {
		if err := tx.lockEditable(ctx, listingID); err != nil {
			return err
		}
		var current []int64
		if err := tx.Gorm.Model(&Photo{}).Where("listing_id = ?", listingID).Order("id").Pluck("id", &current).Error; err != nil {
			return translate(err, "list photo ids")
		}
		sorted := slices.Sorted(slices.Values(ids))
		if !slices.Equal(sorted, current) {
			return ErrNotAPermutation
		}
		for pos, id := range ids {
			if err := tx.Gorm.Model(&Photo{}).Where("id = ?", id).Update("position", pos).Error; err != nil {
				return translate(err, "reorder photos")
			}
		}
		return nil
	})
}
