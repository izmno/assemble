package board_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Izmno/assemble/pkg/inproc"                      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/board" // pragma: allowlist secret
)

func TestProjectClient(t *testing.T) {
	var method, path, body string
	var status int
	var reply string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		body = ""
		if r.Body != nil {
			raw, _ := io.ReadAll(r.Body)
			body = string(raw)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	})
	c := board.NewWithClient(inproc.BaseURL, inproc.Client(h))

	status = http.StatusOK
	reply = `{"projects":[{"id":"p1","name":"Assemble","description":null,"createdAt":"2026-12-08T12:00:00Z"},{"id":"p2","name":"Goblinery","description":"Maps","createdAt":"2026-12-09T12:00:00Z"}]}`
	list, err := c.ListProjects(context.Background())
	if err != nil || method != http.MethodGet || path != "/v1/projects" || len(list) != 2 || list[0].Name != "Assemble" || list[1].Name != "Goblinery" {
		t.Fatalf("list method %s path %s list %+v err %v", method, path, list, err)
	}

	reply = `{"projects":null}`
	list, err = c.ListProjects(context.Background())
	if err != nil || list == nil || len(list) != 0 {
		t.Fatalf("empty %+v err %v", list, err)
	}

	status = http.StatusCreated
	reply = `{"id":"p2","name":"Goblinery","description":null,"createdAt":"2026-12-09T12:00:00Z"}`
	created, err := c.CreateProject(context.Background(), []byte(`{"name":"Goblinery","description":null}`))
	if err != nil || method != http.MethodPost || path != "/v1/projects" || body != `{"name":"Goblinery","description":null}` || created.Name != "Goblinery" || created.Description != nil {
		t.Fatalf("create method %s path %s body %s created %+v err %v", method, path, body, created, err)
	}

	status = http.StatusOK
	reply = `{"id":"p2","name":"Goblinery","description":"Printable maps","createdAt":"2026-12-09T12:00:00Z"}`
	updated, err := c.UpdateProject(context.Background(), "p2", []byte(`{"description":"Printable maps"}`))
	if err != nil || method != http.MethodPatch || path != "/v1/projects/p2" || body != `{"description":"Printable maps"}` || updated.Description == nil || *updated.Description != "Printable maps" {
		t.Fatalf("update method %s path %s body %s updated %+v err %v", method, path, body, updated, err)
	}

	status = http.StatusConflict
	reply = `{"error":{"code":"name_taken","message":"name taken"}}`
	_, err = c.CreateProject(context.Background(), []byte(`{"name":"goblinery"}`))
	if !board.IsStatus(err, http.StatusConflict) || !strings.Contains(err.Error(), "name_taken") {
		t.Fatalf("conflict err %v", err)
	}

	status = http.StatusNotFound
	reply = `{"error":{"code":"not_found","message":"project not found"}}`
	_, err = c.UpdateProject(context.Background(), "missing", []byte(`{"name":"X"}`))
	if !board.IsStatus(err, http.StatusNotFound) {
		t.Fatalf("missing err %v", err)
	}

	status = http.StatusServiceUnavailable
	reply = `{"error":{"code":"internal","message":"board unavailable"}}`
	_, err = c.ListProjects(context.Background())
	if !board.IsStatus(err, http.StatusServiceUnavailable) {
		t.Fatalf("unavailable err %v", err)
	}
}
