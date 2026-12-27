// Package federation is how gorage servers talk to each other (FEDERATION
// §3, §6): permanent keys, signed cards with the current address, signed
// requests, and the codes people exchange to connect two servers.
package federation

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Card is a server's business card: where the holder of Key is now. A higher
// Version replaces a lower one.
type Card struct {
	Key     ed25519.PublicKey `json:"key"`
	Name    string            `json:"name"`
	URL     string            `json:"url"` // an origin
	Version int64             `json:"version"`
	// Introduce: its admin agreed that others pass this card on.
	Introduce bool `json:"introduce,omitempty"`
}

// SignedCard keeps the exact signed bytes, so newer fields survive servers
// that do not know them.
type SignedCard struct {
	Payload   []byte `json:"payload"`
	Signature []byte `json:"signature"`
}

const cardContext = "gorage-card-v1\n"

var ErrBadCard = errors.New("the server card is not valid")

func (c Card) Sign(key ed25519.PrivateKey) (SignedCard, error) {
	payload, err := json.Marshal(c)
	if err != nil {
		return SignedCard{}, fmt.Errorf("encode card: %w", err)
	}
	return SignedCard{Payload: payload, Signature: ed25519.Sign(key, append([]byte(cardContext), payload...))}, nil
}

// Open checks the signature with the key the card names; the caller decides
// whether that key is the expected one.
func (s SignedCard) Open() (Card, error) {
	var c Card
	if len(s.Payload) > 4096 || json.Unmarshal(s.Payload, &c) != nil || len(c.Key) != ed25519.PublicKeySize {
		return Card{}, ErrBadCard
	}
	if !ed25519.Verify(c.Key, append([]byte(cardContext), s.Payload...), s.Signature) {
		return Card{}, ErrBadCard
	}
	if ValidName(c.Name) != nil || ValidOrigin(c.URL) != nil || c.Version < 1 {
		return Card{}, ErrBadCard
	}
	return c, nil
}

// ValidName: shown to people, so nothing invisible.
func ValidName(name string) error {
	if n := utf8.RuneCountInString(name); n < 1 || n > 100 || !utf8.ValidString(name) ||
		strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) || strings.TrimSpace(name) != name {
		return errors.New("a server name is 1-100 printable characters")
	}
	return nil
}

// ValidOrigin accepts scheme://host[:port] and nothing else.
func ValidOrigin(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || len(raw) > 300 || raw != u.Scheme+"://"+u.Host {
		return errors.New("a server address is an origin such as https://market.example.org")
	}
	return nil
}

// Invitation is the one-time code the owner hands to the other server's
// admin: where to go, whom to expect there, and the right to connect.
type Invitation struct {
	URL    string            `json:"u"`
	Key    ed25519.PublicKey `json:"k"`
	Secret []byte            `json:"s"`
}

const invitationPrefix = "gorage1."

var ErrBadCode = errors.New("this is not a pairing code")

func (i Invitation) String() string {
	data, _ := json.Marshal(i) //nolint:errchkjson,gosec // plain values only; the code exists to carry the secret
	return invitationPrefix + base64.RawURLEncoding.EncodeToString(data)
}

func ParseInvitation(code string) (Invitation, error) {
	var i Invitation
	// Messengers wrap long lines.
	code = strings.Join(strings.Fields(code), "")
	enc, ok := strings.CutPrefix(code, invitationPrefix)
	if !ok || len(enc) > 2048 {
		return i, ErrBadCode
	}
	data, err := base64.RawURLEncoding.DecodeString(enc)
	if err != nil || json.Unmarshal(data, &i) != nil || len(i.Key) != ed25519.PublicKeySize || len(i.Secret) != SecretSize || ValidOrigin(i.URL) != nil {
		return Invitation{}, ErrBadCode
	}
	return i, nil
}

// SecretSize of a pairing code.
const SecretSize = 16

// Fingerprint is the reply code: 80 bits of a server's key that a person can
// read out.
func Fingerprint(key ed25519.PublicKey) string {
	s := base32.StdEncoding.EncodeToString(hash("gorage-fingerprint-v1\n", key)[:10])
	return s[:4] + "-" + s[4:8] + "-" + s[8:12] + "-" + s[12:]
}

// MatchFingerprint forgives case, spaces and missing dashes.
func MatchFingerprint(key ed25519.PublicKey, typed string) bool {
	clean := func(s string) []byte {
		return []byte(strings.Map(func(r rune) rune {
			if r == '-' || unicode.IsSpace(r) {
				return -1
			}
			return unicode.ToUpper(r)
		}, s))
	}
	return bytes.Equal(clean(Fingerprint(key)), clean(typed))
}
