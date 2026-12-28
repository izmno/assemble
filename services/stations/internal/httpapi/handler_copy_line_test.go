package httpapi_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Izmno/assemble/services/stations/internal/agents"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/stations/internal/httpapi" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/stations/internal/line"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/stations/internal/lines"   // pragma: allowlist secret
)

func TestCopyLineCreatesNamedCopy(t *testing.T) {
	srv := newStations(t)
	seedThreeStations(t, srv)
	created := postLine(t, srv, `{"name":"Groundwork line","copyFrom":"`+lines.FirstID+`"}`, http.StatusCreated)
	if created["name"] != "Groundwork line" || created["id"] == "" || created["id"] == lines.FirstID {
		t.Fatalf("created %#v", created)
	}
	rows := listLines(t, srv)
	if len(rows) != 2 || rows[1]["id"] != created["id"] {
		t.Fatalf("lines %#v", rows)
	}
}

func TestCopyLineCopiesStationsWithNewIDs(t *testing.T) {
	srv := newStations(t)
	source := seedConfiguredLine(t, srv)
	created := postLine(t, srv, `{"name":"Groundwork line","copyFrom":"`+lines.FirstID+`"}`, http.StatusCreated)
	copied := listStationsQuery(t, srv, "lineId="+created["id"].(string))
	if len(copied) != 3 {
		t.Fatalf("copied %#v", copied)
	}
	wantNames := []string{"Change proposal", "Spec", "Implementation"}
	for i, row := range copied {
		if row["name"] != wantNames[i] || row["lineId"] != created["id"] {
			t.Fatalf("row %d %#v", i, row)
		}
		if row["id"] == source[i]["id"] {
			t.Fatalf("reused id %#v", row)
		}
		if row["artifact"] != source[i]["artifact"] || row["position"] != source[i]["position"] {
			t.Fatalf("settings %d %#v source %#v", i, row, source[i])
		}
		if row["wipLimit"] != source[i]["wipLimit"] {
			t.Fatalf("wip %d %#v", i, row)
		}
		assertSameWorker(t, row, source[i])
		got := getConfig(t, srv, row["id"].(string))
		src := getConfig(t, srv, source[i]["id"].(string))
		if got["guidelines"] != src["guidelines"] || got["sendBack"] != src["sendBack"] {
			t.Fatalf("config %d %#v source %#v", i, got, src)
		}
		if fmt.Sprint(got["inspector"]) != fmt.Sprint(src["inspector"]) {
			t.Fatalf("review %d %#v source %#v", i, got["inspector"], src["inspector"])
		}
		if got["builder"].(map[string]any)["instructions"] != src["builder"].(map[string]any)["instructions"] {
			t.Fatalf("builder %d %#v", i, got)
		}
	}
}

func TestCopyLineEmptySourceHasNoStations(t *testing.T) {
	srv := newStations(t)
	created := postLine(t, srv, `{"name":"Groundwork line","copyFrom":"`+lines.FirstID+`"}`, http.StatusCreated)
	if rows := listStationsQuery(t, srv, "lineId="+created["id"].(string)); len(rows) != 0 {
		t.Fatalf("copied %#v", rows)
	}
}

func TestCopyLineLeavesTheOtherLineAlone(t *testing.T) {
	srv := newStations(t)
	source := seedThreeStations(t, srv)
	created := postLine(t, srv, `{"name":"Groundwork line","copyFrom":"`+lines.FirstID+`"}`, http.StatusCreated)
	copied := listStationsQuery(t, srv, "lineId="+created["id"].(string))
	specID := copied[1]["id"].(string)
	renamed := patchStation(t, srv, specID, `{"name":"Design"}`)
	if renamed["name"] != "Design" {
		t.Fatalf("renamed %#v", renamed)
	}
	putConfig(t, srv, specID, configJSON(t, "changed", "", "look", true, true, "none", 1, nil), http.StatusOK)
	moved := patchStation(t, srv, specID, `{"position":1}`)
	if moved["position"] != 1.0 {
		t.Fatalf("moved %#v", moved)
	}
	deleted := callStation(t, srv, http.MethodDelete, copied[2]["id"].(string), ``)
	if deleted.StatusCode != http.StatusNoContent {
		deleted.Body.Close()
		t.Fatalf("delete %d", deleted.StatusCode)
	}
	deleted.Body.Close()

	kept := listStations(t, srv)
	if len(kept) != 3 || kept[1]["id"] != source[1]["id"] || kept[1]["name"] != "Spec" || kept[1]["position"] != 2.0 {
		t.Fatalf("source %#v", kept)
	}
	cfg := getConfig(t, srv, source[1]["id"].(string))
	if cfg["guidelines"] != "" || cfg["revision"] != 0.0 {
		t.Fatalf("source config %#v", cfg)
	}
}

func TestCopyLineSharesWorker(t *testing.T) {
	srv := newStations(t)
	spec := postStation(t, srv, `{"name":"Spec","artifact":"page"}`, http.StatusCreated)
	builder := postAgent(t, srv, `{"name":"Builder","instructions":"build it"}`, http.StatusCreated)
	patchStation(t, srv, spec["id"].(string), `{"workerId":"`+builder["id"].(string)+`"}`)
	created := postLine(t, srv, `{"name":"Groundwork line","copyFrom":"`+lines.FirstID+`"}`, http.StatusCreated)
	copied := listStationsQuery(t, srv, "lineId="+created["id"].(string))
	if len(copied) != 1 {
		t.Fatalf("copied %#v", copied)
	}
	assertWorker(t, copied[0], builder["id"].(string), "Builder")
	listed := listAgents(t, srv)
	if len(listed) != 1 {
		t.Fatalf("agents %#v", listed)
	}
	rev := int(listed[0]["revision"].(float64))
	patchAgent(t, srv, builder["id"].(string), fmt.Sprintf(`{"revision":%d,"name":"Lead builder","instructions":"build carefully"}`, rev), http.StatusOK)
	src := listStations(t, srv)[0]
	dst := listStationsQuery(t, srv, "lineId="+created["id"].(string))[0]
	assertWorker(t, src, builder["id"].(string), "Lead builder")
	assertWorker(t, dst, builder["id"].(string), "Lead builder")
	if getConfig(t, srv, src["id"].(string))["builder"].(map[string]any)["instructions"] != "build carefully" {
		t.Fatal("source instructions")
	}
	if getConfig(t, srv, dst["id"].(string))["builder"].(map[string]any)["instructions"] != "build carefully" {
		t.Fatal("copy instructions")
	}
}

func TestCopyLineHistoryStartsAgain(t *testing.T) {
	srv := newStations(t)
	spec := postStation(t, srv, `{"name":"Spec","artifact":"page"}`, http.StatusCreated)
	id := spec["id"].(string)
	for i := 0; i < 4; i++ {
		putConfig(t, srv, id, configJSON(t, fmt.Sprintf("rev%d", i+1), "", "", false, false, "none", i, nil), http.StatusOK)
	}
	if n := historyLen(t, srv, id); n != 4 {
		t.Fatalf("source history %d", n)
	}
	created := postLine(t, srv, `{"name":"Groundwork line","copyFrom":"`+lines.FirstID+`"}`, http.StatusCreated)
	copied := listStationsQuery(t, srv, "lineId="+created["id"].(string))
	if len(copied) != 1 {
		t.Fatalf("copied %#v", copied)
	}
	copyID := copied[0]["id"].(string)
	if n := historyLen(t, srv, copyID); n != 1 {
		t.Fatalf("copy history %d", n)
	}
	if historyLen(t, srv, id) != 4 {
		t.Fatal("source history changed")
	}
	cfg := getConfig(t, srv, copyID)
	if cfg["revision"] != 1.0 || cfg["guidelines"] != "rev4" {
		t.Fatalf("copy config %#v", cfg)
	}
}

func TestCopyLineLeavesSourceStationsInPlace(t *testing.T) {
	srv := newStations(t)
	source := seedThreeStations(t, srv)
	before := listStations(t, srv)
	postLine(t, srv, `{"name":"Groundwork line","copyFrom":"`+lines.FirstID+`"}`, http.StatusCreated)
	after := listStations(t, srv)
	if len(after) != 3 {
		t.Fatalf("source %#v", after)
	}
	for i := range before {
		if after[i]["id"] != before[i]["id"] || after[i]["id"] != source[i]["id"] || after[i]["position"] != before[i]["position"] {
			t.Fatalf("moved %#v", after)
		}
	}
}

func TestCopyLineUnknownSourceAddsNothing(t *testing.T) {
	srv := newStations(t)
	seedThreeStations(t, srv)
	before := listLines(t, srv)
	resp := postLineRaw(t, srv, `{"name":"Groundwork line","copyFrom":"`+unknownLineID+`"}`)
	if resp.StatusCode != http.StatusBadRequest {
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("status %d %s", resp.StatusCode, raw)
	}
	assertCode(t, resp, "invalid_request")
	after := listLines(t, srv)
	if len(after) != len(before) {
		t.Fatalf("lines %#v", after)
	}
	if rows := listStationsQuery(t, srv, "lineId=all"); len(rows) != 3 {
		t.Fatalf("stations %#v", rows)
	}
	for _, body := range []string{
		`{"name":"Groundwork line","copyFrom":1}`,
		`{"name":"Groundwork line","copyFrom":true}`,
		`{"name":"Groundwork line","copyFrom":{}}`,
		`{"name":"Groundwork line","copyFrom":[]}`,
		`{"name":"Groundwork line","copyFrom":""}`,
	} {
		bad := postLineRaw(t, srv, body)
		if bad.StatusCode != http.StatusBadRequest {
			raw, _ := io.ReadAll(bad.Body)
			bad.Body.Close()
			t.Fatalf("body %s status %d %s", body, bad.StatusCode, raw)
		}
		assertCode(t, bad, "invalid_request")
	}
	if len(listLines(t, srv)) != len(before) {
		t.Fatal("invalid copy stored a line")
	}
}

func TestCopyLineFailureStoresNothing(t *testing.T) {
	srv, copier := newStationsCopier(t)
	seedThreeStations(t, srv)
	beforeLines := listLines(t, srv)
	beforeStations := listStationsQuery(t, srv, "lineId=all")
	copier.SetCopyFailAfter(1)
	resp := postLineRaw(t, srv, `{"name":"Groundwork line","copyFrom":"`+lines.FirstID+`"}`)
	if resp.StatusCode != http.StatusInternalServerError {
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("status %d %s", resp.StatusCode, raw)
	}
	resp.Body.Close()
	if len(listLines(t, srv)) != len(beforeLines) {
		t.Fatalf("line stored %#v", listLines(t, srv))
	}
	if rows := listStationsQuery(t, srv, "lineId=all"); len(rows) != len(beforeStations) {
		t.Fatalf("stations %#v", rows)
	}
}

func TestCopyLineOmittedOrNullIsEmpty(t *testing.T) {
	srv := newStations(t)
	seedThreeStations(t, srv)
	created := postLine(t, srv, `{"name":"Goblinery line"}`, http.StatusCreated)
	if created["name"] != "Goblinery line" {
		t.Fatalf("created %#v", created)
	}
	if rows := listStationsQuery(t, srv, "lineId="+created["id"].(string)); len(rows) != 0 {
		t.Fatalf("omitted %#v", rows)
	}
	nullCopy := postLine(t, srv, `{"name":"Empty copy","copyFrom":null}`, http.StatusCreated)
	if rows := listStationsQuery(t, srv, "lineId="+nullCopy["id"].(string)); len(rows) != 0 {
		t.Fatalf("null %#v", rows)
	}
	if rows := listStations(t, srv); len(rows) != 3 {
		t.Fatalf("source %#v", rows)
	}
}

func TestCopyLineHonoursNameAndLimit(t *testing.T) {
	srv := newStations(t)
	seedThreeStations(t, srv)
	postLine(t, srv, `{"name":"Groundwork line"}`, http.StatusCreated)
	taken := postLineRaw(t, srv, `{"name":"groundwork line","copyFrom":"`+lines.FirstID+`"}`)
	if taken.StatusCode != http.StatusConflict {
		taken.Body.Close()
		t.Fatalf("taken %d", taken.StatusCode)
	}
	assertCode(t, taken, "name_taken")
	if rows := listStationsQuery(t, srv, "lineId=all"); len(rows) != 3 {
		t.Fatalf("copied after taken %#v", rows)
	}

	for i := 2; i < lines.MaxLines; i++ {
		postLine(t, srv, fmt.Sprintf(`{"name":"N%02d"}`, i), http.StatusCreated)
	}
	limit := postLineRaw(t, srv, `{"name":"overflow","copyFrom":"`+lines.FirstID+`"}`)
	if limit.StatusCode != http.StatusBadRequest {
		limit.Body.Close()
		t.Fatalf("limit %d", limit.StatusCode)
	}
	assertCode(t, limit, "invalid_request")
	if len(listLines(t, srv)) != lines.MaxLines {
		t.Fatal("count")
	}
	if rows := listStationsQuery(t, srv, "lineId=all"); len(rows) != 3 {
		t.Fatalf("copied after limit %#v", rows)
	}
}

func TestCopyLineRepeatedNameIsTaken(t *testing.T) {
	srv := newStations(t)
	seedThreeStations(t, srv)
	postLine(t, srv, `{"name":"Groundwork line","copyFrom":"`+lines.FirstID+`"}`, http.StatusCreated)
	again := postLineRaw(t, srv, `{"name":"Groundwork line","copyFrom":"`+lines.FirstID+`"}`)
	if again.StatusCode != http.StatusConflict {
		again.Body.Close()
		t.Fatalf("again %d", again.StatusCode)
	}
	assertCode(t, again, "name_taken")
}

func seedThreeStations(t *testing.T, srv *httptest.Server) []map[string]any {
	t.Helper()
	postStation(t, srv, `{"name":"Change proposal","artifact":"proposal"}`, http.StatusCreated)
	postStation(t, srv, `{"name":"Spec","artifact":"page"}`, http.StatusCreated)
	postStation(t, srv, `{"name":"Implementation","artifact":"change"}`, http.StatusCreated)
	return listStations(t, srv)
}

func seedConfiguredLine(t *testing.T, srv *httptest.Server) []map[string]any {
	t.Helper()
	first := postStation(t, srv, `{"name":"Change proposal","artifact":"proposal","wipLimit":2}`, http.StatusCreated)
	second := postStation(t, srv, `{"name":"Spec","artifact":"page","wipLimit":3}`, http.StatusCreated)
	third := postStation(t, srv, `{"name":"Implementation","artifact":"change"}`, http.StatusCreated)
	worker := postAgent(t, srv, `{"name":"Builder","instructions":"draft the spec"}`, http.StatusCreated)
	patchStation(t, srv, second["id"].(string), `{"workerId":"`+worker["id"].(string)+`"}`)
	putConfig(t, srv, first["id"].(string), configJSON(t, "propose", "", "check proposal", true, false, "previous_only", 0, nil), http.StatusOK)
	putConfig(t, srv, second["id"].(string), configJSON(t, "specify", "draft the spec", "check spec", true, true, "any_earlier", 1, nil), http.StatusOK)
	putConfig(t, srv, third["id"].(string), configJSON(t, "build", "", "", false, false, "none", 0, nil), http.StatusOK)
	return listStations(t, srv)
}

func newStationsCopier(t *testing.T) (*httptest.Server, *line.MemoryLines) {
	t.Helper()
	mem := line.NewMemory()
	store := agents.NewMemory()
	mem.SetAgents(store.Name)
	mem.SetWorkers(store)
	store.SetHistory(mem)
	copier := line.NewMemoryLines(lines.NewMemory(), mem)
	srv := httptest.NewServer(httpapi.Router(httpapi.New(line.New(mem), agents.New(store), lines.New(copier), nil, nil, nil)))
	t.Cleanup(srv.Close)
	return srv, copier
}

func historyLen(t *testing.T, srv *httptest.Server, id string) int {
	t.Helper()
	resp, err := http.Get(srv.URL + "/v1/stations/" + id + "/config/history")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("history %d %s", resp.StatusCode, raw)
	}
	var out struct {
		Revisions []map[string]any `json:"revisions"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return len(out.Revisions)
}

func assertSameWorker(t *testing.T, got, src map[string]any) {
	t.Helper()
	if src["worker"] == nil {
		if got["worker"] != nil {
			t.Fatalf("worker %#v want nil", got["worker"])
		}
		return
	}
	srcWorker := src["worker"].(map[string]any)
	assertWorker(t, got, srcWorker["id"].(string), srcWorker["name"].(string))
}
