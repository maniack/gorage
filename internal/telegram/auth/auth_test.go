package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"maps"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

const (
	botToken   = "123456:TEST-fake-bot-token"
	otherToken = "654321:another-bot"
	ttl        = 24 * time.Hour
)

var now = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

func ts(t time.Time) string { return strconv.FormatInt(t.Unix(), 10) }

// The vectors are computed here, independently of the code under test, from
// the algorithm in the Telegram documentation.
func signWidget(fields map[string]string, token string) map[string]string {
	secret := sha256.Sum256([]byte(token))
	return withHash(fields, secret[:])
}

func signWebApp(fields map[string]string, token string) map[string]string {
	k := hmac.New(sha256.New, []byte("WebAppData"))
	k.Write([]byte(token))
	return withHash(fields, k.Sum(nil))
}

func withHash(fields map[string]string, secret []byte) map[string]string {
	out := maps.Clone(fields)
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(referenceDataCheckString(fields)))
	out["hash"] = hex.EncodeToString(mac.Sum(nil))
	return out
}

// referenceDataCheckString deliberately duplicates the documented algorithm
// so that a bug in DataCheckString cannot sign its own test vectors.
func referenceDataCheckString(fields map[string]string) string {
	var lines []string
	for k, v := range fields {
		if k != "hash" {
			lines = append(lines, k+"="+v)
		}
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

func TestDataCheckString(t *testing.T) {
	got := DataCheckString(map[string]string{"username": "u", "auth_date": "1", "id": "42", "hash": "x"})
	if want := "auth_date=1\nid=42\nusername=u"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestVerifyWidget(t *testing.T) {
	base := map[string]string{
		"id": "42", "first_name": "Анна", "last_name": "К", "username": "anna",
		"photo_url": "https://t.me/i/userpic/320/anna.jpg", "auth_date": ts(now.Add(-time.Hour)),
	}
	valid := signWidget(base, botToken)

	t.Run("valid", func(t *testing.T) {
		got, err := VerifyWidget(valid, botToken, ttl, now)
		if err != nil {
			t.Fatal(err)
		}
		want := User{ID: 42, FirstName: "Анна", LastName: "К", Username: "anna", PhotoURL: "https://t.me/i/userpic/320/anna.jpg"}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("user (-want +got):\n%s", diff)
		}
	})

	minimal := signWidget(map[string]string{"id": "7", "first_name": "A", "auth_date": ts(now)}, botToken)

	for _, tc := range []struct {
		name    string
		fields  map[string]string
		token   string
		wantErr error
	}{
		{"minimal fields", minimal, botToken, nil},
		{"tampered field", with(valid, "username", "mallory"), botToken, ErrInvalid},
		{"tampered id", with(valid, "id", "43"), botToken, ErrInvalid},
		{"added field", with(valid, "is_admin", "true"), botToken, ErrInvalid},
		{"removed field", without(valid, "last_name"), botToken, ErrInvalid},
		{"wrong token", valid, otherToken, ErrInvalid},
		{"web app secret instead of widget secret", signWebApp(base, botToken), botToken, ErrInvalid},
		{"missing hash", without(valid, "hash"), botToken, ErrInvalid},
		{"non-hex hash", with(valid, "hash", "zz"), botToken, ErrInvalid},
		{"short hash", with(valid, "hash", "abcd"), botToken, ErrInvalid},
		{"expired", signWidget(with(base, "auth_date", ts(now.Add(-ttl-time.Second))), botToken), botToken, ErrExpired},
		{"from the future", signWidget(with(base, "auth_date", ts(now.Add(2*time.Minute))), botToken), botToken, ErrExpired},
		{"slight clock skew", signWidget(with(base, "auth_date", ts(now.Add(30*time.Second))), botToken), botToken, nil},
		{"missing auth_date", signWidget(without(base, "auth_date"), botToken), botToken, ErrInvalid},
		{"non-numeric id", signWidget(with(base, "id", "abc"), botToken), botToken, ErrInvalid},
		{"zero id", signWidget(with(base, "id", "0"), botToken), botToken, ErrInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := VerifyWidget(tc.fields, tc.token, ttl, now)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func encode(fields map[string]string) string {
	q := url.Values{}
	for k, v := range fields {
		q.Set(k, v)
	}
	return q.Encode()
}

func TestVerifyWebApp(t *testing.T) {
	user := `{"id":42,"first_name":"Анна","username":"anna","language_code":"ru","photo_url":"https://t.me/i/userpic/320/a.jpg"}`
	base := map[string]string{
		"query_id": "AAH", "user": user, "auth_date": ts(now.Add(-time.Minute)),
		"signature": "sig-for-third-party-validation", "start_param": "inv_ABC",
	}
	valid := encode(signWebApp(base, botToken))

	t.Run("valid", func(t *testing.T) {
		got, err := VerifyWebApp(valid, botToken, ttl, now)
		if err != nil {
			t.Fatal(err)
		}
		want := User{ID: 42, FirstName: "Анна", Username: "anna", LanguageCode: "ru", PhotoURL: "https://t.me/i/userpic/320/a.jpg"}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("user (-want +got):\n%s", diff)
		}
	})

	for _, tc := range []struct {
		name     string
		initData string
		token    string
		wantErr  error
	}{
		{"tampered user", encode(with(signWebApp(base, botToken), "user", `{"id":1}`)), botToken, ErrInvalid},
		{"tampered start_param", encode(with(signWebApp(base, botToken), "start_param", "inv_EVIL")), botToken, ErrInvalid},
		{"wrong token", valid, otherToken, ErrInvalid},
		{"widget secret instead of web app secret", encode(signWidget(base, botToken)), botToken, ErrInvalid},
		{"missing hash", encode(without(signWebApp(base, botToken), "hash")), botToken, ErrInvalid},
		{"expired", encode(signWebApp(with(base, "auth_date", ts(now.Add(-ttl-time.Second))), botToken)), botToken, ErrExpired},
		{"missing user", encode(signWebApp(without(base, "user"), botToken)), botToken, ErrInvalid},
		{"malformed user", encode(signWebApp(with(base, "user", "{"), botToken)), botToken, ErrInvalid},
		{"repeated field", valid + "&user=x", botToken, ErrInvalid},
		{"bad escape", "%zz", botToken, ErrInvalid},
		{"empty", "", botToken, ErrInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := VerifyWebApp(tc.initData, tc.token, ttl, now)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func with(m map[string]string, k, v string) map[string]string {
	out := maps.Clone(m)
	out[k] = v
	return out
}

func without(m map[string]string, k string) map[string]string {
	out := maps.Clone(m)
	delete(out, k)
	return out
}
