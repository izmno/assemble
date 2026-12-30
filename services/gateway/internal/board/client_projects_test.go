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
	var method, path, body, user string
	var status int
	var reply string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		user = r.Header.Get("X-User-Id")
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
	reply = `{"projects":[{"id":"p1","name":"Assemble","description":null,"lineId":null,"createdAt":"2026-12-08T12:00:00Z"},{"id":"p2","name":"Goblinery","description":"Maps","lineId":"5b7e0000-0000-4000-8000-000000000001","createdAt":"2026-12-09T12:00:00Z"}]}`
	list, err := c.ListProjects(context.Background())
	if err != nil || method != http.MethodGet || path != "/v1/projects" || len(list) != 2 || list[0].Name != "Assemble" || list[0].LineID != nil || list[1].Name != "Goblinery" || list[1].LineID == nil || *list[1].LineID != "5b7e0000-0000-4000-8000-000000000001" {
		t.Fatalf("list method %s path %s list %+v err %v", method, path, list, err)
	}

	reply = `{"projects":null}`
	list, err = c.ListProjects(context.Background())
	if err != nil || list == nil || len(list) != 0 {
		t.Fatalf("empty %+v err %v", list, err)
	}

	status = http.StatusCreated
	reply = `{"id":"p2","name":"Goblinery","description":null,"lineId":null,"createdAt":"2026-12-09T12:00:00Z"}`
	created, err := c.CreateProject(context.Background(), []byte(`{"name":"Goblinery","description":null}`))
	if err != nil || method != http.MethodPost || path != "/v1/projects" || body != `{"name":"Goblinery","description":null}` || created.Name != "Goblinery" || created.Description != nil || created.LineID != nil {
		t.Fatalf("create method %s path %s body %s created %+v err %v", method, path, body, created, err)
	}

	status = http.StatusCreated
	reply = `{"id":"p3","name":"Lined","description":null,"lineId":"5b7e0000-0000-4000-8000-000000000001","createdAt":"2026-12-09T12:00:00Z"}`
	lined, err := c.CreateProject(context.Background(), []byte(`{"name":"Lined","lineId":"5b7e0000-0000-4000-8000-000000000001"}`))
	if err != nil || body != `{"name":"Lined","lineId":"5b7e0000-0000-4000-8000-000000000001"}` || lined.LineID == nil || *lined.LineID != "5b7e0000-0000-4000-8000-000000000001" {
		t.Fatalf("create line body %s created %+v err %v", body, lined, err)
	}

	status = http.StatusOK
	reply = `{"id":"p2","name":"Goblinery","description":"Printable maps","lineId":null,"createdAt":"2026-12-09T12:00:00Z"}`
	updated, err := c.UpdateProject(context.Background(), "p2", []byte(`{"description":"Printable maps"}`))
	if err != nil || method != http.MethodPatch || path != "/v1/projects/p2" || body != `{"description":"Printable maps"}` || updated.Description == nil || *updated.Description != "Printable maps" || updated.LineID != nil {
		t.Fatalf("update method %s path %s body %s updated %+v err %v", method, path, body, updated, err)
	}

	reply = `{"id":"p2","name":"Goblinery","description":"Printable maps","lineId":"5b7e0000-0000-4000-8000-000000000001","createdAt":"2026-12-09T12:00:00Z"}`
	updated, err = c.UpdateProject(context.Background(), "p2", []byte(`{"lineId":"5b7e0000-0000-4000-8000-000000000001"}`))
	if err != nil || body != `{"lineId":"5b7e0000-0000-4000-8000-000000000001"}` || updated.LineID == nil || *updated.LineID != "5b7e0000-0000-4000-8000-000000000001" {
		t.Fatalf("update line body %s updated %+v err %v", body, updated, err)
	}

	status = http.StatusBadRequest
	reply = `{"error":{"code":"invalid_request","message":"invalid request"}}`
	_, err = c.UpdateProject(context.Background(), "p2", []byte(`{"lineId":"9f9f0000-0000-4000-8000-000000000099"}`))
	if !board.IsStatus(err, http.StatusBadRequest) {
		t.Fatalf("unknown line err %v", err)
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

	status = http.StatusOK
	reply = `{"rules":"Keep it short.","revision":2}`
	rules, err := c.GetProjectRules(context.Background(), "p2")
	if err != nil || method != http.MethodGet || path != "/v1/projects/p2/rules" || rules.Rules != "Keep it short." || rules.Revision != 2 {
		t.Fatalf("get rules method %s path %s rules %+v err %v", method, path, rules, err)
	}

	status = http.StatusOK
	reply = `{"rules":"Updated.","revision":3}`
	saved, err := c.PutProjectRules(context.Background(), "p2", "usr_1", []byte(`{"rules":"Updated.","revision":2}`))
	if err != nil || method != http.MethodPut || path != "/v1/projects/p2/rules" || body != `{"rules":"Updated.","revision":2}` || user != "usr_1" || saved.Rules != "Updated." || saved.Revision != 3 {
		t.Fatalf("put rules method %s path %s body %s user %q saved %+v err %v", method, path, body, user, saved, err)
	}

	status = http.StatusOK
	reply = `{"revisions":[{"revision":2,"savedBy":"usr_1","savedAt":"2027-01-04T09:12:00Z"}]}`
	history, err := c.ListProjectRulesHistory(context.Background(), "p2")
	if err != nil || method != http.MethodGet || path != "/v1/projects/p2/rules/history" || len(history) != 1 || history[0].Revision != 2 || history[0].SavedBy == nil || *history[0].SavedBy != "usr_1" {
		t.Fatalf("history method %s path %s history %+v err %v", method, path, history, err)
	}

	reply = `{"revisions":null}`
	history, err = c.ListProjectRulesHistory(context.Background(), "p2")
	if err != nil || history == nil || len(history) != 0 {
		t.Fatalf("empty history %+v err %v", history, err)
	}

	reply = `{"rules":"Components: maps, printer.","revision":1}`
	kept, err := c.GetProjectRulesHistoryRevision(context.Background(), "p2", 1)
	if err != nil || method != http.MethodGet || path != "/v1/projects/p2/rules/history/1" || kept.Rules != "Components: maps, printer." || kept.Revision != 1 {
		t.Fatalf("kept method %s path %s kept %+v err %v", method, path, kept, err)
	}

	status = http.StatusNotFound
	reply = `{"error":{"code":"not_found","message":"project not found"}}`
	_, err = c.GetProjectRules(context.Background(), "missing")
	if !board.IsStatus(err, http.StatusNotFound) {
		t.Fatalf("missing get err %v", err)
	}
	_, err = c.PutProjectRules(context.Background(), "missing", "usr_1", []byte(`{"rules":"","revision":0}`))
	if !board.IsStatus(err, http.StatusNotFound) {
		t.Fatalf("missing put err %v", err)
	}
	_, err = c.ListProjectRulesHistory(context.Background(), "missing")
	if !board.IsStatus(err, http.StatusNotFound) {
		t.Fatalf("missing history err %v", err)
	}
	_, err = c.GetProjectRulesHistoryRevision(context.Background(), "missing", 1)
	if !board.IsStatus(err, http.StatusNotFound) {
		t.Fatalf("missing kept err %v", err)
	}

	status = http.StatusConflict
	reply = `{"error":{"code":"stale_revision","message":"rules were changed by someone else"}}`
	_, err = c.PutProjectRules(context.Background(), "p2", "usr_1", []byte(`{"rules":"Updated.","revision":1}`))
	if !board.IsStatus(err, http.StatusConflict) || !strings.Contains(err.Error(), "stale_revision") {
		t.Fatalf("stale err %v", err)
	}

	status = http.StatusBadRequest
	reply = `{"error":{"code":"invalid_request","message":"invalid request"}}`
	_, err = c.PutProjectRules(context.Background(), "p2", "usr_1", []byte(`{"rules":"`+strings.Repeat("a", 10001)+`","revision":2}`))
	if !board.IsStatus(err, http.StatusBadRequest) {
		t.Fatalf("too long err %v", err)
	}
}
