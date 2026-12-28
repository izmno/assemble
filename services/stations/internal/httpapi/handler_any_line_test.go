package httpapi_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Izmno/assemble/services/stations/internal/lines" // pragma: allowlist secret
)

const unknownLineID = "9f9f9f9f-9f9f-4f9f-8f9f-9f9f9f9f9f9f"

func TestAddStationToChosenLine(t *testing.T) {
	srv := newStations(t)
	second := postLine(t, srv, `{"name":"Discovery"}`, http.StatusCreated)
	created := postStation(t, srv, `{"lineId":"`+second["id"].(string)+`","name":"Spec","artifact":"Spec"}`, http.StatusCreated)
	if created["lineId"] != second["id"] || created["position"] != 1.0 || created["name"] != "Spec" {
		t.Fatalf("created %#v", created)
	}
	rows := listStationsQuery(t, srv, "lineId="+second["id"].(string))
	if len(rows) != 1 || rows[0]["id"] != created["id"] || rows[0]["position"] != 1.0 {
		t.Fatalf("list %#v", rows)
	}
}

func TestAddStationWithoutLineUsesFirstLine(t *testing.T) {
	srv := newStations(t)
	postStation(t, srv, `{"name":"Input","artifact":"entry"}`, http.StatusCreated)
	postStation(t, srv, `{"name":"Spec","artifact":"page"}`, http.StatusCreated)
	postStation(t, srv, `{"name":"Review","artifact":"notes"}`, http.StatusCreated)
	created := postStation(t, srv, `{"name":"Release","artifact":"Release"}`, http.StatusCreated)
	if created["position"] != 4.0 || created["lineId"] != lines.FirstID {
		t.Fatalf("omitted %#v", created)
	}
	nullLine := postStation(t, srv, `{"name":"Ship","artifact":"Ship","lineId":null}`, http.StatusCreated)
	if nullLine["position"] != 5.0 || nullLine["lineId"] != lines.FirstID {
		t.Fatalf("null %#v", nullLine)
	}
}

func TestListStationsOfOneLine(t *testing.T) {
	srv := newStations(t)
	second := postLine(t, srv, `{"name":"Discovery"}`, http.StatusCreated)
	id := second["id"].(string)
	build := postStation(t, srv, `{"lineId":"`+id+`","name":"Build","artifact":"Build"}`, http.StatusCreated)
	release := postStation(t, srv, `{"lineId":"`+id+`","name":"Release","artifact":"Release"}`, http.StatusCreated)
	rows := listStationsQuery(t, srv, "lineId="+id)
	if len(rows) != 2 || rows[0]["id"] != build["id"] || rows[1]["id"] != release["id"] {
		t.Fatalf("list %#v", rows)
	}
	if rows[0]["position"] != 1.0 || rows[1]["position"] != 2.0 {
		t.Fatalf("positions %#v", rows)
	}
}

func TestListEmptyLine(t *testing.T) {
	srv := newStations(t)
	postStation(t, srv, `{"name":"Input","artifact":"entry"}`, http.StatusCreated)
	second := postLine(t, srv, `{"name":"Discovery"}`, http.StatusCreated)
	rows := listStationsQuery(t, srv, "lineId="+second["id"].(string))
	if len(rows) != 0 {
		t.Fatalf("empty %#v", rows)
	}
}

func TestListStationsWithoutLineIsFirstLineOnly(t *testing.T) {
	srv := newStations(t)
	postStation(t, srv, `{"name":"Input","artifact":"entry"}`, http.StatusCreated)
	postStation(t, srv, `{"name":"Spec","artifact":"page"}`, http.StatusCreated)
	postStation(t, srv, `{"name":"Review","artifact":"notes"}`, http.StatusCreated)
	second := postLine(t, srv, `{"name":"Discovery"}`, http.StatusCreated)
	postStation(t, srv, `{"lineId":"`+second["id"].(string)+`","name":"Build","artifact":"Build"}`, http.StatusCreated)
	postStation(t, srv, `{"lineId":"`+second["id"].(string)+`","name":"Release","artifact":"Release"}`, http.StatusCreated)
	rows := listStations(t, srv)
	if len(rows) != 3 {
		t.Fatalf("list %#v", rows)
	}
	for _, row := range rows {
		if row["lineId"] != lines.FirstID {
			t.Fatalf("row %#v", row)
		}
	}
}

func TestListStationsOfAllLines(t *testing.T) {
	srv := newStations(t)
	firstA := postStation(t, srv, `{"name":"Input","artifact":"entry"}`, http.StatusCreated)
	firstB := postStation(t, srv, `{"name":"Spec","artifact":"page"}`, http.StatusCreated)
	firstC := postStation(t, srv, `{"name":"Review","artifact":"notes"}`, http.StatusCreated)
	second := postLine(t, srv, `{"name":"Discovery"}`, http.StatusCreated)
	laterA := postStation(t, srv, `{"lineId":"`+second["id"].(string)+`","name":"Build","artifact":"Build"}`, http.StatusCreated)
	laterB := postStation(t, srv, `{"lineId":"`+second["id"].(string)+`","name":"Release","artifact":"Release"}`, http.StatusCreated)
	rows := listStationsQuery(t, srv, "lineId=all")
	want := []any{firstA["id"], firstB["id"], firstC["id"], laterA["id"], laterB["id"]}
	if len(rows) != len(want) {
		t.Fatalf("list %#v", rows)
	}
	for i, id := range want {
		if rows[i]["id"] != id {
			t.Fatalf("row %d %#v want %v", i, rows[i], id)
		}
	}
}

func TestRemoveStationShiftsOnlyItsLine(t *testing.T) {
	srv := newStations(t)
	kept := postStation(t, srv, `{"name":"Input","artifact":"entry"}`, http.StatusCreated)
	second := postLine(t, srv, `{"name":"Discovery"}`, http.StatusCreated)
	id := second["id"].(string)
	build := postStation(t, srv, `{"lineId":"`+id+`","name":"Build","artifact":"Build"}`, http.StatusCreated)
	release := postStation(t, srv, `{"lineId":"`+id+`","name":"Release","artifact":"Release"}`, http.StatusCreated)
	resp := callStation(t, srv, http.MethodDelete, build["id"].(string), ``)
	if resp.StatusCode != http.StatusNoContent {
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("delete %d %s", resp.StatusCode, raw)
	}
	resp.Body.Close()
	onSecond := listStationsQuery(t, srv, "lineId="+id)
	if len(onSecond) != 1 || onSecond[0]["id"] != release["id"] || onSecond[0]["position"] != 1.0 {
		t.Fatalf("second %#v", onSecond)
	}
	onFirst := listStations(t, srv)
	if len(onFirst) != 1 || onFirst[0]["id"] != kept["id"] || onFirst[0]["position"] != 1.0 {
		t.Fatalf("first %#v", onFirst)
	}
}

func TestMoveStationShiftsOnlyItsLine(t *testing.T) {
	srv := newStations(t)
	first := postStation(t, srv, `{"name":"Input","artifact":"entry"}`, http.StatusCreated)
	postStation(t, srv, `{"name":"Spec","artifact":"page"}`, http.StatusCreated)
	second := postLine(t, srv, `{"name":"Discovery"}`, http.StatusCreated)
	id := second["id"].(string)
	build := postStation(t, srv, `{"lineId":"`+id+`","name":"Build","artifact":"Build"}`, http.StatusCreated)
	release := postStation(t, srv, `{"lineId":"`+id+`","name":"Release","artifact":"Release"}`, http.StatusCreated)
	moved := patchStation(t, srv, release["id"].(string), `{"position":1}`)
	if moved["position"] != 1.0 || moved["lineId"] != id {
		t.Fatalf("moved %#v", moved)
	}
	onSecond := listStationsQuery(t, srv, "lineId="+id)
	if len(onSecond) != 2 || onSecond[0]["id"] != release["id"] || onSecond[1]["id"] != build["id"] {
		t.Fatalf("second %#v", onSecond)
	}
	onFirst := listStations(t, srv)
	if len(onFirst) != 2 || onFirst[0]["id"] != first["id"] || onFirst[0]["position"] != 1.0 || onFirst[1]["position"] != 2.0 {
		t.Fatalf("first %#v", onFirst)
	}
}

func TestSameNameOnAnotherLineIsAllowed(t *testing.T) {
	srv := newStations(t)
	postStation(t, srv, `{"name":"Spec","artifact":"page"}`, http.StatusCreated)
	second := postLine(t, srv, `{"name":"Discovery"}`, http.StatusCreated)
	created := postStation(t, srv, `{"lineId":"`+second["id"].(string)+`","name":"Spec","artifact":"Spec"}`, http.StatusCreated)
	if created["name"] != "Spec" || created["lineId"] != second["id"] {
		t.Fatalf("created %#v", created)
	}
}

func TestSameNameOnTheSameLineIsTaken(t *testing.T) {
	srv := newStations(t)
	second := postLine(t, srv, `{"name":"Discovery"}`, http.StatusCreated)
	id := second["id"].(string)
	postStation(t, srv, `{"lineId":"`+id+`","name":"Spec","artifact":"Spec"}`, http.StatusCreated)
	resp := postRaw(t, srv, `{"lineId":"`+id+`","name":"spec","artifact":"other"}`)
	if resp.StatusCode != http.StatusConflict {
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("status %d %s", resp.StatusCode, raw)
	}
	assertCode(t, resp, "name_taken")
}

func TestFullLineDoesNotBlockAnotherLine(t *testing.T) {
	srv := newStations(t)
	fillLine(t, srv, "")
	second := postLine(t, srv, `{"name":"Discovery"}`, http.StatusCreated)
	created := postStation(t, srv, `{"lineId":"`+second["id"].(string)+`","name":"Build","artifact":"Build"}`, http.StatusCreated)
	if created["lineId"] != second["id"] || created["position"] != 1.0 {
		t.Fatalf("created %#v", created)
	}
}

func TestFullTargetLineIsRejected(t *testing.T) {
	srv := newStations(t)
	second := postLine(t, srv, `{"name":"Discovery"}`, http.StatusCreated)
	id := second["id"].(string)
	fillLine(t, srv, id)
	resp := postRaw(t, srv, `{"lineId":"`+id+`","name":"Extra","artifact":"Extra"}`)
	if resp.StatusCode != http.StatusBadRequest {
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("status %d %s", resp.StatusCode, raw)
	}
	assertCode(t, resp, "invalid_request")
}

func TestChangeAndRemoveStationOnAnotherLine(t *testing.T) {
	srv := newStations(t)
	second := postLine(t, srv, `{"name":"Discovery"}`, http.StatusCreated)
	id := second["id"].(string)
	build := postStation(t, srv, `{"lineId":"`+id+`","name":"Build","artifact":"Build"}`, http.StatusCreated)
	updated := patchStation(t, srv, build["id"].(string), `{"name":"Build step"}`)
	if updated["name"] != "Build step" || updated["lineId"] != id {
		t.Fatalf("updated %#v", updated)
	}
	resp := callStation(t, srv, http.MethodDelete, build["id"].(string), ``)
	if resp.StatusCode != http.StatusNoContent {
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("delete %d %s", resp.StatusCode, raw)
	}
	resp.Body.Close()
	if rows := listStationsQuery(t, srv, "lineId="+id); len(rows) != 0 {
		t.Fatalf("after delete %#v", rows)
	}
}

func TestPatchRejectsLineIDOnAnyLine(t *testing.T) {
	srv := newStations(t)
	second := postLine(t, srv, `{"name":"Discovery"}`, http.StatusCreated)
	id := second["id"].(string)
	build := postStation(t, srv, `{"lineId":"`+id+`","name":"Build","artifact":"Build"}`, http.StatusCreated)
	resp := callStation(t, srv, http.MethodPatch, build["id"].(string), `{"lineId":"`+lines.FirstID+`"}`)
	if resp.StatusCode != http.StatusBadRequest {
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("status %d %s", resp.StatusCode, raw)
	}
	assertCode(t, resp, "invalid_request")
	rows := listStationsQuery(t, srv, "lineId="+id)
	if len(rows) != 1 || rows[0]["lineId"] != id || rows[0]["name"] != "Build" {
		t.Fatalf("changed %#v", rows)
	}
}

func TestUnknownLineWhenListingAndAdding(t *testing.T) {
	srv := newStations(t)
	resp, err := http.Get(srv.URL + "/v1/stations?lineId=" + unknownLineID)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusNotFound {
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("list %d %s", resp.StatusCode, raw)
	}
	assertCode(t, resp, "not_found")

	added := postRaw(t, srv, `{"lineId":"`+unknownLineID+`","name":"Spec","artifact":"Spec"}`)
	if added.StatusCode != http.StatusBadRequest {
		raw, _ := io.ReadAll(added.Body)
		added.Body.Close()
		t.Fatalf("add %d %s", added.StatusCode, raw)
	}
	assertCode(t, added, "invalid_request")
	if rows := listStations(t, srv); len(rows) != 0 {
		t.Fatalf("created %#v", rows)
	}
}

func TestSecondLineStationConfigAndSharedWorker(t *testing.T) {
	srv := newStations(t)
	first := postStation(t, srv, `{"name":"Input","artifact":"entry"}`, http.StatusCreated)
	second := postLine(t, srv, `{"name":"Discovery"}`, http.StatusCreated)
	other := postStation(t, srv, `{"lineId":"`+second["id"].(string)+`","name":"Build","artifact":"Build"}`, http.StatusCreated)

	firstCfg := getConfig(t, srv, first["id"].(string))
	otherCfg := getConfig(t, srv, other["id"].(string))
	if keys := configKeys(firstCfg); keys != configKeys(otherCfg) {
		t.Fatalf("fields first %s other %s", keys, configKeys(otherCfg))
	}
	if otherCfg["revision"] != 0.0 || otherCfg["guidelines"] != firstCfg["guidelines"] {
		t.Fatalf("config %#v", otherCfg)
	}
	saved := putConfig(t, srv, other["id"].(string), configJSON(t, "keep", "", "", false, false, "none", 0, nil), http.StatusOK)
	if saved["guidelines"] != "keep" || saved["revision"] != 1.0 {
		t.Fatalf("saved %#v", saved)
	}
	hist, err := http.Get(srv.URL + "/v1/stations/" + other["id"].(string) + "/config/history")
	if err != nil {
		t.Fatal(err)
	}
	defer hist.Body.Close()
	if hist.StatusCode != http.StatusOK {
		t.Fatalf("history %d", hist.StatusCode)
	}

	writer := postAgent(t, srv, `{"name":"Writer"}`, http.StatusCreated)
	writerID := writer["id"].(string)
	assignedFirst := patchStation(t, srv, first["id"].(string), `{"workerId":"`+writerID+`"}`)
	assignedOther := patchStation(t, srv, other["id"].(string), `{"workerId":"`+writerID+`"}`)
	assertWorker(t, assignedFirst, writerID, "Writer")
	assertWorker(t, assignedOther, writerID, "Writer")
}

func listStationsQuery(t *testing.T, srv *httptest.Server, query string) []map[string]any {
	t.Helper()
	resp, err := http.Get(srv.URL + "/v1/stations?" + query)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("list %d %s", resp.StatusCode, raw)
	}
	var out struct {
		Stations []map[string]any `json:"stations"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if out.Stations == nil {
		t.Fatal("null stations")
	}
	return out.Stations
}

func fillLine(t *testing.T, srv *httptest.Server, lineID string) {
	t.Helper()
	for i := 0; i < 20; i++ {
		body := fmt.Sprintf(`{"name":"Station %d","artifact":"artifact"}`, i)
		if lineID != "" {
			body = fmt.Sprintf(`{"lineId":"%s","name":"Station %d","artifact":"artifact"}`, lineID, i)
		}
		postStation(t, srv, body, http.StatusCreated)
	}
}

func configKeys(cfg map[string]any) string {
	keys := make([]string, 0, len(cfg))
	for key := range cfg {
		keys = append(keys, key)
	}
	// Stable comparison of field names, independent of map order.
	for i := 0; i < len(keys); i++ {
		for j := i + 1; j < len(keys); j++ {
			if keys[j] < keys[i] {
				keys[i], keys[j] = keys[j], keys[i]
			}
		}
	}
	return fmt.Sprintf("%v", keys)
}
