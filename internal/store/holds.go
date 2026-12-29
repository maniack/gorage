package store

import (
	"context"
	"time"
)

// ReportedIn is a community with unresolved reports about a person.
type ReportedIn struct {
	CommunityID int64
	Community   string
	Count       int64
}

// OpenReportsAbout counts reports about a person or their listings.
func (db *DB) OpenReportsAbout(ctx context.Context, userID int64) ([]ReportedIn, error) {
	var out []ReportedIn
	err := db.Gorm.WithContext(ctx).Raw(`
		SELECT r.community_id, c.title AS community, count(*) AS count FROM reports r JOIN communities c ON c.id = r.community_id
		WHERE r.status = 'open' AND NOT community_moved(r.community_id) AND ((r.target_type = 'user' AND r.target_id = ?)
			OR (r.target_type = 'listing' AND r.target_id IN (SELECT id FROM listings WHERE seller_id = ?)))
		GROUP BY 1, 2 ORDER BY 1`, userID, userID).Scan(&out).Error
	return out, translate(err, "count reports")
}

// HoldDeletion puts a due erasure off.
func (db *DB) HoldDeletion(ctx context.Context, userID int64, until time.Time) error {
	return translate(db.Gorm.WithContext(ctx).Exec(`UPDATE users SET delete_held_until = ? WHERE id = ? AND delete_at IS NOT NULL`, until, userID).Error, "hold deletion")
}
