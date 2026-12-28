package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Izmno/assemble/services/stations/internal/agents"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/stations/internal/httpapi" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/stations/internal/line"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/stations/internal/lines"   // pragma: allowlist secret
)

func TestHealthzAndReadyz(t *testing.T) {
	mem := line.NewMemory()
	store := agents.NewMemory()
	mem.SetAgents(store.Name)
	mem.SetWorkers(store)
	srv := httptest.NewServer(httpapi.Router(httpapi.New(line.New(mem), agents.New(store), lines.New(line.NewMemoryLines(lines.NewMemory(), mem)), nil, nil, nil)))
	t.Cleanup(srv.Close)

	resp, err := http.Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health %d", resp.StatusCode)
	}
	resp, err = http.Get(srv.URL + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("ready %d", resp.StatusCode)
	}
}

func TestStationsAPIContract(t *testing.T) {
	srv := newStations(t)
	if got := listStations(t, srv); len(got) != 0 {
		t.Fatalf("empty %#v", got)
	}

	created := postStation(t, srv, `{"name":"  Input  ","artifact":" Input entry "}`, http.StatusCreated)
	if created["name"] != "Input" || created["artifact"] != "Input entry" || created["position"] != 1.0 || created["wipLimit"] != nil {
		t.Fatalf("first %#v", created)
	}
	if _, ok := created["wipLimit"]; !ok {
		t.Fatal("wipLimit omitted")
	}
	if _, ok := created["worker"]; !ok || created["worker"] != nil {
		t.Fatalf("worker %#v", created["worker"])
	}
	if created["id"] == "" || created["createdAt"] == "" {
		t.Fatalf("missing fields %#v", created)
	}

	postStation(t, srv, `{"name":"Proposed change","artifact":"change"}`, http.StatusCreated)
	postStation(t, srv, `{"name":"Spec","artifact":"Spec page"}`, http.StatusCreated)
	inserted := postStation(t, srv, `{"name":"Implementation","artifact":"Pull request","position":2}`, http.StatusCreated)
	if inserted["position"] != 2.0 || inserted["name"] != "Implementation" {
		t.Fatalf("inserted %#v", inserted)
	}
	end := postStation(t, srv, `{"name":"Review","artifact":"Review notes"}`, http.StatusCreated)
	if end["position"] != 5.0 {
		t.Fatalf("end %#v", end)
	}
	names := make([]string, 0)
	for _, row := range listStations(t, srv) {
		names = append(names, row["name"].(string))
		if row["id"] == "" || row["artifact"] == "" || row["createdAt"] == "" || row["position"] == nil {
			t.Fatalf("row %#v", row)
		}
		if _, ok := row["wipLimit"]; !ok {
			t.Fatalf("row %#v", row)
		}
		if _, ok := row["worker"]; !ok || row["worker"] != nil {
			t.Fatalf("row %#v", row)
		}
	}
	want := []string{"Input", "Implementation", "Proposed change", "Spec", "Review"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("names %v", names)
	}

	dup := postRaw(t, srv, `{"name":"  spec ","artifact":"Spec page"}`)
	if dup.StatusCode != http.StatusConflict {
		t.Fatalf("dup status %d", dup.StatusCode)
	}
	assertCode(t, dup, "name_taken")
	if len(listStations(t, srv)) != 5 {
		t.Fatal("duplicate created a station")
	}

	long := strings.Repeat("ü", 64)
	ok := postStation(t, srv, `{"name":"`+long+`","artifact":"`+strings.Repeat("a", 64)+`"}`, http.StatusCreated)
	if ok["name"] != long || ok["position"] != 6.0 {
		t.Fatalf("long %#v", ok["position"])
	}
}

func TestStationsAPIRejectsInvalid(t *testing.T) {
	srv := newStations(t)
	postStation(t, srv, `{"name":"Input","artifact":"entry"}`, http.StatusCreated)
	bodies := []string{
		`not json`,
		`null`,
		`[]`,
		`{}`,
		`{"artifact":"a"}`,
		`{"name":"a"}`,
		`{"name":1,"artifact":"a"}`,
		`{"name":"a","artifact":true}`,
		`{"name":null,"artifact":"a"}`,
		`{"name":"a","artifact":null}`,
		`{"name":"","artifact":"a"}`,
		`{"name":"   ","artifact":"a"}`,
		`{"name":"a","artifact":"   "}`,
		`{"name":"` + strings.Repeat("a", 65) + `","artifact":"a"}`,
		`{"name":"a","artifact":"` + strings.Repeat("b", 65) + `"}`,
		`{"name":"` + strings.Repeat("ü", 65) + `","artifact":"a"}`,
		`{"name":"a","artifact":"b","position":0}`,
		`{"name":"a","artifact":"b","position":-3}`,
		`{"name":"a","artifact":"b","position":3}`,
		`{"name":"a","artifact":"b","position":1.5}`,
		`{"name":"a","artifact":"b","position":2.0}`,
		`{"name":"a","artifact":"b","position":"1"}`,
		`{"name":"a","artifact":"b","position":null}`,
		`{"name":"a","artifact":"b","wipLimit":0}`,
		`{"name":"a","artifact":"b","wipLimit":-1}`,
		`{"name":"a","artifact":"b","wipLimit":100}`,
		`{"name":"a","artifact":"b","wipLimit":1.5}`,
		`{"name":"a","artifact":"b","wipLimit":"3"}`,
		`{"name":"a","artifact":"b","wipLimit":1e1}`,
		`{"name":"a","artifact":"b","wipLimit":true}`,
		`{"name":"a","artifact":"b","wipLimit":[]}`,
		`{"name":"a","artifact":"b","wipLimit":{}}`,
		`{"name":"a","artifact":"b","extra":1}`,
		`{"name":"a","artifact":"b"}{"name":"c","artifact":"d"}`,
	}
	for _, body := range bodies {
		resp := postRaw(t, srv, body)
		if resp.StatusCode != http.StatusBadRequest {
			resp.Body.Close()
			t.Fatalf("body %s status %d", body, resp.StatusCode)
		}
		assertCode(t, resp, "invalid_request")
	}
	rows := listStations(t, srv)
	if len(rows) != 1 || rows[0]["name"] != "Input" || rows[0]["position"] != 1.0 {
		t.Fatalf("line changed %#v", rows)
	}
}

func TestStationsAPIRejectsTheTwentyFirst(t *testing.T) {
	srv := newStations(t)
	for i := 0; i < line.MaxStations; i++ {
		postStation(t, srv, `{"name":"S`+strings.Repeat("x", i)+`","artifact":"artifact"}`, http.StatusCreated)
	}
	resp := postRaw(t, srv, `{"name":"Deploy","artifact":"Release"}`)
	if resp.StatusCode != http.StatusBadRequest {
		resp.Body.Close()
		t.Fatalf("status %d", resp.StatusCode)
	}
	assertCode(t, resp, "invalid_request")
	rows := listStations(t, srv)
	if len(rows) != line.MaxStations {
		t.Fatalf("len %d", len(rows))
	}
	for i, row := range rows {
		if row["position"] != float64(i+1) {
			t.Fatalf("position %v", row["position"])
		}
	}
}

func newStations(t *testing.T) *httptest.Server {
	t.Helper()
	mem := line.NewMemory()
	store := agents.NewMemory()
	mem.SetAgents(store.Name)
	mem.SetWorkers(store)
	store.SetHistory(mem)
	srv := httptest.NewServer(httpapi.Router(httpapi.New(line.New(mem), agents.New(store), lines.New(line.NewMemoryLines(lines.NewMemory(), mem)), nil, nil, nil)))
	t.Cleanup(srv.Close)
	return srv
}

func postStation(t *testing.T, srv *httptest.Server, body string, want int) map[string]any {
	t.Helper()
	resp := postRaw(t, srv, body)
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		t.Fatalf("status %d body %s", resp.StatusCode, raw)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func postRaw(t *testing.T, srv *httptest.Server, body string) *http.Response {
	t.Helper()
	resp, err := http.Post(srv.URL+"/v1/stations", "application/json", bytes.NewReader([]byte(body)))
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func listStations(t *testing.T, srv *httptest.Server) []map[string]any {
	t.Helper()
	resp, err := http.Get(srv.URL + "/v1/stations")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list %d", resp.StatusCode)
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

func TestUpdateAndDeleteMatrix(t *testing.T) {
	srv := newStations(t)
	a := postStation(t, srv, `{"name":"Input","artifact":"entry"}`, http.StatusCreated)
	b := postStation(t, srv, `{"name":"Spec","artifact":"page"}`, http.StatusCreated)
	c := postStation(t, srv, `{"name":"Review","artifact":"notes"}`, http.StatusCreated)
	putConfig(t, srv, c["id"].(string), configJSON(t, "keep", "", "", false, false, "none", 0, nil), http.StatusOK)
	idA, idB, idC := a["id"].(string), b["id"].(string), c["id"].(string)
	steps := []struct {
		method, id, body, code string
		status                 int
	}{
		{http.MethodPatch, idA, `not json`, "invalid_request", http.StatusBadRequest},
		{http.MethodPatch, idA, `null`, "invalid_request", http.StatusBadRequest},
		{http.MethodPatch, idA, `[]`, "invalid_request", http.StatusBadRequest},
		{http.MethodPatch, idA, `{"name":null}`, "invalid_request", http.StatusBadRequest},
		{http.MethodPatch, idA, `{"artifact":null}`, "invalid_request", http.StatusBadRequest},
		{http.MethodPatch, idA, `{"position":null}`, "invalid_request", http.StatusBadRequest},
		{http.MethodPatch, idA, `{"position":1.5}`, "invalid_request", http.StatusBadRequest},
		{http.MethodPatch, idA, `{"position":2.0}`, "invalid_request", http.StatusBadRequest},
		{http.MethodPatch, idA, `{"position":"2"}`, "invalid_request", http.StatusBadRequest},
		{http.MethodPatch, idA, `{"position":1e1}`, "invalid_request", http.StatusBadRequest},
		{http.MethodPatch, idA, `{"position":0}`, "invalid_request", http.StatusBadRequest},
		{http.MethodPatch, idA, `{"position":4}`, "invalid_request", http.StatusBadRequest},
		{http.MethodPatch, idA, `{"extra":1}`, "invalid_request", http.StatusBadRequest},
		{http.MethodPatch, idA, `{"name":"Z"}{"name":"Y"}`, "invalid_request", http.StatusBadRequest},
		{http.MethodPatch, idA, `{"name":"   "}`, "invalid_request", http.StatusBadRequest},
		{http.MethodPatch, idA, `{"name":"` + strings.Repeat("ü", 65) + `"}`, "invalid_request", http.StatusBadRequest},
		{http.MethodPatch, idA, `{"name":"Build","position":9}`, "invalid_request", http.StatusBadRequest},
		{http.MethodPatch, idA, `{"name":"` + strings.Repeat("n", 1<<20) + `"}`, "invalid_request", http.StatusBadRequest},
		{http.MethodPatch, "missing", `{}`, "not_found", http.StatusNotFound},
		{http.MethodPatch, idB, `{"name":" input "}`, "name_taken", http.StatusConflict},
		{http.MethodPatch, idA, `{}`, "", http.StatusOK},
		{http.MethodPatch, idA, `{"name":"  INPUT "}`, "", http.StatusOK},
		{http.MethodPatch, idB, `{"artifact":" page "}`, "", http.StatusOK},
		{http.MethodPatch, idC, `{"position":2}`, "", http.StatusOK},
		{http.MethodDelete, idC, ``, "", http.StatusNoContent},
		{http.MethodDelete, idC, ``, "not_found", http.StatusNotFound},
		{http.MethodPatch, idC, `{"name":"Nope"}`, "not_found", http.StatusNotFound},
		{http.MethodDelete, "missing", ``, "not_found", http.StatusNotFound},
	}
	for _, step := range steps {
		resp := callStation(t, srv, step.method, step.id, step.body)
		if resp.StatusCode != step.status {
			raw, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			t.Fatalf("%s %s -> %d %s", step.method, trim(step.body), resp.StatusCode, raw)
		}
		if step.status == http.StatusNoContent {
			raw, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if len(raw) != 0 {
				t.Fatalf("body %q", raw)
			}
			continue
		}
		if step.code != "" {
			assertCode(t, resp, step.code)
			continue
		}
		if step.body == `{}` {
			var got map[string]any
			err := json.NewDecoder(resp.Body).Decode(&got)
			resp.Body.Close()
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := got["wipLimit"]; !ok || got["wipLimit"] != nil || got["id"] != idA || got["createdAt"] != a["createdAt"] || got["name"] != "Input" || got["artifact"] != "entry" || got["position"] != 1.0 {
				t.Fatalf("empty %#v", got)
			}
			if _, ok := got["worker"]; !ok || got["worker"] != nil {
				t.Fatalf("empty worker %#v", got)
			}
			continue
		}
		resp.Body.Close()
	}
	rows := listStations(t, srv)
	if len(rows) != 2 || rows[0]["name"] != "INPUT" || rows[0]["artifact"] != "entry" || rows[0]["position"] != 1.0 || rows[0]["createdAt"] != a["createdAt"] || rows[1]["name"] != "Spec" || rows[1]["artifact"] != "page" || rows[1]["position"] != 2.0 {
		t.Fatalf("line %#v", rows)
	}
	resp, err := http.Get(srv.URL + "/v1/stations/" + idC + "/config")
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusNotFound {
		resp.Body.Close()
		t.Fatalf("config %d", resp.StatusCode)
	}
	assertCode(t, resp, "not_found")
	put := putConfigRaw(t, srv, idC, configJSON(t, "x", "", "", false, false, "any_earlier", 0, nil))
	if put.StatusCode != http.StatusNotFound {
		put.Body.Close()
		t.Fatalf("put %d", put.StatusCode)
	}
	assertCode(t, put, "not_found")
	if postStation(t, srv, `{"name":"Review","artifact":"notes"}`, http.StatusCreated)["position"] != 3.0 {
		t.Fatal("name was not freed")
	}
}

func TestWipLimitCreateEditClearAndReuse(t *testing.T) {
	srv := newStations(t)
	none := postStation(t, srv, `{"name":"Input","artifact":"entry","wipLimit":null}`, http.StatusCreated)
	if _, ok := none["wipLimit"]; !ok || none["wipLimit"] != nil {
		t.Fatalf("null %#v", none)
	}
	one := postStation(t, srv, `{"name":"Spec","artifact":"page","wipLimit":1}`, http.StatusCreated)
	if one["wipLimit"] != 1.0 || one["position"] != 2.0 {
		t.Fatalf("one %#v", one)
	}
	top := postStation(t, srv, `{"name":"Review","artifact":"notes","wipLimit":99}`, http.StatusCreated)
	if top["wipLimit"] != 99.0 || top["position"] != 3.0 {
		t.Fatalf("top %#v", top)
	}
	id := one["id"].(string)
	topID := top["id"].(string)

	rangeResp := callStation(t, srv, http.MethodPatch, id, `{"name":"Renamed","wipLimit":0}`)
	assertMessage(t, rangeResp, "invalid_request", "wipLimit must be 1 to 99")
	tokenResp := callStation(t, srv, http.MethodPatch, id, `{"name":"Renamed","wipLimit":"3"}`)
	assertMessage(t, tokenResp, "invalid_request", "invalid request")
	for _, body := range []string{
		`{"wipLimit":-1}`,
		`{"wipLimit":100}`,
		`{"wipLimit":1.5}`,
		`{"wipLimit":1e1}`,
		`{"wipLimit":true}`,
		`{"wipLimit":[]}`,
		`{"wipLimit":{}}`,
		`{"artifact":"other","wipLimit":false}`,
	} {
		resp := callStation(t, srv, http.MethodPatch, id, body)
		if resp.StatusCode != http.StatusBadRequest {
			raw, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			t.Fatalf("%s -> %d %s", body, resp.StatusCode, raw)
		}
		assertCode(t, resp, "invalid_request")
	}
	rows := listStations(t, srv)
	if rows[1]["name"] != "Spec" || rows[1]["artifact"] != "page" || rows[1]["wipLimit"] != 1.0 {
		t.Fatalf("edit applied %#v", rows)
	}

	preserved := patchStation(t, srv, id, `{"name":"  SPEC "}`)
	if preserved["name"] != "SPEC" || preserved["artifact"] != "page" || preserved["wipLimit"] != 1.0 || preserved["createdAt"] != one["createdAt"] {
		t.Fatalf("preserve %#v", preserved)
	}
	same := patchStation(t, srv, id, `{}`)
	if same["name"] != "SPEC" || same["wipLimit"] != 1.0 || same["position"] != 2.0 {
		t.Fatalf("empty %#v", same)
	}
	moved := patchStation(t, srv, id, `{"position":1}`)
	if moved["position"] != 1.0 || moved["wipLimit"] != 1.0 || moved["name"] != "SPEC" {
		t.Fatalf("move %#v", moved)
	}
	cleared := patchStation(t, srv, id, `{"wipLimit":null}`)
	if _, ok := cleared["wipLimit"]; !ok || cleared["wipLimit"] != nil || cleared["position"] != 1.0 {
		t.Fatalf("clear %#v", cleared)
	}
	set := patchStation(t, srv, topID, `{"wipLimit":4}`)
	if set["wipLimit"] != 4.0 || set["name"] != "Review" || set["position"] != 3.0 {
		t.Fatalf("set %#v", set)
	}
	cfg, err := http.Get(srv.URL + "/v1/stations/" + topID + "/config")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Body.Close()
	if cfg.StatusCode != http.StatusOK {
		t.Fatalf("config %d", cfg.StatusCode)
	}

	deleted := callStation(t, srv, http.MethodDelete, topID, ``)
	if deleted.StatusCode != http.StatusNoContent {
		raw, _ := io.ReadAll(deleted.Body)
		deleted.Body.Close()
		t.Fatalf("delete %d %s", deleted.StatusCode, raw)
	}
	deleted.Body.Close()
	gone := callStation(t, srv, http.MethodPatch, topID, `{"wipLimit":2}`)
	if gone.StatusCode != http.StatusNotFound {
		gone.Body.Close()
		t.Fatalf("deleted patch %d", gone.StatusCode)
	}
	assertCode(t, gone, "not_found")
	again := postStation(t, srv, `{"name":"Review","artifact":"fresh"}`, http.StatusCreated)
	if _, ok := again["wipLimit"]; !ok || again["wipLimit"] != nil || again["id"] == topID {
		t.Fatalf("reuse %#v", again)
	}
	if again["position"] != 3.0 {
		t.Fatalf("position %#v", again)
	}
}

func patchStation(t *testing.T, srv *httptest.Server, id, body string) map[string]any {
	t.Helper()
	resp := callStation(t, srv, http.MethodPatch, id, body)
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch %s: %d %s", trim(body), resp.StatusCode, raw)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func assertMessage(t *testing.T, resp *http.Response, code, message string) {
	t.Helper()
	defer resp.Body.Close()
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != code || body.Error.Message != message {
		t.Fatalf("error %+v", body.Error)
	}
}

func callStation(t *testing.T, srv *httptest.Server, method, id, body string) *http.Response {
	t.Helper()
	var rdr io.Reader
	if method != http.MethodDelete {
		rdr = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, srv.URL+"/v1/stations/"+id, rdr)
	if err != nil {
		t.Fatal(err)
	}
	if rdr != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func assertCode(t *testing.T, resp *http.Response, code string) {
	t.Helper()
	defer resp.Body.Close()
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != code || body.Error.Message == "" {
		t.Fatalf("error %+v", body.Error)
	}
}

func TestStationWorkerAssignClearAndLiveName(t *testing.T) {
	srv := newStations(t)
	spec := postStation(t, srv, `{"name":"Spec","artifact":"page"}`, http.StatusCreated)
	review := postStation(t, srv, `{"name":"Review","artifact":"notes","wipLimit":3}`, http.StatusCreated)
	if _, ok := spec["worker"]; !ok || spec["worker"] != nil {
		t.Fatalf("created %#v", spec)
	}
	writer := postAgent(t, srv, `{"name":"Writer"}`, http.StatusCreated)
	reader := postAgent(t, srv, `{"name":"Reader"}`, http.StatusCreated)
	specID, reviewID := spec["id"].(string), review["id"].(string)
	writerID, readerID := writer["id"].(string), reader["id"].(string)

	assigned := patchStation(t, srv, specID, `{"workerId":"`+writerID+`"}`)
	assertWorker(t, assigned, writerID, "Writer")
	same := patchStation(t, srv, reviewID, `{"workerId":"`+writerID+`"}`)
	assertWorker(t, same, writerID, "Writer")

	kept := patchStation(t, srv, specID, `{"wipLimit":4}`)
	if kept["wipLimit"] != 4.0 || kept["name"] != "Spec" {
		t.Fatalf("kept %#v", kept)
	}
	assertWorker(t, kept, writerID, "Writer")

	replaced := patchStation(t, srv, specID, `{"workerId":"`+readerID+`"}`)
	assertWorker(t, replaced, readerID, "Reader")
	cleared := patchStation(t, srv, specID, `{"workerId":null}`)
	if _, ok := cleared["worker"]; !ok || cleared["worker"] != nil || cleared["wipLimit"] != 4.0 {
		t.Fatalf("cleared %#v", cleared)
	}

	patchStation(t, srv, specID, `{"workerId":"`+writerID+`"}`)
	renamed := patchAgent(t, srv, writerID, `{"revision":1,"name":"Lead writer"}`, http.StatusOK)
	if renamed["name"] != "Lead writer" {
		t.Fatalf("rename %#v", renamed)
	}
	rows := listStations(t, srv)
	if len(rows) != 2 {
		t.Fatalf("list %#v", rows)
	}
	assertWorker(t, rows[0], writerID, "Lead writer")
	assertWorker(t, rows[1], writerID, "Lead writer")

	for _, body := range []string{
		`{"name":"Nope","workerId":"00000000-0000-4000-8000-000000000000"}`,
		`{"name":"Nope","workerId":"not-a-uuid"}`,
		`{"name":"Nope","workerId":""}`,
		`{"name":"Nope","workerId":123}`,
		`{"name":"Nope","workerId":true}`,
		`{"name":"Nope","workerId":[]}`,
		`{"name":"Nope","workerId":{}}`,
	} {
		resp := callStation(t, srv, http.MethodPatch, specID, body)
		if resp.StatusCode != http.StatusBadRequest {
			raw, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			t.Fatalf("%s -> %d %s", body, resp.StatusCode, raw)
		}
		assertCode(t, resp, "invalid_request")
	}
	rows = listStations(t, srv)
	if rows[0]["name"] != "Spec" || rows[0]["wipLimit"] != 4.0 {
		t.Fatalf("rejected patch applied %#v", rows[0])
	}
	assertWorker(t, rows[0], writerID, "Lead writer")

	missing := callStation(t, srv, http.MethodPatch, "00000000-0000-4000-8000-000000000099", `{"workerId":"`+writerID+`"}`)
	if missing.StatusCode != http.StatusNotFound {
		missing.Body.Close()
		t.Fatalf("missing %d", missing.StatusCode)
	}
	assertCode(t, missing, "not_found")

	deleted := callStation(t, srv, http.MethodDelete, reviewID, ``)
	if deleted.StatusCode != http.StatusNoContent {
		deleted.Body.Close()
		t.Fatalf("delete %d", deleted.StatusCode)
	}
	deleted.Body.Close()
	gone := callStation(t, srv, http.MethodPatch, reviewID, `{"workerId":null}`)
	if gone.StatusCode != http.StatusNotFound {
		gone.Body.Close()
		t.Fatalf("deleted patch %d", gone.StatusCode)
	}
	assertCode(t, gone, "not_found")

	cfg, err := http.Get(srv.URL + "/v1/stations/" + specID + "/config")
	if err != nil {
		t.Fatal(err)
	}
	defer cfg.Body.Close()
	if cfg.StatusCode != http.StatusOK {
		t.Fatalf("config %d", cfg.StatusCode)
	}
	var saved map[string]any
	if err := json.NewDecoder(cfg.Body).Decode(&saved); err != nil {
		t.Fatal(err)
	}
	builder := saved["builder"].(map[string]any)
	if builder["instructions"] != "" || saved["revision"] != 0.0 {
		t.Fatalf("config %#v", saved)
	}
}

func assertWorker(t *testing.T, row map[string]any, id, name string) {
	t.Helper()
	worker, ok := row["worker"].(map[string]any)
	if !ok || worker["id"] != id || worker["name"] != name {
		t.Fatalf("worker %#v want %s %s", row["worker"], id, name)
	}
}
