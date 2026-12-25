package accounts_test

import (
	"context"
	"io"
	"net/http"
	"strconv"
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

func TestUsersLookup(t *testing.T) {
	called := 0
	var ids []string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called++
		if r.URL.Path != "/v1/users" || r.Method != http.MethodGet {
			t.Errorf("request %s %s", r.Method, r.URL.Path)
		}
		ids = r.URL.Query()["id"]
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"users":[{"id":"u1","email":"ada@example.com","displayName":"Ada","avatarUrl":null,"createdAt":"2026-12-08T12:00:00Z"}]}`)
	})
	c := accounts.NewWithClient(inproc.BaseURL, inproc.Client(h))
	users, err := c.Users(context.Background(), nil)
	if err != nil || len(users) != 0 || called != 0 {
		t.Fatalf("empty %+v err %v called %d", users, err, called)
	}
	users, err = c.Users(context.Background(), []string{})
	if err != nil || len(users) != 0 || called != 0 {
		t.Fatalf("empty slice %+v err %v called %d", users, err, called)
	}
	users, err = c.Users(context.Background(), []string{"u1", "u2"})
	if err != nil || called != 1 || len(ids) != 2 || ids[0] != "u1" || ids[1] != "u2" || len(users) != 1 || users[0].DisplayName != "Ada" || users[0].Email != "ada@example.com" {
		t.Fatalf("users %+v ids %v called %d err %v", users, ids, called, err)
	}
}

func TestUsersLookupBatches(t *testing.T) {
	var batches [][]string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/users" || r.Method != http.MethodGet {
			t.Errorf("request %s %s", r.Method, r.URL.Path)
		}
		got := r.URL.Query()["id"]
		if len(got) > 200 {
			t.Errorf("batch %d", len(got))
		}
		batches = append(batches, append([]string(nil), got...))
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"users":[]}`)
	})
	c := accounts.NewWithClient(inproc.BaseURL, inproc.Client(h))
	ids := make([]string, 0, 202)
	for i := 0; i < 201; i++ {
		ids = append(ids, "u"+strconv.Itoa(i))
	}
	ids = append(ids, "u0")
	users, err := c.Users(context.Background(), ids)
	if err != nil || len(users) != 0 || len(batches) != 2 || len(batches[0]) != 200 || len(batches[1]) != 1 || batches[0][0] != "u0" || batches[1][0] != "u200" {
		t.Fatalf("users %+v batches %d err %v", users, len(batches), err)
	}
}
