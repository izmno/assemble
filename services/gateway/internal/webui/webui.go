// Package webui serves the dashboard embedded in the gateway binary.
//
// Hashed files under /assets are cached for a year. index.html, other
// unhashed files, and the single-page fallback use Cache-Control: no-cache.
// /api, /auth, /healthz, and /readyz are left to the API router.
//
// The files in assets/ are a tiny placeholder so the binary builds before
// the container image replaces that directory with web/dist.
package webui

import (
	"bytes"
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

//go:embed all:assets
var embedded embed.FS

const (
	cacheAsset = "public, max-age=31536000, immutable"
	cacheHTML  = "no-cache"
)

// Serve writes a static file or the SPA shell.
// It returns false when the API router should handle the request.
func Serve(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	clean := path.Clean("/" + r.URL.Path)
	if isAPI(clean) {
		return false
	}
	root, err := fs.Sub(embedded, "assets")
	if err != nil {
		http.Error(w, "ui unavailable\n", http.StatusInternalServerError)
		return true
	}
	if isAsset(clean) {
		name := strings.TrimPrefix(clean, "/")
		if name == "assets" || !writeFile(w, r, root, name, cacheAsset) {
			http.NotFound(w, r)
		}
		return true
	}
	rel := strings.TrimPrefix(clean, "/")
	cache := cacheHTML
	if rel != "" && writeFile(w, r, root, rel, cache) {
		return true
	}
	if !writeFile(w, r, root, "index.html", cacheHTML) {
		http.NotFound(w, r)
	}
	return true
}

func isAPI(clean string) bool {
	switch {
	case clean == "/api" || strings.HasPrefix(clean, "/api/"):
		return true
	case clean == "/auth" || strings.HasPrefix(clean, "/auth/"):
		return true
	case clean == "/healthz" || clean == "/readyz":
		return true
	default:
		return false
	}
}

func isAsset(clean string) bool {
	return clean == "/assets" || strings.HasPrefix(clean, "/assets/")
}

func writeFile(w http.ResponseWriter, r *http.Request, root fs.FS, name, cache string) bool {
	data, err := fs.ReadFile(root, name)
	if err != nil {
		return false
	}
	w.Header().Set("Cache-Control", cache)
	http.ServeContent(w, r, path.Base(name), time.Time{}, bytes.NewReader(data))
	return true
}
