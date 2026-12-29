package store

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"time"
)

// Nameless is shown for people without an account here: sides of deals from
// another server, and those who erased theirs.
const Nameless = "Member"

// ErrOwnsCommunity: the account owns a community with other active members.
var ErrOwnsCommunity = errors.New("the account owns a community")

// SetDeletion schedules the erasure of an account, or cancels it with nil.
func (db *DB) SetDeletion(ctx context.Context, userID int64, at *time.Time) (User, error) {
	if err := db.Gorm.WithContext(ctx).Model(&User{}).Where("id = ?", userID).Updates(map[string]any{"delete_at": at, "delete_held_until": nil}).Error; err != nil {
		return User{}, translate(err, "schedule deletion")
	}
	return db.UserByID(ctx, userID)
}

// AccountsOpen reports whether all of these people have an account that is
// not about to be erased, and keeps it so until the transaction ends.
func (db *DB) AccountsOpen(ctx context.Context, ids ...int64) (bool, error) {
	var open []int64
	err := db.Gorm.WithContext(ctx).Raw(`SELECT id FROM users WHERE id IN ? AND delete_at IS NULL AND tg_id IS NOT NULL ORDER BY id FOR SHARE`, ids).Scan(&open).Error
	return len(open) == len(ids), translate(err, "check accounts")
}

// HasOpenDeals: reservations that can still be completed or cancelled here.
func (db *DB) HasOpenDeals(ctx context.Context, userID int64) (bool, error) {
	var found bool
	err := db.Gorm.WithContext(ctx).Raw(`SELECT EXISTS (SELECT 1 FROM deals d JOIN listings l ON l.id = d.listing_id
		WHERE d.status = 'reserved' AND ? IN (d.buyer_id, l.seller_id) AND NOT listing_frozen(l.id))`, userID).Scan(&found).Error
	return found, translate(err, "find open deals")
}

// OwnsSharedCommunity: somebody else is active in a community of theirs.
func (db *DB) OwnsSharedCommunity(ctx context.Context, userID int64) (bool, error) {
	var found bool
	err := db.Gorm.WithContext(ctx).Raw(`SELECT EXISTS (SELECT 1 FROM memberships m JOIN memberships o ON o.community_id = m.community_id AND o.user_id <> m.user_id
		WHERE m.user_id = ? AND m.role = 'owner' AND o.status = 'active' AND NOT community_moved(m.community_id))`, userID).Scan(&found).Error
	return found, translate(err, "find owned communities")
}

// DueErasures lists the accounts whose time has come.
func (db *DB) DueErasures(ctx context.Context, now time.Time) ([]int64, error) {
	var ids []int64
	err := db.Gorm.WithContext(ctx).Raw(`SELECT id FROM users WHERE delete_at <= ? ORDER BY delete_at`, now).Scan(&ids).Error
	return ids, translate(err, "list due erasures")
}

func (db *DB) banHash(ctx context.Context, tgID int64) ([]byte, error) {
	var keys [][]byte
	if err := db.Gorm.WithContext(ctx).Raw(`SELECT key FROM erased_bans_key`).Scan(&keys).Error; err != nil || len(keys) != 1 {
		return nil, errors.Join(errors.New("no key for erased bans"), translate(err, "read key"))
	}
	h := hmac.New(sha256.New, keys[0])
	h.Write([]byte(strconv.FormatInt(tgID, 10)))
	return h.Sum(nil), nil
}

// ErasedWhileBanned reports whether this person erased an account that was
// banned on the server, or suspended in the given community.
func (db *DB) ErasedWhileBanned(ctx context.Context, tgID int64, communityID *int64) (bool, error) {
	hash, err := db.banHash(ctx, tgID)
	if err != nil {
		return false, err
	}
	var found bool
	err = db.Gorm.WithContext(ctx).Raw(`SELECT EXISTS (SELECT 1 FROM erased_bans WHERE hash = ? AND community_id IS NOT DISTINCT FROM CAST(? AS bigint))`, hash, communityID).Scan(&found).Error
	return found, translate(err, "find erased ban")
}

// EraseAccount erases a person if it is still due, and returns the keys of
// their photos and avatar. What others need stays without a name: their
// deals, the reviews this person wrote, offered amounts.
func (db *DB) EraseAccount(ctx context.Context, userID int64, now time.Time) (photos []string, avatar *string, err error) {
	err = db.InTx(ctx, func(tx *DB) error {
		g := tx.Gorm.WithContext(ctx)
		var u User
		if err := g.Raw(`SELECT * FROM users WHERE id = ? AND delete_at <= ? FOR UPDATE`, userID, now).Scan(&u).Error; err != nil {
			return translate(err, "lock account")
		}
		if u.ID == 0 {
			return nil // restored meanwhile
		}
		if shared, err := tx.OwnsSharedCommunity(ctx, userID); err != nil {
			return err
		} else if shared {
			return ErrOwnsCommunity
		}
		avatar = u.AvatarKey
		if err := g.Exec(`SELECT set_config('gorage.erasing', 'on', true)`).Error; err != nil {
			return translate(err, "allow erasing")
		}
		if err := tx.rememberBans(ctx, u, now); err != nil {
			return err
		}

		// Reservations left are only in communities that moved away.
		if err := g.Exec(`UPDATE deals d SET status = 'cancelled', closed_at = @now, cancelled_by = @u FROM listings l
			WHERE l.id = d.listing_id AND d.status = 'reserved' AND @u IN (d.buyer_id, l.seller_id)`, map[string]any{"now": now, "u": userID}).Error; err != nil {
			return translate(err, "cancel deals")
		}
		var listings []Listing
		if err := g.Raw(`SELECT id, status FROM listings WHERE seller_id = ? AND deleted_at IS NULL ORDER BY id FOR UPDATE`, userID).Scan(&listings).Error; err != nil {
			return translate(err, "list listings")
		}
		for _, l := range listings {
			keys, err := tx.eraseListing(ctx, l, now)
			if err != nil {
				return err
			}
			photos = append(photos, keys...)
		}
		person := map[string]any{"u": userID, "now": now, "tg": strconv.FormatInt(u.TgID, 10), "id": strconv.FormatInt(userID, 10), "nameless": Nameless}
		for _, sql := range []string{
			// Titles are kept for the sake of deals only.
			`DELETE FROM listings l WHERE seller_id = @u AND NOT EXISTS (SELECT 1 FROM deals WHERE listing_id = l.id)`,
			`UPDATE messages SET body = '', erased_at = @now WHERE author_id = @u AND body <> ''`,
			`DELETE FROM reviews WHERE target_id = @u`,
			// An open report of theirs still needs a moderator.
			`DELETE FROM reports WHERE (reporter_id = @u AND status <> 'open') OR (target_type = 'user' AND target_id = @u)`,
			`UPDATE reports SET resolved_by = NULL WHERE resolved_by = @u`,
			`DELETE FROM favorites WHERE user_id = @u`,
			`DELETE FROM waitlist WHERE user_id = @u`,
			`DELETE FROM sessions WHERE user_id = @u`,
			`DELETE FROM deletion_requests WHERE user_id = @u`,
			`DELETE FROM warnings WHERE user_id = @u`,
			`UPDATE warnings SET issued_by = NULL WHERE issued_by = @u`,
			`DELETE FROM rescue_sessions WHERE user_id = @u`,
			`DELETE FROM recovery_requests WHERE user_id = @u`,
			`DELETE FROM ownership_transfers WHERE @u IN (from_user_id, to_user_id)`,
			// Communities nobody else is active in; checked above for the others.
			`DELETE FROM communities c USING memberships m WHERE m.community_id = c.id AND m.user_id = @u AND m.role = 'owner' AND c.moved_to IS NULL`,
			`DELETE FROM memberships WHERE user_id = @u`, // with the rescue keys and answers about backups
			`UPDATE memberships SET invited_by = NULL WHERE invited_by = @u`,
			`DELETE FROM outbox WHERE payload->>'user_id' = @id`,
			// The row stays: polling resumes from the last update.
			`UPDATE tg_updates SET payload = '{}' WHERE EXISTS (SELECT 1 FROM jsonb_each(payload) e WHERE e.value->'from'->>'id' = @tg)`,
			`UPDATE users SET uid = gen_random_uuid(), tg_id = NULL, tg_username = NULL, display_name = @nameless, name_custom = false, tg_photo_url = NULL,
				avatar_consent = false, avatar_key = NULL, preferred_currency = NULL, language = 'en', bot_started = false,
				created_at = date_trunc('month', created_at), banned_at = NULL, ban_reason = '', trusted = false, trusted_due = NULL, mark_opt_out = false, delete_at = NULL, delete_held_until = NULL WHERE id = @u`,
			`DELETE FROM users u WHERE id = @u
				AND NOT EXISTS (SELECT 1 FROM listings WHERE seller_id = u.id) AND NOT EXISTS (SELECT 1 FROM deals WHERE u.id IN (buyer_id, cancelled_by))
				AND NOT EXISTS (SELECT 1 FROM conversations WHERE buyer_id = u.id) AND NOT EXISTS (SELECT 1 FROM messages WHERE author_id = u.id)
				AND NOT EXISTS (SELECT 1 FROM reviews WHERE author_id = u.id) AND NOT EXISTS (SELECT 1 FROM reports WHERE reporter_id = u.id)
				AND NOT EXISTS (SELECT 1 FROM communities WHERE created_by = u.id) AND NOT EXISTS (SELECT 1 FROM invites WHERE created_by = u.id)`,
		} {
			if err := g.Exec(sql, person).Error; err != nil {
				return translate(err, "erase account")
			}
		}
		return nil
	})
	return photos, avatar, err
}

func (db *DB) rememberBans(ctx context.Context, u User, now time.Time) error {
	hash, err := db.banHash(ctx, u.TgID)
	if err != nil {
		return err
	}
	return translate(db.Gorm.WithContext(ctx).Exec(`
		INSERT INTO erased_bans (hash, community_id, created_at)
		SELECT decode(@hash, 'hex'), community_id, CAST(@now AS timestamptz) FROM (
			SELECT CAST(NULL AS bigint) AS community_id WHERE @banned
			UNION ALL SELECT community_id FROM memberships WHERE user_id = @u AND status = 'suspended') b
		ON CONFLICT (hash, community_id) DO UPDATE SET created_at = EXCLUDED.created_at`,
		map[string]any{"hash": hex.EncodeToString(hash), "now": now, "banned": u.BannedAt != nil, "u": u.ID}).Error, "remember bans")
}

// DeleteOldChats erases chats that have been silent, about listings that have
// been closed, since before the given time.
func (db *DB) DeleteOldChats(ctx context.Context, before time.Time) (int64, error) {
	r := db.Gorm.WithContext(ctx).Exec(`DELETE FROM conversations c USING listings l
		WHERE l.id = c.listing_id AND l.status IN ('sold', 'archived', 'hidden') AND l.updated_at < ? AND c.last_message_at < ?`, before, before)
	return r.RowsAffected, translate(r.Error, "delete old chats")
}

// ForgetErasedBans drops those remembered since before the given time.
func (db *DB) ForgetErasedBans(ctx context.Context, before time.Time) (int64, error) {
	r := db.Gorm.WithContext(ctx).Exec(`DELETE FROM erased_bans WHERE created_at < ?`, before)
	return r.RowsAffected, translate(r.Error, "forget erased bans")
}
