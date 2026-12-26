package store

import (
	"context"
	"encoding/json"
	"time"
)

// InsertTelegramUpdate records an inbound update; false means the
// update_id was already stored.
func (db *DB) InsertTelegramUpdate(ctx context.Context, updateID int64, payload json.RawMessage) (bool, error) {
	res := db.Gorm.WithContext(ctx).Exec(`INSERT INTO tg_updates (update_id, payload) VALUES (?, ?) ON CONFLICT (update_id) DO NOTHING`,
		updateID, []byte(payload))
	if res.Error != nil {
		return false, translate(res.Error, "store telegram update")
	}
	return res.RowsAffected > 0, nil
}

// TelegramUpdate returns a stored update's payload.
func (db *DB) TelegramUpdate(ctx context.Context, updateID int64) (json.RawMessage, error) {
	var rows []struct{ Payload []byte }
	err := db.Gorm.WithContext(ctx).Raw(`SELECT payload FROM tg_updates WHERE update_id = ?`, updateID).Scan(&rows).Error
	if err != nil {
		return nil, translate(err, "get telegram update")
	}
	if len(rows) == 0 {
		return nil, ErrNotFound
	}
	return rows[0].Payload, nil
}

// MarkTelegramUpdate records the outcome of processing an update.
func (db *DB) MarkTelegramUpdate(ctx context.Context, updateID int64, procErr error, now time.Time) error {
	var err error
	if procErr == nil {
		err = db.Gorm.WithContext(ctx).Exec(`UPDATE tg_updates SET processed_at = ?, attempts = attempts + 1, last_error = NULL WHERE update_id = ?`,
			now, updateID).Error
	} else {
		err = db.Gorm.WithContext(ctx).Exec(`UPDATE tg_updates SET attempts = attempts + 1, last_error = ? WHERE update_id = ?`,
			procErr.Error(), updateID).Error
	}
	return translate(err, "mark telegram update")
}

// LastTelegramUpdateID is where polling resumes after a restart (0: none).
func (db *DB) LastTelegramUpdateID(ctx context.Context) (int64, error) {
	var id int64
	err := db.Gorm.WithContext(ctx).Raw(`SELECT coalesce(max(update_id), 0) FROM tg_updates`).Scan(&id).Error
	return id, translate(err, "last telegram update")
}

// BotStartedProfile records that a Telegram user pressed /start: creates the
// account if needed (with the default name, as at sign-in) or refreshes the
// username, and marks bot_started. Banned accounts stay as they are.
func (db *DB) BotStartedProfile(ctx context.Context, p TelegramProfile) (User, error) {
	var u User
	err := db.Gorm.WithContext(ctx).Raw(`
		INSERT INTO users (tg_id, tg_username, display_name, language, bot_started)
		VALUES (?, ?, ?, ?, true)
		ON CONFLICT (tg_id) DO UPDATE SET
			tg_username = EXCLUDED.tg_username,
			bot_started = users.banned_at IS NULL OR users.bot_started
		RETURNING *`,
		p.TgID, p.Username, p.DisplayName, p.Language).Scan(&u).Error
	return u, translate(err, "bot started")
}

// SetBotStarted flips bot_started, e.g. off when the user blocked the bot.
func (db *DB) SetBotStarted(ctx context.Context, userID int64, on bool) error {
	err := db.Gorm.WithContext(ctx).Exec(`UPDATE users SET bot_started = ? WHERE id = ?`, on, userID).Error
	return translate(err, "set bot_started")
}

// DeleteTelegramUpdates drops updates received before the given time. The
// newest one stays: polling resumes from it.
func (db *DB) DeleteTelegramUpdates(ctx context.Context, before time.Time) error {
	err := db.Gorm.WithContext(ctx).Exec(`DELETE FROM tg_updates
		WHERE received_at < ? AND update_id < (SELECT max(update_id) FROM tg_updates)`, before).Error
	return translate(err, "delete telegram updates")
}

// ForgetTelegramPhoto clears a photo URL that leads nowhere, unless a
// sign-in has replaced it meanwhile.
func (db *DB) ForgetTelegramPhoto(ctx context.Context, userID int64, photoURL string) error {
	err := db.Gorm.WithContext(ctx).Exec(`UPDATE users SET tg_photo_url = NULL WHERE id = ? AND tg_photo_url = ?`, userID, photoURL).Error
	return translate(err, "forget telegram photo")
}
