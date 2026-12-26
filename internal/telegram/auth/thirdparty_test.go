package auth

import (
	"crypto/ed25519"
	"encoding/base64"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestVerifyProof(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	fields := map[string]string{"auth_date": "1800000000", "query_id": "q", "start_param": "switch_1", "user": `{"id":42,"first_name":"Dave"}`}
	msg := "777:WebAppData\nauth_date=1800000000\nquery_id=q\nstart_param=switch_1\nuser=" + fields["user"]
	encode := func(change map[string]string) string {
		q := url.Values{"hash": {"not looked at"}, "signature": {base64.RawURLEncoding.EncodeToString(ed25519.Sign(priv, []byte(msg)))}}
		for k, v := range fields {
			q.Set(k, v)
		}
		for k, v := range change {
			q.Set(k, v)
		}
		return q.Encode()
	}
	p, err := VerifyProof(encode(nil), 777, pub)
	if err != nil || p.UserID != 42 || p.StartParam != "switch_1" || !p.At.Equal(time.Unix(1_800_000_000, 0)) {
		t.Fatalf("%+v %v", p, err)
	}
	if _, err := VerifyProof(encode(nil), 778, pub); err == nil {
		t.Error("accepted for another bot")
	}
	if _, err := VerifyProof(encode(nil), 777, TelegramKey); err == nil {
		t.Error("accepted with another key")
	}
	for name, change := range map[string]map[string]string{
		"another person": {"user": `{"id":43}`}, "another purpose": {"start_param": "switch_2"}, "another time": {"auth_date": "1800000001"},
		"an added field": {"chat_type": "group"}, "no signature": {"signature": ""}, "garbage": {"signature": "!!"},
	} {
		if _, err := VerifyProof(encode(change), 777, pub); err == nil {
			t.Errorf("accepted: %s", name)
		}
	}
}

// TestRealTelegramSignature checks the documentation against a real launch.
// TG_PROOF_FILE holds the Mini App's address or its initData; it signs its
// owner in, so it stays on this computer and is never printed.
func TestRealTelegramSignature(t *testing.T) {
	file, bot := os.Getenv("TG_PROOF_FILE"), os.Getenv("TG_PROOF_BOT_ID")
	if file == "" {
		t.Skip("TG_PROOF_FILE is not set")
	}
	raw, err := os.ReadFile(file) //nolint:gosec // named by whoever runs the test
	if err != nil {
		t.Fatal(err)
	}
	data := strings.TrimSpace(string(raw))
	if _, hash, ok := strings.Cut(data, "#"); ok {
		q, err := url.ParseQuery(hash)
		if err != nil {
			t.Fatal("the address cannot be parsed")
		}
		data = q.Get("tgWebAppData")
	}
	id, err := strconv.ParseInt(bot, 10, 64)
	if err != nil {
		t.Fatal("TG_PROOF_BOT_ID must be the number before the colon in the bot's token")
	}
	p, err := VerifyProof(data, id, TelegramKey)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("signed by Telegram at %s; start_param %q", p.At, p.StartParam)
	if p.StartParam == "" {
		t.Error("no start_param: open the app with a ?startapp= link")
	}
}
