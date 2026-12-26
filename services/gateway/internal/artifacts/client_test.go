package artifacts_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Izmno/assemble/pkg/inproc"                          // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/artifacts" // pragma: allowlist secret
)

func TestClientListCreateGet(t *testing.T) {
	var gotUser string
	var gotBody []byte
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/types":
			_, _ = io.WriteString(w, `{"types":[{"id":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"markdown","kind":"markdown","version":1,"mediaType":"text/markdown","maxBytes":null,"createdBy":null,"createdAt":"2026-12-08T12:00:00Z"},{"id":"bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb","name":"notes","kind":"markdown","version":1,"mediaType":"text/markdown","maxBytes":100,"createdBy":"user-ada","createdAt":"2026-12-08T12:00:00Z"}]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/types":
			gotUser = r.Header.Get("X-User-Id")
			gotBody, _ = io.ReadAll(r.Body)
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":"bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb","name":"notes","kind":"markdown","version":1,"mediaType":"text/markdown","maxBytes":100,"createdBy":"user-ada","createdAt":"2026-12-08T12:00:00Z"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/types/bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb":
			_, _ = io.WriteString(w, `{"id":"bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb","name":"notes","kind":"markdown","version":1,"mediaType":"text/markdown","maxBytes":100,"createdBy":"user-ada","createdAt":"2026-12-08T12:00:00Z"}`)
		default:
			http.NotFound(w, r)
		}
	})
	c := artifacts.NewWithClient(inproc.BaseURL, inproc.Client(h))
	rows, err := c.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Name != "markdown" || rows[1].Name != "notes" {
		t.Fatalf("list %+v", rows)
	}
	created, err := c.Create(context.Background(), "user-ada", []byte(`{"name":"notes","kind":"markdown","maxBytes":100}`))
	if err != nil {
		t.Fatal(err)
	}
	if created.Name != "notes" || gotUser != "user-ada" {
		t.Fatalf("created %+v user %q", created, gotUser)
	}
	if string(gotBody) != `{"name":"notes","kind":"markdown","maxBytes":100}` {
		t.Fatalf("body %s", gotBody)
	}
	got, err := c.Get(context.Background(), "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != created.ID || got.CreatedBy == nil || *got.CreatedBy != "user-ada" {
		t.Fatalf("get %+v", got)
	}
}

func TestClientPassesErrorBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]string{"code": "name_taken", "message": "a type with this name already exists"},
		})
	}))
	t.Cleanup(srv.Close)
	c := artifacts.New(srv.URL)
	_, err := c.Create(context.Background(), "user-ada", []byte(`{"name":"notes","kind":"markdown"}`))
	if !artifacts.IsStatus(err, http.StatusConflict) {
		t.Fatalf("err %v", err)
	}
}
