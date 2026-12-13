package mcp_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/inproc"                    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/mcp" // pragma: allowlist secret
)

func TestClientList(t *testing.T) {
	body := `{"connections":[` +
		`{"id":"7c1e5a52-3b0d-4c8e-9a41-0f2d6b7e8a13","clientName":"Example Assistant","clientVersion":"1.2.3","connectedAt":"2026-12-13T12:00:00Z","lastActivityAt":"2026-12-13T12:04:00Z"},` +
		`{"id":"8d2f6b63-4c1e-4d9f-8b52-1a3e7c8f9b24","clientName":"Other","clientVersion":"","connectedAt":"2026-12-13T11:00:00Z","lastActivityAt":"2026-12-13T11:01:00Z"}]}`
	empty := []string{`{"connections":[]}`, `{"connections":null}`, `{}`}
	var respond string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.EscapedPath() != "/v1/users/user-1/connections" || r.Method != http.MethodGet {
			t.Errorf("request %s %s", r.Method, r.URL.EscapedPath())
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, respond)
	})
	c := mcp.NewWithClient(inproc.BaseURL, inproc.Client(h))
	respond = body
	list, err := c.List(context.Background(), "user-1")
	if err != nil || len(list) != 2 {
		t.Fatalf("list %v %v", list, err)
	}
	wantAt := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	if list[0].ID != "7c1e5a52-3b0d-4c8e-9a41-0f2d6b7e8a13" || list[0].ClientName != "Example Assistant" || list[0].ClientVersion != "1.2.3" || !list[0].ConnectedAt.Equal(wantAt) || !list[0].LastActivityAt.Equal(wantAt.Add(4*time.Minute)) {
		t.Fatalf("first %+v", list[0])
	}
	if list[1].ID != "8d2f6b63-4c1e-4d9f-8b52-1a3e7c8f9b24" || list[1].ClientVersion != "" || list[0].ID == list[1].ID {
		t.Fatalf("order %+v", list)
	}
	for _, respond = range empty {
		got, err := c.List(context.Background(), "user-1")
		if err != nil || got == nil || len(got) != 0 {
			t.Fatalf("empty %q %#v %v", respond, got, err)
		}
	}
}

func TestClientPathEscape(t *testing.T) {
	var got []string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.URL.EscapedPath())
		if r.Method == http.MethodGet {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"connections":[]}`)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	c := mcp.NewWithClient(inproc.BaseURL, inproc.Client(h))
	cases := []struct{ userID, sessionID string }{
		{"a/b", ".."},
		{"..", "a/b"},
	}
	for _, tc := range cases {
		if _, err := c.List(context.Background(), tc.userID); err != nil {
			t.Fatal(err)
		}
		if err := c.End(context.Background(), tc.userID, tc.sessionID); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{
		"GET /v1/users/a%2Fb/connections",
		"DELETE /v1/users/a%2Fb/connections/..",
		"GET /v1/users/../connections",
		"DELETE /v1/users/../connections/a%2Fb",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("paths\n%s", strings.Join(got, "\n"))
	}
	for _, path := range got {
		parts := strings.Split(strings.Trim(strings.Split(path, " ")[1], "/"), "/")
		if parts[0] != "v1" || parts[1] != "users" || parts[3] != "connections" {
			t.Fatalf("segment %s", path)
		}
	}
}

func TestClientErrors(t *testing.T) {
	cases := []struct {
		status          int
		body, code, msg string
	}{
		{http.StatusNotFound, `{"error":{"code":"not_found","message":"connection not found"}}`, "not_found", "connection not found"},
		{http.StatusBadRequest, `{"error":{"code":"invalid_request","message":"invalid request"}}`, "invalid_request", "invalid request"},
		{http.StatusServiceUnavailable, `{"error":{"code":"unavailable","message":"temporarily unavailable"}}`, "unavailable", "temporarily unavailable"},
		{http.StatusServiceUnavailable, `not json`, "internal", "mcp request failed"},
	}
	for _, tc := range cases {
		h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(tc.status)
			_, _ = io.WriteString(w, tc.body)
		})
		c := mcp.NewWithClient(inproc.BaseURL, inproc.Client(h))
		_, listErr := c.List(context.Background(), "user-1")
		endErr := c.End(context.Background(), "user-1", "sess")
		for _, err := range []error{listErr, endErr} {
			var api *mcp.APIError
			if !errors.As(err, &api) || !mcp.IsStatus(err, tc.status) || api.Code != tc.code || api.Message != tc.msg {
				t.Fatalf("status %d err %v", tc.status, err)
			}
		}
	}
}
