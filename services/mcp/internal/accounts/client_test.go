package accounts_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/mcp/internal/accounts" // pragma: allowlist secret
)

func TestLookup(t *testing.T) {
	const (
		issuer  = "https://idp.example/realms/assemble"
		subject = "user 1"
	)
	c := accounts.New("http://accounts.example/", &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/v1/users" || strings.Contains(r.URL.Path, "//") {
			t.Errorf("path %s", r.URL.Path)
		}
		q := r.URL.Query()
		if q.Get("issuer") != issuer || q.Get("subject") != subject {
			t.Errorf("query %s", r.URL.RawQuery)
		}
		dl, ok := r.Context().Deadline()
		if !ok || dl.Before(time.Now().Add(4*time.Second)) || dl.After(time.Now().Add(6*time.Second)) {
			t.Errorf("deadline %v ok %v", dl, ok)
		}
		rec := httptest.NewRecorder()
		rec.Header().Set("Content-Type", "application/json")
		rec.WriteString(`{"id":"11111111-1111-4111-8111-111111111111","email":"ada@example.com","displayName":"Ada","avatarUrl":null}`)
		return rec.Result(), nil
	})})
	user, err := c.Lookup(context.Background(), issuer, subject)
	if err != nil {
		t.Fatal(err)
	}
	if user.ID != "11111111-1111-4111-8111-111111111111" || user.Email != "ada@example.com" || user.DisplayName != "Ada" {
		t.Fatalf("%+v", user)
	}
	for _, status := range []int{http.StatusNotFound, http.StatusBadRequest} {
		statusSrv := statusServer(t, status)
		_, err = accounts.New(statusSrv, nil).Lookup(context.Background(), issuer, subject)
		if !errors.Is(err, accounts.ErrNoAccount) {
			t.Fatalf("%d %v", status, err)
		}
	}
	_, err = accounts.New(statusServer(t, http.StatusInternalServerError), nil).Lookup(context.Background(), issuer, subject)
	if err == nil || errors.Is(err, accounts.ErrNoAccount) || strings.Contains(err.Error(), issuer) {
		t.Fatal(err)
	}
}

func TestLookupNetworkAndCancel(t *testing.T) {
	const issuer = "https://idp.example/unique-issuer"
	c := accounts.New("http://127.0.0.1:1", &http.Client{Timeout: time.Second})
	_, err := c.Lookup(context.Background(), issuer, "subject-unique")
	if err == nil || errors.Is(err, accounts.ErrNoAccount) || strings.Contains(err.Error(), "unique-issuer") || strings.Contains(err.Error(), "subject-unique") {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		t.Error("request on canceled context")
	}))
	t.Cleanup(srv.Close)
	_, err = accounts.New(srv.URL, nil).Lookup(ctx, issuer, "subject-unique")
	if err == nil || errors.Is(err, accounts.ErrNoAccount) || strings.Contains(err.Error(), "unique-issuer") {
		t.Fatal(err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func statusServer(t *testing.T, status int) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}
