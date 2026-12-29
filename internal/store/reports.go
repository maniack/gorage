package store

import (
	"context"
	"time"
)

// Report statuses and targets (DESIGN §4).
const (
	ReportOpen      = "open"
	ReportActioned  = "actioned"
	ReportDismissed = "dismissed"

	TargetListing = "listing"
	TargetUser    = "user"
)

// Report mirrors the reports table.
type Report struct {
	ID          int64
	ReporterID  int64
	TargetType  string
	TargetID    int64
	CommunityID int64
	Reason      string
	Status      string
	ResolvedBy  *int64
	ResolvedAt  *time.Time
	CreatedAt   time.Time
}

func (db *DB) CreateReport(ctx context.Context, r Report) (Report, error) {
	return r, translate(db.Gorm.WithContext(ctx).Create(&r).Error, "create report")
}

func (db *DB) ReportByID(ctx context.Context, id int64) (Report, error) {
	var r Report
	err := db.Gorm.WithContext(ctx).Take(&r, id).Error
	return r, translate(err, "get report")
}

// ResolveReports closes every open report on a target in a community.
func (db *DB) ResolveReports(ctx context.Context, communityID int64, targetType string, targetID int64, status string, by int64, now time.Time) error {
	err := db.Gorm.WithContext(ctx).Model(&Report{}).
		Where("community_id = ? AND target_type = ? AND target_id = ? AND status = ?", communityID, targetType, targetID, ReportOpen).
		Updates(map[string]any{"status": status, "resolved_by": by, "resolved_at": now}).Error
	return translate(err, "resolve reports")
}

// SetReportStatus closes one report.
func (db *DB) SetReportStatus(ctx context.Context, id int64, status string, by int64, now time.Time) error {
	err := db.Gorm.WithContext(ctx).Model(&Report{}).Where("id = ?", id).
		Updates(map[string]any{"status": status, "resolved_by": by, "resolved_at": now}).Error
	return translate(err, "set report status")
}

// ReportRow is a report in a moderation queue with names for display.
type ReportRow struct {
	Report
	ReporterName  string
	ResolverName  *string
	ListingTitle  *string
	ListingStatus *string
	SellerID      *int64
	SellerName    *string
	UserName      *string
	MemberStatus  *string // the reported user's (or seller's) status in the community
	MemberRole    *string
}

// CommunityReports lists a community's reports, open ones or closed ones.
func (db *DB) CommunityReports(ctx context.Context, communityID int64, open bool, limit int) ([]ReportRow, error) {
	statuses := []string{ReportOpen}
	if !open {
		statuses = []string{ReportActioned, ReportDismissed}
	}
	var out []ReportRow
	err := db.Gorm.WithContext(ctx).Raw(`
		SELECT r.*, rp.display_name AS reporter_name, rs.display_name AS resolver_name,
		       l.title AS listing_title, l.status AS listing_status, l.seller_id, s.display_name AS seller_name,
		       u.display_name AS user_name, m.status AS member_status, m.role AS member_role
		FROM reports r
		JOIN users rp ON rp.id = r.reporter_id
		LEFT JOIN users rs ON rs.id = r.resolved_by
		LEFT JOIN listings l ON r.target_type = 'listing' AND l.id = r.target_id
		LEFT JOIN users s ON s.id = l.seller_id
		LEFT JOIN users u ON r.target_type = 'user' AND u.id = r.target_id
		LEFT JOIN memberships m ON m.community_id = r.community_id
		     AND m.user_id = CASE WHEN r.target_type = 'user' THEN r.target_id ELSE l.seller_id END
		WHERE r.community_id = ? AND r.status IN ?
		ORDER BY r.created_at DESC, r.id DESC
		LIMIT ?`, communityID, statuses, limit).Scan(&out).Error
	return out, translate(err, "list reports")
}

// ReportCommunities returns where a report about a listing can go: the
// reporter's active communities in which the listing is shown (posted
// there, or an instance listing whose seller is an active member).
func (db *DB) ListingReportCommunities(ctx context.Context, listingID, reporter int64) ([]int64, error) {
	var ids []int64
	err := db.Gorm.WithContext(ctx).Raw(`
		SELECT m.community_id FROM memberships m JOIN listings l ON l.id = ?
		WHERE m.user_id = ? AND m.status = 'active' AND (
			(l.visibility = 'communities' AND EXISTS (SELECT 1 FROM listing_communities lc WHERE lc.listing_id = l.id AND lc.community_id = m.community_id))
			OR (l.visibility = 'instance' AND EXISTS (SELECT 1 FROM memberships sm WHERE sm.community_id = m.community_id AND sm.user_id = l.seller_id AND sm.status = 'active')))
		ORDER BY m.community_id`, listingID, reporter).Scan(&ids).Error
	return ids, translate(err, "listing report communities")
}

// SharedCommunities returns the communities where both users are active.
func (db *DB) SharedCommunities(ctx context.Context, a, b int64) ([]int64, error) {
	var ids []int64
	err := db.Gorm.WithContext(ctx).Raw(`
		SELECT x.community_id FROM memberships x JOIN memberships y ON y.community_id = x.community_id
		WHERE x.user_id = ? AND y.user_id = ? AND x.status = 'active' AND y.status = 'active'
		ORDER BY x.community_id`, a, b).Scan(&ids).Error
	return ids, translate(err, "shared communities")
}

// PhotoMatch is another seller's listing with a near-identical photo. The
// seller's name is only meaningful when SellerVisible.
type PhotoMatch struct {
	ListingID     int64
	Title         string
	SellerID      int64
	SellerName    string
	SellerVisible bool
	Distance      int
}

// PhotoMatches finds listings of other sellers whose photos are within
// maxDistance bits of this listing's photos, restricted to listings the
// viewer may see (moderators must not learn about other communities'
// listings). Degenerate hashes (0, -1: flat or gradient images) are ignored.
// The scan is quadratic in photos; fine at community scale.
func (db *DB) PhotoMatches(ctx context.Context, listingID, viewer int64, maxDistance, limit int) ([]PhotoMatch, error) {
	var out []PhotoMatch
	err := db.Gorm.WithContext(ctx).Raw(`
		SELECT l.id AS listing_id, l.title, l.seller_id, u.display_name AS seller_name,
		       `+identityVisible("l.seller_id")+` AS seller_visible,
		       min(bit_count(int8send(a.phash # b.phash)))::int AS distance
		FROM listing_photos a
		JOIN listings me ON me.id = a.listing_id
		JOIN listing_photos b ON b.listing_id <> a.listing_id
		JOIN listings l ON l.id = b.listing_id AND l.seller_id <> me.seller_id
		JOIN users u ON u.id = l.seller_id
		WHERE a.listing_id = @listing AND a.phash NOT IN (0, -1) AND b.phash NOT IN (0, -1)
		  AND bit_count(int8send(a.phash # b.phash)) <= @max
		  AND `+visibleTo+`
		GROUP BY l.id, l.title, l.seller_id, u.display_name
		ORDER BY distance, l.id
		LIMIT @limit`, map[string]any{"listing": listingID, "viewer": viewer, "max": maxDistance, "limit": limit}).Scan(&out).Error
	return out, translate(err, "photo matches")
}

// BanUser sets or lifts a ban and reports whether that changed anything. A
// ban deletes the user's sessions.
func (db *DB) BanUser(ctx context.Context, id int64, banned bool, reason string, now time.Time) (changed bool, err error) {
	var at *time.Time
	if banned {
		at = &now
	}
	res := db.Gorm.WithContext(ctx).Exec(`UPDATE users SET banned_at = ?, ban_reason = ? WHERE id = ? AND (banned_at IS NOT NULL) <> ?`, at, reason, id, banned)
	if res.Error != nil {
		return false, translate(res.Error, "ban user")
	}
	if banned {
		err = db.Gorm.WithContext(ctx).Where("user_id = ?", id).Delete(&Session{}).Error
	}
	return res.RowsAffected > 0, translate(err, "revoke sessions")
}

// ActiveJournals are the communities whose journals tell of a ban: where the
// person is active, except those led by another server now.
func (db *DB) ActiveJournals(ctx context.Context, userID int64) ([]int64, error) {
	var ids []int64
	err := db.Gorm.WithContext(ctx).Raw(`SELECT community_id FROM memberships WHERE user_id = ? AND status = 'active' AND NOT community_moved(community_id) ORDER BY 1`, userID).Scan(&ids).Error
	return ids, translate(err, "list journals")
}

// OwnPhotos reports the "photos taken by the seller" badge (DESIGN
// "Transparency"): the listing has photos, every one carried EXIF, all name
// the same camera, and none is within maxDistance bits of a photo in another
// seller's listing. It is a yes/no, so checking every listing (not only
// those the viewer may see) discloses nothing.
func (db *DB) OwnPhotos(ctx context.Context, listingID int64, maxDistance int) (bool, error) {
	var ok bool
	err := db.Gorm.WithContext(ctx).Raw(`
		SELECT count(*) > 0
		   AND bool_and(a.had_exif)
		   AND count(a.camera) = count(*)
		   AND count(DISTINCT a.camera) = 1
		   AND NOT EXISTS (
			SELECT 1 FROM listing_photos p
			JOIN listings me ON me.id = p.listing_id
			JOIN listing_photos b ON b.listing_id <> p.listing_id AND b.phash NOT IN (0, -1)
			JOIN listings l ON l.id = b.listing_id AND l.seller_id <> me.seller_id
			WHERE p.listing_id = @listing AND p.phash NOT IN (0, -1)
			  AND bit_count(int8send(p.phash # b.phash)) <= @max)
		FROM listing_photos a WHERE a.listing_id = @listing`,
		map[string]any{"listing": listingID, "max": maxDistance}).Scan(&ok).Error
	return ok, translate(err, "own photos")
}
