package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/maniack/gorage/internal/devmode"
	"github.com/maniack/gorage/internal/money"
	"github.com/maniack/gorage/internal/store"
	tgauth "github.com/maniack/gorage/internal/telegram/auth"
)

const (
	// SessionTTL is the lifetime of a session token (DESIGN §5).
	SessionTTL = 30 * 24 * time.Hour
	// lastSeenInterval limits last_seen_at writes to one per hour per session.
	lastSeenInterval = time.Hour
)

// Languages supported by the UI and bot templates.
var Languages = []string{"ru", "en"}

// AuthConfig configures Auth.
type AuthConfig struct {
	BotToken    string        // empty disables Telegram sign-in
	AuthDateTTL time.Duration // max age of Telegram auth_date
	AdminTgIDs  []int64
	DevUsers    devmode.Users // nil disables dev sign-in
}

// Auth signs users in and resolves session tokens.
type Auth struct {
	db  *store.DB
	cfg AuthConfig
	now func() time.Time
}

func NewAuth(db *store.DB, cfg AuthConfig) *Auth {
	return &Auth{db: db, cfg: cfg, now: func() time.Time { return time.Now().UTC() }}
}

// SetClock replaces the clock; for tests.
func (a *Auth) SetClock(now func() time.Time) { a.now = now }

// Principal is the authenticated caller.
type Principal struct {
	User    store.User
	IsAdmin bool
}

// SignedIn is the result of a sign-in: the bearer token is returned to the
// client once and never stored.
type SignedIn struct {
	Token     string
	ExpiresAt time.Time
	Principal Principal
}

// SignInWidget verifies Login Widget fields. fallbackLanguage seeds the
// language of a new account (the widget does not send one).
func (a *Auth) SignInWidget(ctx context.Context, fields map[string]string, fallbackLanguage string) (SignedIn, error) {
	if a.cfg.BotToken == "" {
		return SignedIn{}, ErrDisabled
	}
	u, err := tgauth.VerifyWidget(fields, a.cfg.BotToken, a.cfg.AuthDateTTL, a.now())
	if err != nil {
		return SignedIn{}, fmt.Errorf("%w: %w", ErrUnauthorized, err)
	}
	return a.signInTelegram(ctx, u, fallbackLanguage)
}

// SignInWebApp verifies Mini App initData.
func (a *Auth) SignInWebApp(ctx context.Context, initData, fallbackLanguage string) (SignedIn, error) {
	if a.cfg.BotToken == "" {
		return SignedIn{}, ErrDisabled
	}
	u, err := tgauth.VerifyWebApp(initData, a.cfg.BotToken, a.cfg.AuthDateTTL, a.now())
	if err != nil {
		return SignedIn{}, fmt.Errorf("%w: %w", ErrUnauthorized, err)
	}
	return a.signInTelegram(ctx, u, fallbackLanguage)
}

func (a *Auth) signInTelegram(ctx context.Context, u tgauth.User, fallbackLanguage string) (SignedIn, error) {
	lang := LanguageFromTag(u.LanguageCode)
	if u.LanguageCode == "" {
		lang = LanguageFromTag(fallbackLanguage)
	}
	return a.signIn(ctx, store.TelegramProfile{
		TgID:        u.ID,
		Username:    optional(u.Username),
		DisplayName: displayName(u),
		PhotoURL:    optional(u.PhotoURL),
		Language:    lang,
	})
}

// DevSignInEnabled reports whether dev sign-in is available.
func (a *Auth) DevSignInEnabled() bool { return a.cfg.DevUsers != nil }

// DevUsers lists the identities available for dev sign-in.
func (a *Auth) DevUsers() (devmode.Users, error) {
	if !a.DevSignInEnabled() {
		return nil, ErrDisabled
	}
	return a.cfg.DevUsers, nil
}

// SignInDev signs in as a user from the dev users file.
func (a *Auth) SignInDev(ctx context.Context, tgID int64) (SignedIn, error) {
	if !a.DevSignInEnabled() {
		return SignedIn{}, ErrDisabled
	}
	du, ok := a.cfg.DevUsers.Find(tgID)
	if !ok {
		return SignedIn{}, ErrNotFound
	}
	return a.signIn(ctx, store.TelegramProfile{
		TgID:        du.TgID,
		Username:    optional(du.Username),
		DisplayName: du.DisplayName,
		Language:    du.Language,
		NameCustom:  true, // dev identities have chosen names
	})
}

func (a *Auth) signIn(ctx context.Context, p store.TelegramProfile) (SignedIn, error) {
	if banned, err := a.db.ErasedWhileBanned(ctx, p.TgID, nil); err != nil {
		return SignedIn{}, err
	} else if banned {
		return SignedIn{}, ErrBanned
	}
	user, err := a.db.UpsertTelegramUser(ctx, p)
	if err != nil {
		return SignedIn{}, err
	}
	var raw [32]byte
	_, _ = rand.Read(raw[:]) // crypto/rand.Read never returns an error
	token := base64.RawURLEncoding.EncodeToString(raw[:])
	now := a.now()
	s, err := a.db.CreateSession(ctx, user.ID, hashToken(token), now, now.Add(SessionTTL))
	if err != nil {
		return SignedIn{}, err
	}
	return SignedIn{Token: token, ExpiresAt: s.ExpiresAt, Principal: a.principal(user)}, nil
}

// Authenticate resolves a bearer token. Unknown and expired tokens are
// ErrUnauthorized. The caller must turn away those who may not act: banned
// people, who can still get their data, and those whose account is closing.
func (a *Auth) Authenticate(ctx context.Context, token string) (Principal, error) {
	if token == "" {
		return Principal{}, ErrUnauthorized
	}
	now := a.now()
	s, user, err := a.db.SessionUser(ctx, hashToken(token), now)
	if errors.Is(err, store.ErrNotFound) {
		return Principal{}, ErrUnauthorized
	}
	if err != nil {
		return Principal{}, err
	}
	// Skip the write in the common case; the conditional UPDATE still guards
	// against concurrent requests bumping it twice.
	if now.Sub(s.LastSeenAt) >= lastSeenInterval {
		if err := a.db.TouchSession(ctx, s.ID, now, lastSeenInterval); err != nil {
			return Principal{}, err
		}
	}
	return a.principal(user), nil
}

// SignOut deletes the session of token.
func (a *Auth) SignOut(ctx context.Context, token string) error {
	return a.db.DeleteSession(ctx, hashToken(token))
}

// MePatch is a partial update of the caller's settings.
type MePatch struct {
	PreferredCurrency *string
	Language          *string
	DisplayName       *string
	MarkOptOut        *bool // no "experienced member" mark, please
}

// UpdateMe validates and applies p.
func (a *Auth) UpdateMe(ctx context.Context, userID int64, p MePatch) (Principal, error) {
	if p.PreferredCurrency != nil && !money.IsCurrency(*p.PreferredCurrency) {
		return Principal{}, invalid("preferred_currency", "unknown currency code")
	}
	if p.Language != nil && !slices.Contains(Languages, *p.Language) {
		return Principal{}, invalid("language", "must be one of: "+strings.Join(Languages, ", "))
	}
	if p.DisplayName != nil {
		name := strings.Join(strings.Fields(*p.DisplayName), " ")
		if n := utf8.RuneCountInString(name); n < 1 || n > 40 {
			return Principal{}, invalid("display_name", "1–40 characters")
		}
		p.DisplayName = &name
	}
	user, err := a.db.UpdateUserSettings(ctx, userID, store.UserSettings{PreferredCurrency: p.PreferredCurrency, Language: p.Language, DisplayName: p.DisplayName, MarkOptOut: p.MarkOptOut})
	if errors.Is(err, store.ErrNotFound) {
		return Principal{}, ErrNotFound
	}
	if err != nil {
		return Principal{}, err
	}
	return a.principal(user), nil
}

func (a *Auth) principal(u store.User) Principal {
	return Principal{User: u, IsAdmin: slices.Contains(a.cfg.AdminTgIDs, u.TgID)}
}

func hashToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// LanguageFromTag maps a BCP 47 tag (Telegram language_code or
// Accept-Language) to a supported language; anything else is English.
func LanguageFromTag(tag string) string {
	base, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(tag)), "-")
	if slices.Contains(Languages, base) {
		return base
	}
	return "en"
}

// displayName is the default in-app name: the first name and the initial of
// the last one ("Anna K."), so that the full Telegram name — which finds the
// account in Telegram search — is not spread around (DESIGN §2).
func displayName(u tgauth.User) string {
	first := strings.TrimSpace(u.FirstName)
	last := []rune(strings.TrimSpace(u.LastName))
	switch {
	case first != "" && len(last) > 0:
		return truncate(first, 40) + " " + string(last[0]) + "."
	case first != "":
		return truncate(first, 40)
	case len(last) > 0:
		return truncate(string(last), 40)
	}
	return "User " + strconv.FormatInt(u.ID%10000, 10)
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
