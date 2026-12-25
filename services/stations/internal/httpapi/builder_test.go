package httpapi_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Izmno/assemble/services/stations/internal/agents" // pragma: allowlist secret
)

func TestBuilderConfigReadsWorkerAndClears(t *testing.T) {
	srv := newStations(t)
	spec := postStation(t, srv, `{"name":"Spec","artifact":"page"}`, http.StatusCreated)
	id := spec["id"].(string)
	putConfig(t, srv, id, configJSON(t, "keep", "Text A", "", false, false, "none", 0, nil), http.StatusOK)
	writer := postAgent(t, srv, `{"name":"Writer","instructions":"Text B"}`, http.StatusCreated)
	patchStation(t, srv, id, `{"workerId":"`+writer["id"].(string)+`"}`)

	got := getConfig(t, srv, id)
	builder := got["builder"].(map[string]any)
	if builder["instructions"] != "Text B" || got["guidelines"] != "keep" {
		t.Fatalf("read %#v", got)
	}

	patchStation(t, srv, id, `{"workerId":null}`)
	got = getConfig(t, srv, id)
	builder = got["builder"].(map[string]any)
	if builder["instructions"] != "" {
		t.Fatalf("cleared %#v", got)
	}
	status, raw := callPath(t, http.MethodGet, srv.URL+"/v1/stations/"+id+"/config/history/1", "", nil)
	hist := asJSON(t, raw)
	if status != http.StatusOK || hist["builder"].(map[string]any)["instructions"] != "Text A" {
		t.Fatalf("history %d %#v", status, hist)
	}
}

func TestBuilderConfigWritesSharedWorker(t *testing.T) {
	srv := newStations(t)
	spec := postStation(t, srv, `{"name":"Spec","artifact":"page"}`, http.StatusCreated)
	review := postStation(t, srv, `{"name":"Review","artifact":"notes"}`, http.StatusCreated)
	writer := postAgent(t, srv, `{"name":"Writer","instructions":"old"}`, http.StatusCreated)
	specID, reviewID, writerID := spec["id"].(string), review["id"].(string), writer["id"].(string)
	patchStation(t, srv, specID, `{"workerId":"`+writerID+`"}`)
	patchStation(t, srv, reviewID, `{"workerId":"`+writerID+`"}`)

	saved := putConfig(t, srv, specID, configJSON(t, "", "new", "", false, false, "any_earlier", 0, nil), http.StatusOK)
	if saved["builder"].(map[string]any)["instructions"] != "new" {
		t.Fatalf("saved %#v", saved)
	}
	other := getConfig(t, srv, reviewID)
	if other["builder"].(map[string]any)["instructions"] != "new" {
		t.Fatalf("shared %#v", other)
	}
	agent := agentByID(t, srv, writerID)
	if agent["instructions"] != "new" || agent["revision"] != 2.0 {
		t.Fatalf("agent %#v", agent)
	}

	putConfig(t, srv, specID, configJSON(t, "guidelines", "new", "", false, false, "any_earlier", 1, nil), http.StatusOK)
	agent = agentByID(t, srv, writerID)
	if agent["revision"] != 2.0 || agent["instructions"] != "new" {
		t.Fatalf("unchanged %#v", agent)
	}
	got := getConfig(t, srv, specID)
	if got["revision"] != 2.0 || got["guidelines"] != "guidelines" {
		t.Fatalf("station %#v", got)
	}
}

func TestBuilderConfigCreatesWorkerAndLimit(t *testing.T) {
	srv := newStations(t)
	spec := postStation(t, srv, `{"name":"Spec","artifact":"page"}`, http.StatusCreated)
	id := spec["id"].(string)
	putConfig(t, srv, id, configJSON(t, "", "", "", false, false, "none", 0, nil), http.StatusOK)
	rows := listStations(t, srv)
	if rows[0]["worker"] != nil {
		t.Fatalf("empty created worker %#v", rows[0])
	}
	if len(listAgents(t, srv)) != 0 {
		t.Fatal("agent created for empty builder")
	}

	postAgent(t, srv, `{"name":"Spec worker"}`, http.StatusCreated)
	putConfig(t, srv, id, configJSON(t, "", "draft", "", false, false, "none", 1, nil), http.StatusOK)
	rows = listStations(t, srv)
	worker := rows[0]["worker"].(map[string]any)
	if worker["name"] != "Spec worker 2" {
		t.Fatalf("collision %#v", worker)
	}
	got := getConfig(t, srv, id)
	if got["builder"].(map[string]any)["instructions"] != "draft" {
		t.Fatalf("draft %#v", got)
	}

	full := postStation(t, srv, `{"name":"Full","artifact":"full"}`, http.StatusCreated)
	for i := len(listAgents(t, srv)); i < agents.MaxAgents; i++ {
		postAgent(t, srv, fmt.Sprintf(`{"name":"N%03d"}`, i), http.StatusCreated)
	}
	resp := putConfigRaw(t, srv, full["id"].(string), configJSON(t, "keep", "nope", "", false, false, "none", 0, nil))
	if resp.StatusCode != http.StatusBadRequest {
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("limit %d %s", resp.StatusCode, raw)
	}
	assertCode(t, resp, "invalid_request")
	cfg := getConfig(t, srv, full["id"].(string))
	if cfg["revision"] != 0.0 || cfg["guidelines"] != "" || cfg["builder"].(map[string]any)["instructions"] != "" {
		t.Fatalf("changed %#v", cfg)
	}
	rows = listStations(t, srv)
	for _, row := range rows {
		if row["id"] == full["id"] && row["worker"] != nil {
			t.Fatalf("assigned %#v", row)
		}
	}
}

func TestBuilderConfigNoWorkerIsEmpty(t *testing.T) {
	srv := newStations(t)
	id := postStation(t, srv, `{"name":"Spec","artifact":"page"}`, http.StatusCreated)["id"].(string)
	got := getConfig(t, srv, id)
	if got["builder"].(map[string]any)["instructions"] != "" {
		t.Fatalf("default %#v", got)
	}
}

func agentByID(t *testing.T, srv *httptest.Server, id string) map[string]any {
	t.Helper()
	for _, row := range listAgents(t, srv) {
		if row["id"] == id {
			return row
		}
	}
	t.Fatalf("missing agent %s", id)
	return nil
}
