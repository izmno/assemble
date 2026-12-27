package httpapi_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Izmno/assemble/services/stations/internal/lines" // pragma: allowlist secret
)

func TestLinesAPIListAndCreate(t *testing.T) {
	srv := newStations(t)
	got := listLines(t, srv)
	if len(got) != 1 || got[0]["name"] != lines.FirstName || got[0]["id"] != lines.FirstID {
		t.Fatalf("first %#v", got)
	}
	if got[0]["createdAt"] == "" {
		t.Fatalf("createdAt %#v", got[0])
	}
	if _, err := time.Parse(time.RFC3339Nano, got[0]["createdAt"].(string)); err != nil {
		if _, err2 := time.Parse(time.RFC3339, got[0]["createdAt"].(string)); err2 != nil {
			t.Fatal(err)
		}
	}
	resp, err := http.Get(srv.URL + "/v1/lines")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !bytes.Contains(raw, []byte(`"name":"Main line"`)) {
		t.Fatalf("body %d %s", resp.StatusCode, raw)
	}

	created := postLine(t, srv, `{"name":"  Discovery  "}`, http.StatusCreated)
	if created["name"] != "Discovery" || created["id"] == "" || created["id"] == lines.FirstID || created["createdAt"] == "" {
		t.Fatalf("created %#v", created)
	}
	postLine(t, srv, `{"name":"Delivery"}`, http.StatusCreated)
	names := make([]string, 0)
	ids := map[string]bool{}
	for _, row := range listLines(t, srv) {
		names = append(names, row["name"].(string))
		if row["id"] == "" || row["createdAt"] == "" {
			t.Fatalf("row %#v", row)
		}
		if ids[row["id"].(string)] {
			t.Fatalf("duplicate id %#v", row)
		}
		ids[row["id"].(string)] = true
	}
	want := []string{"Main line", "Discovery", "Delivery"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("names %v", names)
	}
}

func TestLinesAPIRejectsInvalid(t *testing.T) {
	srv := newStations(t)
	bodies := []string{
		`not json`,
		`null`,
		`[]`,
		`{}`,
		`{"name":null}`,
		`{"name":1}`,
		`{"name":true}`,
		`{"name":""}`,
		`{"name":"   "}`,
		`{"name":"` + strings.Repeat("a", 65) + `"}`,
		`{"name":"` + strings.Repeat("ü", 65) + `"}`,
		`{"name":"Extra","extra":1}`,
		`{"name":"Trail"}{"name":"Again"}`,
	}
	for _, body := range bodies {
		resp := postLineRaw(t, srv, body)
		if resp.StatusCode != http.StatusBadRequest {
			raw, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			t.Fatalf("body %s status %d %s", trim(body), resp.StatusCode, raw)
		}
		assertCode(t, resp, "invalid_request")
	}
	over := postLineRaw(t, srv, `{"name":"`+strings.Repeat("n", 1<<20)+`"}`)
	if over.StatusCode != http.StatusBadRequest {
		over.Body.Close()
		t.Fatalf("oversize %d", over.StatusCode)
	}
	assertCode(t, over, "invalid_request")
	rows := listLines(t, srv)
	if len(rows) != 1 || rows[0]["name"] != lines.FirstName {
		t.Fatalf("changed %#v", rows)
	}
}

func TestLinesAPIAcceptsUnicodeName(t *testing.T) {
	srv := newStations(t)
	name := strings.Repeat("あ", lines.MaxName)
	created := postLine(t, srv, `{"name":"  `+name+`  "}`, http.StatusCreated)
	if created["name"] != name || utf8.RuneCountInString(created["name"].(string)) != lines.MaxName {
		t.Fatalf("unicode %#v", created)
	}
}

func TestLinesAPINameTakenAndLimit(t *testing.T) {
	srv := newStations(t)
	postLine(t, srv, `{"name":"Discovery"}`, http.StatusCreated)
	dup := postLineRaw(t, srv, `{"name":"  discovery "}`)
	if dup.StatusCode != http.StatusConflict {
		dup.Body.Close()
		t.Fatalf("dup %d", dup.StatusCode)
	}
	assertCode(t, dup, "name_taken")
	main := postLineRaw(t, srv, `{"name":"MAIN LINE"}`)
	if main.StatusCode != http.StatusConflict {
		main.Body.Close()
		t.Fatalf("main %d", main.StatusCode)
	}
	assertCode(t, main, "name_taken")
	if len(listLines(t, srv)) != 2 {
		t.Fatal("duplicate stored")
	}

	for i := 2; i < lines.MaxLines; i++ {
		postLine(t, srv, fmt.Sprintf(`{"name":"N%02d"}`, i), http.StatusCreated)
	}
	limit := postLineRaw(t, srv, `{"name":"overflow"}`)
	if limit.StatusCode != http.StatusBadRequest {
		limit.Body.Close()
		t.Fatalf("limit %d", limit.StatusCode)
	}
	assertCode(t, limit, "invalid_request")
	taken := postLineRaw(t, srv, `{"name":"Discovery"}`)
	if taken.StatusCode != http.StatusBadRequest {
		taken.Body.Close()
		t.Fatalf("limit before taken %d", taken.StatusCode)
	}
	assertCode(t, taken, "invalid_request")
	if len(listLines(t, srv)) != lines.MaxLines {
		t.Fatal("count")
	}
}

func TestLinesAPINewLineLeavesStationsUnchanged(t *testing.T) {
	srv := newStations(t)
	first := postStation(t, srv, `{"name":"Input","artifact":"entry"}`, http.StatusCreated)
	second := postStation(t, srv, `{"name":"Spec","artifact":"page","wipLimit":2}`, http.StatusCreated)
	putConfig(t, srv, first["id"].(string), configJSON(t, "keep", "", "", false, false, "none", 0, nil), http.StatusOK)
	before := listStations(t, srv)

	created := postLine(t, srv, `{"name":"Discovery"}`, http.StatusCreated)
	if created["name"] != "Discovery" {
		t.Fatalf("line %#v", created)
	}
	after := listStations(t, srv)
	if len(after) != 2 || after[0]["id"] != first["id"] || after[1]["id"] != second["id"] {
		t.Fatalf("stations %#v", after)
	}
	if after[0]["name"] != before[0]["name"] || after[0]["position"] != before[0]["position"] || after[0]["createdAt"] != before[0]["createdAt"] {
		t.Fatalf("first station %#v", after[0])
	}
	if after[1]["wipLimit"] != 2.0 || after[1]["name"] != "Spec" || after[1]["position"] != 2.0 {
		t.Fatalf("second station %#v", after[1])
	}
	cfg := getConfig(t, srv, first["id"].(string))
	if cfg["guidelines"] != "keep" || cfg["revision"] != 1.0 {
		t.Fatalf("config %#v", cfg)
	}

	added := postStation(t, srv, `{"name":"Review","artifact":"notes"}`, http.StatusCreated)
	if added["position"] != 3.0 {
		t.Fatalf("added %#v", added)
	}
	patched := patchStation(t, srv, second["id"].(string), `{"name":"Spec page"}`)
	if patched["name"] != "Spec page" {
		t.Fatalf("patch %#v", patched)
	}
	deleted := callStation(t, srv, http.MethodDelete, added["id"].(string), ``)
	if deleted.StatusCode != http.StatusNoContent {
		deleted.Body.Close()
		t.Fatalf("delete %d", deleted.StatusCode)
	}
	deleted.Body.Close()
	if len(listStations(t, srv)) != 2 {
		t.Fatal("station calls changed")
	}
	agent := postAgent(t, srv, `{"name":"Writer"}`, http.StatusCreated)
	if agent["name"] != "Writer" {
		t.Fatalf("agent %#v", agent)
	}
	if len(listAgents(t, srv)) != 1 {
		t.Fatal("agents")
	}
}

func TestLinesAPIConcurrentAdds(t *testing.T) {
	srv := newStations(t)
	var wg sync.WaitGroup
	codes := make([]int, 2)
	start := make(chan struct{})
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			resp := postLineRaw(t, srv, `{"name":"Same"}`)
			codes[i] = resp.StatusCode
			resp.Body.Close()
		}(i)
	}
	close(start)
	wg.Wait()
	var created, taken int
	for _, code := range codes {
		switch code {
		case http.StatusCreated:
			created++
		case http.StatusConflict:
			taken++
		default:
			t.Fatalf("status %v", codes)
		}
	}
	if created != 1 || taken != 1 {
		t.Fatalf("created %d taken %d %v", created, taken, codes)
	}

	for i := 2; i < lines.MaxLines-1; i++ {
		postLine(t, srv, fmt.Sprintf(`{"name":"N%02d"}`, i), http.StatusCreated)
	}
	codes = make([]int, 2)
	start = make(chan struct{})
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			resp := postLineRaw(t, srv, fmt.Sprintf(`{"name":"Race%d"}`, i))
			codes[i] = resp.StatusCode
			resp.Body.Close()
		}(i)
	}
	close(start)
	wg.Wait()
	var ok, limit int
	for _, code := range codes {
		switch code {
		case http.StatusCreated:
			ok++
		case http.StatusBadRequest:
			limit++
		default:
			t.Fatalf("limit status %v", codes)
		}
	}
	if ok != 1 || limit != 1 {
		t.Fatalf("ok %d limit %d %v", ok, limit, codes)
	}
	if len(listLines(t, srv)) != lines.MaxLines {
		t.Fatal("count")
	}
}

func postLine(t *testing.T, srv *httptest.Server, body string, want int) map[string]any {
	t.Helper()
	resp := postLineRaw(t, srv, body)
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

func postLineRaw(t *testing.T, srv *httptest.Server, body string) *http.Response {
	t.Helper()
	resp, err := http.Post(srv.URL+"/v1/lines", "application/json", bytes.NewReader([]byte(body)))
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func listLines(t *testing.T, srv *httptest.Server) []map[string]any {
	t.Helper()
	resp, err := http.Get(srv.URL + "/v1/lines")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list %d", resp.StatusCode)
	}
	var out struct {
		Lines []map[string]any `json:"lines"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if out.Lines == nil {
		t.Fatal("null lines")
	}
	return out.Lines
}
