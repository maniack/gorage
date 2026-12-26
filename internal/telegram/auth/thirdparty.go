package auth

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"maps"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// TelegramKey is Telegram's public key for data validated by third parties
// (core.telegram.org/bots/webapps, "Validating data for Third-Party Use").
var TelegramKey = mustKey("e7bf03a2fa4602af4580703d88dda5bb59f32ed8b02a56c187fe7d34caed242d")

func mustKey(s string) ed25519.PublicKey {
	k, err := hex.DecodeString(s)
	if err != nil || len(k) != ed25519.PublicKeySize {
		panic("telegram auth: bad built-in key")
	}
	return k
}

// Proof is what Telegram itself says about a Mini App launch.
type Proof struct {
	UserID     int64
	StartParam string // what the opened link was for
	At         time.Time
}

// VerifyProof checks Mini App initData of any bot by Telegram's own
// signature. Unlike the hash, which every holder of the bot's token can make,
// it proves the launch to other servers (FEDERATION §5). Freshness is up to
// the caller: a proof may be looked at long after it was given.
func VerifyProof(initData string, botID int64, key ed25519.PublicKey) (Proof, error) {
	fields, err := parseInitData(initData)
	if err != nil {
		return Proof{}, err
	}
	sig, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(fields["signature"], "="))
	if err != nil {
		return Proof{}, fmt.Errorf("%w: signature", ErrInvalid)
	}
	signed := maps.Clone(fields)
	delete(signed, "signature") // DataCheckString leaves out the hash
	msg := strconv.FormatInt(botID, 10) + ":WebAppData\n" + DataCheckString(signed)
	if !ed25519.Verify(key, []byte(msg), sig) {
		return Proof{}, fmt.Errorf("%w: not signed by Telegram for this bot", ErrInvalid)
	}
	u, err := webAppUser(fields["user"])
	if err != nil {
		return Proof{}, err
	}
	sec, err := strconv.ParseInt(fields["auth_date"], 10, 64)
	if err != nil {
		return Proof{}, fmt.Errorf("%w: auth_date", ErrInvalid)
	}
	return Proof{UserID: u.ID, StartParam: fields["start_param"], At: time.Unix(sec, 0).UTC()}, nil
}

func parseInitData(initData string) (map[string]string, error) {
	q, err := url.ParseQuery(initData)
	if err != nil {
		return nil, fmt.Errorf("%w: query", ErrInvalid)
	}
	fields := make(map[string]string, len(q))
	for k, v := range q {
		if len(v) != 1 {
			return nil, fmt.Errorf("%w: repeated field", ErrInvalid)
		}
		fields[k] = v[0]
	}
	return fields, nil
}
