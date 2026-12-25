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
	if len(rows) != 1 || rows[0]["name"] != "Proposal" || len(rows[0]) != 7 || rows[0]["wipLimit"] != nil {
		t.Fatalf("list changed %#v", rows[0])
	}
	worker, _ := rows[0]["worker"].(map[string]any)
	if worker == nil || worker["name"] != "Proposal worker" {
		t.Fatalf("worker %#v", rows[0]["worker"])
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

func TestStationConfigHistory(t *testing.T) {
	srv := newStations(t)
	id := postStation(t, srv, `{"name":"Proposal","artifact":"proposal"}`, http.StatusCreated)["id"].(string)
	base := srv.URL + "/v1/stations/" + id + "/config"
	history := base + "/history"
	missing := srv.URL + "/v1/stations/00000000-0000-4000-8000-000000000000/config/history"
	def := configJSON(t, "", "", "", false, false, "any_earlier", 0, nil)

	status, raw := callPath(t, http.MethodGet, history, "", nil)
	if status != http.StatusOK || !bytes.Contains(raw, []byte(`"revisions":[]`)) {
		t.Fatalf("empty %d %s", status, raw)
	}
	if status, raw = callPath(t, http.MethodPut, base, def, nil); status != http.StatusOK {
		t.Fatalf("save %d %s", status, raw)
	}
	status, raw = callPath(t, http.MethodGet, history, "", nil)
	if status != http.StatusOK || !bytes.Contains(raw, []byte(`"savedBy":null`)) || !bytes.Contains(raw, []byte(`"changed":[]`)) {
		t.Fatalf("null %d %s", status, raw)
	}
	blank := "   "
	if status, raw = callPath(t, http.MethodPut, base, configJSON(t, "", "", "", false, false, "any_earlier", 1, nil), map[string]string{"X-User-Id": blank}); status != http.StatusOK {
		t.Fatalf("blank %d %s", status, raw)
	}
	status, raw = callPath(t, http.MethodPut, base, configJSON(t, "A", "", "", false, false, "any_earlier", 2, nil), map[string]string{"X-User-Id": "  user-ada  "})
	if status != http.StatusOK {
		t.Fatalf("user %d %s", status, raw)
	}
	status, raw = callPath(t, http.MethodGet, history, "", nil)
	list := asJSON(t, raw)
	revs, _ := list["revisions"].([]any)
	if status != http.StatusOK || len(revs) != 3 {
		t.Fatalf("list %d %s", status, raw)
	}
	newest := revs[0].(map[string]any)
	changed, _ := newest["changed"].([]any)
	if newest["revision"] != 3.0 || newest["savedBy"] != "user-ada" || len(changed) != 1 || changed[0] != "guidelines" {
		t.Fatalf("newest %#v", newest)
	}
	oldest := revs[2].(map[string]any)
	if oldest["revision"] != 1.0 || oldest["savedBy"] != nil || len(oldest["changed"].([]any)) != 0 {
		t.Fatalf("oldest %#v", oldest)
	}
	status, raw = callPath(t, http.MethodGet, history+"/1", "", nil)
	got := asJSON(t, raw)
	if status != http.StatusOK || got["revision"] != 1.0 || got["guidelines"] != "" || got["updatedAt"] != oldest["savedAt"] || got["sendBack"] != "any_earlier" {
		t.Fatalf("rev1 %d %#v", status, got)
	}
	status, raw = callPath(t, http.MethodGet, history+"/3", "", nil)
	got = asJSON(t, raw)
	if status != http.StatusOK || got["guidelines"] != "A" || got["revision"] != 3.0 || got["updatedAt"] != newest["savedAt"] {
		t.Fatalf("rev3 %d %#v", status, got)
	}

	long := " " + strings.Repeat("u", 65) + " "
	status, raw = callPath(t, http.MethodPut, base, configJSON(t, "B", "", "", false, false, "any_earlier", 3, nil), map[string]string{"X-User-Id": long})
	if status != http.StatusBadRequest {
		t.Fatalf("long %d %s", status, raw)
	}
	assertAPI(t, raw, "invalid_request", "invalid request")
	if cur := getConfig(t, srv, id); cur["revision"] != 3.0 || cur["guidelines"] != "A" {
		t.Fatalf("unchanged %#v", cur)
	}
	exact := strings.Repeat("u", 64)
	status, raw = callPath(t, http.MethodPut, base, configJSON(t, "B", "", "", false, false, "any_earlier", 3, nil), map[string]string{"X-User-Id": " " + exact + " "})
	if status != http.StatusOK || asJSON(t, raw)["revision"] != 4.0 {
		t.Fatalf("exact %d %s", status, raw)
	}
	status, raw = callPath(t, http.MethodGet, history, "", nil)
	revs, _ = asJSON(t, raw)["revisions"].([]any)
	if status != http.StatusOK || revs[0].(map[string]any)["savedBy"] != exact {
		t.Fatalf("saved64 %d %s", status, raw)
	}

	cases := []struct {
		path, code, message string
		status              int
	}{
		{missing, "not_found", "station not found", http.StatusNotFound},
		{missing + "/1", "not_found", "station not found", http.StatusNotFound},
		{missing + "/0", "not_found", "station not found", http.StatusNotFound},
		{missing + "/-1", "not_found", "station not found", http.StatusNotFound},
		{history + "/0", "not_found", "revision not found", http.StatusNotFound},
		{history + "/-1", "not_found", "revision not found", http.StatusNotFound},
		{history + "/99", "not_found", "revision not found", http.StatusNotFound},
		{history + "/abc", "invalid_request", "invalid request", http.StatusBadRequest},
		{history + "/1.5", "invalid_request", "invalid request", http.StatusBadRequest},
	}
	for _, tc := range cases {
		status, raw = callPath(t, http.MethodGet, tc.path, "", nil)
		if status != tc.status {
			t.Fatalf("%s %d %s", tc.path, status, raw)
		}
		assertAPI(t, raw, tc.code, tc.message)
	}
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		for _, path := range []string{history, history + "/1"} {
			status, raw = callPath(t, method, path, `{}`, nil)
			if status != http.StatusMethodNotAllowed {
				t.Fatalf("%s %s %d %s", method, path, status, raw)
			}
			assertAPI(t, raw, "method_not_allowed", "method not allowed")
		}
	}
}

func callPath(t *testing.T, method, url, body string, header map[string]string) (int, []byte) {
	t.Helper()
	var rdr io.Reader
	if method != http.MethodGet && method != http.MethodDelete {
		rdr = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, url, rdr)
	if err != nil {
		t.Fatal(err)
	}
	if rdr != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for key, value := range header {
		req.Header.Set(key, value)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, raw
}

func asJSON(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("%s %v", raw, err)
	}
	return out
}

func assertAPI(t *testing.T, raw []byte, code, message string) {
	t.Helper()
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("%s %v", raw, err)
	}
	if body.Error.Code != code || body.Error.Message != message {
		t.Fatalf("%s", raw)
	}
}

func trim(body string) string {
	if len(body) > 80 {
		return body[:80]
	}
	return body
}
