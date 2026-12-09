package webui_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Izmno/assemble/services/gateway/internal/webui" // pragma: allowlist secret
)

func TestIndexIsNoCache(t *testing.T) {
	rec := httptest.NewRecorder()
	if !webui.Serve(rec, httptest.NewRequest(http.MethodGet, "/", nil)) {
		t.Fatal("not handled")
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	if rec.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("cache %q", rec.Header().Get("Cache-Control"))
	}
	if !strings.Contains(rec.Body.String(), `id="root"`) {
		t.Fatalf("body %s", rec.Body.String())
	}
}

func TestSPAFallback(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/settings?from=test", nil)
	if !webui.Serve(rec, req) {
		t.Fatal("not handled")
	}
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("status %d cache %q", rec.Code, rec.Header().Get("Cache-Control"))
	}
	if !strings.Contains(rec.Body.String(), `id="root"`) {
		t.Fatalf("body %s", rec.Body.String())
	}
}

func TestHashedAssetIsImmutable(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodHead, "/assets/fixture.txt", nil)
	if !webui.Serve(rec, req) {
		t.Fatal("not handled")
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	if rec.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatalf("cache %q", rec.Header().Get("Cache-Control"))
	}
}

func TestMissingAssetDoesNotFallBack(t *testing.T) {
	rec := httptest.NewRecorder()
	if !webui.Serve(rec, httptest.NewRequest(http.MethodGet, "/assets/missing.js", nil)) {
		t.Fatal("not handled")
	}
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), `id="root"`) {
		t.Fatal("missing asset served the shell")
	}
	if strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("cache %q", rec.Header().Get("Cache-Control"))
	}
}

func TestAPIPathsAreLeftAlone(t *testing.T) {
	for _, p := range []string{"/api/me", "/auth/login", "/healthz", "/readyz"} {
		rec := httptest.NewRecorder()
		if webui.Serve(rec, httptest.NewRequest(http.MethodGet, p, nil)) {
			t.Fatalf("%s handled by the UI", p)
		}
	}
}

func TestPostIsLeftAlone(t *testing.T) {
	rec := httptest.NewRecorder()
	if webui.Serve(rec, httptest.NewRequest(http.MethodPost, "/settings", nil)) {
		t.Fatal("POST handled by the UI")
	}
}
