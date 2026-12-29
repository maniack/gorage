package store

import (
	"context"
	"time"
)

// LockConversation serializes accepting an offer with new messages, which
// bump the conversation. NO KEY UPDATE: the foreign key of a message being
// written must not deadlock with it.
func (db *DB) LockConversation(ctx context.Context, id int64) error {
	return translate(db.Gorm.WithContext(ctx).Exec(`SELECT 1 FROM conversations WHERE id = ? FOR NO KEY UPDATE`, id).Error, "lock conversation")
}

// MessageIn returns a message of the given conversation.
func (db *DB) MessageIn(ctx context.Context, conversationID, id int64) (Message, error) {
	var m Message
	err := db.Gorm.WithContext(ctx).Where("conversation_id = ? AND id = ?", conversationID, id).Take(&m).Error
	return m, translate(err, "get message")
}

// StandingOffer returns the last offer of a conversation, accepted or not;
// ErrNotFound if there is none. Amounts are in the listing's currency, so an
// offer made before the currency changed does not stand.
func (db *DB) StandingOffer(ctx context.Context, conversationID int64) (Message, error) {
	var rows []Message
	err := db.Gorm.WithContext(ctx).Raw(`
		SELECT o.* FROM (
			SELECT * FROM messages WHERE conversation_id = ? AND offer_amount IS NOT NULL ORDER BY id DESC LIMIT 1
		) o
		JOIN conversations c ON c.id = o.conversation_id
		JOIN listings l ON l.id = c.listing_id
		WHERE NOT EXISTS (
			SELECT 1 FROM listing_price_history h
			WHERE h.listing_id = l.id AND h.replaced_at >= o.created_at AND h.currency IS DISTINCT FROM l.currency)`,
		conversationID).Scan(&rows).Error
	if err != nil {
		return Message{}, translate(err, "get standing offer")
	}
	if len(rows) == 0 {
		return Message{}, ErrNotFound
	}
	return rows[0], nil
}

// AcceptOffer marks an offer accepted by the other side.
func (db *DB) AcceptOffer(ctx context.Context, messageID int64, now time.Time) error {
	err := db.Gorm.WithContext(ctx).Model(&Message{}).Where("id = ?", messageID).Update("accepted_at", now).Error
	return translate(err, "accept offer")
}
