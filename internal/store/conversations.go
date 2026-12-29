package store

import (
	"context"
	"time"

	"github.com/shopspring/decimal"
)

// Conversation mirrors the conversations table.
type Conversation struct {
	ID            int64
	ListingID     int64
	BuyerID       int64
	CreatedAt     time.Time
	LastMessageAt time.Time
}

// Message mirrors the messages table.
type Message struct {
	ID             int64
	ConversationID int64
	AuthorID       int64
	Body           string
	OfferAmount    decimal.NullDecimal
	CreatedAt      time.Time
	ReadAt         *time.Time
	AcceptedAt     *time.Time // offers only: the other side agreed
	ErasedAt       *time.Time // the author's account is gone, and the text with it
}

// completedWithBuyer: the listing was sold to the buyer of conversation c.
const completedWithBuyer = `EXISTS (SELECT 1 FROM deals kd WHERE kd.listing_id = c.listing_id AND kd.buyer_id = c.buyer_id AND kd.status = 'completed')`

// chatOpen: the listing l is visible, or it was deleted after its sale to
// the buyer: the chat is theirs too.
const chatOpen = `(` + visibleTo + ` OR (l.deleted_at IS NOT NULL AND ` + completedWithBuyer + `))`

// ConversationFor returns a conversation if viewer is its seller or buyer
// and can see its listing (the shared visibility predicate), else
// ErrNotFound. It also returns the listing's seller.
func (db *DB) ConversationFor(ctx context.Context, id, viewer int64) (Conversation, int64, error) {
	var rows []struct {
		Conversation
		SellerID int64
	}
	err := db.Gorm.WithContext(ctx).Raw(`
		SELECT c.*, l.seller_id FROM conversations c JOIN listings l ON l.id = c.listing_id
		WHERE c.id = @id AND (c.buyer_id = @viewer OR l.seller_id = @viewer) AND `+chatOpen,
		map[string]any{"id": id, "viewer": viewer}).Scan(&rows).Error
	if err != nil {
		return Conversation{}, 0, translate(err, "get conversation")
	}
	if len(rows) == 0 {
		return Conversation{}, 0, ErrNotFound
	}
	return rows[0].Conversation, rows[0].SellerID, nil
}

// ConversationByBuyer finds the buyer's conversation about a listing.
func (db *DB) ConversationByBuyer(ctx context.Context, listingID, buyerID int64) (Conversation, error) {
	var c Conversation
	err := db.Gorm.WithContext(ctx).Where("listing_id = ? AND buyer_id = ?", listingID, buyerID).Take(&c).Error
	return c, translate(err, "find conversation")
}

// OpenConversation returns the buyer's conversation about a listing,
// creating it if needed (concurrent opens converge on one row).
func (db *DB) OpenConversation(ctx context.Context, listingID, buyerID int64, now time.Time) (Conversation, error) {
	var c Conversation
	err := db.Gorm.WithContext(ctx).Raw(`
		INSERT INTO conversations (listing_id, buyer_id, created_at, last_message_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (listing_id, buyer_id) DO UPDATE SET listing_id = EXCLUDED.listing_id
		RETURNING *`, listingID, buyerID, now, now).Scan(&c).Error
	return c, translate(err, "open conversation")
}

// AddMessage stores a message and bumps the conversation.
func (db *DB) AddMessage(ctx context.Context, m Message) (Message, error) {
	if err := translate(db.Gorm.WithContext(ctx).Create(&m).Error, "add message"); err != nil {
		return Message{}, err
	}
	err := db.Gorm.WithContext(ctx).Model(&Conversation{}).Where("id = ?", m.ConversationID).Update("last_message_at", m.CreatedAt).Error
	return m, translate(err, "bump conversation")
}

// UnreadFrom counts the author's messages in a conversation not yet read.
func (db *DB) UnreadFrom(ctx context.Context, conversationID, authorID int64) (int64, error) {
	var n int64
	err := db.Gorm.WithContext(ctx).Model(&Message{}).
		Where("conversation_id = ? AND author_id = ? AND read_at IS NULL", conversationID, authorID).Count(&n).Error
	return n, translate(err, "count unread")
}

// Messages returns up to limit messages older than beforeID (0: newest),
// newest first.
func (db *DB) Messages(ctx context.Context, conversationID, beforeID int64, limit int) ([]Message, error) {
	q := db.Gorm.WithContext(ctx).Where("conversation_id = ?", conversationID)
	if beforeID > 0 {
		q = q.Where("id < ?", beforeID)
	}
	var out []Message
	err := q.Order("id DESC").Limit(limit).Find(&out).Error
	return out, translate(err, "list messages")
}

// MarkRead marks the counterpart's messages as read by reader.
func (db *DB) MarkRead(ctx context.Context, conversationID, reader int64, now time.Time) (int64, error) {
	res := db.Gorm.WithContext(ctx).Model(&Message{}).
		Where("conversation_id = ? AND author_id <> ? AND read_at IS NULL", conversationID, reader).Update("read_at", now)
	return res.RowsAffected, translate(res.Error, "mark read")
}

// ConversationRow is a conversation in the viewer's inbox.
type ConversationRow struct {
	Conversation
	ListingTitle     string
	ListingStatus    string
	ListingPriceType string
	ListingAmount    decimal.NullDecimal
	ListingCurrency  *string
	SellerID         int64
	Counterpart      Person `gorm:"embedded;embeddedPrefix:cp_"`
	CoverPhotoID     *int64
	LastBody         string
	LastOffer        decimal.NullDecimal
	LastAuthorID     int64
	Unread           int64
}

// counterpartExpr is the other side of a conversation for @viewer.
const counterpartExpr = "(CASE WHEN c.buyer_id = @viewer THEN l.seller_id ELSE c.buyer_id END)"

// Inbox lists the viewer's conversations (as buyer or seller) whose listing
// the viewer can still see, most recent first.
func (db *DB) Inbox(ctx context.Context, viewer int64, limit int) ([]ConversationRow, error) {
	var out []ConversationRow
	err := db.Gorm.WithContext(ctx).Raw(`
		SELECT c.*, l.title AS listing_title, l.status AS listing_status, l.price_type AS listing_price_type,
		       l.price_amount AS listing_amount, l.currency AS listing_currency, l.seller_id,`+personColumns(counterpartExpr, "cp_")+`,
		       (SELECT p.id FROM listing_photos p WHERE p.listing_id = l.id ORDER BY p.position LIMIT 1) AS cover_photo_id,
		       lm.body AS last_body, lm.offer_amount AS last_offer, lm.author_id AS last_author_id,
		       (SELECT count(*) FROM messages u WHERE u.conversation_id = c.id AND u.author_id <> @viewer AND u.read_at IS NULL) AS unread
		FROM conversations c
		JOIN listings l ON l.id = c.listing_id`+personJoin(counterpartExpr, "cp_")+`
		JOIN LATERAL (SELECT m.body, m.offer_amount, m.author_id FROM messages m WHERE m.conversation_id = c.id ORDER BY m.id DESC LIMIT 1) lm ON true
		WHERE (c.buyer_id = @viewer OR l.seller_id = @viewer) AND `+chatOpen+`
		ORDER BY c.last_message_at DESC, c.id DESC
		LIMIT @limit`, map[string]any{"viewer": viewer, "limit": limit}).Scan(&out).Error
	return out, translate(err, "list conversations")
}
