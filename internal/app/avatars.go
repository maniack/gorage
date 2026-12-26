package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/maniack/gorage/internal/media"
	"github.com/maniack/gorage/internal/store"
)

// Avatars handles opt-in profile photos (DESIGN §2): with consent the
// server copies the Telegram photo and serves the copy behind signed URLs and
// the identity predicate; clients never receive a Telegram URL.
type Avatars struct {
	db      *store.DB
	blobs   *media.Store
	signer  PhotoSigner
	client  *http.Client
	allowed func(string) bool
	logger  *slog.Logger
	now     func() time.Time
}

// telegramPhoto: only Telegram's own profile photo URLs are fetched (the URL
// comes from a signed Telegram payload, but the check also prevents SSRF).
func telegramPhoto(u string) bool {
	parsed, err := url.Parse(u)
	return err == nil && parsed.Scheme == "https" && parsed.Host == "t.me" && !strings.HasSuffix(strings.ToLower(parsed.Path), ".svg")
}

// HasTelegramPhoto reports whether Telegram gave us a real photo of the user.
// For people without a photo, or with one hidden by their privacy settings,
// Mini Apps get an SVG placeholder with initials instead of no URL.
func HasTelegramPhoto(u store.User) bool { return u.TgPhotoURL != nil && telegramPhoto(*u.TgPhotoURL) }

func NewAvatars(db *store.DB, blobs *media.Store, signer PhotoSigner, logger *slog.Logger) *Avatars {
	client := &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 3 || !strings.HasSuffix(req.URL.Hostname(), "t.me") && !strings.HasSuffix(req.URL.Hostname(), "telegram.org") {
				return errors.New("redirect outside Telegram")
			}
			return nil
		},
	}
	return &Avatars{db: db, blobs: blobs, signer: signer, client: client, allowed: telegramPhoto, logger: logger,
		now: func() time.Time { return time.Now().UTC() }}
}

// SetFetcher replaces the HTTP client and the URL check; for tests.
func (s *Avatars) SetFetcher(client *http.Client, allowed func(string) bool) {
	s.client, s.allowed = client, allowed
}

// URL is the signed avatar URL for viewer, or nil without consent or copy.
// Callers decide identity visibility first.
func (s *Avatars) URL(userID int64, key *string, consent bool, viewer int64) *string {
	if !consent || key == nil {
		return nil
	}
	u := s.signer.AvatarURL(userID, viewer, s.now())
	return &u
}

// SetConsent turns the caller's avatar on (copying their Telegram photo) or
// off (deleting the copy).
func (s *Avatars) SetConsent(ctx context.Context, p Principal, on bool) (store.User, error) {
	u := p.User
	if !on {
		if u.AvatarKey != nil {
			if err := s.blobs.Delete(ctx, *u.AvatarKey); err != nil {
				s.logger.WarnContext(ctx, "avatar blob not deleted", "error", err)
			}
		}
		off, none := false, (*string)(nil)
		return s.db.UpdateUserSettings(ctx, u.ID, store.UserSettings{AvatarConsent: &off, AvatarKey: &none})
	}
	if u.TgPhotoURL == nil || !s.allowed(*u.TgPhotoURL) {
		return store.User{}, invalid("avatar_consent", "there is no Telegram profile photo to show")
	}
	img, err := s.fetch(ctx, *u.TgPhotoURL)
	if err != nil {
		cause := err
		var ue *url.Error
		if errors.As(err, &ue) {
			cause = ue.Err // without the photo's URL
		}
		s.logger.WarnContext(ctx, "telegram photo not loaded", "user", u.ID, "error", cause)
		if errors.Is(err, errNoPhoto) {
			// Forget the link, so the profile says there is no photo. The next
			// sign-in brings a new one.
			if err := s.db.ForgetTelegramPhoto(ctx, u.ID, *u.TgPhotoURL); err != nil {
				return store.User{}, err
			}
			return store.User{}, invalid("avatar_consent", "there is no Telegram profile photo to show")
		}
		return store.User{}, invalid("avatar_consent", "the Telegram photo could not be loaded")
	}
	var rnd [8]byte
	_, _ = rand.Read(rnd[:]) // crypto/rand.Read never returns an error
	key := fmt.Sprintf("avatars/%d/%s.jpg", u.ID, hex.EncodeToString(rnd[:]))
	if err := s.blobs.Put(ctx, key, img.Thumb); err != nil {
		return store.User{}, err
	}
	yes, newKey := true, &key
	updated, err := s.db.UpdateUserSettings(ctx, u.ID, store.UserSettings{AvatarConsent: &yes, AvatarKey: &newKey})
	if err != nil {
		_ = s.blobs.Delete(context.WithoutCancel(ctx), key)
		return store.User{}, err
	}
	if u.AvatarKey != nil {
		if err := s.blobs.Delete(ctx, *u.AvatarKey); err != nil {
			s.logger.WarnContext(ctx, "old avatar blob not deleted", "error", err)
		}
	}
	return updated, nil
}

// errNoPhoto: Telegram answered, and there is no photo behind the link. The
// Login Widget sends such links for photos hidden by the privacy settings.
var errNoPhoto = errors.New("no photo behind the link")

func (s *Avatars) fetch(ctx context.Context, src string) (media.Photo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
	if err != nil {
		return media.Photo{}, err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return media.Photo{}, fmt.Errorf("fetch avatar: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
		return media.Photo{}, fmt.Errorf("fetch avatar: status %d: %w", resp.StatusCode, errNoPhoto)
	}
	if resp.StatusCode != http.StatusOK {
		return media.Photo{}, fmt.Errorf("fetch avatar: status %d", resp.StatusCode)
	}
	return media.Process(io.LimitReader(resp.Body, media.MaxUploadBytes+1))
}

// Open serves an avatar to the signed viewer if they may see the identity.
// Every failure is ErrNotFound.
func (s *Avatars) Open(ctx context.Context, userID int64, q url.Values) (ServedPhoto, error) {
	viewer, exp, ok := s.signer.Verify(userID, sizeAvatar, q, s.now())
	if !ok {
		return ServedPhoto{}, ErrNotFound
	}
	u, err := s.db.UserByID(ctx, userID)
	if errors.Is(err, store.ErrNotFound) || (err == nil && (!u.AvatarConsent || u.AvatarKey == nil || u.BannedAt != nil)) {
		return ServedPhoto{}, ErrNotFound
	}
	if err != nil {
		return ServedPhoto{}, err
	}
	if visible, err := s.db.IdentityVisible(ctx, viewer, userID); err != nil {
		return ServedPhoto{}, err
	} else if !visible {
		return ServedPhoto{}, ErrNotFound
	}
	body, n, err := s.blobs.Open(ctx, *u.AvatarKey)
	if errors.Is(err, media.ErrNotFound) {
		return ServedPhoto{}, ErrNotFound
	}
	if err != nil {
		return ServedPhoto{}, err
	}
	return ServedPhoto{Body: body, Size: n, Expires: exp, ETag: `"` + strings.TrimPrefix(*u.AvatarKey, "avatars/") + `"`}, nil
}
