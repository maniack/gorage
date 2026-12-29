package store

import (
	"context"
	"time"
)

// DeleteListing erases a listing and returns the keys of its photo files. The
// row stays, without content, if the listing has deals or was hidden by
// moderators; so does the chat with the buyer of a completed deal. It fails
// with ErrListingLocked while the listing is reserved or reported.
func (db *DB) DeleteListing(ctx context.Context, id int64, now time.Time) (blobs []string, err error) {
	err = db.InTx(ctx, func(tx *DB) error {
		l, err := tx.LockListing(ctx, id)
		if err != nil {
			return err
		}
		g := tx.Gorm.WithContext(ctx)
		var locked bool
		if err := g.Raw(`SELECT EXISTS (SELECT 1 FROM reports WHERE target_type = 'listing' AND target_id = ? AND status = 'open')`, id).Scan(&locked).Error; err != nil {
			return translate(err, "find reports")
		}
		if locked || l.Status == ListingReserved {
			return ErrListingLocked
		}
		blobs, err = tx.eraseListing(ctx, l, now)
		return err
	})
	return blobs, err
}

// eraseListing does it, whatever state the listing l (its id and status) is in.
func (db *DB) eraseListing(ctx context.Context, l Listing, now time.Time) (blobs []string, err error) {
	g := db.Gorm.WithContext(ctx)
	var keep bool
	if err := g.Raw(`SELECT EXISTS (SELECT 1 FROM deals WHERE listing_id = ?)`, l.ID).Scan(&keep).Error; err != nil {
		return nil, translate(err, "find deals")
	}
	if err := g.Model(&Photo{}).Where("listing_id = ?", l.ID).Pluck("blob_key", &blobs).Error; err != nil {
		return nil, translate(err, "list photos")
	}
	// First of all, so that the trigger refuses it in a community that moved away.
	err = g.Exec(`UPDATE listings SET deleted_at = ?, updated_at = ?, description = '',
		status = CASE WHEN status IN ('sold', 'hidden') THEN status ELSE 'archived' END WHERE id = ?`, now, now, l.ID).Error
	if err != nil {
		return nil, translate(err, "delete listing")
	}
	if !keep && l.Status != ListingHidden {
		return blobs, translate(g.Exec(`DELETE FROM listings WHERE id = ?`, l.ID).Error, "delete listing")
	}
	for _, sql := range []string{
		`DELETE FROM listing_photos WHERE listing_id = ?`,
		`DELETE FROM listing_price_history WHERE listing_id = ?`,
		`DELETE FROM favorites WHERE listing_id = ?`,
		`DELETE FROM waitlist WHERE listing_id = ?`,
		`DELETE FROM conversations c WHERE listing_id = ? AND NOT ` + completedWithBuyer,
	} {
		if err := g.Exec(sql, l.ID).Error; err != nil {
			return nil, translate(err, "erase listing")
		}
	}
	return blobs, nil
}
