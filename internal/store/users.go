package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// ErrNotFound is returned when a row does not exist.
var ErrNotFound = errors.New("not found")

// UserByTgID returns a user or ErrNotFound.
func (db *DB) UserByTgID(ctx context.Context, tgID int64) (User, error) {
	var u User
	err := db.Gorm.WithContext(ctx).Where("tg_id = ?", tgID).Take(&u).Error
	return u, translate(err, "get user by tg_id")
}

// User mirrors the users table.
type User struct {
	ID                int64
	TgID              int64 // 0: known only as a side of a deal from another server
	TgUsername        *string
	DisplayName       string
	NameCustom        bool    // set by the user; never overwritten from Telegram
	TgPhotoURL        *string // Telegram's photo URL: private, never sent to clients
	AvatarConsent     bool    // the user allowed showing their Telegram photo
	AvatarKey         *string // blob key of our copy of it
	PreferredCurrency *string // nil until the user chooses one
	Language          string
	BotStarted        bool
	CreatedAt         time.Time
	DeleteHeldUntil   *time.Time // the erasure is due but waits for moderators, at most until then
	BannedAt          *time.Time
	BanReason         string
	Trusted           bool // the mark; read it with DB.Trusted
	TrustedDue        *time.Time
	MarkOptOut        bool       // the person objects to the mark
	DeleteAt          *time.Time // the person asked to erase the account; hidden until then
}

// TelegramProfile is what a sign-in learns about a user. Username and photo
// URL are refreshed on every sign-in; the display name only while the user
// has not chosen their own; Language only seeds a new account.
type TelegramProfile struct {
	TgID        int64
	Username    *string
	DisplayName string
	PhotoURL    *string
	Language    string
	NameCustom  bool // the name was chosen (dev identities)
}

// UpsertTelegramUser creates the user on first sign-in or refreshes the
// Telegram profile fields, keeping the user's own settings.
func (db *DB) UpsertTelegramUser(ctx context.Context, p TelegramProfile) (User, error) {
	var u User
	err := db.Gorm.WithContext(ctx).Raw(`
		INSERT INTO users (tg_id, tg_username, display_name, name_custom, tg_photo_url, language)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (tg_id) DO UPDATE SET
			tg_username  = EXCLUDED.tg_username,
			display_name = CASE WHEN users.name_custom AND NOT EXCLUDED.name_custom THEN users.display_name ELSE EXCLUDED.display_name END,
			name_custom  = users.name_custom OR EXCLUDED.name_custom,
			tg_photo_url = EXCLUDED.tg_photo_url
		RETURNING *`,
		p.TgID, p.Username, p.DisplayName, p.NameCustom, p.PhotoURL, p.Language,
	).Scan(&u).Error
	if err != nil {
		return User{}, fmt.Errorf("upsert user: %w", err)
	}
	return u, nil
}

// UserByID returns a user or ErrNotFound.
func (db *DB) UserByID(ctx context.Context, id int64) (User, error) {
	var u User
	err := db.Gorm.WithContext(ctx).Take(&u, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("get user: %w", err)
	}
	return u, nil
}

// UserSettings is a partial update of the user's own settings; nil fields
// are left unchanged. Setting DisplayName marks the name as custom.
type UserSettings struct {
	PreferredCurrency *string
	Language          *string
	DisplayName       *string
	AvatarConsent     *bool
	MarkOptOut        *bool
	AvatarKey         **string // set to update; *AvatarKey == nil clears it
}

// UpdateUserSettings applies s and returns the updated user.
func (db *DB) UpdateUserSettings(ctx context.Context, id int64, s UserSettings) (User, error) {
	updates := map[string]any{}
	if s.PreferredCurrency != nil {
		updates["preferred_currency"] = *s.PreferredCurrency
	}
	if s.Language != nil {
		updates["language"] = *s.Language
	}
	if s.DisplayName != nil {
		updates["display_name"] = *s.DisplayName
		updates["name_custom"] = true
	}
	if s.MarkOptOut != nil {
		updates["mark_opt_out"] = *s.MarkOptOut
	}
	if s.AvatarConsent != nil {
		updates["avatar_consent"] = *s.AvatarConsent
	}
	if s.AvatarKey != nil {
		updates["avatar_key"] = *s.AvatarKey
	}
	if len(updates) > 0 {
		res := db.Gorm.WithContext(ctx).Model(&User{}).Where("id = ?", id).Updates(updates)
		if res.Error != nil {
			return User{}, fmt.Errorf("update user settings: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			return User{}, ErrNotFound
		}
	}
	return db.UserByID(ctx, id)
}
