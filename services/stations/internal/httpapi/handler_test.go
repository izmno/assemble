package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Izmno/assemble/services/stations/internal/httpapi" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/stations/internal/line"    // pragma: allowlist secret
)

func TestHealthzAndReadyz(t *testing.T) {
	srv := httptest.NewServer(httpapi.Router(httpapi.New(line.New(line.NewMemory()), nil, nil, nil)))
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
	if created["name"] != "Input" || created["artifact"] != "Input entry" || created["position"] != 1.0 {
		t.Fatalf("first %#v", created)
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
	srv := httptest.NewServer(httpapi.Router(httpapi.New(line.New(line.NewMemory()), nil, nil, nil)))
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
