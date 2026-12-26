package federation

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"syscall"
	"time"
)

// Requests and responses are signed, whatever TLS says: the key, not the
// domain, is the server. A request also names its recipient, so it cannot be
// passed on to another server, and expires within MaxSkew. Within that time it
// can be repeated: every operation must be idempotent.
const (
	headerServer    = "Gorage-Server"
	headerTime      = "Gorage-Time"
	headerSignature = "Gorage-Signature"
	headerDigest    = "Gorage-Digest" // SHA-256 of the body

	MaxSkew = 5 * time.Minute
	// MaxBody bounds an ordinary request and every answer; MaxCopy a request
	// with copies, which only connected servers may send.
	MaxBody = 1 << 20
	MaxCopy = 32 << 20
)

var (
	// ErrUnauthenticated: the signature is missing, wrong, for another
	// server, or too old.
	ErrUnauthenticated = errors.New("the request is not signed for this server")
	// ErrUnreachable: no valid answer from the other server.
	ErrUnreachable = errors.New("the other server does not answer")
)

// Refusal: the other server answered and said no.
type Refusal struct{ Status int }

func (e *Refusal) Error() string { return "the other server refused: status " + strconv.Itoa(e.Status) }

func hash(context string, parts ...[]byte) []byte {
	h := sha256.New()
	h.Write([]byte(context))
	for _, p := range parts {
		// Lengths keep ("ab", "c") and ("a", "bc") apart.
		h.Write([]byte(strconv.Itoa(len(p)) + ":"))
		h.Write(p)
	}
	return h.Sum(nil)
}

func requestDigest(method, path string, to ed25519.PublicKey, at string, bodyHash []byte) []byte {
	return hash("gorage-request-v1\n", []byte(method), []byte(path), to, []byte(at), bodyHash)
}

func responseDigest(requestSignature []byte, status int, body []byte) []byte {
	return hash("gorage-response-v1\n", requestSignature, []byte(strconv.Itoa(status)), body)
}

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

// Authenticate reads a request's body and returns it with the sender's key.
// It proves who sent the request, not that they may do anything. The signature
// is checked before the body is read, and limit says how much to accept from
// that sender.
func Authenticate(w http.ResponseWriter, r *http.Request, self ed25519.PublicKey, now time.Time, limit func(from ed25519.PublicKey) int64) (ed25519.PublicKey, []byte, error) {
	from, err1 := base64.StdEncoding.DecodeString(r.Header.Get(headerServer))
	sig, err2 := base64.StdEncoding.DecodeString(r.Header.Get(headerSignature))
	at, err3 := time.Parse(time.RFC3339, r.Header.Get(headerTime))
	sum, err4 := base64.StdEncoding.DecodeString(r.Header.Get(headerDigest))
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil || len(from) != ed25519.PublicKeySize || now.Sub(at).Abs() > MaxSkew {
		return nil, nil, ErrUnauthenticated
	}
	if !ed25519.Verify(from, requestDigest(r.Method, r.URL.Path, self, r.Header.Get(headerTime), sum), sig) {
		return nil, nil, ErrUnauthenticated
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit(from)))
	if err != nil {
		return nil, nil, fmt.Errorf("read request: %w", err)
	}
	if got := sha256.Sum256(body); !bytes.Equal(got[:], sum) {
		return nil, nil, ErrUnauthenticated
	}
	return from, body, nil
}

// Respond answers an authenticated request.
func Respond(w http.ResponseWriter, r *http.Request, key ed25519.PrivateKey, status int, v any) error {
	body, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("encode response: %w", err)
	}
	sig, err := base64.StdEncoding.DecodeString(r.Header.Get(headerSignature))
	if err != nil {
		return ErrUnauthenticated
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set(headerSignature, b64(ed25519.Sign(key, responseDigest(sig, status, body))))
	w.WriteHeader(status)
	if _, err := w.Write(body); err != nil {
		return fmt.Errorf("write response: %w", err)
	}
	return nil
}

// Client sends signed requests to other servers.
type Client struct {
	http     *http.Client
	insecure bool
	now      func() time.Time
}

// NewClient: insecure allows http and local addresses, for --dev and tests.
// Otherwise only https to public addresses: other servers choose the URLs, and
// must not make this one probe its own network.
func NewClient(insecure bool) *Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	if !insecure {
		// After name resolution, on the address really used.
		dialer.Control = func(_, address string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(address)
			if err != nil || !Public(ap.Addr()) {
				return errors.New("not a public address")
			}
			return nil
		}
	}
	return &Client{
		http: &http.Client{
			Transport:     &http.Transport{DialContext: dialer.DialContext, TLSHandshakeTimeout: 5 * time.Second, MaxIdleConns: 10, IdleConnTimeout: 30 * time.Second},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		insecure: insecure,
		now:      time.Now,
	}
}

var notPublic = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("240.0.0.0/4"),
	// Ways to write an IPv4 address in IPv6.
	netip.MustParsePrefix("64:ff9b::/96"), netip.MustParsePrefix("64:ff9b:1::/48"), netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("::/96"),
}

// Public reports whether an address belongs to the internet.
func Public(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsGlobalUnicast() || a.IsPrivate() {
		return false
	}
	for _, p := range notPublic {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

// Post sends in to a server and decodes its answer into out. The answer
// counts only if the holder of `to` signed it.
func (c *Client) Post(ctx context.Context, key ed25519.PrivateKey, origin string, to ed25519.PublicKey, path string, in, out any) error {
	if err := ValidOrigin(origin); err != nil {
		return err
	}
	if !c.insecure && origin[:8] != "https://" {
		return fmt.Errorf("%w: https is required", ErrUnreachable)
	}
	body, err := json.Marshal(in)
	if err != nil {
		return fmt.Errorf("encode request: %w", err)
	}
	// Longer for copies on a slow line, but within the usual limits of proxies.
	timeout := min(15*time.Second+time.Duration(len(body)>>16)*time.Second, 90*time.Second)
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+path, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	at := c.now().UTC().Format(time.RFC3339)
	sum := sha256.Sum256(body)
	sig := ed25519.Sign(key, requestDigest(http.MethodPost, path, to, at, sum[:]))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "gorage")
	req.Header.Set(headerServer, b64(key.Public().(ed25519.PublicKey)))
	req.Header.Set(headerTime, at)
	req.Header.Set(headerDigest, b64(sum[:]))
	req.Header.Set(headerSignature, b64(sig))
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxBody+1))
	if err != nil || len(data) > MaxBody {
		return fmt.Errorf("%w: unreadable answer", ErrUnreachable)
	}
	proof, err := base64.StdEncoding.DecodeString(resp.Header.Get(headerSignature))
	if err != nil || !ed25519.Verify(to, responseDigest(sig, resp.StatusCode, data), proof) {
		// Another server, a proxy's error page, or no gorage at all.
		return fmt.Errorf("%w: status %d without its signature", ErrUnreachable, resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return &Refusal{Status: resp.StatusCode}
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%w: malformed answer", ErrUnreachable)
	}
	return nil
}
