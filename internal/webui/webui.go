// Package webui serves the embedded Vue SPA (built by `make web` into dist/).
package webui

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed all:dist
var embedded embed.FS

// Dist returns the embedded build output.
func Dist() fs.FS {
	sub, err := fs.Sub(embedded, "dist")
	if err != nil {
		panic(err) // the directive above guarantees dist exists
	}
	return sub
}

const (
	indexFile = "index.html"
	// Vite puts content-hashed files here; any change produces a new name.
	assetsDir = "assets/"

	cacheImmutable  = "public, max-age=31536000, immutable"
	cacheRevalidate = "no-cache"
	// The SPA entry names the files of the current release. Telegram's web
	// views are lax about revalidation, so they may not keep it at all.
	cacheNever = "no-store"
)

// contentSecurityPolicy (DESIGN §10.4): the Login Widget is a script from
// telegram.org that opens an iframe on oauth.telegram.org; Telegram Web
// embeds the Mini App in an iframe, so web.telegram.org may frame us.
// Vuetify injects its theme as <style> elements, hence 'unsafe-inline'
// for styles only.
const contentSecurityPolicy = "default-src 'self'; " +
	"script-src 'self' https://telegram.org; " +
	"style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: blob:; " +
	"connect-src 'self'; " +
	"frame-src https://oauth.telegram.org; " +
	"frame-ancestors 'self' https://web.telegram.org; " +
	"base-uri 'none'; object-src 'none'; form-action 'self'"

// Handler serves files from fsys, falling back to index.html for client-side
// routes. API paths never fall back: an unknown /api/... is a JSON 404, not
// an HTML page with status 200.
func Handler(fsys fs.FS, apiNotFound http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
			apiNotFound.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Content-Security-Policy", contentSecurityPolicy)

		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name != "" && name != indexFile && fs.ValidPath(name) && isFile(fsys, name) {
			if isAsset(name) {
				w.Header().Set("Cache-Control", cacheImmutable)
			} else {
				w.Header().Set("Cache-Control", cacheRevalidate)
			}
			// name is rooted-and-cleaned and fs.ValidPath rejects "..": it cannot leave fsys.
			http.ServeFileFS(w, r, fsys, name) //nolint:gosec // see above

			return
		}
		// A missing hashed asset is a stale or broken reference; answering
		// with HTML would make the browser report a confusing MIME error.
		if isAsset(name) {
			http.NotFound(w, r)
			return
		}
		if !isFile(fsys, indexFile) {
			http.Error(w, "web UI is not built: run `make web`", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Cache-Control", cacheNever)
		serveIndex(w, r, fsys)
	})
}

// serveIndex writes index.html directly: http.ServeFileFS would redirect a
// request for /index.html and sniff by the request path.
func serveIndex(w http.ResponseWriter, r *http.Request, fsys fs.FS) {
	data, err := fs.ReadFile(fsys, indexFile)
	if err != nil {
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodGet {
		_, _ = w.Write(data) // client gone; nothing to do
	}
}

func isFile(fsys fs.FS, name string) bool {
	st, err := fs.Stat(fsys, name)
	return err == nil && st.Mode().IsRegular()
}

// isAsset takes a cleaned name, so "/assets/" arrives as "assets".
func isAsset(name string) bool {
	return name == strings.TrimSuffix(assetsDir, "/") || strings.HasPrefix(name, assetsDir)
}
