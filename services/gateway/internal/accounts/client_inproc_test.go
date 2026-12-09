package accounts_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Izmno/assemble/pkg/inproc"                         // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/accounts" // pragma: allowlist secret
)

func TestClientOverInProc(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/readyz":
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, "ok\n")
		case "/v1/sessions/sess-1":
			_, _ = io.WriteString(w, `{"user":{"id":"user-1","email":"ada@example.com","displayName":"Ada","avatarUrl":null,"createdAt":"2026-12-08T12:00:00Z"}}`)
		default:
			http.NotFound(w, r)
		}
	})
	c := accounts.NewWithClient(inproc.BaseURL, inproc.Client(h))
	if err := c.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	user, err := c.Session(context.Background(), "sess-1")
	if err != nil {
		t.Fatal(err)
	}
	if user.Email != "ada@example.com" || user.ID != "user-1" {
		t.Fatalf("user %+v", user)
	}
}

func TestClientOverInProcStatus(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"code":"unauthenticated","message":"authentication required"}}`)
	})
	c := accounts.NewWithClient(inproc.BaseURL, inproc.Client(h))
	_, err := c.Session(context.Background(), "missing")
	if !accounts.IsStatus(err, http.StatusUnauthorized) {
		t.Fatalf("err %v", err)
	}
	if err == nil || !strings.Contains(err.Error(), "unauthenticated") {
		t.Fatal(err)
	}
}
