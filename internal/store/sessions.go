package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// Session mirrors the sessions table. Only the SHA-256 of the token is stored.
type Session struct {
	ID         int64
	UserID     int64
	TokenHash  []byte
	CreatedAt  time.Time
	ExpiresAt  time.Time
	LastSeenAt time.Time
}

// CreateSession stores a new session.
func (db *DB) CreateSession(ctx context.Context, userID int64, tokenHash []byte, now, expiresAt time.Time) (Session, error) {
	s := Session{UserID: userID, TokenHash: tokenHash, CreatedAt: now, ExpiresAt: expiresAt, LastSeenAt: now}
	if err := db.Gorm.WithContext(ctx).Create(&s).Error; err != nil {
		return Session{}, fmt.Errorf("create session: %w", err)
	}
	return s, nil
}

// SessionUser returns the live (unexpired) session for a token hash and its
// user, or ErrNotFound.
func (db *DB) SessionUser(ctx context.Context, tokenHash []byte, now time.Time) (Session, User, error) {
	var s Session
	err := db.Gorm.WithContext(ctx).Where("token_hash = ? AND expires_at > ?", tokenHash, now).Take(&s).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Session{}, User{}, ErrNotFound
	}
	if err != nil {
		return Session{}, User{}, fmt.Errorf("get session: %w", err)
	}
	u, err := db.UserByID(ctx, s.UserID)
	if err != nil {
		return Session{}, User{}, err
	}
	return s, u, nil
}

// TouchSession bumps last_seen_at unless it was bumped within minInterval,
// so an active client does not cause a write on every request.
func (db *DB) TouchSession(ctx context.Context, id int64, now time.Time, minInterval time.Duration) error {
	err := db.Gorm.WithContext(ctx).Model(&Session{}).
		Where("id = ? AND last_seen_at < ?", id, now.Add(-minInterval)).
		Update("last_seen_at", now).Error
	if err != nil {
		return fmt.Errorf("touch session: %w", err)
	}
	return nil
}

// DeleteSession removes the session with the given token hash, if any.
func (db *DB) DeleteSession(ctx context.Context, tokenHash []byte) error {
	if err := db.Gorm.WithContext(ctx).Where("token_hash = ?", tokenHash).Delete(&Session{}).Error; err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}
