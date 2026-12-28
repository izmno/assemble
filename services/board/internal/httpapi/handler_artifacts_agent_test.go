package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/board/internal/artifacts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/httpapi"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/stations"  // pragma: allowlist secret
)

func TestCreateArtifactAgentHTTP(t *testing.T) {
	mem := newArtMem()
	mem.names[artUser] = "Ada"
	mem.add(artItem, &artStation, "in_progress")
	svc := artifacts.New(mem, mem)
	svc.SetDocs(&stubDocs{})
	svc.SetStations(artLine{ids: []string{artStation}, agents: []stations.Agent{
		{ID: "7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", Name: "Proposal writer"},
	}})
	when := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	svc.SetClock(func() time.Time { return when })
	h := httpapi.Router(httpapi.New(nil, nil, svc, nil, nil, nil, nil))
	call := func(body string) (int, string) {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/items/"+artItem+"/artifacts", strings.NewReader(body)))
		return rec.Code, rec.Body.String()
	}

	status, raw := call(`{"userId":"user-ada","content":"# Draft","agent":"  proposal writer  "}`)
	if status != http.StatusCreated || !strings.Contains(raw, `"agent":{"id":"7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Proposal writer"}`) {
		t.Fatalf("named %d %s", status, raw)
	}
	var created apiArtifact
	if err := json.Unmarshal([]byte(raw), &created); err != nil || created.Agent == nil || created.Agent.Name != "Proposal writer" {
		t.Fatalf("decode %v %+v", err, created)
	}

	mem.set(artItem, &artStation, "changes_requested")
	status, raw = call(`{"userId":"user-ada","content":"# Draft","agent":"Ghost"}`)
	if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) || !strings.Contains(raw, "unknown agent") || len(mem.rows) != 1 {
		t.Fatalf("unknown %d %s rows %d", status, raw, len(mem.rows))
	}
	status, raw = call(`{"userId":"user-ada","content":"# Draft","agent":"  "}`)
	if status != http.StatusBadRequest || !strings.Contains(raw, "agent name is empty") || len(mem.rows) != 1 {
		t.Fatalf("empty %d %s", status, raw)
	}
	status, raw = call(`{"userId":"user-ada","content":"v2"}`)
	if status != http.StatusCreated || !strings.Contains(raw, `"agent":null`) {
		t.Fatalf("omitted %d %s", status, raw)
	}

	list := httptest.NewRecorder()
	h.ServeHTTP(list, httptest.NewRequest(http.MethodGet, "/v1/items/"+artItem+"/artifacts", nil))
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), `"agent":null`) || !strings.Contains(list.Body.String(), `"name":"Proposal writer"`) {
		t.Fatalf("list %d %s", list.Code, list.Body.String())
	}
	got := httptest.NewRecorder()
	h.ServeHTTP(got, httptest.NewRequest(http.MethodGet, "/v1/items/"+artItem+"/artifacts/1?stationId="+artStation, nil))
	if got.Code != http.StatusOK || !strings.Contains(got.Body.String(), `"agent":{"id":"7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Proposal writer"}`) {
		t.Fatalf("get %d %s", got.Code, got.Body.String())
	}
}

func (a artLine) Agents(context.Context) ([]stations.Agent, error) {
	return append([]stations.Agent(nil), a.agents...), nil
}
