package httpapi_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Izmno/assemble/services/stations/internal/agents" // pragma: allowlist secret
)

func TestAgentsAPICreateAndList(t *testing.T) {
	srv := newStations(t)
	if got := listAgents(t, srv); len(got) != 0 {
		t.Fatalf("empty %#v", got)
	}
	resp, err := http.Get(srv.URL + "/v1/agents")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !bytes.Contains(raw, []byte(`"agents":[]`)) {
		t.Fatalf("empty body %d %s", resp.StatusCode, raw)
	}

	created := postAgent(t, srv, `{"name":"  Proposal writer  ","instructions":"Turn the idea into one page..."}`, http.StatusCreated)
	if created["name"] != "Proposal writer" || created["instructions"] != "Turn the idea into one page..." || created["revision"] != 1.0 {
		t.Fatalf("created %#v", created)
	}
	if created["id"] == "" || created["updatedAt"] == "" {
		t.Fatalf("missing fields %#v", created)
	}
	if _, err := time.Parse(time.RFC3339, created["updatedAt"].(string)); err != nil {
		t.Fatal(err)
	}

	omitted := postAgent(t, srv, `{"name":"Omitted"}`, http.StatusCreated)
	if omitted["instructions"] != "" {
		t.Fatalf("omitted %#v", omitted)
	}
	nullInst := postAgent(t, srv, `{"name":"NullInst","instructions":null}`, http.StatusCreated)
	if nullInst["instructions"] != "" {
		t.Fatalf("null %#v", nullInst)
	}

	postAgent(t, srv, `{"name":"zebra"}`, http.StatusCreated)
	postAgent(t, srv, `{"name":"Alpha"}`, http.StatusCreated)
	postAgent(t, srv, `{"name":"beta"}`, http.StatusCreated)
	names := make([]string, 0)
	for _, row := range listAgents(t, srv) {
		names = append(names, row["name"].(string))
		if row["id"] == "" || row["updatedAt"] == "" || row["revision"] != 1.0 {
			t.Fatalf("row %#v", row)
		}
		if _, ok := row["instructions"]; !ok {
			t.Fatalf("row %#v", row)
		}
	}
	want := []string{"Alpha", "beta", "NullInst", "Omitted", "Proposal writer", "zebra"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("names %v", names)
	}
}

func TestAgentsAPIRejectsInvalid(t *testing.T) {
	srv := newStations(t)
	postAgent(t, srv, `{"name":"Keep"}`, http.StatusCreated)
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
		`{"name":"` + strings.Repeat("a", 81) + `"}`,
		`{"name":"` + strings.Repeat("ü", 81) + `"}`,
		`{"name":"BadInst","instructions":1}`,
		`{"name":"BadInst","instructions":true}`,
		`{"name":"BadInst","instructions":[]}`,
		`{"name":"TooLong","instructions":"` + strings.Repeat("i", 10001) + `"}`,
		`{"name":"Extra","extra":1}`,
		`{"name":"Trail"}{"name":"Again"}`,
	}
	for _, body := range bodies {
		resp := postAgentRaw(t, srv, body)
		if resp.StatusCode != http.StatusBadRequest {
			raw, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			t.Fatalf("body %s status %d %s", trim(body), resp.StatusCode, raw)
		}
		assertCode(t, resp, "invalid_request")
	}
	over := postAgentRaw(t, srv, `{"name":"`+strings.Repeat("n", 1<<20)+`"}`)
	if over.StatusCode != http.StatusBadRequest {
		over.Body.Close()
		t.Fatalf("oversize %d", over.StatusCode)
	}
	assertCode(t, over, "invalid_request")
	rows := listAgents(t, srv)
	if len(rows) != 1 || rows[0]["name"] != "Keep" {
		t.Fatalf("changed %#v", rows)
	}
}

func TestAgentsAPIAcceptsUnicodeNameAndVerbatimInstructions(t *testing.T) {
	srv := newStations(t)
	name := strings.Repeat("あ", agents.MaxName)
	created := postAgent(t, srv, `{"name":"  `+name+`  "}`, http.StatusCreated)
	if created["name"] != name || utf8.RuneCountInString(created["name"].(string)) != agents.MaxName {
		t.Fatalf("unicode %#v", created)
	}
	spaced := "  " + strings.Repeat("i", agents.MaxInstructions-4) + "  "
	body, err := json.Marshal(map[string]string{"name": "Spaced", "instructions": spaced})
	if err != nil {
		t.Fatal(err)
	}
	got := postAgent(t, srv, string(body), http.StatusCreated)
	if got["instructions"] != spaced {
		t.Fatalf("verbatim %#v", got["instructions"])
	}
}

func TestAgentsAPINameTakenAndLimit(t *testing.T) {
	srv := newStations(t)
	postAgent(t, srv, `{"name":"Writer"}`, http.StatusCreated)
	dup := postAgentRaw(t, srv, `{"name":"  writer "}`)
	if dup.StatusCode != http.StatusConflict {
		dup.Body.Close()
		t.Fatalf("dup %d", dup.StatusCode)
	}
	assertCode(t, dup, "name_taken")
	if len(listAgents(t, srv)) != 1 {
		t.Fatal("duplicate stored")
	}

	for i := 1; i < agents.MaxAgents; i++ {
		postAgent(t, srv, fmt.Sprintf(`{"name":"N%03d"}`, i), http.StatusCreated)
	}
	limit := postAgentRaw(t, srv, `{"name":"overflow"}`)
	if limit.StatusCode != http.StatusBadRequest {
		limit.Body.Close()
		t.Fatalf("limit %d", limit.StatusCode)
	}
	assertCode(t, limit, "invalid_request")
	taken := postAgentRaw(t, srv, `{"name":"Writer"}`)
	if taken.StatusCode != http.StatusBadRequest {
		taken.Body.Close()
		t.Fatalf("limit before taken %d", taken.StatusCode)
	}
	assertCode(t, taken, "invalid_request")
	if len(listAgents(t, srv)) != agents.MaxAgents {
		t.Fatal("count")
	}
}

func TestAgentsAPILeavesStationRoutesUnchanged(t *testing.T) {
	srv := newStations(t)
	postAgent(t, srv, `{"name":"Writer"}`, http.StatusCreated)
	created := postStation(t, srv, `{"name":"Input","artifact":"entry"}`, http.StatusCreated)
	if created["name"] != "Input" || created["position"] != 1.0 {
		t.Fatalf("station %#v", created)
	}
	rows := listStations(t, srv)
	if len(rows) != 1 || rows[0]["name"] != "Input" {
		t.Fatalf("list %#v", rows)
	}
	cfg, err := http.Get(srv.URL + "/v1/stations/" + created["id"].(string) + "/config")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Body.Close()
	if cfg.StatusCode != http.StatusOK {
		t.Fatalf("config %d", cfg.StatusCode)
	}
	hist, err := http.Get(srv.URL + "/v1/stations/" + created["id"].(string) + "/config/history")
	if err != nil {
		t.Fatal(err)
	}
	hist.Body.Close()
	if hist.StatusCode != http.StatusOK {
		t.Fatalf("history %d", hist.StatusCode)
	}
	health, err := http.Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	health.Body.Close()
	if health.StatusCode != http.StatusOK {
		t.Fatalf("health %d", health.StatusCode)
	}
}

func postAgent(t *testing.T, srv *httptest.Server, body string, want int) map[string]any {
	t.Helper()
	resp := postAgentRaw(t, srv, body)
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

func postAgentRaw(t *testing.T, srv *httptest.Server, body string) *http.Response {
	t.Helper()
	resp, err := http.Post(srv.URL+"/v1/agents", "application/json", bytes.NewReader([]byte(body)))
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func listAgents(t *testing.T, srv *httptest.Server) []map[string]any {
	t.Helper()
	resp, err := http.Get(srv.URL + "/v1/agents")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list %d", resp.StatusCode)
	}
	var out struct {
		Agents []map[string]any `json:"agents"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if out.Agents == nil {
		t.Fatal("null agents")
	}
	return out.Agents
}
