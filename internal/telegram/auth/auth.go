// Package auth verifies Telegram sign-in payloads (DESIGN §5): Login Widget
// data and Mini App initData. Both are HMAC-SHA256 over a data-check string
// of the sorted key=value pairs (all fields except hash), joined by "\n".
package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

var (
	// ErrInvalid covers a missing or wrong hash and malformed payloads.
	ErrInvalid = errors.New("telegram auth: invalid payload")
	// ErrExpired means auth_date is older than the TTL or in the future.
	ErrExpired = errors.New("telegram auth: payload expired")
)

// clockSkew tolerates an auth_date slightly ahead of our clock.
const clockSkew = time.Minute

// User is the verified Telegram identity.
type User struct {
	ID           int64
	FirstName    string
	LastName     string
	Username     string
	PhotoURL     string
	LanguageCode string // Mini App only; the Login Widget does not send it
}

// VerifyWidget checks Login Widget fields with secret = SHA256(botToken).
func VerifyWidget(fields map[string]string, botToken string, ttl time.Duration, now time.Time) (User, error) {
	secret := sha256.Sum256([]byte(botToken))
	if err := verify(fields, secret[:], ttl, now); err != nil {
		return User{}, err
	}
	id, err := strconv.ParseInt(fields["id"], 10, 64)
	if err != nil || id <= 0 {
		return User{}, fmt.Errorf("%w: id", ErrInvalid)
	}
	return User{
		ID:        id,
		FirstName: fields["first_name"],
		LastName:  fields["last_name"],
		Username:  fields["username"],
		PhotoURL:  fields["photo_url"],
	}, nil
}

// VerifyWebApp checks Mini App initData (the raw query string) with
// secret = HMAC_SHA256(key="WebAppData", botToken).
func VerifyWebApp(initData, botToken string, ttl time.Duration, now time.Time) (User, error) {
	q, err := url.ParseQuery(initData)
	if err != nil {
		return User{}, fmt.Errorf("%w: query", ErrInvalid)
	}
	fields := make(map[string]string, len(q))
	for k, v := range q {
		if len(v) != 1 {
			return User{}, fmt.Errorf("%w: repeated field", ErrInvalid)
		}
		fields[k] = v[0]
	}
	mac := hmac.New(sha256.New, []byte("WebAppData"))
	mac.Write([]byte(botToken))
	if err := verify(fields, mac.Sum(nil), ttl, now); err != nil {
		return User{}, err
	}
	var u struct {
		ID           int64  `json:"id"`
		FirstName    string `json:"first_name"`
		LastName     string `json:"last_name"`
		Username     string `json:"username"`
		PhotoURL     string `json:"photo_url"`
		LanguageCode string `json:"language_code"`
	}
	if err := json.Unmarshal([]byte(fields["user"]), &u); err != nil || u.ID <= 0 {
		return User{}, fmt.Errorf("%w: user", ErrInvalid)
	}
	return User{
		ID:           u.ID,
		FirstName:    u.FirstName,
		LastName:     u.LastName,
		Username:     u.Username,
		PhotoURL:     u.PhotoURL,
		LanguageCode: u.LanguageCode,
	}, nil
}

func verify(fields map[string]string, secret []byte, ttl time.Duration, now time.Time) error {
	got, err := hex.DecodeString(fields["hash"])
	if err != nil || len(got) != sha256.Size {
		return fmt.Errorf("%w: hash", ErrInvalid)
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(DataCheckString(fields)))
	if !hmac.Equal(mac.Sum(nil), got) {
		return fmt.Errorf("%w: signature mismatch", ErrInvalid)
	}
	// Freshness is checked only after the signature: an unsigned auth_date
	// is meaningless.
	sec, err := strconv.ParseInt(fields["auth_date"], 10, 64)
	if err != nil {
		return fmt.Errorf("%w: auth_date", ErrInvalid)
	}
	authDate := time.Unix(sec, 0)
	if now.Sub(authDate) > ttl || authDate.Sub(now) > clockSkew {
		return ErrExpired
	}
	return nil
}

// DataCheckString builds the signed string: every field except hash, sorted
// by key, as key=value lines.
func DataCheckString(fields map[string]string) string {
	keys := make([]string, 0, len(fields))
	for k := range fields {
		if k != "hash" {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(fields[k])
	}
	return b.String()
}
