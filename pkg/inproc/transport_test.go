package inproc_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/Izmno/assemble/pkg/inproc" // pragma: allowlist secret
)

func TestClientCallsHandler(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/sessions/abc" {
			t.Errorf("path %s", r.URL.Path)
		}
		if r.Host == "" {
			t.Error("empty host")
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	resp, err := inproc.Client(h).Get(inproc.BaseURL + "/v1/sessions/abc")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || string(body) != `{"ok":true}` {
		t.Fatalf("status %d body %s", resp.StatusCode, body)
	}
}

func TestNestedChiRouterMatchesItsOwnRoute(t *testing.T) {
	inner := chi.NewRouter()
	inner.Post("/v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method %s", r.Method)
		}
		w.WriteHeader(http.StatusCreated)
	})
	client := inproc.Client(inner)

	outer := chi.NewRouter()
	outer.Get("/auth/callback", func(w http.ResponseWriter, r *http.Request) {
		req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, inproc.BaseURL+"/v1/sessions", nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("status %d", resp.StatusCode)
		}
		w.WriteHeader(http.StatusNoContent)
	})

	rec := httptest.NewRecorder()
	outer.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/auth/callback", nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("outer status %d", rec.Code)
	}
}

func TestNilHandler(t *testing.T) {
	_, err := inproc.Transport{}.RoundTrip(httptestNew(t))
	if err == nil {
		t.Fatal("expected error")
	}
}

func httptestNew(t *testing.T) *http.Request {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, inproc.BaseURL+"/readyz", nil)
	if err != nil {
		t.Fatal(err)
	}
	return req
}
