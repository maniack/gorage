package federation

import (
	"crypto/ed25519"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func newKey(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	return pub, priv
}

func TestCard(t *testing.T) {
	pub, priv := newKey(t)
	good := Card{Key: pub, Name: "Bob's server", URL: "https://bob.example", Version: 3}
	signed, err := good.Sign(priv)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := signed.Open(); err != nil || got.URL != good.URL || got.Version != 3 {
		t.Errorf("Open = %+v, %v", got, err)
	}
	forged := signed
	forged.Payload = []byte(strings.Replace(string(signed.Payload), "bob.example", "eve.example", 1))
	if _, err := forged.Open(); !errors.Is(err, ErrBadCard) {
		t.Errorf("a changed address: %v", err)
	}
	_, other := newKey(t)
	if s, _ := good.Sign(other); true {
		if _, err := s.Open(); !errors.Is(err, ErrBadCard) {
			t.Errorf("signed by somebody else: %v", err)
		}
	}
	for name, c := range map[string]Card{
		"path in the address": {pub, "Bob", "https://bob.example/x", 1, false},
		"password":            {pub, "Bob", "https://a:b@bob.example", 1, false},
		"another scheme":      {pub, "Bob", "file://bob", 1, false},
		"no name":             {pub, "", "https://bob.example", 1, false},
		"invisible name":      {pub, "Bob\u202e", "https://bob.example", 1, false},
		"no version":          {pub, "Bob", "https://bob.example", 0, false},
	} {
		s, err := c.Sign(priv)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Open(); !errors.Is(err, ErrBadCard) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestCodes(t *testing.T) {
	pub, _ := newKey(t)
	in := Invitation{URL: "https://alice.example", Key: pub, Secret: make([]byte, SecretSize)}
	code := in.String()
	if got, err := ParseInvitation(" " + code[:40] + "\n" + code[40:] + " "); err != nil || got.URL != in.URL || !got.Key.Equal(pub) {
		t.Errorf("wrapped code: %+v, %v", got, err)
	}
	for _, bad := range []string{"", "gorage1.", "gorage1.!!!", code[:len(code)-8], strings.TrimPrefix(code, "gorage1."), Invitation{URL: "ftp://x", Key: pub, Secret: in.Secret}.String(), Invitation{URL: in.URL, Key: pub}.String()} {
		if _, err := ParseInvitation(bad); !errors.Is(err, ErrBadCode) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	fp := Fingerprint(pub)
	if len(fp) != 19 || !MatchFingerprint(pub, strings.ToLower(strings.ReplaceAll(fp, "-", " "))) {
		t.Errorf("fingerprint %q does not match itself typed loosely", fp)
	}
	other, _ := newKey(t)
	if MatchFingerprint(other, fp) || MatchFingerprint(pub, "") {
		t.Error("another key matches")
	}
}

func TestSignedExchange(t *testing.T) {
	aPub, aPriv := newKey(t)
	bPub, bPriv := newKey(t)
	evePub, evePriv := newKey(t)
	answerWith := bPriv
	now := time.Now
	status := http.StatusOK
	limit := int64(100)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		from, body, err := Authenticate(w, r, bPub, now(), func(ed25519.PublicKey) int64 { return limit })
		if err != nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if !from.Equal(aPub) || string(body) != `"hi"` {
			t.Errorf("from %x, body %s", from, body)
		}
		if err := Respond(w, r, answerWith, status, "hello"); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(srv.Close)
	c := NewClient(true)
	post := func(to ed25519.PublicKey) error {
		var out string
		err := c.Post(t.Context(), aPriv, srv.URL, to, "/x", "hi", &out)
		if err == nil && out != "hello" {
			t.Errorf("answer %q", out)
		}
		return err
	}
	if err := post(bPub); err != nil {
		t.Fatal(err)
	}
	if err := post(evePub); !errors.Is(err, ErrUnreachable) {
		t.Errorf("a request for another server was accepted: %v", err)
	}
	answerWith = evePriv
	if err := post(bPub); !errors.Is(err, ErrUnreachable) {
		t.Errorf("an answer signed by somebody else: %v", err)
	}
	answerWith, status = bPriv, http.StatusForbidden
	var refusal *Refusal
	if err := post(bPub); !errors.As(err, &refusal) || refusal.Status != http.StatusForbidden {
		t.Errorf("a refusal: %v", err)
	}
	status, limit = http.StatusOK, 3
	if err := post(bPub); !errors.Is(err, ErrUnreachable) {
		t.Errorf("a body over the limit: %v", err)
	}
	limit = 100
	now = func() time.Time { return time.Now().Add(MaxSkew + time.Minute) }
	if err := post(bPub); !errors.Is(err, ErrUnreachable) {
		t.Errorf("an old request: %v", err)
	}
}

func TestClientStaysOnThePublicInternet(t *testing.T) {
	_, priv := newKey(t)
	pub, _ := newKey(t)
	reached := false
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	t.Cleanup(srv.Close)
	c := NewClient(false)
	for _, origin := range []string{srv.URL, strings.Replace(srv.URL, "https", "http", 1), strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)} {
		if err := c.Post(t.Context(), priv, origin, pub, "/", nil, nil); !errors.Is(err, ErrUnreachable) {
			t.Errorf("%s: %v", origin, err)
		}
	}
	if reached {
		t.Error("a local address was contacted")
	}
	for _, a := range []string{"127.0.0.1", "10.1.2.3", "172.16.0.1", "192.168.1.1", "169.254.169.254", "100.64.0.1", "0.0.0.0", "224.0.0.1", "255.255.255.255",
		"::1", "::", "fe80::1", "fd00::1", "ff02::1", "::ffff:127.0.0.1", "64:ff9b::7f00:1", "2002:7f00:1::"} {
		if Public(netip.MustParseAddr(a)) {
			t.Errorf("%s counts as public", a)
		}
	}
	for _, a := range []string{"1.1.1.1", "2606:4700::1111"} {
		if !Public(netip.MustParseAddr(a)) {
			t.Errorf("%s does not count as public", a)
		}
	}
}
