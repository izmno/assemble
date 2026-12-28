package work_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/board/internal/artifacts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/httpapi"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/stations"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/work"      // pragma: allowlist secret
)

func TestWorkProjectsDedupedAndSorted(t *testing.T) {
	b := rulesBox()
	at := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	for i := 0; i < 5; i++ {
		b.add(namedProject("a"+string(rune('0'+i)), p1, "beta", p(s1), "in_progress", at.Add(time.Duration(i)*time.Minute)))
	}
	b.add(namedProject("b0", p2, "Alpha", p(s1), "in_progress", at.Add(6*time.Minute)))
	b.add(namedProject("b1", p2, "Alpha", p(s2), "changes_requested", at.Add(7*time.Minute)))
	b.rules = map[string]string{p1: "keep beta", p2: "keep alpha"}
	svc := work.New(b, b, b)
	got, err := svc.List(context.Background(), work.RoleBuilder, "", "", nil, nil)
	if err != nil || join(got) != "a0,a1,a2,a3,a4,b0,b1" {
		t.Fatalf("work %v %s", err, join(got))
	}
	if b.rulesCalls != 1 || len(b.rulesIDs) != 2 {
		t.Fatalf("batch %d %v", b.rulesCalls, b.rulesIDs)
	}
	if len(got.Projects) != 2 || got.Projects[0].ID != p2 || got.Projects[0].Name != "Alpha" || got.Projects[0].Rules != "keep alpha" || got.Projects[1].ID != p1 || got.Projects[1].Name != "beta" || got.Projects[1].Rules != "keep beta" {
		t.Fatalf("projects %+v", got.Projects)
	}
	status, raw := workGET(t, httpapi.Router(httpapi.New(nil, nil, nil, nil, nil, nil, nil).WithWork(svc)), "/v1/work?role=builder")
	listed := decodeWork(t, raw)
	if status != http.StatusOK || len(listed.Work) != 7 || len(listed.Projects) != 2 || listed.Projects[0].Name != "Alpha" || listed.Projects[1].Rules != "keep beta" {
		t.Fatalf("http %d %s", status, raw)
	}
	if strings.Contains(raw, `"projects":null`) {
		t.Fatalf("null projects %s", raw)
	}
}

func TestWorkProjectsEmptyRulesAndProjectlessItems(t *testing.T) {
	b := rulesBox()
	at := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	b.add(namedProject("held", p1, "Alpha", p(s1), "in_progress", at))
	b.add(items.Record{ID: "free", Title: "free", UserID: ada, CreatedAt: at.Add(time.Minute), StationID: p(s1), Status: "in_progress", StatusChangedAt: at.Add(time.Minute)})
	svc := work.New(b, b, b)
	got, err := svc.List(context.Background(), work.RoleBuilder, "", "", nil, nil)
	if err != nil || join(got) != "held,free" || len(got.Projects) != 1 || got.Projects[0].ID != p1 || got.Projects[0].Rules != "" {
		t.Fatalf("mix %v %s %+v", err, join(got), got.Projects)
	}
	status, raw := workGET(t, httpapi.Router(httpapi.New(nil, nil, nil, nil, nil, nil, nil).WithWork(svc)), "/v1/work?role=builder")
	listed := decodeWork(t, raw)
	if status != http.StatusOK || len(listed.Projects) != 1 || listed.Projects[0].Rules != "" || !strings.Contains(raw, `"rules":""`) {
		t.Fatalf("http mix %d %s", status, raw)
	}

	onlyFree := rulesBox()
	onlyFree.add(items.Record{ID: "free", Title: "free", UserID: ada, CreatedAt: at, StationID: p(s1), Status: "in_progress", StatusChangedAt: at})
	got, err = work.New(onlyFree, onlyFree, onlyFree).List(context.Background(), work.RoleBuilder, "", "", nil, nil)
	if err != nil || join(got) != "free" || len(got.Projects) != 0 || got.Projects == nil || onlyFree.rulesCalls != 0 {
		t.Fatalf("projectless %v %s %+v calls %d", err, join(got), got.Projects, onlyFree.rulesCalls)
	}
	status, raw = workGET(t, httpapi.Router(httpapi.New(nil, nil, nil, nil, nil, nil, nil).WithWork(work.New(onlyFree, onlyFree, onlyFree))), "/v1/work?role=builder")
	if status != http.StatusOK || !strings.Contains(raw, `"projects":[]`) || strings.Contains(raw, `"projects":null`) {
		t.Fatalf("http projectless %d %s", status, raw)
	}

	empty := rulesBox()
	got, err = work.New(empty, empty, empty).List(context.Background(), work.RoleBuilder, "", "", nil, nil)
	if err != nil || len(got.Work) != 0 || got.Work == nil || len(got.Projects) != 0 || got.Projects == nil {
		t.Fatalf("empty %v %+v", err, got)
	}
	status, raw = workGET(t, httpapi.Router(httpapi.New(nil, nil, nil, nil, nil, nil, nil).WithWork(work.New(empty, empty, empty))), "/v1/work?role=builder")
	if status != http.StatusOK || !strings.Contains(raw, `"work":[]`) || !strings.Contains(raw, `"projects":[]`) {
		t.Fatalf("http empty %d %s", status, raw)
	}
}

func TestWorkProjectsFiltersAndInspector(t *testing.T) {
	b := rulesBox()
	b.cfg[s1] = stations.Config{InspectorEnabled: true, Guidelines: "g", BuilderInstructions: "b", InspectorInstructions: "i"}
	at := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	b.add(namedProject("a-s1", p1, "Alpha", p(s1), "in_progress", at))
	b.add(namedProject("b-s2", p2, "Beta", p(s2), "in_progress", at.Add(time.Minute)))
	b.add(namedProject("a-insp", p1, "Alpha", p(s1), "inspecting", at.Add(2*time.Minute)))
	b.add(namedProject("b-insp", p2, "Beta", p(s1), "inspecting", at.Add(3*time.Minute)))
	b.art["a-insp/"+s1] = artifacts.Record{ItemID: "a-insp", StationID: s1, Version: 1, Type: "text", Status: "current", UserID: ada, CreatedAt: at}
	b.art["b-insp/"+s1] = artifacts.Record{ItemID: "b-insp", StationID: s1, Version: 1, Type: "text", Status: "current", UserID: ada, CreatedAt: at}
	b.rules = map[string]string{p1: "alpha rules", p2: "beta rules"}
	svc := work.New(b, b, b)

	station, err := svc.List(context.Background(), work.RoleBuilder, s1, "", nil, nil)
	if err != nil || join(station) != "a-s1" || len(station.Projects) != 1 || station.Projects[0].ID != p1 || station.Projects[0].Rules != "alpha rules" {
		t.Fatalf("station %v %s %+v", err, join(station), station.Projects)
	}
	filtered, err := svc.List(context.Background(), work.RoleBuilder, "", "", strPtr(p2), nil)
	if err != nil || join(filtered) != "b-s2" || len(filtered.Projects) != 1 || filtered.Projects[0].ID != p2 {
		t.Fatalf("project %v %s %+v", err, join(filtered), filtered.Projects)
	}
	none := "none"
	projectless, err := svc.List(context.Background(), work.RoleBuilder, "", "", &none, nil)
	if err != nil || len(projectless.Work) != 0 || len(projectless.Projects) != 0 || projectless.Projects == nil {
		t.Fatalf("none %v %+v", err, projectless)
	}

	insp, err := svc.List(context.Background(), work.RoleInspector, "", uma, nil, nil)
	if err != nil || join(insp) != "a-insp,b-insp" || len(insp.Projects) != 2 || insp.Projects[0].ID != p1 || insp.Projects[1].ID != p2 {
		t.Fatalf("inspector %v %s %+v", err, join(insp), insp.Projects)
	}
	inspFiltered, err := svc.List(context.Background(), work.RoleInspector, "", uma, strPtr(p1), nil)
	if err != nil || join(inspFiltered) != "a-insp" || len(inspFiltered.Projects) != 1 || inspFiltered.Projects[0].Rules != "alpha rules" {
		t.Fatalf("inspector project %v %s %+v", err, join(inspFiltered), inspFiltered.Projects)
	}

	h := httpapi.Router(httpapi.New(nil, nil, nil, nil, nil, nil, nil).WithWork(svc))
	status, raw := workGET(t, h, "/v1/work?role=builder&stationId="+s1)
	listed := decodeWork(t, raw)
	if status != http.StatusOK || len(listed.Projects) != 1 || listed.Projects[0].ID != p1 {
		t.Fatalf("http station %d %s", status, raw)
	}
	status, raw = workGET(t, h, "/v1/work?role=builder&projectId="+p2)
	listed = decodeWork(t, raw)
	if status != http.StatusOK || len(listed.Projects) != 1 || listed.Projects[0].ID != p2 {
		t.Fatalf("http project %d %s", status, raw)
	}
	status, raw = workGET(t, h, "/v1/work?role=inspector&userId="+uma)
	listed = decodeWork(t, raw)
	if status != http.StatusOK || len(listed.Projects) != 2 || listed.Projects[0].Name != "Alpha" || listed.Projects[1].Name != "Beta" {
		t.Fatalf("http inspector %d %s", status, raw)
	}
}

func TestWorkProjectsSortTieBreakAndClearedRules(t *testing.T) {
	b := rulesBox()
	at := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	later := "cccccccc-cccc-4ccc-8ccc-ccccccccccc3"
	b.add(namedProject("z", later, "same", p(s1), "in_progress", at))
	b.add(namedProject("a", p1, "Same", p(s1), "in_progress", at.Add(time.Minute)))
	b.rules = map[string]string{p1: ""}
	got, err := work.New(b, b, b).List(context.Background(), work.RoleBuilder, "", "", nil, nil)
	if err != nil || len(got.Projects) != 2 || got.Projects[0].ID != p1 || got.Projects[1].ID != later || got.Projects[0].Rules != "" || got.Projects[1].Rules != "" {
		t.Fatalf("tie %v %+v", err, got.Projects)
	}
}

func TestWorkProjectsRulesLookupFailure(t *testing.T) {
	b := rulesBox()
	at := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	b.add(namedProject("held", p1, "Alpha", p(s1), "in_progress", at))
	b.rulesErr = errors.New("rules down")
	_, err := work.New(b, b, b).List(context.Background(), work.RoleBuilder, "", "", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "rules down") {
		t.Fatalf("err %v", err)
	}
}

func rulesBox() *box {
	b := projectBox()
	b.rules = map[string]string{}
	return b
}

func namedProject(id, projectID, name string, station *string, status string, at time.Time) items.Record {
	rec := projectRecord(id, projectID, station, status, at)
	rec.Project = &items.ProjectRef{ID: projectID, Name: name}
	return rec
}

type workJSON struct {
	Work     []map[string]any `json:"work"`
	Projects []struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Rules string `json:"rules"`
	} `json:"projects"`
}

func decodeWork(t *testing.T, raw string) workJSON {
	t.Helper()
	var listed workJSON
	if err := json.Unmarshal([]byte(raw), &listed); err != nil {
		t.Fatal(err)
	}
	if listed.Projects == nil {
		t.Fatalf("projects null %s", raw)
	}
	return listed
}
