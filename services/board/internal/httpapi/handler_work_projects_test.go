package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/board/internal/artifacts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/httpapi"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/messages"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/stations"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/work"      // pragma: allowlist secret
)

const (
	workStation = "7a20c1d4-0000-4000-8000-000000000001"
	workOther   = "7a20c1d4-0000-4000-8000-000000000002"
	workAda     = "user-ada"
	workUma     = "4f1c2b00-0000-4000-8000-000000000007"
	workP1      = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1"
	workP2      = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb2"
)

func TestWorkListIncludesDedupedProjectRules(t *testing.T) {
	store := newWorkRulesStore()
	at := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	for i := 0; i < 5; i++ {
		store.add(workProjectItem("a"+string(rune('0'+i)), workP1, "beta", workStation, "in_progress", at.Add(time.Duration(i)*time.Minute)))
	}
	store.add(workProjectItem("b0", workP2, "Alpha", workStation, "in_progress", at.Add(6*time.Minute)))
	store.add(workProjectItem("b1", workP2, "Alpha", workOther, "changes_requested", at.Add(7*time.Minute)))
	store.rules[workP1] = "keep beta"
	store.rules[workP2] = "keep alpha"
	listed := getWorkList(t, store, "/v1/work?role=builder")
	if len(listed.Work) != 7 || len(listed.Projects) != 2 {
		t.Fatalf("%+v", listed)
	}
	if listed.Projects[0].ID != workP2 || listed.Projects[0].Name != "Alpha" || listed.Projects[0].Rules != "keep alpha" {
		t.Fatalf("first %+v", listed.Projects[0])
	}
	if listed.Projects[1].ID != workP1 || listed.Projects[1].Name != "beta" || listed.Projects[1].Rules != "keep beta" {
		t.Fatalf("second %+v", listed.Projects[1])
	}
	if store.rulesCalls != 1 {
		t.Fatalf("batch %d", store.rulesCalls)
	}
}

func TestWorkListEmptyRulesAndProjectlessItems(t *testing.T) {
	store := newWorkRulesStore()
	at := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	store.add(workProjectItem("held", workP1, "Alpha", workStation, "in_progress", at))
	store.add(items.Record{ID: "free", Title: "free", UserID: workAda, CreatedAt: at.Add(time.Minute), StationID: strPtr(workStation), Status: "in_progress", StatusChangedAt: at.Add(time.Minute)})
	listed := getWorkList(t, store, "/v1/work?role=builder")
	if len(listed.Work) != 2 || len(listed.Projects) != 1 || listed.Projects[0].ID != workP1 || listed.Projects[0].Rules != "" {
		t.Fatalf("%+v", listed)
	}

	onlyFree := newWorkRulesStore()
	onlyFree.add(items.Record{ID: "free", Title: "free", UserID: workAda, CreatedAt: at, StationID: strPtr(workStation), Status: "in_progress", StatusChangedAt: at})
	listed = getWorkList(t, onlyFree, "/v1/work?role=builder")
	if len(listed.Work) != 1 || listed.Projects == nil || len(listed.Projects) != 0 {
		t.Fatalf("projectless %+v", listed)
	}

	empty := newWorkRulesStore()
	listed = getWorkList(t, empty, "/v1/work?role=builder")
	if listed.Work == nil || len(listed.Work) != 0 || listed.Projects == nil || len(listed.Projects) != 0 {
		t.Fatalf("empty %+v", listed)
	}
}

func TestWorkListProjectRulesFollowFiltersAndInspector(t *testing.T) {
	store := newWorkRulesStore()
	at := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	store.add(workProjectItem("a-s1", workP1, "Alpha", workStation, "in_progress", at))
	store.add(workProjectItem("b-s2", workP2, "Beta", workOther, "in_progress", at.Add(time.Minute)))
	store.add(workProjectItem("a-insp", workP1, "Alpha", workStation, "inspecting", at.Add(2*time.Minute)))
	store.add(workProjectItem("b-insp", workP2, "Beta", workStation, "inspecting", at.Add(3*time.Minute)))
	store.art["a-insp/"+workStation] = artifacts.Record{ItemID: "a-insp", StationID: workStation, Version: 1, Type: "text", Status: "current", UserID: workAda, CreatedAt: at}
	store.art["b-insp/"+workStation] = artifacts.Record{ItemID: "b-insp", StationID: workStation, Version: 1, Type: "text", Status: "current", UserID: workAda, CreatedAt: at}
	store.rules[workP1] = "alpha rules"
	store.rules[workP2] = "beta rules"

	listed := getWorkList(t, store, "/v1/work?role=builder&stationId="+workStation)
	if len(listed.Work) != 1 || len(listed.Projects) != 1 || listed.Projects[0].ID != workP1 || listed.Projects[0].Rules != "alpha rules" {
		t.Fatalf("station %+v", listed)
	}
	listed = getWorkList(t, store, "/v1/work?role=builder&projectId="+workP2)
	if len(listed.Work) != 1 || len(listed.Projects) != 1 || listed.Projects[0].ID != workP2 {
		t.Fatalf("project %+v", listed)
	}
	listed = getWorkList(t, store, "/v1/work?role=inspector&userId="+workUma)
	if len(listed.Work) != 2 || len(listed.Projects) != 2 || listed.Projects[0].ID != workP1 || listed.Projects[1].ID != workP2 {
		t.Fatalf("inspector %+v", listed)
	}
	listed = getWorkList(t, store, "/v1/work?role=inspector&userId="+workUma+"&projectId="+workP1)
	if len(listed.Work) != 1 || len(listed.Projects) != 1 || listed.Projects[0].Rules != "alpha rules" {
		t.Fatalf("inspector project %+v", listed)
	}
}

func TestWorkListKeepsEntryShapeWhenProjectsPresent(t *testing.T) {
	store := newWorkRulesStore()
	at := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	store.add(workProjectItem("held", workP1, "Alpha", workStation, "in_progress", at))
	store.rules[workP1] = "do the thing"
	srv := workRulesServer(t, store)
	resp, err := http.Get(srv.URL + "/v1/work?role=builder")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var raw map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%d %+v", resp.StatusCode, raw)
	}
	workRows, _ := raw["work"].([]any)
	if len(workRows) != 1 {
		t.Fatalf("%+v", raw)
	}
	entry, _ := workRows[0].(map[string]any)
	item, _ := entry["item"].(map[string]any)
	project, _ := item["project"].(map[string]any)
	if project["id"] != workP1 || project["name"] != "Alpha" {
		t.Fatalf("item project %+v", item["project"])
	}
	if _, ok := item["rules"]; ok {
		t.Fatalf("rules leaked onto item %+v", item)
	}
	if _, ok := entry["rules"]; ok {
		t.Fatalf("rules leaked onto entry %+v", entry)
	}
}

type workListBody struct {
	Work     []map[string]any `json:"work"`
	Projects []struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Rules string `json:"rules"`
	} `json:"projects"`
}

func getWorkList(t *testing.T, store *workRulesStore, path string) workListBody {
	t.Helper()
	srv := workRulesServer(t, store)
	resp, err := http.Get(srv.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var listed workListBody
	if err := json.NewDecoder(resp.Body).Decode(&listed); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || listed.Projects == nil {
		t.Fatalf("%s -> %d %+v", path, resp.StatusCode, listed)
	}
	return listed
}

func workRulesServer(t *testing.T, store *workRulesStore) *httptest.Server {
	t.Helper()
	svc := work.New(store, store, store)
	srv := httptest.NewServer(httpapi.Router(httpapi.New(nil, nil, nil, nil, nil, nil, nil).WithWork(svc)))
	t.Cleanup(srv.Close)
	return srv
}

func newWorkRulesStore() *workRulesStore {
	return &workRulesStore{
		art:   map[string]artifacts.Record{},
		insp:  map[string][]artifacts.InspectionRecord{},
		msg:   map[string][]messages.Record{},
		rules: map[string]string{},
		line: []stations.Station{
			{ID: workStation, Name: "Spec", Artifact: "Page"},
			{ID: workOther, Name: "Build", Artifact: "Code"},
		},
		cfg: map[string]stations.Config{
			workStation: {Guidelines: "g", BuilderInstructions: "b", InspectorInstructions: "i", InspectorEnabled: true},
			workOther:   {Guidelines: "g", BuilderInstructions: "b"},
		},
		names: map[string]string{workAda: "Ada", workUma: "Uma"},
	}
}

func workProjectItem(id, projectID, name, station, status string, at time.Time) items.Record {
	pid := projectID
	return items.Record{
		ID: id, Title: id, UserID: workAda, CreatedAt: at, StationID: strPtr(station),
		Status: status, StatusChangedAt: at, ProjectID: &pid,
		Project: &items.ProjectRef{ID: projectID, Name: name},
	}
}

func strPtr(s string) *string { return &s }

type workRulesStore struct {
	items      []items.Record
	art        map[string]artifacts.Record
	insp       map[string][]artifacts.InspectionRecord
	msg        map[string][]messages.Record
	line       []stations.Station
	cfg        map[string]stations.Config
	names      map[string]string
	rules      map[string]string
	rulesCalls int
	agents     []stations.Agent
}

func (s *workRulesStore) add(it items.Record) { s.items = append(s.items, it) }

func (s *workRulesStore) ListBuilder(_ context.Context, station string) ([]items.Record, error) {
	return s.pick(station, "in_progress", "changes_requested"), nil
}
func (s *workRulesStore) ListInbox(context.Context) ([]items.Record, error) {
	var out []items.Record
	for _, it := range s.items {
		if it.StationID == nil && it.Status == "in_progress" {
			out = append(out, it)
		}
	}
	return out, nil
}
func (s *workRulesStore) ListInspector(_ context.Context, station string) ([]items.Record, error) {
	return s.pick(station, "inspecting", "awaiting_review"), nil
}
func (s *workRulesStore) pick(station string, status ...string) []items.Record {
	ok := map[string]bool{}
	for _, st := range status {
		ok[st] = true
	}
	var out []items.Record
	for _, it := range s.items {
		if !ok[it.Status] || (station != "" && (it.StationID == nil || *it.StationID != station)) {
			continue
		}
		out = append(out, it)
	}
	return out
}
func (s *workRulesStore) Current(_ context.Context, itemID, stationID string) (artifacts.Record, bool, error) {
	rec, ok := s.art[itemID+"/"+stationID]
	return rec, ok, nil
}
func (s *workRulesStore) Inspections(_ context.Context, itemID, stationID string, version int) ([]artifacts.InspectionRecord, error) {
	return s.insp[itemID+"/"+stationID+"/"+string(rune('0'+version))], nil
}
func (s *workRulesStore) Messages(_ context.Context, itemID, stationID string) ([]messages.Record, error) {
	return s.msg[itemID+"/"+stationID], nil
}
func (s *workRulesStore) InboxMessages(_ context.Context, itemID string) ([]messages.Record, error) {
	return s.msg[itemID+"/inbox"], nil
}
func (s *workRulesStore) RulesByProjectIDs(_ context.Context, ids []string) (map[string]string, error) {
	s.rulesCalls++
	out := map[string]string{}
	for _, id := range ids {
		if rules, ok := s.rules[id]; ok {
			out[id] = rules
		}
	}
	return out, nil
}
func (s *workRulesStore) Stations(context.Context) ([]stations.Station, error) { return s.line, nil }

func (s *workRulesStore) Line(context.Context) ([]string, error) {
	if len(s.line) == 0 {
		return nil, nil
	}
	first := s.line[0].LineID
	ids := make([]string, 0, len(s.line))
	for _, st := range s.line {
		if st.LineID == first {
			ids = append(ids, st.ID)
		}
	}
	return ids, nil
}
func (s *workRulesStore) Config(_ context.Context, id string) (stations.Config, error) {
	return s.cfg[id], nil
}
func (s *workRulesStore) Agents(context.Context) ([]stations.Agent, error) {
	return s.agents, nil
}
func (s *workRulesStore) DisplayNames(context.Context, []string) (map[string]string, error) {
	return s.names, nil
}
