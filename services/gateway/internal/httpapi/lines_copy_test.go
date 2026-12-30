package httpapi_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestCopyLineReturnsTheNewLine(t *testing.T) {
	srv := newLineGateway(t)
	first := getLines(t, srv)[0]
	created := postLine(t, srv, `{"name":"Groundwork line","copyFrom":"`+first["id"].(string)+`"}`, http.StatusCreated)
	if created["name"] != "Groundwork line" || created["id"] == first["id"] {
		t.Fatalf("created %#v", created)
	}
	assertLine(t, created)
	if _, ok := created["stations"]; ok {
		t.Fatalf("stations in answer %#v", created)
	}
}

func TestCopyLineStationsCanBeRead(t *testing.T) {
	srv := newLineGateway(t)
	postStation(t, srv, `{"name":"Change proposal","artifact":"proposal"}`, http.StatusCreated)
	postStation(t, srv, `{"name":"Spec","artifact":"page"}`, http.StatusCreated)
	postStation(t, srv, `{"name":"Implementation","artifact":"change"}`, http.StatusCreated)
	source := getStations(t, srv)
	if len(source) != 3 {
		t.Fatalf("source %#v", source)
	}
	firstID := getLines(t, srv)[0]["id"].(string)
	created := postLine(t, srv, `{"name":"Groundwork line","copyFrom":"`+firstID+`"}`, http.StatusCreated)
	if _, ok := created["stations"]; ok {
		t.Fatalf("stations in answer %#v", created)
	}
	copied := getStationsQuery(t, srv, "lineId="+created["id"].(string))
	if len(copied) != 3 {
		t.Fatalf("copied %#v", copied)
	}
	for i, row := range copied {
		if row["name"] != source[i]["name"] || row["artifact"] != source[i]["artifact"] || row["position"] != source[i]["position"] {
			t.Fatalf("row %d %#v source %#v", i, row, source[i])
		}
		if row["id"] == source[i]["id"] || row["lineId"] != created["id"] {
			t.Fatalf("ids %d %#v", i, row)
		}
	}
	if kept := getStations(t, srv); len(kept) != 3 || kept[0]["id"] != source[0]["id"] {
		t.Fatalf("source changed %#v", kept)
	}
}

func TestCopyLineOmittedOrNullIsEmpty(t *testing.T) {
	srv := newLineGateway(t)
	postStation(t, srv, `{"name":"Input","artifact":"Input entry"}`, http.StatusCreated)
	omitted := postLine(t, srv, `{"name":"Goblinery line"}`, http.StatusCreated)
	if omitted["name"] != "Goblinery line" {
		t.Fatalf("omitted %#v", omitted)
	}
	if rows := getStationsQuery(t, srv, "lineId="+omitted["id"].(string)); len(rows) != 0 {
		t.Fatalf("omitted stations %#v", rows)
	}
	nullCopy := postLine(t, srv, `{"name":"Empty copy","copyFrom":null}`, http.StatusCreated)
	if nullCopy["name"] != "Empty copy" {
		t.Fatalf("null %#v", nullCopy)
	}
	assertLine(t, nullCopy)
	if rows := getStationsQuery(t, srv, "lineId="+nullCopy["id"].(string)); len(rows) != 0 {
		t.Fatalf("null stations %#v", rows)
	}
	if rows := getStations(t, srv); len(rows) != 1 {
		t.Fatalf("source %#v", rows)
	}
}

func TestCopyLineUnknownSourceAddsNothing(t *testing.T) {
	srv := newLineGateway(t)
	before := lineNames(t, srv)
	resp := postLineRaw(t, srv, `{"name":"Groundwork line","copyFrom":"`+unknownLineID+`"}`, true, true)
	if resp.StatusCode != http.StatusBadRequest {
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("status %d %s", resp.StatusCode, raw)
	}
	assertErrorCode(t, resp, "invalid_request")
	resp.Body.Close()
	if names := lineNames(t, srv); strings.Join(names, ",") != strings.Join(before, ",") {
		t.Fatalf("changed %v", names)
	}
}

func TestCopyLineNameTaken(t *testing.T) {
	srv := newLineGateway(t)
	firstID := getLines(t, srv)[0]["id"].(string)
	postLine(t, srv, `{"name":"Groundwork line"}`, http.StatusCreated)
	taken := postLineRaw(t, srv, `{"name":"groundwork line","copyFrom":"`+firstID+`"}`, true, true)
	if taken.StatusCode != http.StatusConflict {
		taken.Body.Close()
		t.Fatalf("taken %d", taken.StatusCode)
	}
	assertErrorCode(t, taken, "name_taken")
	taken.Body.Close()
	if names := lineNames(t, srv); strings.Join(names, ",") != "Main line,Groundwork line" {
		t.Fatalf("names %v", names)
	}

	copied := postLine(t, srv, `{"name":"Copy line","copyFrom":"`+firstID+`"}`, http.StatusCreated)
	again := postLineRaw(t, srv, `{"name":"Copy line","copyFrom":"`+firstID+`"}`, true, true)
	if again.StatusCode != http.StatusConflict {
		again.Body.Close()
		t.Fatalf("again %d", again.StatusCode)
	}
	assertErrorCode(t, again, "name_taken")
	again.Body.Close()
	if copied["name"] != "Copy line" {
		t.Fatalf("copied %#v", copied)
	}
}

func TestCookieCopyLineNeedsTheCSRFHeader(t *testing.T) {
	srv := newLineGateway(t)
	firstID := getLines(t, srv)[0]["id"].(string)
	resp := postLineRaw(t, srv, `{"name":"Groundwork line","copyFrom":"`+firstID+`"}`, true, false)
	if resp.StatusCode != http.StatusForbidden {
		resp.Body.Close()
		t.Fatalf("status %d", resp.StatusCode)
	}
	assertErrorCode(t, resp, "forbidden")
	resp.Body.Close()
	if names := lineNames(t, srv); strings.Join(names, ",") != "Main line" {
		t.Fatalf("names %v", names)
	}
}

func TestCopyLineKeepsAddRenameAndLimitRules(t *testing.T) {
	srv := newLineGateway(t)
	firstID := getLines(t, srv)[0]["id"].(string)
	created := postLine(t, srv, `{"name":"Goblinery line","copyFrom":null}`, http.StatusCreated)
	renamed := patchLine(t, srv, created["id"].(string), `{"name":"Map line"}`, http.StatusOK)
	if renamed["name"] != "Map line" {
		t.Fatalf("renamed %#v", renamed)
	}

	for i := 3; i <= 20; i++ {
		postLine(t, srv, `{"name":"Line `+strings.Repeat("n", i)+`"}`, http.StatusCreated)
	}
	if rows := getLines(t, srv); len(rows) != 20 {
		t.Fatalf("len %d", len(rows))
	}
	limit := postLineRaw(t, srv, `{"name":"Overflow line","copyFrom":"`+firstID+`"}`, true, true)
	if limit.StatusCode != http.StatusBadRequest {
		limit.Body.Close()
		t.Fatalf("limit %d", limit.StatusCode)
	}
	assertErrorCode(t, limit, "invalid_request")
	limit.Body.Close()
	if rows := getLines(t, srv); len(rows) != 20 {
		t.Fatalf("after %d", len(rows))
	}
}

func TestAPIKeyCanCopyALineWithoutCSRF(t *testing.T) {
	srv := newLineKeyGateway(t)
	listed := keyCall(t, srv, http.MethodGet, "/api/lines", "", bearer(apiKeySecret), "", "")
	raw, _ := io.ReadAll(listed.Body)
	listed.Body.Close()
	if listed.StatusCode != http.StatusOK {
		t.Fatalf("list %d %s", listed.StatusCode, raw)
	}
	var list struct {
		Lines []map[string]any `json:"lines"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	created := keyCall(t, srv, http.MethodPost, "/api/lines", `{"name":"Groundwork line","copyFrom":"`+list.Lines[0]["id"].(string)+`"}`, bearer(apiKeySecret), "", "")
	raw, _ = io.ReadAll(created.Body)
	created.Body.Close()
	if created.StatusCode != http.StatusCreated {
		t.Fatalf("create %d %s", created.StatusCode, raw)
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	if body["name"] != "Groundwork line" {
		t.Fatalf("created %#v", body)
	}
	assertLine(t, body)
}

func TestGuestCanCopyALine(t *testing.T) {
	srv := newLineUsersGateway(t)
	firstID := getLines(t, srv)[0]["id"].(string)
	resp := callLine(t, srv, http.MethodPost, "/api/lines", `{"name":"Guest copy","copyFrom":"`+firstID+`"}`, true, true, "guest")
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status %d %s", resp.StatusCode, raw)
	}
	var created map[string]any
	if err := json.Unmarshal(raw, &created); err != nil {
		t.Fatal(err)
	}
	if created["name"] != "Guest copy" {
		t.Fatalf("created %#v", created)
	}
}

func TestCopyLineRejectsInvalidCopyFrom(t *testing.T) {
	srv := newLineGateway(t)
	firstID := getLines(t, srv)[0]["id"].(string)
	before := lineNames(t, srv)
	for _, body := range []string{
		`{"name":"Groundwork line","copyFrom":1}`,
		`{"name":"Groundwork line","copyFrom":true}`,
		`{"name":"Groundwork line","copyFrom":{}}`,
		`{"name":"Groundwork line","copyFrom":[]}`,
		`{"name":"Groundwork line","copyFrom":""}`,
		`{"copyFrom":"` + firstID + `"}`,
		`{"name":"Groundwork line","copyFrom":"` + firstID + `","extra":true}`,
	} {
		resp := postLineRaw(t, srv, body, true, true)
		if resp.StatusCode != http.StatusBadRequest {
			raw, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			t.Fatalf("body %s status %d %s", body, resp.StatusCode, raw)
		}
		assertErrorCode(t, resp, "invalid_request")
		resp.Body.Close()
	}
	if names := lineNames(t, srv); strings.Join(names, ",") != strings.Join(before, ",") {
		t.Fatalf("changed %v", names)
	}
}
