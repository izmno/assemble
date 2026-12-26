package artifactstore

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Izmno/assemble/pkg/runtime" // pragma: allowlist secret
)

func TestStoreMarkdownSendsExactContent(t *testing.T) {
	content := "  <hi> &\n\tcafé  "
	var gotBody []byte
	var gotUser, gotType, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotUser = r.Header.Get("X-User-Id")
		gotType = r.Header.Get("Content-Type")
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"id":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","version":1}`)
	}))
	t.Cleanup(srv.Close)

	id, version, err := New(srv.URL, slog.New(slog.NewTextHandler(io.Discard, nil))).StoreMarkdown(context.Background(), "user-ada", content)
	if err != nil || id != "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" || version != 1 {
		t.Fatalf("%v %s %d", err, id, version)
	}
	if gotPath != "/v1/artifacts" || gotUser != "user-ada" || gotType != "application/json" {
		t.Fatalf("path %s user %s type %s", gotPath, gotUser, gotType)
	}
	if strings.Contains(string(gotBody), `\u003c`) || strings.Contains(string(gotBody), "typeId") {
		t.Fatalf("body %s", gotBody)
	}
	var payload struct {
		Content string `json:"content"`
	}
	if err := json.Unmarshal(gotBody, &payload); err != nil || payload.Content != content {
		t.Fatalf("%v %q", err, payload.Content)
	}
}

func TestStoreMarkdownUnavailable(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if _, _, err := New("http://127.0.0.1:1", log).StoreMarkdown(context.Background(), "user-ada", "secret-body"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("down %v", err)
	}
	for _, status := range []int{http.StatusOK, http.StatusBadRequest, http.StatusInternalServerError, http.StatusServiceUnavailable} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"error":{"code":"internal","message":"nope"}}`)
		}))
		_, _, err := New(srv.URL, log).StoreMarkdown(context.Background(), "user-ada", "secret-body")
		srv.Close()
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("status %d: %v", status, err)
		}
	}
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"version":1}`)
	}))
	t.Cleanup(bad.Close)
	if _, _, err := New(bad.URL, log).StoreMarkdown(context.Background(), "user-ada", "x"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("missing id %v", err)
	}
}

func TestRawReturnsExactBytes(t *testing.T) {
	content := "  <hi> &\n\tcafé  "
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "text/markdown")
		_, _ = io.WriteString(w, content)
	}))
	t.Cleanup(srv.Close)
	got, err := New(srv.URL, slog.New(slog.NewTextHandler(io.Discard, nil))).Raw(context.Background(), "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", 2)
	if err != nil || got != content || gotPath != "/v1/artifacts/aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa/versions/2/raw" {
		t.Fatalf("%v %q %s", err, got, gotPath)
	}
}

func TestRawUnavailable(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if _, err := New("http://127.0.0.1:1", log).Raw(context.Background(), "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", 1); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("down %v", err)
	}
	for _, status := range []int{http.StatusCreated, http.StatusBadRequest, http.StatusNotFound, http.StatusInternalServerError, http.StatusServiceUnavailable} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, "secret-body")
		}))
		_, err := New(srv.URL, log).Raw(context.Background(), "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", 1)
		srv.Close()
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("status %d: %v", status, err)
		}
	}
}

func TestLazyLooksUpHandlerOnUse(t *testing.T) {
	deps := runtime.Deps{Handlers: map[string]http.Handler{}}
	lazy := NewLazy(deps, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if _, _, err := lazy.StoreMarkdown(context.Background(), "user-ada", "draft"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("missing %v", err)
	}
	var called bool
	deps.Handlers["artifacts"] = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		if r.URL.Path != "/v1/artifacts" || r.Header.Get("X-User-Id") != "user-ada" {
			t.Errorf("%s %s", r.URL.Path, r.Header.Get("X-User-Id"))
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"id":"bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb","version":1}`)
	})
	id, version, err := lazy.StoreMarkdown(context.Background(), "user-ada", "draft")
	if err != nil || !called || id != "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb" || version != 1 {
		t.Fatalf("%v %v %s %d", err, called, id, version)
	}
}
