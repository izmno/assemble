package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/gateway/internal/auth"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/httpapi" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/mcp"     // pragma: allowlist secret
)

func TestListMcpSessions(t *testing.T) {
	connected := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	activeAt := connected.Add(4 * time.Minute)
	older := connected.Add(-time.Hour)
	fake := &fakeSessions{list: []mcp.Session{
		{ID: "7c1e5a52-3b0d-4c8e-9a41-0f2d6b7e8a13", ClientName: "Example Assistant", ClientVersion: "1.2.3", ConnectedAt: connected, LastActivityAt: activeAt},
		{ID: "8d2f6b63-4c1e-4d9f-8b52-1a3e7c8f9b24", ClientName: "Other", ConnectedAt: older, LastActivityAt: older},
	}}
	srv := sessionGateway(t, keyAccounts(), fake, func() time.Time { return activeAt }, nil)
	var raws []string
	for _, call := range []struct{ auth, cookie string }{{"", "sess"}, {bearer(apiKeySecret), ""}} {
		resp := keyCall(t, srv, http.MethodGet, "/api/me/mcp-sessions", "", call.auth, "", call.cookie)
		raw := readBody(t, resp)
		raws = append(raws, raw)
		var body httpapi.McpSessionList
		if resp.StatusCode != http.StatusOK || json.Unmarshal([]byte(raw), &body) != nil || len(body.Sessions) != 2 || fake.userID != apiOwner {
			t.Fatalf("list %d %s user %s", resp.StatusCode, raw, fake.userID)
		}
		first, second := body.Sessions[0], body.Sessions[1]
		if first.Id != fake.list[0].ID || second.Id != fake.list[1].ID || first.ClientName != "Example Assistant" || first.ClientVersion == nil || *first.ClientVersion != "1.2.3" || first.Status != httpapi.Active || !first.ConnectedAt.Equal(connected) || !first.LastActivityAt.Equal(activeAt) {
			t.Fatalf("first %+v second %+v", first, second)
		}
		if second.ClientVersion != nil || !strings.Contains(raw, `"clientVersion":null`) || second.Status != httpapi.Idle || second.ClientName != "Other" {
			t.Fatalf("version %s", raw)
		}
	}
	if raws[0] != raws[1] {
		t.Fatalf("cookie and key differ\n%s\n%s", raws[0], raws[1])
	}
}

func TestListMcpSessionsEmpty(t *testing.T) {
	fake := &fakeSessions{}
	srv := sessionGateway(t, keyAccounts(), fake, nil, nil)
	resp := keyCall(t, srv, http.MethodGet, "/api/me/mcp-sessions", "", "", "", "sess")
	raw := readBody(t, resp)
	if resp.StatusCode != http.StatusOK || strings.TrimSpace(raw) != `{"sessions":[]}` || fake.userID != apiOwner {
		t.Fatalf("%d %s user %s", resp.StatusCode, raw, fake.userID)
	}
}

func TestMcpSessionStatus(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	fake := &fakeSessions{}
	srv := sessionGateway(t, keyAccounts(), fake, func() time.Time { return now }, nil)
	cases := []struct {
		last, connected time.Duration
		zeroLast        bool
		want            httpapi.McpSessionStatus
	}{
		{0, -time.Hour, false, httpapi.Active},
		{-(4*time.Minute + 59*time.Second), -time.Hour, false, httpapi.Active},
		{-5 * time.Minute, -time.Hour, false, httpapi.Active},
		{-(5*time.Minute + time.Second), -time.Hour, false, httpapi.Idle},
		{time.Minute, -time.Hour, false, httpapi.Active},
		{0, -5 * time.Minute, true, httpapi.Active},
		{0, -(5*time.Minute + time.Second), true, httpapi.Idle},
	}
	for _, tc := range cases {
		last := now.Add(tc.last)
		if tc.zeroLast {
			last = time.Time{}
		}
		fake.list = []mcp.Session{{
			ID: "7c1e5a52-3b0d-4c8e-9a41-0f2d6b7e8a13", ClientName: "Example Assistant",
			ConnectedAt: now.Add(tc.connected), LastActivityAt: last,
		}}
		resp := keyCall(t, srv, http.MethodGet, "/api/me/mcp-sessions", "", "", "", "sess")
		raw := readBody(t, resp)
		var body httpapi.McpSessionList
		if resp.StatusCode != http.StatusOK || json.Unmarshal([]byte(raw), &body) != nil || len(body.Sessions) != 1 || body.Sessions[0].Status != tc.want {
			t.Fatalf("want %s last zero %v raw %s", tc.want, tc.zeroLast, raw)
		}
	}
}

func TestEndMcpSession(t *testing.T) {
	id := "7c1e5a52-3b0d-4c8e-9a41-0f2d6b7e8a13"
	fake := &fakeSessions{known: map[string]error{id: nil}}
	srv := sessionGateway(t, keyAccounts(), fake, nil, nil)
	path := "/api/me/mcp-sessions/" + id
	resp := keyCall(t, srv, http.MethodDelete, path, "", "", "assemble", "sess")
	if raw := readBody(t, resp); resp.StatusCode != http.StatusNoContent || raw != "" || fake.userID != apiOwner || fake.sessionID != id {
		t.Fatalf("delete %d %q user %s id %s", resp.StatusCode, raw, fake.userID, fake.sessionID)
	}
	for _, header := range []string{"", "nope"} {
		resp = keyCall(t, srv, http.MethodDelete, path, "", "", header, "sess")
		if resp.StatusCode != http.StatusForbidden {
			resp.Body.Close()
			t.Fatalf("cookie %q %d", header, resp.StatusCode)
		}
		assertExactError(t, resp, "forbidden", "missing X-Requested-With header")
		resp = keyCall(t, srv, http.MethodDelete, path, "", bearer(apiKeySecret), header, "")
		if raw := readBody(t, resp); resp.StatusCode != http.StatusNoContent || raw != "" || fake.userID != apiOwner {
			t.Fatalf("key %q %d %q user %s", header, resp.StatusCode, raw, fake.userID)
		}
	}
}

func TestMcpSessionAuth(t *testing.T) {
	id := "7c1e5a52-3b0d-4c8e-9a41-0f2d6b7e8a13"
	fake := &fakeSessions{known: map[string]error{id: nil}}
	srv := sessionGateway(t, keyAccounts(), fake, nil, nil)
	bad := bearer("asm_" + strings.Repeat("b", 43))
	calls := []struct{ method, path, header string }{
		{http.MethodGet, "/api/me/mcp-sessions", ""},
		{http.MethodDelete, "/api/me/mcp-sessions/" + id, "assemble"},
	}
	for _, call := range calls {
		resp := keyCall(t, srv, call.method, call.path, "", "", call.header, "")
		assertExactError(t, resp, "unauthenticated", "authentication required")
		for _, header := range []string{call.header, "nope"} {
			resp = keyCall(t, srv, call.method, call.path, "", bad, header, "")
			if resp.Header.Get("WWW-Authenticate") != "Bearer" {
				resp.Body.Close()
				t.Fatalf("www %s %q", call.method, resp.Header.Get("WWW-Authenticate"))
			}
			assertExactError(t, resp, "unauthenticated", "invalid API key")
		}
	}
	if fake.userID != "" {
		t.Fatalf("called mcp as %s", fake.userID)
	}
}

func TestEndMcpSessionNotFound(t *testing.T) {
	other := "8d2f6b63-4c1e-4d9f-8b52-1a3e7c8f9b24"
	ended := "9e306c74-5d2f-4e0a-9c63-2b4f8d90ac35"
	unknown := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	bad := "not-a-uuid"
	fake := &fakeSessions{known: map[string]error{
		other:   &mcp.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "connection not found"},
		ended:   &mcp.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "already ended"},
		bad:     &mcp.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "invalid request"},
		unknown: &mcp.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "connection not found"},
	}}
	srv := sessionGateway(t, keyAccounts(), fake, nil, nil)
	for _, id := range []string{unknown, other, ended, bad} {
		resp := keyCall(t, srv, http.MethodDelete, "/api/me/mcp-sessions/"+id, "", "", "assemble", "sess")
		if resp.StatusCode != http.StatusNotFound {
			resp.Body.Close()
			t.Fatalf("%s %d", id, resp.StatusCode)
		}
		assertExactError(t, resp, "not_found", "session not found")
		if fake.userID != apiOwner || fake.sessionID != id {
			t.Fatalf("user %s id %s", fake.userID, fake.sessionID)
		}
	}
}

func TestMcpSessionUpstreamErrors(t *testing.T) {
	id := "7c1e5a52-3b0d-4c8e-9a41-0f2d6b7e8a13"
	cases := []struct {
		err    error
		secret string
	}{
		{&mcp.APIError{Status: http.StatusServiceUnavailable, Code: "unavailable", Message: "temporarily unavailable"}, "temporarily unavailable"},
		{errors.New("database exploded"), "database exploded"},
	}
	for _, tc := range cases {
		var logs bytes.Buffer
		fake := &fakeSessions{listErr: tc.err, endErr: tc.err}
		srv := sessionGateway(t, keyAccounts(), fake, nil, slog.New(slog.NewTextHandler(&logs, nil)))
		for _, call := range []struct{ method, path, header string }{
			{http.MethodGet, "/api/me/mcp-sessions", ""},
			{http.MethodDelete, "/api/me/mcp-sessions/" + id, "assemble"},
		} {
			resp := keyCall(t, srv, call.method, call.path, "", "", call.header, "sess")
			raw := readBody(t, resp)
			if resp.StatusCode != http.StatusInternalServerError || strings.Contains(raw, tc.secret) || !strings.Contains(raw, `"code":"internal"`) || !strings.Contains(raw, `"message":"internal error"`) || !strings.Contains(logs.String(), "mcp sessions") || !strings.Contains(logs.String(), tc.secret) {
				t.Fatalf("%s %d %s log %s", call.method, resp.StatusCode, raw, logs.String())
			}
		}
	}
}

func TestMcpSessionsUnwired(t *testing.T) {
	srv := keyGateway(t, keyAccounts(), nil, nil, nil)
	resp := keyCall(t, srv, http.MethodGet, "/api/me/mcp-sessions", "", "", "", "")
	assertExactError(t, resp, "unauthenticated", "authentication required")
	resp = keyCall(t, srv, http.MethodGet, "/api/me/mcp-sessions", "", "", "", "sess")
	if raw := readBody(t, resp); resp.StatusCode != http.StatusOK || strings.TrimSpace(raw) != `{"sessions":[]}` {
		t.Fatalf("list %d %s", resp.StatusCode, raw)
	}
	path := "/api/me/mcp-sessions/7c1e5a52-3b0d-4c8e-9a41-0f2d6b7e8a13"
	resp = keyCall(t, srv, http.MethodDelete, path, "", "", "assemble", "")
	assertExactError(t, resp, "unauthenticated", "authentication required")
	resp = keyCall(t, srv, http.MethodDelete, path, "", "", "assemble", "sess")
	assertExactError(t, resp, "not_found", "session not found")
}

func sessionGateway(t *testing.T, users *fakeAccounts, sessions *fakeSessions, now func() time.Time, log *slog.Logger) *httptest.Server {
	t.Helper()
	h := httpapi.New(&fakeOIDC{}, users, &fakeStations{}, &fakeBoard{}, auth.Cookies{
		SessionName: "assemble_session",
		TxnName:     "assemble_oidc",
		Secret:      []byte("0123456789abcdef0123456789abcdef"),
		Secure:      false,
	}, nil, log)
	if sessions != nil {
		h = h.WithSessions(sessions)
	}
	if now != nil {
		h = h.WithClock(now)
	}
	srv := httptest.NewServer(httpapi.Router(h))
	t.Cleanup(srv.Close)
	return srv
}

type fakeSessions struct {
	userID    string
	sessionID string
	list      []mcp.Session
	listErr   error
	endErr    error
	known     map[string]error
}

func (f *fakeSessions) List(_ context.Context, userID string) ([]mcp.Session, error) {
	f.userID = userID
	if f.listErr != nil {
		return nil, f.listErr
	}
	if f.list == nil {
		return []mcp.Session{}, nil
	}
	return f.list, nil
}

func (f *fakeSessions) End(_ context.Context, userID, sessionID string) error {
	f.userID, f.sessionID = userID, sessionID
	if f.endErr != nil {
		return f.endErr
	}
	if f.known != nil {
		if err, ok := f.known[sessionID]; ok {
			return err
		}
	}
	return &mcp.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "connection not found"}
}
