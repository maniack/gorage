package app

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestPhotoSigner(t *testing.T) {
	s := NewPhotoSigner([]byte("0123456789abcdef0123456789abcdef"))
	now := time.Date(2026, 12, 20, 10, 15, 0, 0, time.UTC)
	raw := s.URL(42, SizeThumb, 7, now)
	if !strings.HasPrefix(raw, "/api/v1/photos/42/thumb?") {
		t.Fatalf("url %s", raw)
	}
	if again := s.URL(42, SizeThumb, 7, now.Add(30*time.Minute)); again != raw {
		t.Error("URLs within one window must be identical (browser cache)")
	}
	u, _ := url.Parse(raw)
	q := u.Query()

	viewer, exp, ok := s.Verify(42, SizeThumb, q, now)
	if !ok || viewer != 7 || !exp.Equal(time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)) {
		t.Fatalf("verify: %v %v %v", viewer, exp, ok)
	}
	tamper := func(k, v string) url.Values {
		c := url.Values{}
		for key, vals := range q {
			c[key] = append([]string(nil), vals...)
		}
		c.Set(k, v)
		return c
	}
	for name, tc := range map[string]struct {
		id   int64
		size string
		q    url.Values
		at   time.Time
	}{
		"other photo":    {43, SizeThumb, q, now},
		"other size":     {42, SizeFull, q, now},
		"other viewer":   {42, SizeThumb, tamper("u", "8"), now},
		"later expiry":   {42, SizeThumb, tamper("e", "9999999999"), now},
		"bad signature":  {42, SizeThumb, tamper("s", "AAAAAAAAAAAAAAAAAAAAAA"), now},
		"expired":        {42, SizeThumb, q, now.Add(2 * time.Hour)},
		"missing params": {42, SizeThumb, url.Values{}, now},
	} {
		if _, _, ok := s.Verify(tc.id, tc.size, tc.q, tc.at); ok {
			t.Errorf("%s: verified", name)
		}
	}
	other := NewPhotoSigner([]byte("another secret, another instance"))
	if _, _, ok := other.Verify(42, SizeThumb, q, now); ok {
		t.Error("a different secret verified the URL")
	}
}
