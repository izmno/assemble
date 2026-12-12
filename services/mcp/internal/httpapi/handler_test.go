package httpapi_test

import (
	"context"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Izmno/assemble/services/mcp/internal/httpapi" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/tools"   // pragma: allowlist secret
)

func TestProbes(t *testing.T) {
	up := handler(nil, func() bool { return true })
	if rec := call(up, http.MethodGet, "/healthz", nil, ""); rec.Code != http.StatusOK || rec.Body.String() != "ok\n" {
		t.Fatalf("healthz %d %q", rec.Code, rec.Body.String())
	}
	if rec := call(up, http.MethodGet, "/readyz", nil, ""); rec.Code != http.StatusOK || rec.Body.String() != "ok\n" {
		t.Fatalf("readyz %d %q", rec.Code, rec.Body.String())
	}
	down := handler(nil, func() bool { return false })
	if rec := call(down, http.MethodGet, "/readyz", nil, ""); rec.Code != http.StatusServiceUnavailable || rec.Body.String() != "not ready\n" {
		t.Fatalf("not ready %d %q", rec.Code, rec.Body.String())
	}
}

// discover is a 2026-07-28 server/discover request.
const discover = `{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{"_meta":{` +
	`"io.modelcontextprotocol/clientCapabilities":{},` +
	`"io.modelcontextprotocol/clientInfo":{"name":"test","version":"v0"},` +
	`"io.modelcontextprotocol/protocolVersion":"2026-07-28"}}}`

var discoverHeaders = map[string]string{
	"Content-Type":         "application/json",
	"Accept":               "application/json, text/event-stream",
	"Mcp-Protocol-Version": "2026-07-28",
	"Mcp-Method":           "server/discover",
}

func TestOrigin(t *testing.T) {
	h := handler([]string{"http://localhost:8084", "https://Tools.Example.com"}, nil)
	cases := []struct {
		name   string
		origin string
		want   int
	}{
		{name: "foreign", origin: "https://evil.example", want: http.StatusForbidden},
		{name: "null", origin: "null", want: http.StatusForbidden},
		{name: "absent", want: http.StatusOK},
		{name: "public", origin: "HTTP://LocalHost:8084", want: http.StatusOK},
		{name: "allow-listed", origin: "https://tools.example.com", want: http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hdr := maps.Clone(discoverHeaders)
			if tc.origin != "" {
				hdr["Origin"] = tc.origin
			}
			rec := call(h, http.MethodPost, "/mcp", hdr, discover)
			if rec.Code != tc.want {
				t.Fatalf("%d %s", rec.Code, rec.Body.String())
			}
			if tc.want == http.StatusForbidden {
				assertCode(t, rec, "forbidden")
			}
		})
	}
}

// TestStateless checks ADR 0002 rule 3: no session id, and no GET stream
// or DELETE.
func TestStateless(t *testing.T) {
	h := handler(nil, nil)
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		rec := call(h, method, "/mcp", nil, "")
		if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != http.MethodPost {
			t.Fatalf("%s %d Allow %q", method, rec.Code, rec.Header().Get("Allow"))
		}
	}
	rec := call(h, http.MethodPost, "/mcp", discoverHeaders, discover)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, `"supportedVersions":[`) || !strings.Contains(body, `"2026-07-28"`) || !strings.Contains(body, `"name":"assemble"`) {
		t.Fatalf("discover %d %s", rec.Code, body)
	}
	if id := rec.Header().Get("Mcp-Session-Id"); id != "" {
		t.Fatalf("session id %q", id)
	}
}

// TestLegacyInitialize checks that a client on an older protocol version
// still gets its handshake from the stateless handler.
func TestLegacyInitialize(t *testing.T) {
	body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"v0"}}}`
	hdr := map[string]string{"Content-Type": "application/json", "Accept": "application/json, text/event-stream"}
	rec := call(handler(nil, nil), http.MethodPost, "/mcp", hdr, body)
	got := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(got, `"protocolVersion":"2025-06-18"`) || !strings.Contains(got, `"name":"assemble"`) || !strings.Contains(got, `"tools":{}`) {
		t.Fatalf("initialize %d %s", rec.Code, got)
	}
	if id := rec.Header().Get("Mcp-Session-Id"); id != "" {
		t.Fatalf("session id %q", id)
	}
}

// TestClient runs the SDK client against a real listener, through the
// logging wrapper, which must let event streams flush.
func TestClient(t *testing.T) {
	ts := httptest.NewServer(handler(nil, nil))
	defer ts.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "v0"}, nil)
	cs, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: ts.URL + "/mcp"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Tools) != 0 {
		t.Fatalf("tools %d", len(res.Tools))
	}
}

func TestBodyLimit(t *testing.T) {
	over := `{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{"pad":"` + strings.Repeat("a", 1<<20) + `"}}`
	rec := call(handler(nil, nil), http.MethodPost, "/mcp", discoverHeaders, over)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

func TestUnknownPath(t *testing.T) {
	rec := call(handler(nil, nil), http.MethodPost, "/nope", nil, "")
	if rec.Code != http.StatusNotFound || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("%d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	assertCode(t, rec, "not_found")
	if !strings.Contains(rec.Body.String(), `"message":"not found"`) {
		t.Fatalf("%s", rec.Body.String())
	}
}

func handler(allowed []string, ready func() bool) http.Handler {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv, err := tools.NewServer(tools.Deps{}, log)
	if err != nil {
		panic(err)
	}
	return httpapi.New(srv, allowed, ready, log)
}

func call(h http.Handler, method, target string, hdr map[string]string, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func assertCode(t *testing.T, rec *httptest.ResponseRecorder, code string) {
	t.Helper()
	if rec.Header().Get("Content-Type") != "application/json" || !strings.Contains(rec.Body.String(), `"code":"`+code+`"`) {
		t.Fatalf("content-type %q body %s", rec.Header().Get("Content-Type"), rec.Body.String())
	}
}
