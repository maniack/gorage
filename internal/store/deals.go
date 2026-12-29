package store

import (
	"context"
	"time"

	"github.com/shopspring/decimal"
)

// Deal statuses (DESIGN §4).
const (
	DealReserved  = "reserved"
	DealCompleted = "completed"
	DealCancelled = "cancelled"
)

// Deal mirrors the deals table.
type Deal struct {
	ID            int64
	ListingID     int64
	BuyerID       int64
	AgreedPrice   decimal.NullDecimal
	AcceptedPrice decimal.NullDecimal // what both had agreed on in the chat, if anything
	Currency      *string
	Status        string
	CreatedAt     time.Time
	ClosedAt      *time.Time

	SellerConfirmedAt *time.Time
	BuyerConfirmedAt  *time.Time
	AutoCompleted     bool
	CancelledBy       *int64
	ConsentPrice      decimal.NullDecimal // the most the buyer had consented to; none in earlier deals
	CancelledForPrice bool                // counts as the seller's cancellation
	HandoverCode      *string
	HandoverAttempts  int  // wrong ones
	Met               bool // completed by the code
}

// PriceChanged: the seller reserved at another price than both had agreed on.
func (d Deal) PriceChanged() bool {
	return d.AcceptedPrice.Valid && !d.AcceptedPrice.Decimal.Equal(d.AgreedPrice.Decimal)
}

// HandoverTries is how many wrong codes turn the code off.
const HandoverTries = 5

// CodeWorks: the deal can be completed by the hand-over code.
func (d Deal) CodeWorks() bool {
	return d.Status == DealReserved && d.HandoverCode != nil && d.HandoverAttempts < HandoverTries
}

func (db *DB) CountHandoverAttempt(ctx context.Context, id int64) error {
	return translate(db.Gorm.WithContext(ctx).Exec(`UPDATE deals SET handover_attempts = handover_attempts + 1 WHERE id = ?`, id).Error, "count attempt")
}

// ConfirmMeeting records both confirmations at once, keeping earlier ones.
func (db *DB) ConfirmMeeting(ctx context.Context, id int64, now time.Time) error {
	return translate(db.Gorm.WithContext(ctx).Exec(`UPDATE deals SET met = true, seller_confirmed_at = coalesce(seller_confirmed_at, ?),
		buyer_confirmed_at = coalesce(buyer_confirmed_at, ?) WHERE id = ?`, now, now, id).Error, "confirm meeting")
}

// FreeCancelTime is how long the buyer can refuse a raised price for free.
const FreeCancelTime = 3 * 24 * time.Hour

// PriceRaised: the seller reserved above what the buyer had consented to.
func (d Deal) PriceRaised() bool {
	return d.ConsentPrice.Valid && d.AgreedPrice.Valid && d.AgreedPrice.Decimal.GreaterThan(d.ConsentPrice.Decimal)
}

// FreeCancelUntil is when the buyer's right to refuse the price ends; nil if
// there is none. Only the buyer's own confirmation ends it earlier: the seller
// could confirm the hand-over at once.
func (d Deal) FreeCancelUntil(now time.Time) *time.Time {
	until := d.CreatedAt.Add(FreeCancelTime)
	if d.Status != DealReserved || !d.PriceRaised() || d.BuyerConfirmedAt != nil || !now.Before(until) {
		return nil
	}
	return &until
}

// LockListing takes the listing row lock for the rest of the transaction.
func (db *DB) LockListing(ctx context.Context, id int64) (Listing, error) {
	var l Listing
	err := db.Gorm.WithContext(ctx).Omit("search", "search_text").Raw(`SELECT id, seller_id, title, description, category, condition, price_type,
		price_amount, currency, visibility, status, created_at, updated_at, bumped_at FROM listings WHERE id = ? FOR UPDATE`, id).Scan(&l).Error
	if err != nil {
		return Listing{}, translate(err, "lock listing")
	}
	if l.ID == 0 {
		return Listing{}, ErrNotFound
	}
	return l, nil
}

// CreateDeal inserts a reservation; ErrDuplicate if the listing already has one.
func (db *DB) CreateDeal(ctx context.Context, d Deal) (Deal, error) {
	return d, translate(db.Gorm.WithContext(ctx).Create(&d).Error, "create deal")
}

func (db *DB) DealByID(ctx context.Context, id int64) (Deal, error) {
	var d Deal
	err := db.Gorm.WithContext(ctx).Take(&d, id).Error
	return d, translate(err, "get deal")
}

// LockDeal reads a deal with a row lock.
func (db *DB) LockDeal(ctx context.Context, id int64) (Deal, error) {
	var d Deal
	err := db.Gorm.WithContext(ctx).Raw(`SELECT * FROM deals WHERE id = ? FOR UPDATE`, id).Scan(&d).Error
	if err != nil {
		return Deal{}, translate(err, "lock deal")
	}
	if d.ID == 0 {
		return Deal{}, ErrNotFound
	}
	return d, nil
}

// CompleteDeal closes a deal as completed; auto marks a completion by
// timeout with only one side's confirmation.
func (db *DB) CompleteDeal(ctx context.Context, id int64, auto bool, now time.Time) error {
	err := db.Gorm.WithContext(ctx).Model(&Deal{}).Where("id = ?", id).
		Updates(map[string]any{"status": DealCompleted, "closed_at": now, "auto_completed": auto}).Error
	return translate(err, "complete deal")
}

// CancelDeal closes a deal as cancelled by the given party; forPrice makes it
// count as the seller's cancellation.
func (db *DB) CancelDeal(ctx context.Context, id, by int64, forPrice bool, now time.Time) error {
	err := db.Gorm.WithContext(ctx).Model(&Deal{}).Where("id = ?", id).
		Updates(map[string]any{"status": DealCancelled, "closed_at": now, "cancelled_by": by, "cancelled_for_price": forPrice}).Error
	return translate(err, "cancel deal")
}

// ConfirmDeal records one side's confirmation of the hand-over.
func (db *DB) ConfirmDeal(ctx context.Context, id int64, seller bool, now time.Time) error {
	col := "buyer_confirmed_at"
	if seller {
		col = "seller_confirmed_at"
	}
	err := db.Gorm.WithContext(ctx).Model(&Deal{}).Where("id = ?", id).Update(col, now).Error
	return translate(err, "confirm deal")
}

// HalfConfirmedDeals lists reserved deals confirmed by one side before the
// given instant: due for auto-completion.
func (db *DB) HalfConfirmedDeals(ctx context.Context, before time.Time, limit int) ([]int64, error) {
	var ids []int64
	err := db.Gorm.WithContext(ctx).Raw(`
		SELECT id FROM deals
		WHERE status = 'reserved' AND (seller_confirmed_at IS NOT NULL OR buyer_confirmed_at IS NOT NULL)
		  AND coalesce(seller_confirmed_at, buyer_confirmed_at) < ? AND NOT listing_frozen(listing_id)
		ORDER BY id LIMIT ?`, before, limit).Scan(&ids).Error
	return ids, translate(err, "list half-confirmed deals")
}

// SetListingStatus changes a listing's status (deals move it between
// active, reserved and sold). With from set, the change applies only to a
// listing in one of those statuses: a moderator's "hidden" must survive a
// later cancel or completion of its reservation.
func (db *DB) SetListingStatus(ctx context.Context, id int64, status string, now time.Time, from ...string) error {
	q := db.Gorm.WithContext(ctx).Model(&Listing{}).Where("id = ?", id)
	if len(from) > 0 {
		q = q.Where("status IN ?", from)
	}
	err := q.Updates(map[string]any{"status": status, "updated_at": now}).Error
	return translate(err, "set listing status")
}

// CurrentDealFor returns the reserved or completed deal on a listing in
// which user takes part (as buyer, or as the seller), newest first.
func (db *DB) CurrentDealFor(ctx context.Context, listingID, user int64) (*Deal, error) {
	var rows []Deal
	err := db.Gorm.WithContext(ctx).Raw(`
		SELECT d.* FROM deals d JOIN listings l ON l.id = d.listing_id
		WHERE d.listing_id = ? AND d.status IN ('reserved', 'completed') AND (d.buyer_id = ? OR l.seller_id = ?)
		ORDER BY d.created_at DESC LIMIT 1`, listingID, user, user).Scan(&rows).Error
	if err != nil {
		return nil, translate(err, "find deal")
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// DealBetween returns the reserved or completed deal of a listing with a
// specific buyer, if any.
func (db *DB) DealBetween(ctx context.Context, listingID, buyerID int64) (*Deal, error) {
	var rows []Deal
	err := db.Gorm.WithContext(ctx).Where("listing_id = ? AND buyer_id = ? AND status IN ?", listingID, buyerID, []string{DealReserved, DealCompleted}).
		Order("created_at DESC").Limit(1).Find(&rows).Error
	if err != nil || len(rows) == 0 {
		return nil, translate(err, "find deal")
	}
	return &rows[0], nil
}

// Waitlist.

func (db *DB) SetWaitlist(ctx context.Context, listingID, userID int64, on bool) error {
	var err error
	if on {
		err = db.Gorm.WithContext(ctx).Exec(`INSERT INTO waitlist (listing_id, user_id) VALUES (?, ?) ON CONFLICT DO NOTHING`, listingID, userID).Error
	} else {
		err = db.Gorm.WithContext(ctx).Exec(`DELETE FROM waitlist WHERE listing_id = ? AND user_id = ?`, listingID, userID).Error
	}
	return translate(err, "set waitlist")
}

// TakeWaitlist removes and returns everyone waiting for a listing.
func (db *DB) TakeWaitlist(ctx context.Context, listingID int64) ([]int64, error) {
	var ids []int64
	err := db.Gorm.WithContext(ctx).Raw(`DELETE FROM waitlist WHERE listing_id = ? RETURNING user_id`, listingID).Scan(&ids).Error
	return ids, translate(err, "take waitlist")
}

func (db *DB) Waitlisted(ctx context.Context, listingID, userID int64) (bool, error) {
	var n int64
	err := db.Gorm.WithContext(ctx).Table("waitlist").Where("listing_id = ? AND user_id = ?", listingID, userID).Count(&n).Error
	return n > 0, translate(err, "check waitlist")
}

// Reviews.

// Review mirrors the reviews table.
type Review struct {
	DealID    int64
	AuthorID  int64
	TargetID  int64
	Positive  bool
	Text      string
	CreatedAt time.Time
}

func (db *DB) AddReview(ctx context.Context, r Review) error {
	return translate(db.Gorm.WithContext(ctx).Create(&r).Error, "add review")
}

func (db *DB) DealReviews(ctx context.Context, dealID int64) ([]Review, error) {
	var out []Review
	err := db.Gorm.WithContext(ctx).Where("deal_id = ?", dealID).Find(&out).Error
	return out, translate(err, "list deal reviews")
}

// Profiles.

// SharesCommunity reports whether two users are active members of a common community.
func (db *DB) SharesCommunity(ctx context.Context, a, b int64) (bool, error) {
	var ok bool
	err := db.Gorm.WithContext(ctx).Raw(`
		SELECT EXISTS (SELECT 1 FROM memberships x JOIN memberships y ON y.community_id = x.community_id
		WHERE x.user_id = ? AND y.user_id = ? AND x.status = 'active' AND y.status = 'active')`, a, b).Scan(&ok).Error
	return ok, translate(err, "check shared community")
}

// DealCounts are completed deals as seller and as buyer.
type DealCounts struct {
	AsSeller, AsBuyer  int64
	Positive, Negative int64
}

func (db *DB) ProfileCounts(ctx context.Context, userID int64) (DealCounts, error) {
	var c DealCounts
	err := db.Gorm.WithContext(ctx).Raw(`
		SELECT
		  (SELECT count(*) FROM deals d JOIN listings l ON l.id = d.listing_id WHERE d.status = 'completed' AND NOT d.auto_completed AND l.seller_id = @u) AS as_seller,
		  (SELECT count(*) FROM deals d WHERE d.status = 'completed' AND NOT d.auto_completed AND d.buyer_id = @u) AS as_buyer,
		  (SELECT count(*) FROM reviews r WHERE r.target_id = @u AND r.positive) AS positive,
		  (SELECT count(*) FROM reviews r WHERE r.target_id = @u AND NOT r.positive) AS negative`,
		map[string]any{"u": userID}).Scan(&c).Error
	return c, translate(err, "profile counts")
}

// ReviewRow is a review with its author (as seen by the viewer) and whether
// they were the buyer.
type ReviewRow struct {
	Review
	Author         Person `gorm:"embedded;embeddedPrefix:ap_"` // not "author_": ap_id must not collide with author_id
	AuthorWasBuyer bool
	ListingTitle   string
}

func (db *DB) ReviewsAbout(ctx context.Context, userID, viewer int64, limit int) ([]ReviewRow, error) {
	var out []ReviewRow
	err := db.Gorm.WithContext(ctx).Raw(`
		SELECT r.*,`+personColumns("r.author_id", "ap_")+`,
		       d.buyer_id = r.author_id AS author_was_buyer, l.title AS listing_title
		FROM reviews r`+personJoin("r.author_id", "ap_")+` JOIN deals d ON d.id = r.deal_id JOIN listings l ON l.id = d.listing_id
		WHERE r.target_id = @target ORDER BY r.created_at DESC LIMIT @limit`,
		map[string]any{"target": userID, "viewer": viewer, "limit": limit}).Scan(&out).Error
	return out, translate(err, "list reviews")
}
