package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// Listing statuses and visibility modes (DESIGN §4).
const (
	ListingDraft    = "draft"
	ListingActive   = "active"
	ListingReserved = "reserved"
	ListingSold     = "sold"
	ListingArchived = "archived"
	ListingHidden   = "hidden"

	VisibilityCommunities = "communities"
	VisibilityInstance    = "instance"
)

// Listing mirrors the listings table (without the generated search column).
type Listing struct {
	ID          int64
	SellerID    int64
	Title       string
	Description string
	Category    string
	Condition   string
	PriceType   string
	PriceAmount decimal.NullDecimal
	Currency    *string
	Visibility  string
	Status      string
	CreatedAt   time.Time
	UpdatedAt   time.Time
	BumpedAt    time.Time
}

// ListingRow is a listing as shown to a viewer. The seller's identity is
// only meaningful when Seller.Visible (DESIGN §2).
type ListingRow struct {
	Listing
	Seller       Person `gorm:"embedded;embeddedPrefix:sp_"` // not "seller_": sp_id must not collide with seller_id
	Favorite     bool
	CoverPhotoID *int64 // the first photo, for feed cards
}

// CommunityRef names a community.
type CommunityRef struct {
	ID    int64
	Title string
}

var listingRowSelect = `
	SELECT l.id, l.title, l.description, l.category, l.condition, l.price_type, l.price_amount,
	       l.currency, l.visibility, l.status, l.created_at, l.updated_at, l.bumped_at, l.seller_id,` + personColumns("l.seller_id", "sp_") + `,
	       EXISTS (SELECT 1 FROM favorites f WHERE f.user_id = @viewer AND f.listing_id = l.id) AS favorite,
	       (SELECT p.id FROM listing_photos p WHERE p.listing_id = l.id ORDER BY p.position LIMIT 1) AS cover_photo_id
	FROM listings l` + personJoin("l.seller_id", "sp_")

// CreateListing inserts a listing and its communities.
func (db *DB) CreateListing(ctx context.Context, l Listing, communityIDs []int64) (Listing, error) {
	if l.BumpedAt.IsZero() {
		// GORM fills CreatedAt/UpdatedAt by convention but not BumpedAt; a
		// zero bump time would sink the listing to the end of every feed.
		return Listing{}, errors.New("create listing: bumped_at is not set")
	}
	err := db.InTx(ctx, func(tx *DB) error {
		if err := translate(tx.Gorm.Omit("search").Create(&l).Error, "create listing"); err != nil {
			return err
		}
		return tx.setListingCommunities(ctx, l.ID, communityIDs)
	})
	return l, err
}

// ListingByID returns a listing without any visibility check; callers must
// have checked visibility (ListingFor) or ownership first.
func (db *DB) ListingByID(ctx context.Context, id int64) (Listing, error) {
	var l Listing
	err := db.Gorm.WithContext(ctx).Omit("search").Take(&l, id).Error
	return l, translate(err, "get listing")
}

// UpdateListing applies column updates and, if communityIDs is non-nil,
// replaces the listing's communities.
func (db *DB) UpdateListing(ctx context.Context, id int64, updates map[string]any, communityIDs *[]int64) error {
	return db.updateListing(ctx, id, updates, communityIDs, true)
}

// updateListing skips the content lock only for the dev seed, which resets
// listings whatever state manual testing left them in.
func (db *DB) updateListing(ctx context.Context, id int64, updates map[string]any, communityIDs *[]int64, checked bool) error {
	return db.InTx(ctx, func(tx *DB) error {
		if checked {
			if err := tx.lockEditable(ctx, id); err != nil {
				return err
			}
			if err := tx.keepPrice(ctx, id, updates); err != nil {
				return err
			}
		}
		if len(updates) > 0 {
			if err := tx.Gorm.Model(&Listing{}).Where("id = ?", id).Updates(updates).Error; err != nil {
				return translate(err, "update listing")
			}
		}
		if communityIDs == nil {
			return nil
		}
		if err := tx.Gorm.Exec(`DELETE FROM listing_communities WHERE listing_id = ?`, id).Error; err != nil {
			return translate(err, "clear listing communities")
		}
		return tx.setListingCommunities(ctx, id, *communityIDs)
	})
}

// keepPrice saves the current price to the history if updates change it. The
// row is locked, so concurrent edits do not lose a price.
func (db *DB) keepPrice(ctx context.Context, id int64, updates map[string]any) error {
	if _, ok := updates["price_type"]; !ok {
		return nil
	}
	err := db.Gorm.WithContext(ctx).Exec(`
		INSERT INTO listing_price_history (listing_id, price_type, price_amount, currency, replaced_at)
		SELECT id, price_type, price_amount, currency, @now FROM listings
		WHERE id = @id AND (price_type, price_amount, currency) IS DISTINCT FROM (CAST(@type AS text), CAST(@amount AS numeric), CAST(@currency AS char(3)))`,
		map[string]any{"id": id, "now": updates["updated_at"], "type": updates["price_type"], "amount": updates["price_amount"], "currency": updates["currency"]}).Error
	return translate(err, "keep the old price")
}

// ErrListingLocked: the listing is reserved, sold, hidden or archived; its
// content is frozen (DESIGN §3 step 6: the reservation's terms are binding).
var ErrListingLocked = errors.New("listing content is locked")

// lockEditable locks the listing row and checks its content may change; it
// closes the race between an edit and a reservation.
func (db *DB) lockEditable(ctx context.Context, id int64) error {
	var status string
	if err := db.Gorm.WithContext(ctx).Raw(`SELECT status FROM listings WHERE id = ? FOR UPDATE`, id).Scan(&status).Error; err != nil {
		return translate(err, "lock listing")
	}
	if status == "" {
		return ErrNotFound
	}
	if status != ListingDraft && status != ListingActive {
		return ErrListingLocked
	}
	return nil
}

func (db *DB) setListingCommunities(ctx context.Context, listingID int64, communityIDs []int64) error {
	for _, cid := range communityIDs {
		err := db.Gorm.WithContext(ctx).Exec(`INSERT INTO listing_communities (listing_id, community_id) VALUES (?, ?) ON CONFLICT DO NOTHING`, listingID, cid).Error
		if err != nil {
			return translate(err, "add listing community")
		}
	}
	return nil
}

// ListingFor returns the listing if viewer may see it, else ErrNotFound.
func (db *DB) ListingFor(ctx context.Context, id, viewer int64) (ListingRow, error) {
	var rows []ListingRow
	err := db.Gorm.WithContext(ctx).Raw(listingRowSelect+` WHERE l.id = @id AND `+visibleTo,
		map[string]any{"id": id, "viewer": viewer}).Scan(&rows).Error
	if err != nil {
		return ListingRow{}, translate(err, "get listing")
	}
	if len(rows) == 0 {
		return ListingRow{}, ErrNotFound
	}
	return rows[0], nil
}

// ListingCommunitiesFor lists the listing's communities that the viewer may
// know about: all of them for the seller, shared ones for everyone else.
func (db *DB) ListingCommunitiesFor(ctx context.Context, listingID, viewer int64) ([]CommunityRef, error) {
	var out []CommunityRef
	err := db.Gorm.WithContext(ctx).Raw(`
		SELECT c.id, c.title FROM listing_communities lc
		JOIN communities c ON c.id = lc.community_id
		JOIN listings l ON l.id = lc.listing_id
		WHERE lc.listing_id = @id AND (l.seller_id = @viewer OR EXISTS (
			SELECT 1 FROM memberships m WHERE m.community_id = c.id AND m.user_id = @viewer AND m.status = 'active'))
		ORDER BY c.title, c.id`, map[string]any{"id": listingID, "viewer": viewer}).Scan(&out).Error
	return out, translate(err, "list listing communities")
}

// ListingFilter narrows a feed. All filters apply in SQL together with the
// visibility predicate, before the page is cut.
type ListingFilter struct {
	Viewer      int64
	CommunityID int64  // 0: everything the viewer can see
	Query       string // full-text, websearch syntax
	Category    string
	PriceType   string
	Min, Max    decimal.NullDecimal // in Currency
	Currency    string              // the viewer's; empty: amounts are compared as they are
	FXBase      string              // the base stored rates refer to
	Mine        bool                // the viewer's own listings, any status
	Statuses    []string            // with Mine only; default: all
	Favorites   bool
	After       *Cursor
	Limit       int
}

// Cursor is a position in the (bumped_at DESC, id DESC) order.
type Cursor struct {
	BumpedAt time.Time
	ID       int64
}

// Listings returns one page of a feed.
func (db *DB) Listings(ctx context.Context, f ListingFilter) ([]ListingRow, error) {
	where := []string{visibleTo}
	args := map[string]any{"viewer": f.Viewer, "limit": f.Limit}
	switch {
	case f.Mine:
		where = append(where, "l.seller_id = @viewer")
		if len(f.Statuses) > 0 {
			where = append(where, "l.status IN @statuses")
			args["statuses"] = f.Statuses
		}
	default:
		// Others' sold and hidden listings stay reachable by link (deals,
		// moderation) but are not part of a feed.
		where = append(where, "l.status IN ('active', 'reserved')")
	}
	if f.CommunityID != 0 {
		where = append(where, `(
			(l.visibility = 'communities' AND EXISTS (SELECT 1 FROM listing_communities lc WHERE lc.listing_id = l.id AND lc.community_id = @community))
			OR (l.visibility = 'instance' AND EXISTS (SELECT 1 FROM memberships sm WHERE sm.community_id = @community AND sm.user_id = l.seller_id AND sm.status = 'active')))`)
		args["community"] = f.CommunityID
	}
	if f.Query != "" {
		where = append(where, "l.search @@ (websearch_to_tsquery('simple', @q) || websearch_to_tsquery('russian', @q))")
		args["q"] = f.Query
	}
	if f.Category != "" {
		where = append(where, "l.category = @category")
		args["category"] = f.Category
	}
	if f.PriceType != "" {
		where = append(where, "l.price_type = @price_type")
		args["price_type"] = f.PriceType
	}
	// Listings whose currency has no rate fall out of any price range: there
	// is nothing honest to compare.
	price := "l.price_amount"
	if f.Currency != "" {
		price = convertedPrice
		args["currency"], args["fx_base"] = f.Currency, f.FXBase
	}
	if f.Min.Valid {
		where = append(where, price+" >= @min")
		args["min"] = f.Min.Decimal
	}
	if f.Max.Valid {
		where = append(where, price+" <= @max")
		args["max"] = f.Max.Decimal
	}
	if f.Favorites {
		where = append(where, "EXISTS (SELECT 1 FROM favorites f2 WHERE f2.user_id = @viewer AND f2.listing_id = l.id)")
	}
	if f.After != nil {
		where = append(where, "(l.bumped_at, l.id) < (@after_at, @after_id)")
		args["after_at"], args["after_id"] = f.After.BumpedAt, f.After.ID
	}
	var out []ListingRow
	err := db.Gorm.WithContext(ctx).Raw(listingRowSelect+" WHERE "+strings.Join(where, " AND ")+
		" ORDER BY l.bumped_at DESC, l.id DESC LIMIT @limit", args).Scan(&out).Error
	return out, translate(err, "list listings")
}

// ActiveCommunityIDs returns the communities where the user is an active member.
func (db *DB) ActiveCommunityIDs(ctx context.Context, userID int64) ([]int64, error) {
	var ids []int64
	err := db.Gorm.WithContext(ctx).Model(&Membership{}).
		Where("user_id = ? AND status = ?", userID, StatusActive).Order("community_id").Pluck("community_id", &ids).Error
	return ids, translate(err, "list active communities")
}

// SetFavorite adds or removes a favourite (idempotent).
func (db *DB) SetFavorite(ctx context.Context, userID, listingID int64, on bool) error {
	var err error
	if on {
		err = db.Gorm.WithContext(ctx).Exec(`INSERT INTO favorites (user_id, listing_id) VALUES (?, ?) ON CONFLICT DO NOTHING`, userID, listingID).Error
	} else {
		err = db.Gorm.WithContext(ctx).Exec(`DELETE FROM favorites WHERE user_id = ? AND listing_id = ?`, userID, listingID).Error
	}
	return translate(err, "set favorite")
}

// UpsertListingByTitle creates or updates a seller's listing matched by
// title; for the dev seed only.
func (db *DB) UpsertListingByTitle(ctx context.Context, l Listing, communityIDs []int64) (Listing, error) {
	var existing Listing
	err := db.Gorm.WithContext(ctx).Omit("search").Where("seller_id = ? AND title = ?", l.SellerID, l.Title).Take(&existing).Error
	switch err := translate(err, "find seed listing"); {
	case errors.Is(err, ErrNotFound):
		return db.CreateListing(ctx, l, communityIDs)
	case err != nil:
		return Listing{}, err
	}
	updates := map[string]any{
		"description": l.Description, "category": l.Category, "condition": l.Condition, "price_type": l.PriceType,
		"price_amount": l.PriceAmount, "currency": l.Currency, "visibility": l.Visibility, "status": l.Status,
		"created_at": l.CreatedAt, "updated_at": l.UpdatedAt, "bumped_at": l.BumpedAt,
	}
	if err := db.updateListing(ctx, existing.ID, updates, &communityIDs, false); err != nil {
		return Listing{}, err
	}
	return db.ListingByID(ctx, existing.ID)
}
