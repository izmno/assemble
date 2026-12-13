package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/mcp/internal/connections" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/httpapi"     // pragma: allowlist secret
)

const userID = "11111111-1111-4111-8111-111111111111"

func TestRecordsConnection(t *testing.T) {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	body := toolsListBody(1, "Codex", "0.9")
	for _, tc := range []struct {
		name, key string
		extra     map[string]any
	}{
		{"client_id", "oauth:app", map[string]any{"client_id": "app", "azp": "other", "iat": now.Unix()}},
		{"azp", "oauth:other", map[string]any{"azp": "other", "iat": now.Unix()}},
		{"unknown", "oauth:unknown", map[string]any{"iat": now.Unix()}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rg := newRig(t, nil)
			rg.useConnections(now)
			rec := call(rg.h, http.MethodPost, "/mcp", authHdr(rg.claims(t, tc.extra)), body)
			listed := mustList(t, rg, userID)
			if rec.Code != http.StatusOK || len(listed) != 1 || listed[0].ClientKey != tc.key || listed[0].ClientName != "Codex" || listed[0].ClientVersion != "0.9" {
				t.Fatalf("%d %+v %s", rec.Code, listed, rec.Body.String())
			}
		})
	}
}

func TestAPIKeyAndRejectedRequests(t *testing.T) {
	now := time.Date(2026, 6, 2, 0, 0, 0, 0, time.UTC)
	rg := newRig(t, nil)
	rg.useConnections(now)
	tok := rg.claims(t, map[string]any{"client_id": "app", "iat": now.Unix()})
	if rec := call(rg.h, http.MethodPost, "/mcp", map[string]string{"Authorization": "Bearer " + tok}, `{"jsonrpc":"2.0","method":"tools/list","id":1}`); rec.Code != http.StatusUnsupportedMediaType {
		t.Fatal(rec.Body.String())
	}
	if rec := call(rg.h, http.MethodPost, "/mcp", authHdr(tok), `{`); rec.Code != http.StatusBadRequest || len(mustList(t, rg, userID)) != 0 {
		t.Fatalf("recorded %d %s", rec.Code, rec.Body.String())
	}
	body := toolsListBody(1, "KeyClient", "2")
	if rec := call(rg.h, http.MethodPost, "/mcp", authHdr(fakeAPIKey), body); rec.Code != http.StatusOK {
		t.Fatal(rec.Body.String())
	}
	listed := mustList(t, rg, userID)
	if len(listed) != 1 || listed[0].ClientKey != "key:22222222-2222-4222-8222-222222222222" || listed[0].ClientName != "KeyClient" || listed[0].ClientVersion != "2" {
		t.Fatalf("%+v", listed)
	}
}

func TestEndedTokenMatchesRejectedJWT(t *testing.T) {
	now := time.Date(2026, 6, 4, 12, 0, 0, 0, time.UTC)
	rg := newRig(t, nil)
	rg.useConnections(now)
	body := toolsList()
	old := rg.claims(t, map[string]any{"client_id": "app", "iat": now.Add(-time.Hour).Unix()})
	if call(rg.h, http.MethodPost, "/mcp", authHdr(old), body).Code != http.StatusOK || call(rg.h, http.MethodPost, "/mcp", authHdr(fakeAPIKey), body).Code != http.StatusOK {
		t.Fatal("setup")
	}
	var oauthID, keyID string
	for _, rec := range mustList(t, rg, userID) {
		if strings.HasPrefix(rec.ClientKey, "oauth:") {
			oauthID = rec.ID
		} else {
			keyID = rec.ID
		}
	}
	if err := rg.conns.End(context.Background(), userID, oauthID); err != nil {
		t.Fatal(err)
	}
	garbage := call(rg.h, http.MethodPost, "/mcp", authHdr("not-a-jwt"), body)
	got := call(rg.h, http.MethodPost, "/mcp", authHdr(old), body)
	if got.Code != garbage.Code || got.Header().Get("WWW-Authenticate") != garbage.Header().Get("WWW-Authenticate") || got.Body.String() != garbage.Body.String() {
		t.Fatalf("old %d %q %s", got.Code, got.Header().Get("WWW-Authenticate"), got.Body.String())
	}
	newer := rg.claims(t, map[string]any{"client_id": "app", "iat": now.Add(time.Second).Unix()})
	if rec := call(rg.h, http.MethodPost, "/mcp", authHdr(newer), body); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"tools"`) {
		t.Fatalf("newer %d %s", rec.Code, rec.Body.String())
	}
	if err := rg.conns.End(context.Background(), userID, keyID); err != nil {
		t.Fatal(err)
	}
	got = call(rg.h, http.MethodPost, "/mcp", authHdr(fakeAPIKey), body)
	if got.Code != garbage.Code || got.Header().Get("WWW-Authenticate") != garbage.Header().Get("WWW-Authenticate") || got.Body.String() != garbage.Body.String() {
		t.Fatalf("key %d %q %s", got.Code, got.Header().Get("WWW-Authenticate"), got.Body.String())
	}
}

func TestLegacyInitializeKeepsClientName(t *testing.T) {
	now := time.Date(2026, 6, 3, 12, 0, 0, 0, time.UTC)
	rg := newRig(t, nil)
	rg.useConnections(now)
	tok := rg.claims(t, map[string]any{"client_id": "app", "iat": now.Unix()})
	initBody := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"Legacy","version":"1.2"}}}`
	hdr := map[string]string{
		"Authorization":        "Bearer " + tok,
		"Content-Type":         "application/json",
		"Accept":               "application/json, text/event-stream",
		"MCP-Protocol-Version": "2025-06-18",
	}
	rec := call(rg.h, http.MethodPost, "/mcp", hdr, initBody)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"protocolVersion":"2025-06-18"`) || rec.Header().Get("Mcp-Session-Id") != "" {
		t.Fatalf("initialize %d session %q %s", rec.Code, rec.Header().Get("Mcp-Session-Id"), rec.Body.String())
	}
	rec = call(rg.h, http.MethodPost, "/mcp", hdr, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	listed := mustList(t, rg, userID)
	if rec.Code != http.StatusOK || len(listed) != 1 || listed[0].ClientKey != "oauth:app" || listed[0].ClientName != "Legacy" || listed[0].ClientVersion != "1.2" {
		t.Fatalf("follow-up %d %+v %s", rec.Code, listed, rec.Body.String())
	}
}

func TestConnectionStoreErrorAndOff(t *testing.T) {
	rg := newRig(t, nil)
	rg.conns = connections.New(failStore{}, nil)
	rg.h = rg.handler()
	tok := rg.claims(t, map[string]any{"client_id": "app", "iat": time.Now().Unix()})
	rec := call(rg.h, http.MethodPost, "/mcp", authHdr(tok), toolsList())
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("WWW-Authenticate") != "" || strings.Contains(rec.Body.String(), `"result"`) || !strings.Contains(rg.logs.String(), "connection record") {
		t.Fatalf("%d %q %s", rec.Code, rec.Header().Get("WWW-Authenticate"), rec.Body.String())
	}
	assertCode(t, rec, "unavailable")
	plain := newRig(t, nil)
	if rec := call(plain.h, http.MethodPost, "/mcp", authHdr(plain.token(t)), toolsList()); rec.Code != http.StatusOK {
		t.Fatal(rec.Body.String())
	}
	if listed, err := connections.New(plain.mem, nil).List(context.Background(), userID); err != nil || len(listed) != 0 {
		t.Fatal(err)
	}
	if rec := call(plain.h, http.MethodGet, "/v1/users/"+userID+"/connections", nil, ""); rec.Code != http.StatusNotFound {
		t.Fatal(rec.Body.String())
	}
}

func TestInternalConnections(t *testing.T) {
	clock := time.Date(2026, 6, 5, 12, 0, 0, 0, time.UTC)
	rg := newRig(t, nil)
	rg.conns = connections.New(rg.mem, func() time.Time { return clock })
	h := httpapi.NewInternal(rg.conns, nil)
	if rec := call(h, http.MethodGet, "/v1/users/"+userID+"/connections", nil, ""); strings.TrimSpace(rec.Body.String()) != `{"connections":[]}` || rec.Code != http.StatusOK {
		t.Fatalf("empty %d %s", rec.Code, rec.Body.String())
	}
	ctx := context.Background()
	if err := rg.conns.Observe(ctx, userID, connections.Client{Key: "oauth:a", Name: "A", Version: "1", IssuedAt: clock}); err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(time.Minute)
	if err := rg.conns.Observe(ctx, userID, connections.Client{Key: "oauth:b", Name: "B", Version: "2", IssuedAt: clock}); err != nil {
		t.Fatal(err)
	}
	rec := call(h, http.MethodGet, "/v1/users/"+userID+"/connections", nil, "")
	var body struct {
		Connections []struct {
			ID, ClientName, ClientVersion, ConnectedAt, LastActivityAt string
		}
	}
	if json.Unmarshal(rec.Body.Bytes(), &body) != nil || rec.Code != http.StatusOK || len(body.Connections) != 2 || body.Connections[0].ClientName != "B" || body.Connections[1].ClientName != "A" || body.Connections[0].ClientVersion != "2" || body.Connections[0].ConnectedAt != "2026-06-05T12:01:00Z" || body.Connections[0].LastActivityAt != "2026-06-05T12:01:00Z" || body.Connections[1].LastActivityAt != "2026-06-05T12:00:00Z" {
		t.Fatalf("%+v %s", body.Connections, rec.Body.String())
	}
	for _, id := range []string{body.Connections[0].ID, body.Connections[1].ID} {
		if del := call(h, http.MethodDelete, "/v1/users/"+userID+"/connections/"+id, nil, ""); del.Code != http.StatusNoContent || del.Body.Len() != 0 {
			t.Fatalf("delete %d %q", del.Code, del.Body.String())
		}
	}
	if again := call(h, http.MethodGet, "/v1/users/"+userID+"/connections", nil, ""); strings.TrimSpace(again.Body.String()) != `{"connections":[]}` {
		t.Fatal(again.Body.String())
	}
	if missing := call(h, http.MethodDelete, "/v1/users/"+userID+"/connections/"+body.Connections[0].ID, nil, ""); missing.Code != http.StatusNotFound || !strings.Contains(missing.Body.String(), "connection not found") {
		t.Fatal(missing.Body.String())
	}
	other := "44444444-4444-4444-8444-444444444444"
	if err := rg.conns.Observe(ctx, other, connections.Client{Key: "oauth:a", Name: "C", Version: "1", IssuedAt: clock}); err != nil {
		t.Fatal(err)
	}
	otherID := mustList(t, rg, other)[0].ID
	bad := "zzzzzzzz-zzzz-zzzz-zzzz-zzzzzzzzzzzz"
	for _, tc := range []struct {
		method, path, allow string
		code                int
	}{
		{http.MethodDelete, "/v1/users/" + userID + "/connections/" + otherID, "", http.StatusNotFound},
		{http.MethodGet, "/v1/users/bad/connections", "", http.StatusBadRequest},
		{http.MethodGet, "/v1/users/" + bad + "/connections", "", http.StatusBadRequest},
		{http.MethodGet, "/v1/users/" + userID + "/connections/bad", "", http.StatusBadRequest},
		{http.MethodDelete, "/v1/users/" + userID + "/connections/" + bad, "", http.StatusBadRequest},
		{http.MethodPost, "/v1/users/" + userID + "/connections", http.MethodGet, http.StatusMethodNotAllowed},
		{http.MethodGet, "/v1/users/" + userID + "/connections/" + otherID, http.MethodDelete, http.StatusMethodNotAllowed},
		{http.MethodGet, "/v1/nope", "", http.StatusNotFound},
	} {
		got := call(h, tc.method, tc.path, nil, "")
		if got.Code != tc.code || (tc.allow != "" && got.Header().Get("Allow") != tc.allow) {
			t.Fatalf("%s %s %d Allow %q", tc.method, tc.path, got.Code, got.Header().Get("Allow"))
		}
	}
	for _, path := range []string{"/v1/users/" + userID + "/connections", "/v1/users/" + userID + "/connections/" + otherID} {
		if got := call(rg.handler(), http.MethodGet, path, nil, ""); got.Code != http.StatusNotFound {
			t.Fatalf("public %s %d", path, got.Code)
		}
	}
	if got := call(httpapi.NewInternal(connections.New(failStore{}, nil), nil), http.MethodGet, "/v1/users/"+userID+"/connections", nil, ""); got.Code != http.StatusServiceUnavailable || got.Header().Get("WWW-Authenticate") != "" {
		t.Fatalf("503 %d %s", got.Code, got.Body.String())
	}
}

type failStore struct{}

func (failStore) Get(context.Context, string, string) (connections.Record, bool, error) {
	return connections.Record{}, false, errors.New("db down")
}
func (failStore) Upsert(context.Context, connections.Record, time.Time) error {
	return errors.New("db down")
}
func (failStore) List(context.Context, string, time.Time, int) ([]connections.Record, error) {
	return nil, errors.New("db down")
}
func (failStore) End(context.Context, string, string, time.Time, time.Time) (bool, error) {
	return false, errors.New("db down")
}

func mustList(t *testing.T, rg *rig, user string) []connections.Record {
	t.Helper()
	recs, err := rg.conns.List(context.Background(), user)
	if err != nil {
		t.Fatal(err)
	}
	return recs
}
