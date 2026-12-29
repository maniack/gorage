package api

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/maniack/gorage/internal/app"
	"github.com/maniack/gorage/internal/store"
)

type principalKey struct{}

// principal returns the authenticated caller; only valid behind requireUser.
func principal(ctx context.Context) app.Principal {
	p, _ := ctx.Value(principalKey{}).(app.Principal)
	return p
}

func bearerToken(r *http.Request) string {
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(token)
}

// optionalUser authenticates when a token is sent and passes anonymous
// requests through; an invalid token is still rejected so a client notices.
func (h *handlers) optionalUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if bearerToken(r) == "" {
			next.ServeHTTP(w, r)
			return
		}
		h.requireUser(next).ServeHTTP(w, r)
	})
}

// optionalPrincipal returns the caller behind optionalUser, or nil.
func optionalPrincipal(ctx context.Context) *app.Principal {
	p, ok := ctx.Value(principalKey{}).(app.Principal)
	if !ok {
		return nil
	}
	return &p
}

// readLimit rate-limits reads of other members' data (DESIGN §2): a crawl
// gets 429 long before it has the whole community. Admins are exempt.
func (h *handlers) readLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := principal(r.Context())
		if h.guard != nil && !p.IsAdmin {
			if ok, wait := h.guard.Allow(p.User.ID); !ok {
				w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
				writeError(w, r, http.StatusTooManyRequests, CodeRateLimited, "too many requests, slow down")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// requireUser also turns away banned people, and those whose account waits to
// be erased: it is hidden from others, so it must not act either.
func (h *handlers) requireUser(next http.Handler) http.Handler {
	return h.requireAccount(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if principal(r.Context()).User.BannedAt != nil {
			writeAppError(w, r, h.logger, app.ErrBanned)
			return
		}
		if principal(r.Context()).User.DeleteAt != nil {
			writeError(w, r, http.StatusForbidden, CodeAccountClosing, "the account is about to be deleted")
			return
		}
		next.ServeHTTP(w, r)
	}))
}

// requireAccount is for what everybody may do with their own account.
func (h *handlers) requireAccount(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, err := h.auth.Authenticate(r.Context(), bearerToken(r))
		if err != nil {
			writeAppError(w, r, h.logger, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalKey{}, p)))
	})
}

// userJSON is the caller's own view of their account (GET /me).
type userJSON struct {
	ID                int64      `json:"id"`
	TgID              int64      `json:"tg_id"`
	TgUsername        *string    `json:"tg_username"`
	DisplayName       string     `json:"display_name"`
	NameCustom        bool       `json:"name_custom"`
	AvatarURL         *string    `json:"avatar_url"`
	AvatarConsent     bool       `json:"avatar_consent"`
	HasTelegramPhoto  bool       `json:"has_telegram_photo"`
	PreferredCurrency *string    `json:"preferred_currency"`
	Language          string     `json:"language"`
	MarkOptOut        bool       `json:"mark_opt_out"` // says nothing about whether there was a mark
	BotStarted        bool       `json:"bot_started"`
	IsAdmin           bool       `json:"is_admin"`
	CreatedAt         time.Time  `json:"created_at"`
	DeleteAt          *time.Time `json:"delete_at,omitempty"`         // the account waits to be erased
	DeleteHeldUntil   *time.Time `json:"delete_held_until,omitempty"` // put off by an unresolved report
	DeleteLatestAt    *time.Time `json:"delete_latest_at,omitempty"`  // there are unresolved reports: they can put it off until then
	Banned            *banJSON   `json:"banned,omitempty"`            // only the account itself can be used
}

type banJSON struct {
	Reason string    `json:"reason"`
	Since  time.Time `json:"since"`
}

func (h *handlers) meJSON(p app.Principal) userJSON {
	u := p.User
	if u.DeleteAt != nil {
		at := u.DeleteAt.UTC()
		u.DeleteAt = &at
	}
	var avatar *string
	if h.avatars != nil {
		avatar = h.avatars.URL(u.ID, u.AvatarKey, u.AvatarConsent, u.ID)
	}
	var ban *banJSON
	if u.BannedAt != nil {
		ban = &banJSON{Reason: u.BanReason, Since: u.BannedAt.UTC()}
	}
	return userJSON{
		Banned: ban,
		ID:     u.ID, TgID: u.TgID, TgUsername: u.TgUsername, DisplayName: u.DisplayName, NameCustom: u.NameCustom,
		AvatarURL: avatar, AvatarConsent: u.AvatarConsent, HasTelegramPhoto: app.HasTelegramPhoto(u),
		PreferredCurrency: trimCurrency(u.PreferredCurrency), Language: u.Language, BotStarted: u.BotStarted, MarkOptOut: u.MarkOptOut,
		IsAdmin: p.IsAdmin, CreatedAt: u.CreatedAt.UTC(), DeleteAt: u.DeleteAt, DeleteHeldUntil: utcPtr(u.DeleteHeldUntil),
	}
}

// trimCurrency undoes char(3) padding defensively; codes are always 3 letters.
func trimCurrency(c *string) *string {
	if c == nil {
		return nil
	}
	s := strings.TrimSpace(*c)
	return &s
}

type sessionJSON struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
	User      userJSON  `json:"user"`
}

func (h *handlers) writeSession(w http.ResponseWriter, r *http.Request, s app.SignedIn, err error) {
	if err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, r, http.StatusOK, sessionJSON{Token: s.Token, ExpiresAt: s.ExpiresAt.UTC(), User: h.meJSON(s.Principal)})
}

// acceptLanguage picks the first supported language from Accept-Language;
// it only seeds a new account's language.
func acceptLanguage(r *http.Request) string {
	for part := range strings.SplitSeq(r.Header.Get("Accept-Language"), ",") {
		tag, _, _ := strings.Cut(part, ";")
		base, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(tag)), "-")
		if slices.Contains(app.Languages, base) {
			return base
		}
	}
	return "en"
}

// POST /auth/telegram/widget: the Login Widget callback object as is.
func (h *handlers) signInWidget(w http.ResponseWriter, r *http.Request) {
	var raw map[string]json.RawMessage
	if !decodeJSON(w, r, &raw) {
		return
	}
	fields := make(map[string]string, len(raw))
	for k, v := range raw {
		// The widget sends strings and integers; the signature covers their
		// textual form, so numbers keep their exact literal.
		var s string
		if err := json.Unmarshal(v, &s); err == nil {
			fields[k] = s
			continue
		}
		var n json.Number
		if err := json.Unmarshal(v, &n); err == nil {
			fields[k] = n.String()
			continue
		}
		writeError(w, r, http.StatusBadRequest, CodeInvalidRequest, "field "+k+" must be a string or a number")
		return
	}
	s, err := h.auth.SignInWidget(r.Context(), fields, acceptLanguage(r))
	h.writeSession(w, r, s, err)
}

// POST /auth/telegram/webapp: {"init_data": "<Telegram.WebApp.initData>"}.
func (h *handlers) signInWebApp(w http.ResponseWriter, r *http.Request) {
	var body struct {
		InitData string `json:"init_data"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	s, err := h.auth.SignInWebApp(r.Context(), body.InitData, acceptLanguage(r))
	h.writeSession(w, r, s, err)
}

// POST /auth/dev: {"tg_id": 100001}; registered only with --dev.
func (h *handlers) signInDev(w http.ResponseWriter, r *http.Request) {
	var body struct {
		TgID int64 `json:"tg_id"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	s, err := h.auth.SignInDev(r.Context(), body.TgID)
	h.writeSession(w, r, s, err)
}

// GET /dev/users; registered only with --dev.
func (h *handlers) devUsers(w http.ResponseWriter, r *http.Request) {
	us, err := h.auth.DevUsers()
	if err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	writeJSON(w, r, http.StatusOK, map[string]any{"users": us})
}

// DELETE /auth/session
func (h *handlers) signOut(w http.ResponseWriter, r *http.Request) {
	if err := h.auth.SignOut(r.Context(), bearerToken(r)); err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GET /me
func (h *handlers) getMe(w http.ResponseWriter, r *http.Request) {
	h.respondMe(w, r, principal(r.Context()).User, nil)
}

// PATCH /me: {"preferred_currency"?, "language"?, "display_name"?, "avatar_consent"?, "mark_opt_out"?}
func (h *handlers) patchMe(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PreferredCurrency *string `json:"preferred_currency"`
		Language          *string `json:"language"`
		DisplayName       *string `json:"display_name"`
		AvatarConsent     *bool   `json:"avatar_consent"`
		MarkOptOut        *bool   `json:"mark_opt_out"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	caller := principal(r.Context())
	p, err := h.auth.UpdateMe(r.Context(), caller.User.ID, app.MePatch{
		PreferredCurrency: body.PreferredCurrency,
		Language:          body.Language,
		DisplayName:       body.DisplayName,
		MarkOptOut:        body.MarkOptOut,
	})
	if err == nil && body.AvatarConsent != nil && h.avatars != nil {
		var u store.User
		if u, err = h.avatars.SetConsent(r.Context(), p, *body.AvatarConsent); err == nil {
			p.User = u
		}
	}
	if err != nil {
		writeAppError(w, r, h.logger, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, r, http.StatusOK, h.meJSON(p))
}
