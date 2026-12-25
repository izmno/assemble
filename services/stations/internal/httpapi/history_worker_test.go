package httpapi_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestAgentInstructionEditAddsHistoryToAssignedStations(t *testing.T) {
	srv := newStations(t)
	spec := postStation(t, srv, `{"name":"Spec","artifact":"page"}`, http.StatusCreated)
	review := postStation(t, srv, `{"name":"Review","artifact":"notes"}`, http.StatusCreated)
	gone := postStation(t, srv, `{"name":"Gone","artifact":"old"}`, http.StatusCreated)
	writer := postAgent(t, srv, `{"name":"Writer","instructions":"old"}`, http.StatusCreated)
	specID, reviewID, goneID, writerID := spec["id"].(string), review["id"].(string), gone["id"].(string), writer["id"].(string)
	patchStation(t, srv, specID, `{"workerId":"`+writerID+`"}`)
	patchStation(t, srv, reviewID, `{"workerId":"`+writerID+`"}`)
	patchStation(t, srv, goneID, `{"workerId":"`+writerID+`"}`)
	putConfig(t, srv, specID, configJSON(t, "keep-spec", "old", "check", true, false, "previous_only", 1, nil), http.StatusOK)
	putConfig(t, srv, reviewID, configJSON(t, "keep-review", "old", "", false, false, "none", 1, nil), http.StatusOK)

	deleted := callStation(t, srv, http.MethodDelete, goneID, ``)
	deleted.Body.Close()
	if deleted.StatusCode != http.StatusNoContent {
		t.Fatalf("delete %d", deleted.StatusCode)
	}

	status, raw := callPath(t, http.MethodPatch, srv.URL+"/v1/agents/"+writerID, `{"revision":1,"instructions":"Do X"}`, map[string]string{"X-User-Id": "u1"})
	if status != http.StatusOK {
		t.Fatalf("patch agent %d %s", status, raw)
	}

	for _, id := range []string{specID, reviewID} {
		cfg := getConfig(t, srv, id)
		if cfg["revision"] != 3.0 || cfg["builder"].(map[string]any)["instructions"] != "Do X" {
			t.Fatalf("config %s %#v", id, cfg)
		}
		status, raw = callPath(t, http.MethodGet, srv.URL+"/v1/stations/"+id+"/config/history", "", nil)
		revs := asJSON(t, raw)["revisions"].([]any)
		newest := revs[0].(map[string]any)
		changed := newest["changed"].([]any)
		if status != http.StatusOK || newest["revision"] != 3.0 || newest["savedBy"] != "u1" || len(changed) != 1 || changed[0] != "builder" {
			t.Fatalf("history %s %d %s", id, status, raw)
		}
		status, raw = callPath(t, http.MethodGet, srv.URL+"/v1/stations/"+id+"/config/history/2", "", nil)
		prev := asJSON(t, raw)
		if status != http.StatusOK || prev["builder"].(map[string]any)["instructions"] != "old" {
			t.Fatalf("pre-change %s %d %#v", id, status, prev)
		}
		status, raw = callPath(t, http.MethodGet, srv.URL+"/v1/stations/"+id+"/config/history/3", "", nil)
		snap := asJSON(t, raw)
		if status != http.StatusOK || snap["builder"].(map[string]any)["instructions"] != "Do X" {
			t.Fatalf("snapshot %s %d %#v", id, status, snap)
		}
	}
	specCfg := getConfig(t, srv, specID)
	if specCfg["guidelines"] != "keep-spec" || specCfg["sendBack"] != "previous_only" || specCfg["inspector"].(map[string]any)["enabled"] != true {
		t.Fatalf("copied %#v", specCfg)
	}
	status, raw = callPath(t, http.MethodGet, srv.URL+"/v1/stations/"+goneID+"/config/history", "", nil)
	if status != http.StatusNotFound {
		t.Fatalf("deleted history %d %s", status, raw)
	}
}

func TestAgentRenameOnlyAddsNoStationHistory(t *testing.T) {
	srv := newStations(t)
	id := postStation(t, srv, `{"name":"Spec","artifact":"page"}`, http.StatusCreated)["id"].(string)
	writer := postAgent(t, srv, `{"name":"Writer","instructions":"keep"}`, http.StatusCreated)
	patchStation(t, srv, id, `{"workerId":"`+writer["id"].(string)+`"}`)
	before := getConfig(t, srv, id)
	status, raw := callPath(t, http.MethodPatch, srv.URL+"/v1/agents/"+writer["id"].(string), `{"revision":1,"name":"Lead writer"}`, map[string]string{"X-User-Id": "u1"})
	if status != http.StatusOK {
		t.Fatalf("rename %d %s", status, raw)
	}
	status, raw = callPath(t, http.MethodPatch, srv.URL+"/v1/agents/"+writer["id"].(string), `{"revision":2}`, nil)
	if status != http.StatusOK {
		t.Fatalf("noop %d %s", status, raw)
	}
	after := getConfig(t, srv, id)
	if after["revision"] != before["revision"] {
		t.Fatalf("revision %#v -> %#v", before, after)
	}
	status, raw = callPath(t, http.MethodGet, srv.URL+"/v1/stations/"+id+"/config/history", "", nil)
	revs := asJSON(t, raw)["revisions"].([]any)
	if status != http.StatusOK || len(revs) != 1 {
		t.Fatalf("history %d %s", status, raw)
	}
}

func TestStationWorkerChangeRecordsHistoryWhenTextChanges(t *testing.T) {
	srv := newStations(t)
	id := postStation(t, srv, `{"name":"Spec","artifact":"page"}`, http.StatusCreated)["id"].(string)
	writer := postAgent(t, srv, `{"name":"Writer","instructions":"Do X"}`, http.StatusCreated)
	empty := postAgent(t, srv, `{"name":"Empty"}`, http.StatusCreated)
	same := postAgent(t, srv, `{"name":"Same","instructions":"Do X"}`, http.StatusCreated)

	status, raw := callPath(t, http.MethodPatch, srv.URL+"/v1/stations/"+id, `{"workerId":"`+writer["id"].(string)+`"}`, map[string]string{"X-User-Id": "u2"})
	if status != http.StatusOK {
		t.Fatalf("assign %d %s", status, raw)
	}
	cfg := getConfig(t, srv, id)
	if cfg["revision"] != 1.0 || cfg["builder"].(map[string]any)["instructions"] != "Do X" || cfg["sendBack"] != "none" {
		t.Fatalf("initialized %#v", cfg)
	}
	status, raw = callPath(t, http.MethodGet, srv.URL+"/v1/stations/"+id+"/config/history", "", nil)
	revs := asJSON(t, raw)["revisions"].([]any)
	newest := revs[0].(map[string]any)
	changed := newest["changed"].([]any)
	if status != http.StatusOK || len(revs) != 1 || newest["revision"] != 1.0 || newest["savedBy"] != "u2" || changed[0] != "builder" {
		t.Fatalf("assign history %d %s", status, raw)
	}

	status, raw = callPath(t, http.MethodPatch, srv.URL+"/v1/stations/"+id, `{"workerId":"`+same["id"].(string)+`"}`, nil)
	if status != http.StatusOK {
		t.Fatalf("same text %d %s", status, raw)
	}
	cfg = getConfig(t, srv, id)
	if cfg["revision"] != 1.0 {
		t.Fatalf("same text revision %#v", cfg)
	}

	status, raw = callPath(t, http.MethodPatch, srv.URL+"/v1/stations/"+id, `{"workerId":null}`, map[string]string{"X-User-Id": "u2"})
	if status != http.StatusOK {
		t.Fatalf("clear %d %s", status, raw)
	}
	cfg = getConfig(t, srv, id)
	if cfg["revision"] != 2.0 || cfg["builder"].(map[string]any)["instructions"] != "" {
		t.Fatalf("cleared %#v", cfg)
	}
	status, raw = callPath(t, http.MethodGet, srv.URL+"/v1/stations/"+id+"/config/history/2", "", nil)
	snap := asJSON(t, raw)
	if status != http.StatusOK || snap["builder"].(map[string]any)["instructions"] != "" {
		t.Fatalf("clear snapshot %d %#v", status, snap)
	}

	blank := postStation(t, srv, `{"name":"Blank","artifact":"none"}`, http.StatusCreated)["id"].(string)
	status, raw = callPath(t, http.MethodPatch, srv.URL+"/v1/stations/"+blank, `{"workerId":"`+empty["id"].(string)+`"}`, nil)
	if status != http.StatusOK {
		t.Fatalf("empty assign %d %s", status, raw)
	}
	cfg = getConfig(t, srv, blank)
	if cfg["revision"] != 0.0 {
		t.Fatalf("empty assign %#v", cfg)
	}
	status, raw = callPath(t, http.MethodGet, srv.URL+"/v1/stations/"+blank+"/config/history", "", nil)
	if status != http.StatusOK || !strings.Contains(string(raw), `"revisions":[]`) {
		t.Fatalf("empty history %d %s", status, raw)
	}
}

func TestSharedWorkerConfigSavePropagatesHistory(t *testing.T) {
	srv := newStations(t)
	a := postStation(t, srv, `{"name":"A","artifact":"a"}`, http.StatusCreated)["id"].(string)
	b := postStation(t, srv, `{"name":"B","artifact":"b"}`, http.StatusCreated)["id"].(string)
	writer := postAgent(t, srv, `{"name":"Writer","instructions":"old"}`, http.StatusCreated)
	patchStation(t, srv, a, `{"workerId":"`+writer["id"].(string)+`"}`)
	patchStation(t, srv, b, `{"workerId":"`+writer["id"].(string)+`"}`)
	putConfig(t, srv, b, configJSON(t, "keep-b", "old", "look", true, true, "previous_only", 1, nil), http.StatusOK)

	status, raw := callPath(t, http.MethodPut, srv.URL+"/v1/stations/"+a+"/config", configJSON(t, "keep-a", "new", "", false, false, "any_earlier", 1, nil), map[string]string{"X-User-Id": "u3"})
	if status != http.StatusOK {
		t.Fatalf("save %d %s", status, raw)
	}
	saved := getConfig(t, srv, a)
	if saved["revision"] != 2.0 || saved["builder"].(map[string]any)["instructions"] != "new" {
		t.Fatalf("station A %#v", saved)
	}
	other := getConfig(t, srv, b)
	if other["revision"] != 3.0 || other["guidelines"] != "keep-b" || other["sendBack"] != "previous_only" || other["builder"].(map[string]any)["instructions"] != "new" {
		t.Fatalf("station B %#v", other)
	}
	status, raw = callPath(t, http.MethodGet, srv.URL+"/v1/stations/"+b+"/config/history", "", nil)
	newest := asJSON(t, raw)["revisions"].([]any)[0].(map[string]any)
	changed := newest["changed"].([]any)
	if status != http.StatusOK || newest["revision"] != 3.0 || newest["savedBy"] != "u3" || len(changed) != 1 || changed[0] != "builder" {
		t.Fatalf("B history %d %s", status, raw)
	}
	status, raw = callPath(t, http.MethodGet, srv.URL+"/v1/stations/"+b+"/config/history/2", "", nil)
	prev := asJSON(t, raw)
	if status != http.StatusOK || prev["builder"].(map[string]any)["instructions"] != "old" || prev["guidelines"] != "keep-b" {
		t.Fatalf("B snapshot %d %#v", status, prev)
	}

	status, raw = callPath(t, http.MethodPut, srv.URL+"/v1/stations/"+b+"/config", configJSON(t, "keep-b", "new", "look", true, true, "previous_only", 2, nil), nil)
	if status != http.StatusConflict {
		t.Fatalf("stale %d %s", status, raw)
	}
	assertAPI(t, raw, "revision_conflict", "the configuration was changed")
	if cur := getConfig(t, srv, b); cur["revision"] != 3.0 || cur["guidelines"] != "keep-b" {
		t.Fatalf("stale overwrite %#v", cur)
	}
}

func TestWorkerHistoryOmitsSavedByAndKeepsCap(t *testing.T) {
	srv := newStations(t)
	id := postStation(t, srv, `{"name":"Spec","artifact":"page"}`, http.StatusCreated)["id"].(string)
	writer := postAgent(t, srv, `{"name":"Writer","instructions":"v0"}`, http.StatusCreated)
	status, raw := callPath(t, http.MethodPatch, srv.URL+"/v1/stations/"+id, `{"workerId":"`+writer["id"].(string)+`"}`, nil)
	if status != http.StatusOK {
		t.Fatalf("assign %d %s", status, raw)
	}
	status, raw = callPath(t, http.MethodGet, srv.URL+"/v1/stations/"+id+"/config/history", "", nil)
	newest := asJSON(t, raw)["revisions"].([]any)[0].(map[string]any)
	if status != http.StatusOK || newest["savedBy"] != nil {
		t.Fatalf("omitted %d %s", status, raw)
	}

	for i := 1; i <= 105; i++ {
		status, raw = callPath(t, http.MethodPatch, srv.URL+"/v1/agents/"+writer["id"].(string), fmt.Sprintf(`{"revision":%d,"instructions":"v%d"}`, i, i), nil)
		if status != http.StatusOK {
			t.Fatalf("edit %d %d %s", i, status, raw)
		}
	}
	status, raw = callPath(t, http.MethodGet, srv.URL+"/v1/stations/"+id+"/config/history", "", nil)
	revs := asJSON(t, raw)["revisions"].([]any)
	if status != http.StatusOK || len(revs) != 100 {
		t.Fatalf("cap %d %s", status, raw)
	}
	if revs[0].(map[string]any)["revision"] != 106.0 || revs[99].(map[string]any)["revision"] != 7.0 {
		t.Fatalf("window %#v %#v", revs[0], revs[99])
	}
	status, raw = callPath(t, http.MethodGet, srv.URL+"/v1/stations/"+id+"/config/history/1", "", nil)
	first := asJSON(t, raw)
	if status != http.StatusOK || first["builder"].(map[string]any)["instructions"] != "v0" || first["guidelines"] != "" {
		t.Fatalf("first snapshot %d %#v", status, first)
	}
	status, raw = callPath(t, http.MethodPatch, srv.URL+"/v1/agents/"+writer["id"].(string), `{"revision":106,"instructions":"late"}`, map[string]string{"X-User-Id": "  "})
	if status != http.StatusOK {
		t.Fatalf("blank user %d %s", status, raw)
	}
	status, raw = callPath(t, http.MethodGet, srv.URL+"/v1/stations/"+id+"/config/history", "", nil)
	newest = asJSON(t, raw)["revisions"].([]any)[0].(map[string]any)
	if status != http.StatusOK || newest["savedBy"] != nil || newest["revision"] != 107.0 {
		t.Fatalf("blank savedBy %d %#v", status, newest)
	}
}
