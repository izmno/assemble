package stations_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Izmno/assemble/pkg/inproc"                         // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/stations" // pragma: allowlist secret
)

func TestClientLines(t *testing.T) {
	var method, path, rawBody string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.EscapedPath()
		rawBody = ""
		if r.Body != nil {
			body, _ := io.ReadAll(r.Body)
			rawBody = string(body)
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/lines":
			_, _ = io.WriteString(w, `{"lines":[{"id":"l1","name":"Main line","createdAt":"2026-12-11T21:00:00Z"},{"id":"l2","name":"Groundwork line","createdAt":"2026-12-12T21:00:00Z"}]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/lines":
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":"l3","name":"Goblinery line","createdAt":"2026-12-13T21:00:00Z"}`)
		case strings.HasSuffix(r.URL.Path, "/missing"):
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"code":"not_found","message":"line not found"}}`)
		case r.Method == http.MethodPatch:
			_, _ = io.WriteString(w, `{"id":"l3","name":"Map line","createdAt":"2026-12-13T21:00:00Z"}`)
		default:
			http.NotFound(w, r)
		}
	})
	c := stations.NewWithClient(inproc.BaseURL, inproc.Client(h))
	rows, err := c.ListLines(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Name != "Main line" || rows[1].Name != "Groundwork line" {
		t.Fatalf("rows %+v", rows)
	}
	created, err := c.CreateLine(context.Background(), []byte(`{"name":"Goblinery line"}`))
	if err != nil {
		t.Fatal(err)
	}
	if created.ID != "l3" || created.Name != "Goblinery line" || method != http.MethodPost || path != "/v1/lines" || rawBody != `{"name":"Goblinery line"}` {
		t.Fatalf("create %s %s %q %+v", method, path, rawBody, created)
	}
	copied, err := c.CreateLine(context.Background(), []byte(`{"name":"Groundwork line","copyFrom":"l1"}`))
	if err != nil {
		t.Fatal(err)
	}
	if copied.ID != "l3" || method != http.MethodPost || path != "/v1/lines" || rawBody != `{"name":"Groundwork line","copyFrom":"l1"}` {
		t.Fatalf("copy %s %s %q %+v", method, path, rawBody, copied)
	}
	updated, err := c.UpdateLine(context.Background(), "a/b c", []byte(`{"name":"Map line"}`))
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "Map line" || method != http.MethodPatch || path != "/v1/lines/a%2Fb%20c" || rawBody != `{"name":"Map line"}` {
		t.Fatalf("update %s %s %q %+v", method, path, rawBody, updated)
	}
	if _, err := c.UpdateLine(context.Background(), "missing", []byte(`{"name":"Map line"}`)); !stations.IsStatus(err, http.StatusNotFound) || !strings.Contains(err.Error(), "line not found") {
		t.Fatal(err)
	}
}
