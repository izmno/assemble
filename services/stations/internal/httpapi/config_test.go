package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestStationConfigRoundTrip(t *testing.T) {
	srv := newStations(t)
	created := postStation(t, srv, `{"name":"Proposal","artifact":"proposal"}`, http.StatusCreated)
	id := created["id"].(string)

	def := getConfig(t, srv, id)
	if def["guidelines"] != "" || def["sendBack"] != "any_earlier" || def["revision"] != 0.0 || def["updatedAt"] != nil {
		t.Fatalf("default %#v", def)
	}
	builder := def["builder"].(map[string]any)
	inspector := def["inspector"].(map[string]any)
	if builder["instructions"] != "" || inspector["enabled"] != false || inspector["instructions"] != "" || inspector["blocksApproval"] != false {
		t.Fatalf("default agents %#v", def)
	}

	body := configJSON(t, "A proposal has a goal", "Draft the proposal", "Check against the guidelines", true, true, "previous_only", 0, nil)
	saved := putConfig(t, srv, id, body, http.StatusOK)
	if saved["guidelines"] != "A proposal has a goal" || saved["revision"] != 1.0 || saved["updatedAt"] == nil || saved["sendBack"] != "previous_only" {
		t.Fatalf("saved %#v", saved)
	}
	if _, err := time.Parse(time.RFC3339, saved["updatedAt"].(string)); err != nil {
		t.Fatal(err)
	}
	again := getConfig(t, srv, id)
	if again["guidelines"] != saved["guidelines"] || again["revision"] != 1.0 || again["updatedAt"] != saved["updatedAt"] {
		t.Fatalf("get %#v", again)
	}

	ignored := configJSON(t, "A proposal has a goal", "Draft the proposal", "Check against the guidelines", true, true, "previous_only", 1, map[string]any{"updatedAt": 1})
	next := putConfig(t, srv, id, ignored, http.StatusOK)
	if next["revision"] != 2.0 || next["updatedAt"] == saved["updatedAt"] {
		t.Fatalf("ignored updatedAt %#v", next)
	}

	rows := listStations(t, srv)
	if len(rows) != 1 || rows[0]["name"] != "Proposal" || len(rows[0]) != 6 || rows[0]["wipLimit"] != nil {
		t.Fatalf("list changed %#v", rows[0])
	}
}

func TestStationConfigConflictChangesNothing(t *testing.T) {
	srv := newStations(t)
	id := postStation(t, srv, `{"name":"Proposal","artifact":"proposal"}`, http.StatusCreated)["id"].(string)
	putConfig(t, srv, id, configJSON(t, "A", "", "", false, false, "any_earlier", 0, nil), http.StatusOK)
	resp := putConfigRaw(t, srv, id, configJSON(t, "B", "", "", false, false, "any_earlier", 0, nil))
	if resp.StatusCode != http.StatusConflict {
		resp.Body.Close()
		t.Fatalf("status %d", resp.StatusCode)
	}
	assertCode(t, resp, "revision_conflict")
	got := getConfig(t, srv, id)
	if got["guidelines"] != "A" || got["revision"] != 1.0 {
		t.Fatalf("changed %#v", got)
	}
}

func TestStationConfigRejectsInvalidBodies(t *testing.T) {
	srv := newStations(t)
	id := postStation(t, srv, `{"name":"Proposal","artifact":"proposal"}`, http.StatusCreated)["id"].(string)
	long := strings.Repeat("ü", 20001)
	builderLong := strings.Repeat("a", 10001)
	bodies := []string{
		`not json`,
		`null`,
		`[]`,
		`{}`,
		configJSON(t, long, "", "", false, false, "any_earlier", 0, nil),
		configJSON(t, strings.Repeat("ü", 20000), builderLong, "", false, false, "any_earlier", 0, nil),
		configJSON(t, strings.Repeat("a", 20000), "", builderLong, false, false, "any_earlier", 0, nil),
		configJSON(t, "", "", "", false, false, "later", 0, nil),
		`{"builder":{"instructions":""},"inspector":{"enabled":false,"instructions":"","blocksApproval":false},"sendBack":"any_earlier","revision":0}`,
		`{"guidelines":"","builder":{},"inspector":{"enabled":false,"instructions":"","blocksApproval":false},"sendBack":"any_earlier","revision":0}`,
		`{"guidelines":"","builder":{"instructions":"","extra":1},"inspector":{"enabled":false,"instructions":"","blocksApproval":false},"sendBack":"any_earlier","revision":0}`,
		`{"guidelines":"","builder":{"instructions":""},"inspector":{"enabled":"yes","instructions":"","blocksApproval":false},"sendBack":"any_earlier","revision":0}`,
		`{"guidelines":1,"builder":{"instructions":""},"inspector":{"enabled":false,"instructions":"","blocksApproval":false},"sendBack":"any_earlier","revision":0}`,
		`{"guidelines":"","builder":{"instructions":""},"inspector":{"enabled":false,"instructions":"","blocksApproval":false},"sendBack":"any_earlier","revision":0,"nope":true}`,
		`{"guidelines":"","builder":{"instructions":""},"inspector":{"enabled":false,"instructions":"","blocksApproval":false},"sendBack":"any_earlier","revision":-1}`,
		`{"guidelines":"","builder":{"instructions":""},"inspector":{"enabled":false,"instructions":"","blocksApproval":false},"sendBack":"any_earlier","revision":1.5}`,
		`{"guidelines":"","builder":{"instructions":""},"inspector":{"enabled":false,"instructions":"","blocksApproval":false},"sendBack":"any_earlier","revision":1.0}`,
		`{"guidelines":"","builder":{"instructions":""},"inspector":{"enabled":false,"instructions":"","blocksApproval":false},"sendBack":"any_earlier","revision":"0"}`,
		`{"guidelines":"","builder":null,"inspector":{"enabled":false,"instructions":"","blocksApproval":false},"sendBack":"any_earlier","revision":0}`,
		`{"guidelines":"","builder":{"instructions":""},"inspector":{"enabled":false,"instructions":"","blocksApproval":false},"sendBack":"any_earlier","revision":0}{"revision":1}`,
	}
	for _, body := range bodies {
		resp := putConfigRaw(t, srv, id, body)
		if resp.StatusCode != http.StatusBadRequest {
			resp.Body.Close()
			t.Fatalf("body %s status %d", trim(body), resp.StatusCode)
		}
		assertCode(t, resp, "invalid_request")
	}
	ok := putConfig(t, srv, id, configJSON(t, strings.Repeat("ü", 20000), strings.Repeat("b", 10000), strings.Repeat("c", 10000), false, false, "none", 0, nil), http.StatusOK)
	if ok["revision"] != 1.0 || ok["guidelines"] != strings.Repeat("ü", 20000) {
		t.Fatalf("boundary %#v", ok["revision"])
	}
	got := getConfig(t, srv, id)
	if got["revision"] != 1.0 {
		t.Fatalf("stored %#v", got["revision"])
	}
}

func TestStationConfigUnknownStation(t *testing.T) {
	srv := newStations(t)
	missing := "00000000-0000-4000-8000-000000000000"
	resp, err := http.Get(srv.URL + "/v1/stations/" + missing + "/config")
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusNotFound {
		resp.Body.Close()
		t.Fatalf("get %d", resp.StatusCode)
	}
	assertCode(t, resp, "not_found")

	valid := configJSON(t, "", "", "", false, false, "any_earlier", 0, nil)
	put := putConfigRaw(t, srv, missing, valid)
	if put.StatusCode != http.StatusNotFound {
		put.Body.Close()
		t.Fatalf("put %d", put.StatusCode)
	}
	assertCode(t, put, "not_found")

	bad := putConfigRaw(t, srv, missing, `{}`)
	if bad.StatusCode != http.StatusBadRequest {
		bad.Body.Close()
		t.Fatalf("bad unknown %d", bad.StatusCode)
	}
	assertCode(t, bad, "invalid_request")
}

func getConfig(t *testing.T, srv *httptest.Server, id string) map[string]any {
	t.Helper()
	resp, err := http.Get(srv.URL + "/v1/stations/" + id + "/config")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get %d %s", resp.StatusCode, raw)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func putConfig(t *testing.T, srv *httptest.Server, id, body string, want int) map[string]any {
	t.Helper()
	resp := putConfigRaw(t, srv, id, body)
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		t.Fatalf("put %d %s", resp.StatusCode, raw)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func putConfigRaw(t *testing.T, srv *httptest.Server, id, body string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPut, srv.URL+"/v1/stations/"+id+"/config", bytes.NewReader([]byte(body)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func configJSON(t *testing.T, guidelines, builder, inspector string, enabled, blocks bool, sendBack string, revision int, extra map[string]any) string {
	t.Helper()
	body := map[string]any{
		"guidelines": guidelines,
		"builder":    map[string]any{"instructions": builder},
		"inspector": map[string]any{
			"enabled":        enabled,
			"instructions":   inspector,
			"blocksApproval": blocks,
		},
		"sendBack": sendBack,
		"revision": revision,
	}
	for key, value := range extra {
		body[key] = value
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func trim(body string) string {
	if len(body) > 80 {
		return body[:80]
	}
	return body
}
