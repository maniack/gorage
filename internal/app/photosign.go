package app

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/url"
	"strconv"
	"time"
)

// Photo sizes served by GET /photos/{id}/{size}.
const (
	SizeThumb = "thumb"
	SizeFull  = "full"
)

// photoURLWindow is how long a signed photo URL stays valid at least. Expiry
// is rounded up to the next window so a viewer gets the same URL for a while
// and the browser cache works.
const photoURLWindow = time.Hour

// PhotoSigner issues and checks signed photo URLs. An <img> cannot send the
// bearer token, so the listing response carries per-viewer URLs signed with
// a server secret; the photo handler then re-checks listing visibility for
// that viewer (DESIGN §10.4), so revoking access takes effect immediately.
type PhotoSigner struct {
	secret []byte
}

func NewPhotoSigner(secret []byte) PhotoSigner { return PhotoSigner{secret: secret} }

func (s PhotoSigner) mac(photoID int64, size string, viewer, exp int64) string {
	m := hmac.New(sha256.New, s.secret)
	fmt.Fprintf(m, "%d|%s|%d|%d", photoID, size, viewer, exp)
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil)[:16])
}

// URL returns the signed path for viewer, valid for one to two windows.
func (s PhotoSigner) URL(photoID int64, size string, viewer int64, now time.Time) string {
	exp := now.Truncate(photoURLWindow).Add(2 * photoURLWindow).Unix()
	q := url.Values{"u": {strconv.FormatInt(viewer, 10)}, "e": {strconv.FormatInt(exp, 10)}, "s": {s.mac(photoID, size, viewer, exp)}}
	return fmt.Sprintf("/api/v1/photos/%d/%s?%s", photoID, size, q.Encode())
}

// AvatarURL returns the signed path of a user's avatar for viewer.
func (s PhotoSigner) AvatarURL(userID, viewer int64, now time.Time) string {
	exp := now.Truncate(photoURLWindow).Add(2 * photoURLWindow).Unix()
	q := url.Values{"u": {strconv.FormatInt(viewer, 10)}, "e": {strconv.FormatInt(exp, 10)}, "s": {s.mac(userID, sizeAvatar, viewer, exp)}}
	return fmt.Sprintf("/api/v1/avatars/%d?%s", userID, q.Encode())
}

// sizeAvatar keeps avatar signatures distinct from photo signatures.
const sizeAvatar = "avatar"

// Verify checks a signed request and returns the viewer and the expiry.
func (s PhotoSigner) Verify(photoID int64, size string, q url.Values, now time.Time) (viewer int64, exp time.Time, ok bool) {
	viewer, err1 := strconv.ParseInt(q.Get("u"), 10, 64)
	e, err2 := strconv.ParseInt(q.Get("e"), 10, 64)
	if err1 != nil || err2 != nil || viewer <= 0 {
		return 0, time.Time{}, false
	}
	if !hmac.Equal([]byte(s.mac(photoID, size, viewer, e)), []byte(q.Get("s"))) {
		return 0, time.Time{}, false
	}
	exp = time.Unix(e, 0)
	if !now.Before(exp) {
		return 0, time.Time{}, false
	}
	return viewer, exp, true
}
