package rescue

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/maniack/gorage/internal/app"
	"github.com/maniack/gorage/internal/federation"
	"github.com/maniack/gorage/internal/media"
)

// client talks to the new main server.
type client struct {
	base  string
	token string
	http  *http.Client
}

func newClient(code app.RescueCode) (*client, error) {
	u, err := url.Parse(code.URL)
	if err != nil {
		return nil, errors.New("this is not a rescue code")
	}
	addr, aerr := netip.ParseAddr(u.Hostname())
	if local := u.Hostname() == "localhost" || (aerr == nil && addr.IsLoopback()); u.Scheme != "https" && !local {
		return nil, errors.New("the server's address must begin with https")
	}
	return &client{base: strings.TrimRight(code.URL, "/") + "/api/v1", token: base64.RawURLEncoding.EncodeToString(code.Token), http: &http.Client{Timeout: 2 * time.Minute}}, nil
}

// do sends in as JSON, or as it is if it is []byte; out likewise.
func (c *client) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	switch v := in.(type) {
	case nil:
	case []byte:
		body = bytes.NewReader(v)
	default:
		data, err := json.Marshal(v)
		if err != nil {
			return fmt.Errorf("encode request: %w", err)
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json, application/octet-stream")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("the server does not answer: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, federation.MaxCopy))
	if err != nil {
		return fmt.Errorf("read answer: %w", err)
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return errors.New("the code has expired; get a new one on the page")
	case resp.StatusCode == http.StatusNotFound && method == http.MethodGet && strings.HasPrefix(path, "/rescue/items/"):
		return media.ErrNotFound
	case resp.StatusCode >= 300:
		return fmt.Errorf("the server answered %d to %s %s", resp.StatusCode, method, path)
	}
	if b, ok := out.(*[]byte); ok {
		*b = data
		return nil
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("read answer: %w", err)
	}
	return nil
}
