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

func TestClientOverInProc(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/readyz":
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, "ok\n")
		case r.Method == http.MethodGet && r.URL.Path == "/v1/stations":
			_, _ = io.WriteString(w, `{"stations":[{"id":"s1","name":"Input","artifact":"entry","position":1,"createdAt":"2026-12-11T21:00:00Z"}]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/stations":
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":"s2","name":"Spec","artifact":"page","position":2,"createdAt":"2026-12-11T21:00:00Z"}`)
		default:
			http.NotFound(w, r)
		}
	})
	c := stations.NewWithClient(inproc.BaseURL, inproc.Client(h))
	if err := c.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	rows, err := c.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Name != "Input" || rows[0].Position != 1 {
		t.Fatalf("rows %+v", rows)
	}
	created, err := c.Create(context.Background(), []byte(`{"name":"Spec","artifact":"page"}`))
	if err != nil {
		t.Fatal(err)
	}
	if created.ID != "s2" || created.Position != 2 {
		t.Fatalf("created %+v", created)
	}
}

func TestClientUpdateAndDelete(t *testing.T) {
	var method, path, rawBody string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.EscapedPath()
		rawBody = ""
		if r.Body != nil {
			body, _ := io.ReadAll(r.Body)
			rawBody = string(body)
		}
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/missing") {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"code":"not_found","message":"station not found"}}`)
			return
		}
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `{"id":"s1","name":"Spec","artifact":"page","position":2,"createdAt":"2026-12-11T21:00:00Z","wipLimit":3}`)
	})
	c := stations.NewWithClient(inproc.BaseURL, inproc.Client(h))
	updated, err := c.Update(context.Background(), "a/b c", []byte(`{"name":"Spec"}`))
	if err != nil {
		t.Fatal(err)
	}
	if updated.ID != "s1" || updated.Name != "Spec" || updated.Position != 2 || method != http.MethodPatch || path != "/v1/stations/a%2Fb%20c" || rawBody != `{"name":"Spec"}` {
		t.Fatalf("update %s %s %q %+v", method, path, rawBody, updated)
	}
	if err := c.Delete(context.Background(), "a/b c"); err != nil {
		t.Fatal(err)
	}
	if method != http.MethodDelete || path != "/v1/stations/a%2Fb%20c" || rawBody != "" {
		t.Fatalf("delete %s %s %q", method, path, rawBody)
	}
	if _, err := c.Update(context.Background(), "missing", []byte(`{}`)); !stations.IsStatus(err, http.StatusNotFound) || !strings.Contains(err.Error(), "station not found") {
		t.Fatal(err)
	}
}

func TestClientMapsNameTaken(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		_, _ = io.WriteString(w, `{"error":{"code":"name_taken","message":"a station with this name already exists"}}`)
	})
	c := stations.NewWithClient(inproc.BaseURL, inproc.Client(h))
	_, err := c.Create(context.Background(), []byte(`{}`))
	if !stations.IsStatus(err, http.StatusConflict) {
		t.Fatalf("err %v", err)
	}
	if err == nil || !strings.Contains(err.Error(), "name_taken") {
		t.Fatal(err)
	}
}
