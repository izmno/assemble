package httpapi_test

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/Izmno/assemble/services/stations/internal/lines" // pragma: allowlist secret
)

func TestListStationsIncludeFirstLineID(t *testing.T) {
	srv := newStations(t)
	first := postStation(t, srv, `{"name":"Input","artifact":"entry","wipLimit":3}`, http.StatusCreated)
	second := postStation(t, srv, `{"name":"Spec","artifact":"page"}`, http.StatusCreated)
	third := postStation(t, srv, `{"name":"Review","artifact":"notes"}`, http.StatusCreated)
	putConfig(t, srv, first["id"].(string), configJSON(t, "keep", "", "", false, false, "none", 0, nil), http.StatusOK)

	rows := listStations(t, srv)
	if len(rows) != 3 {
		t.Fatalf("len %d", len(rows))
	}
	want := []map[string]any{first, second, third}
	for i, row := range rows {
		if row["lineId"] != lines.FirstID {
			t.Fatalf("row %d lineId %#v", i, row["lineId"])
		}
		if row["id"] != want[i]["id"] || row["name"] != want[i]["name"] || row["artifact"] != want[i]["artifact"] || row["position"] != want[i]["position"] || row["createdAt"] != want[i]["createdAt"] {
			t.Fatalf("row %d %#v", i, row)
		}
	}
	if rows[0]["wipLimit"] != 3.0 {
		t.Fatalf("settings %#v", rows[0])
	}
	cfg := getConfig(t, srv, first["id"].(string))
	if cfg["guidelines"] != "keep" || cfg["revision"] != 1.0 {
		t.Fatalf("config %#v", cfg)
	}
	hist, err := http.Get(srv.URL + "/v1/stations/" + first["id"].(string) + "/config/history")
	if err != nil {
		t.Fatal(err)
	}
	defer hist.Body.Close()
	raw, _ := io.ReadAll(hist.Body)
	if hist.StatusCode != http.StatusOK {
		t.Fatalf("history %d %s", hist.StatusCode, raw)
	}
	var listed struct {
		Revisions []map[string]any `json:"revisions"`
	}
	if err := json.Unmarshal(raw, &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Revisions) != 1 || listed.Revisions[0]["revision"] != 1.0 {
		t.Fatalf("history %#v", listed)
	}
}

func TestCreateStationUsesFirstLineWhenAnotherLineExists(t *testing.T) {
	srv := newStations(t)
	postLine(t, srv, `{"name":"Discovery"}`, http.StatusCreated)
	if got := listLines(t, srv); len(got) != 2 {
		t.Fatalf("lines %#v", got)
	}
	created := postStation(t, srv, `{"name":"QA","artifact":"Report"}`, http.StatusCreated)
	if created["lineId"] != lines.FirstID || created["name"] != "QA" || created["artifact"] != "Report" {
		t.Fatalf("created %#v", created)
	}
	rows := listStations(t, srv)
	if len(rows) != 1 || rows[0]["id"] != created["id"] || rows[0]["lineId"] != lines.FirstID {
		t.Fatalf("list %#v", rows)
	}
}

func TestCreateStationRejectsLineID(t *testing.T) {
	srv := newStations(t)
	resp := postRaw(t, srv, `{"name":"QA","artifact":"Report","lineId":"`+lines.FirstID+`"}`)
	if resp.StatusCode != http.StatusBadRequest {
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("status %d %s", resp.StatusCode, raw)
	}
	assertCode(t, resp, "invalid_request")
	if got := listStations(t, srv); len(got) != 0 {
		t.Fatalf("created %#v", got)
	}
}

func TestUpdateStationReturnsLineIDAndRejectsLineID(t *testing.T) {
	srv := newStations(t)
	created := postStation(t, srv, `{"name":"Spec","artifact":"page","wipLimit":2}`, http.StatusCreated)
	id := created["id"].(string)
	updated := patchStation(t, srv, id, `{"name":"Proposal"}`)
	if updated["lineId"] != lines.FirstID || updated["name"] != "Proposal" || updated["id"] != id || updated["artifact"] != "page" || updated["wipLimit"] != 2.0 {
		t.Fatalf("updated %#v", updated)
	}

	resp := callStation(t, srv, http.MethodPatch, id, `{"lineId":"`+lines.FirstID+`"}`)
	if resp.StatusCode != http.StatusBadRequest {
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("status %d %s", resp.StatusCode, raw)
	}
	assertCode(t, resp, "invalid_request")

	resp = callStation(t, srv, http.MethodPatch, id, `{"name":"Changed","lineId":"`+lines.FirstID+`"}`)
	if resp.StatusCode != http.StatusBadRequest {
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("mixed status %d %s", resp.StatusCode, raw)
	}
	assertCode(t, resp, "invalid_request")

	rows := listStations(t, srv)
	if len(rows) != 1 || rows[0]["name"] != "Proposal" || rows[0]["artifact"] != "page" || rows[0]["wipLimit"] != 2.0 || rows[0]["lineId"] != lines.FirstID || rows[0]["id"] != id {
		t.Fatalf("changed %#v", rows)
	}
}

func TestRemovedStationStaysOffTheList(t *testing.T) {
	srv := newStations(t)
	kept := postStation(t, srv, `{"name":"Input","artifact":"entry"}`, http.StatusCreated)
	gone := postStation(t, srv, `{"name":"Gone","artifact":"old"}`, http.StatusCreated)
	resp := callStation(t, srv, http.MethodDelete, gone["id"].(string), ``)
	if resp.StatusCode != http.StatusNoContent {
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("delete %d %s", resp.StatusCode, raw)
	}
	resp.Body.Close()
	rows := listStations(t, srv)
	if len(rows) != 1 || rows[0]["id"] != kept["id"] || rows[0]["lineId"] != lines.FirstID {
		t.Fatalf("list %#v", rows)
	}
	missing := callStation(t, srv, http.MethodPatch, gone["id"].(string), `{"name":"Nope"}`)
	if missing.StatusCode != http.StatusNotFound {
		missing.Body.Close()
		t.Fatalf("patch removed %d", missing.StatusCode)
	}
	assertCode(t, missing, "not_found")
}

func TestStationCallsIgnoreLineIDOnRequests(t *testing.T) {
	srv := newStations(t)
	created := postStation(t, srv, `{"name":"Input","artifact":"entry"}`, http.StatusCreated)
	id := created["id"].(string)
	if created["name"] != "Input" || created["artifact"] != "entry" || created["position"] != 1.0 {
		t.Fatalf("created %#v", created)
	}
	listed := listStations(t, srv)
	if len(listed) != 1 || listed[0]["id"] != id || listed[0]["name"] != "Input" || listed[0]["position"] != 1.0 {
		t.Fatalf("list %#v", listed)
	}
	updated := patchStation(t, srv, id, `{"artifact":"brief"}`)
	if updated["id"] != id || updated["artifact"] != "brief" || updated["name"] != "Input" {
		t.Fatalf("updated %#v", updated)
	}
	saved := putConfig(t, srv, id, configJSON(t, "keep", "", "", false, false, "none", 0, nil), http.StatusOK)
	if saved["guidelines"] != "keep" || saved["revision"] != 1.0 {
		t.Fatalf("config %#v", saved)
	}
	got := getConfig(t, srv, id)
	if got["guidelines"] != "keep" || got["revision"] != 1.0 {
		t.Fatalf("get config %#v", got)
	}
	hist, err := http.Get(srv.URL + "/v1/stations/" + id + "/config/history")
	if err != nil {
		t.Fatal(err)
	}
	hist.Body.Close()
	if hist.StatusCode != http.StatusOK {
		t.Fatalf("history %d", hist.StatusCode)
	}
	del := callStation(t, srv, http.MethodDelete, id, ``)
	if del.StatusCode != http.StatusNoContent {
		raw, _ := io.ReadAll(del.Body)
		del.Body.Close()
		t.Fatalf("delete %d %s", del.StatusCode, raw)
	}
	del.Body.Close()
	if rows := listStations(t, srv); len(rows) != 0 {
		t.Fatalf("after delete %#v", rows)
	}
}
