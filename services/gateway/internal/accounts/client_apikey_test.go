package accounts_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Izmno/assemble/services/gateway/internal/accounts" // pragma: allowlist secret
)

func TestVerifyAPIKeyRequest(t *testing.T) {
	secret := "asm_" + strings.Repeat("a", 43)
	const (
		keyID = "11111111-1111-4111-8111-111111111111"
		user  = "22222222-2222-4222-8222-222222222222"
	)
	body := `{"apiKey":{"id":"` + keyID + `"},"user":{"id":"` + user + `","email":"ada@example.com","displayName":"Ada","avatarUrl":null,"createdAt":"2026-12-08T12:00:00Z"}}`
	var method, path, ctype, raw string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path, ctype = r.Method, r.URL.Path, r.Header.Get("Content-Type")
		b, _ := io.ReadAll(r.Body)
		raw = string(b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	for _, base := range []string{srv.URL, srv.URL + "/"} {
		c := accounts.NewWithClient(base, srv.Client())
		got, err := c.VerifyAPIKey(context.Background(), secret)
		if err != nil {
			t.Fatal(err)
		}
		if method != http.MethodPost || path != "/v1/api-keys/verify" || ctype != "application/json" || raw != `{"key":"`+secret+`"}` {
			t.Fatalf("%s %s %s %s", method, path, ctype, raw)
		}
		if got.KeyID != keyID || got.User.ID != user || got.User.Email != "ada@example.com" || got.User.DisplayName != "Ada" || got.User.AvatarURL != nil {
			t.Fatalf("%+v", got)
		}
	}
}

func TestVerifyAPIKeyErrorsOmitTheKey(t *testing.T) {
	secret := "asm_" + strings.Repeat("a", 43)
	noKey := func(t *testing.T, err error) {
		t.Helper()
		if err == nil || strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "asm_") {
			t.Fatalf("err %v", err)
		}
	}
	for _, status := range []int{http.StatusUnauthorized, http.StatusBadRequest} {
		c := accountsClient(t, status, `{"error":{"code":"unauthenticated","message":"authentication required"}}`)
		_, err := c.VerifyAPIKey(context.Background(), secret)
		if !accounts.IsStatus(err, status) {
			t.Fatalf("status %d err %v", status, err)
		}
		noKey(t, err)
	}
	for _, tc := range []struct {
		status int
		body   string
	}{
		{status: http.StatusInternalServerError, body: `{"error":{"code":"internal","message":"unavailable"}}`},
		{status: http.StatusNotFound, body: `{"error":{"code":"not_found","message":"missing"}}`},
		{status: http.StatusOK, body: `{}`},
		{status: http.StatusOK, body: `not-json`},
	} {
		c := accountsClient(t, tc.status, tc.body)
		_, err := c.VerifyAPIKey(context.Background(), secret)
		if accounts.IsStatus(err, http.StatusUnauthorized) || accounts.IsStatus(err, http.StatusBadRequest) {
			t.Fatalf("status %d treated as refusal: %v", tc.status, err)
		}
		noKey(t, err)
	}
	down := accounts.NewWithClient("http://127.0.0.1:1", &http.Client{Timeout: 0})
	_, err := down.VerifyAPIKey(context.Background(), secret)
	noKey(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c := accountsClient(t, http.StatusOK, `{}`)
	_, err = c.VerifyAPIKey(ctx, secret)
	noKey(t, err)
}

func accountsClient(t *testing.T, status int, body string) *accounts.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return accounts.NewWithClient(srv.URL, srv.Client())
}
