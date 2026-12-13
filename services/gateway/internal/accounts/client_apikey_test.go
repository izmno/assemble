package accounts_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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

func TestAPIKeyManagementRequest(t *testing.T) {
	secret := "asm_" + strings.Repeat("b", 43)
	const (
		name   = "ci-bot"
		userID = "ada/example"
		keyID  = "key/1%"
		when   = "2026-12-08T12:00:00Z"
		until  = "2027-03-08T12:00:00Z"
		used   = "2026-12-09T15:04:00Z"
	)
	listBody := `{"items":[` +
		`{"id":"6b1e2a44-1c0a-4e3b-9f77-0c1d2e3f4a5b","name":"nightly","prefix":"asm_bbbb","createdAt":"` + when + `","expiresAt":"` + until + `","lastUsedAt":null},` +
		`{"id":"7c2f3b55-2d1b-4f4c-8a88-1d2e3f4a5b6c","name":"used","prefix":"asm_cccc","createdAt":"` + when + `","expiresAt":"` + until + `","lastUsedAt":"` + used + `"}]}`
	createBody := `{"id":"6b1e2a44-1c0a-4e3b-9f77-0c1d2e3f4a5b","name":"ci-bot","prefix":"asm_bbbb","createdAt":"` + when + `","expiresAt":"` + until + `","lastUsedAt":null,"secret":"` + secret + `"}`
	var method, path, ctype, raw string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path, ctype = r.Method, r.URL.RequestURI(), r.Header.Get("Content-Type")
		b, _ := io.ReadAll(r.Body)
		raw = string(b)
		switch r.Method {
		case http.MethodGet:
			_, _ = io.WriteString(w, listBody)
		case http.MethodPost:
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, createBody)
		case http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	wantUsed := time.Date(2026, 12, 9, 15, 4, 0, 0, time.UTC)
	wantList := "/v1/users/ada%2Fexample/api-keys"
	wantDelete := "/v1/users/ada%2Fexample/api-keys/key%2F1%25"
	for _, base := range []string{srv.URL, srv.URL + "/"} {
		c := accounts.NewWithClient(base, srv.Client())
		keys, err := c.ListAPIKeys(context.Background(), userID)
		if err != nil {
			t.Fatal(err)
		}
		if method != http.MethodGet || path != wantList || ctype != "" || raw != "" {
			t.Fatalf("list %s %s %q %q", method, path, ctype, raw)
		}
		if len(keys) != 2 || keys[0].LastUsedAt != nil || keys[0].Name != "nightly" || keys[1].LastUsedAt == nil || !keys[1].LastUsedAt.Equal(wantUsed) {
			t.Fatalf("%+v", keys)
		}
		created, err := c.CreateAPIKey(context.Background(), userID, name)
		if err != nil {
			t.Fatal(err)
		}
		if method != http.MethodPost || path != wantList || ctype != "application/json" || raw != `{"name":"ci-bot"}` {
			t.Fatalf("create %s %s %q %q", method, path, ctype, raw)
		}
		if created.Secret != secret || created.Name != name || created.Prefix != "asm_bbbb" || created.LastUsedAt != nil || created.ID == "" {
			t.Fatalf("%+v", created)
		}
		if err := c.DeleteAPIKey(context.Background(), userID, keyID); err != nil {
			t.Fatal(err)
		}
		if method != http.MethodDelete || path != wantDelete || ctype != "" || raw != "" {
			t.Fatalf("delete %s %s %q %q", method, path, ctype, raw)
		}
	}
}

func TestAPIKeyManagementNilItems(t *testing.T) {
	for _, body := range []string{`{"items":null}`, `{}`, `{"items":[]}`} {
		c := accountsClient(t, http.StatusOK, body)
		keys, err := c.ListAPIKeys(context.Background(), "user-1")
		if err != nil || keys == nil || len(keys) != 0 {
			t.Fatalf("%s err %v keys %#v", body, err, keys)
		}
	}
}

func TestAPIKeyManagementErrorsOmitSecretAndName(t *testing.T) {
	secret := "asm_" + strings.Repeat("b", 43)
	const name = "nightly-bot"
	noLeak := func(t *testing.T, err error) {
		t.Helper()
		if err == nil || strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), name) || strings.Contains(err.Error(), "asm_") {
			t.Fatalf("%v", err)
		}
	}
	for _, tc := range []struct {
		status int
		code   string
	}{
		{http.StatusBadRequest, "invalid_request"},
		{http.StatusNotFound, "not_found"},
		{http.StatusConflict, "limit_reached"},
	} {
		body := `{"error":{"code":"` + tc.code + `","message":"nope"}}`
		c := accountsClient(t, tc.status, body)
		_, err := c.CreateAPIKey(context.Background(), "user-1", name)
		if !accounts.IsStatus(err, tc.status) {
			t.Fatalf("create %d %v", tc.status, err)
		}
		noLeak(t, err)
		_, err = c.ListAPIKeys(context.Background(), "user-1")
		if !accounts.IsStatus(err, tc.status) {
			t.Fatalf("list %d %v", tc.status, err)
		}
		noLeak(t, err)
		err = c.DeleteAPIKey(context.Background(), "user-1", "key-1")
		if !accounts.IsStatus(err, tc.status) {
			t.Fatalf("delete %d %v", tc.status, err)
		}
		noLeak(t, err)
	}
	c := accountsClient(t, http.StatusInternalServerError, `{"error":{"code":"internal","message":"unavailable"}}`)
	_, err := c.CreateAPIKey(context.Background(), "user-1", name)
	if accounts.IsStatus(err, http.StatusBadRequest) || accounts.IsStatus(err, http.StatusNotFound) || accounts.IsStatus(err, http.StatusConflict) {
		t.Fatal(err)
	}
	noLeak(t, err)
	c = accountsClient(t, http.StatusOK, `not-json`)
	_, err = c.ListAPIKeys(context.Background(), "user-1")
	noLeak(t, err)
	c = accountsClient(t, http.StatusCreated, `not-json`)
	_, err = c.CreateAPIKey(context.Background(), "user-1", name)
	noLeak(t, err)
	down := accounts.NewWithClient("http://127.0.0.1:1", &http.Client{Timeout: 0})
	_, err = down.ListAPIKeys(context.Background(), "user-1")
	noLeak(t, err)
	_, err = down.CreateAPIKey(context.Background(), "user-1", name)
	noLeak(t, err)
	err = down.DeleteAPIKey(context.Background(), "user-1", "key-1")
	noLeak(t, err)
}
