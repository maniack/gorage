package webui

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

const indexHTML = `<!doctype html><div id="app"></div>`

var built = fstest.MapFS{
	"index.html":           {Data: []byte(indexHTML)},
	"favicon.svg":          {Data: []byte(`<svg/>`)},
	"assets/index-abc.js":  {Data: []byte(`console.log(1)`)},
	"assets/index-abc.css": {Data: []byte(`body{}`)},
	"assets/nested/x.js":   {Data: []byte(`1`)},
}

var apiNotFound = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write([]byte(`{"error":{"code":"not_found","message":"not found"}}`))
})

func do(t *testing.T, fsys fs.FS, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	Handler(fsys, apiNotFound).ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), method, target, nil))
	return rec
}

func TestHandler(t *testing.T) {
	for _, tc := range []struct {
		name        string
		method      string
		target      string
		wantStatus  int
		wantCache   string
		wantType    string
		wantBodyHas string
	}{
		{"root serves index", "GET", "/", 200, "no-store", "text/html", indexHTML},
		{"explicit index has no redirect", "GET", "/index.html", 200, "no-store", "text/html", indexHTML},
		{"deep link falls back to index", "GET", "/listings/123", 200, "no-store", "text/html", indexHTML},
		{"invite link falls back to index", "GET", "/join/AbC123", 200, "no-store", "text/html", indexHTML},
		{"hashed js is immutable", "GET", "/assets/index-abc.js", 200, "public, max-age=31536000, immutable", "text/javascript", "console.log"},
		{"hashed css is immutable", "GET", "/assets/index-abc.css", 200, "public, max-age=31536000, immutable", "text/css", "body{}"},
		{"nested asset", "GET", "/assets/nested/x.js", 200, "public, max-age=31536000, immutable", "text/javascript", "1"},
		{"unhashed public file revalidates", "GET", "/favicon.svg", 200, "no-cache", "image/svg+xml", "<svg/>"},
		{"missing asset is 404, not index", "GET", "/assets/gone-123.js", 404, "", "text/plain", "404"},
		{"assets dir itself is 404", "GET", "/assets/", 404, "", "text/plain", ""},
		{"traversal stays inside", "GET", "/../../etc/passwd", 200, "no-store", "text/html", indexHTML},
		{"unknown api path is JSON 404", "GET", "/api/v2/nope", 404, "", "application/json", `"not_found"`},
		{"bare api is JSON 404", "GET", "/api", 404, "", "application/json", `"not_found"`},
		{"api POST is JSON 404", "POST", "/api/nope", 404, "", "application/json", `"not_found"`},
		{"HEAD on deep link", "HEAD", "/listings/1", 200, "no-store", "text/html", ""},
		{"POST on a page", "POST", "/listings/1", 405, "", "text/plain", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := do(t, built, tc.method, tc.target)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body %q)", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if got := rec.Header().Get("Cache-Control"); got != tc.wantCache {
				t.Errorf("Cache-Control = %q, want %q", got, tc.wantCache)
			}
			if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, tc.wantType) {
				t.Errorf("Content-Type = %q, want prefix %q", got, tc.wantType)
			}
			if !strings.Contains(rec.Body.String(), tc.wantBodyHas) {
				t.Errorf("body %q does not contain %q", rec.Body.String(), tc.wantBodyHas)
			}
			if tc.wantStatus == 200 {
				if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "frame-ancestors 'self' https://web.telegram.org") ||
					!strings.Contains(csp, "script-src 'self' https://telegram.org;") {
					t.Errorf("Content-Security-Policy = %q", csp)
				}
			}
			if tc.method == "HEAD" && rec.Body.Len() != 0 {
				t.Error("HEAD response has a body")
			}
		})
	}
}

func TestHandlerWithoutBuild(t *testing.T) {
	empty := fstest.MapFS{".gitkeep": {}}
	rec := do(t, empty, "GET", "/")
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "make web") {
		t.Fatalf("got %d %q, want 503 pointing at make web", rec.Code, rec.Body.String())
	}
	if rec := do(t, empty, "GET", "/api/v1/x"); rec.Code != http.StatusNotFound {
		t.Errorf("api path without a build: status %d, want 404", rec.Code)
	}
}

func TestEmbeddedDist(t *testing.T) {
	// Compiles and opens in a fresh clone (only .gitkeep) and after a build.
	if _, err := fs.Stat(Dist(), "."); err != nil {
		t.Fatal(err)
	}
}
