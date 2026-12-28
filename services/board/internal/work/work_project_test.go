package work_test

import (
	"context"
	"fmt"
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

const (
	p1 = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1"
	p2 = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb2"
)

func TestWorkProjectFilterBuilderInboxOrder(t *testing.T) {
	b := projectBox()
	at := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	b.add(projectRecord("p1-station", p1, p(s1), "in_progress", at))
	b.add(projectRecord("p1-inbox", p1, nil, "in_progress", at.Add(time.Hour)))
	b.add(projectRecord("p2-a", p2, p(s1), "in_progress", at.Add(2*time.Hour)))
	b.add(projectRecord("p2-b", p2, p(s2), "in_progress", at.Add(3*time.Hour)))
	svc := work.New(b, b, b)
	got, err := svc.List(context.Background(), work.RoleBuilder, "", "", strPtr(p1), nil)
	if err != nil || join(got) != "p1-station,p1-inbox" {
		t.Fatalf("p1 %v %s", err, join(got))
	}
	upper := strings.ToUpper(p1)
	got, err = svc.List(context.Background(), work.RoleBuilder, "", "", &upper, nil)
	if err != nil || join(got) != "p1-station,p1-inbox" {
		t.Fatalf("upper %v %s", err, join(got))
	}
	status, raw := workGET(t, httpapi.Router(httpapi.New(nil, nil, nil, nil, nil, nil, nil).WithWork(svc)), "/v1/work?role=builder&projectId="+p1)
	if status != http.StatusOK || !strings.Contains(raw, `"id":"p1-station"`) || !strings.Contains(raw, `"id":"p1-inbox"`) || strings.Contains(raw, `"id":"p2-a"`) {
		t.Fatalf("http %d %s", status, raw)
	}
}

func TestWorkProjectFilterNoneAndUnknown(t *testing.T) {
	b := projectBox()
	at := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	b.add(items.Record{ID: "free", Title: "free", UserID: ada, CreatedAt: at, StationID: p(s1), Status: "in_progress", StatusChangedAt: at})
	b.add(items.Record{ID: "free-inbox", Title: "free-inbox", UserID: ada, CreatedAt: at.Add(time.Minute), Status: "in_progress", StatusChangedAt: at.Add(time.Minute)})
	b.add(projectRecord("held-a", p1, p(s1), "in_progress", at.Add(time.Hour)))
	b.add(projectRecord("held-b", p1, p(s1), "changes_requested", at.Add(2*time.Hour)))
	b.add(projectRecord("held-inbox", p1, nil, "in_progress", at.Add(3*time.Hour)))
	svc := work.New(b, b, b)
	none := "none"
	got, err := svc.List(context.Background(), work.RoleBuilder, "", "", &none, nil)
	if err != nil || join(got) != "free,free-inbox" {
		t.Fatalf("none %v %s", err, join(got))
	}
	unknown := "00000000-0000-4000-8000-000000000099"
	got, err = svc.List(context.Background(), work.RoleBuilder, "", "", &unknown, nil)
	if err != nil || len(got.Work) != 0 || got.Work == nil || len(got.Projects) != 0 || got.Projects == nil {
		t.Fatalf("unknown %v %d", err, len(got.Work))
	}
	status, raw := workGET(t, httpapi.Router(httpapi.New(nil, nil, nil, nil, nil, nil, nil).WithWork(svc)), "/v1/work?role=builder&projectId="+unknown)
	if status != http.StatusOK || !strings.Contains(raw, `"work":[]`) || !strings.Contains(raw, `"projects":[]`) {
		t.Fatalf("http unknown %d %s", status, raw)
	}
	all, err := svc.List(context.Background(), work.RoleBuilder, "", "", nil, nil)
	if err != nil || join(all) != "free,held-a,held-b,free-inbox,held-inbox" {
		t.Fatalf("omit %v %s", err, join(all))
	}
}

func TestWorkProjectFilterInspector(t *testing.T) {
	b := projectBox()
	b.cfg[s1] = stations.Config{InspectorEnabled: true, Guidelines: "g", InspectorInstructions: "i"}
	at := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	b.add(projectRecord("p1-open", p1, p(s1), "inspecting", at))
	b.add(projectRecord("p1-seen", p1, p(s1), "awaiting_review", at.Add(time.Hour)))
	b.add(projectRecord("p2-open", p2, p(s1), "inspecting", at.Add(2*time.Hour)))
	b.art["p1-open/"+s1] = artifacts.Record{ItemID: "p1-open", StationID: s1, Version: 1, Type: "text", Status: "current", UserID: ada, CreatedAt: at}
	b.art["p1-seen/"+s1] = artifacts.Record{ItemID: "p1-seen", StationID: s1, Version: 1, Type: "text", Status: "current", UserID: ada, CreatedAt: at}
	b.art["p2-open/"+s1] = artifacts.Record{ItemID: "p2-open", StationID: s1, Version: 1, Type: "text", Status: "current", UserID: ada, CreatedAt: at}
	b.insp["p1-seen/"+s1+"/1"] = []artifacts.InspectionRecord{{UserID: uma, Kind: "human", Verdict: "pass", At: at}}
	got, err := work.New(b, b, b).List(context.Background(), work.RoleInspector, "", uma, strPtr(p1), nil)
	if err != nil || join(got) != "p1-open" {
		t.Fatalf("inspector %v %s", err, join(got))
	}
}

func TestWorkProjectFilterBeforeCap(t *testing.T) {
	b := projectBox()
	base := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
	for i := 0; i < 201; i++ {
		id := fmt.Sprintf("busy-%03d", i)
		at := base.Add(time.Duration(i) * time.Millisecond)
		b.add(projectRecord(id, p2, p(s1), "in_progress", at))
	}
	quietAt := base.Add(time.Second)
	b.add(projectRecord("quiet", p1, p(s1), "in_progress", quietAt))
	got, err := work.New(b, b, b).List(context.Background(), work.RoleBuilder, "", "", strPtr(p1), nil)
	if err != nil || join(got) != "quiet" {
		t.Fatalf("builder cap %v %s", err, join(got))
	}

	b = projectBox()
	b.cfg[s1] = stations.Config{InspectorEnabled: true}
	for i := 0; i < 201; i++ {
		id := fmt.Sprintf("insp-%03d", i)
		at := base.Add(time.Duration(i) * time.Millisecond)
		b.add(projectRecord(id, p2, p(s1), "inspecting", at))
		b.art[id+"/"+s1] = artifacts.Record{ItemID: id, StationID: s1, Version: 1, Type: "text", Status: "current", UserID: ada, CreatedAt: at}
	}
	b.add(projectRecord("quiet-insp", p1, p(s1), "inspecting", quietAt))
	b.art["quiet-insp/"+s1] = artifacts.Record{ItemID: "quiet-insp", StationID: s1, Version: 1, Type: "text", Status: "current", UserID: ada, CreatedAt: quietAt}
	got, err = work.New(b, b, b).List(context.Background(), work.RoleInspector, "", uma, strPtr(p1), nil)
	if err != nil || join(got) != "quiet-insp" {
		t.Fatalf("inspector cap %v %s", err, join(got))
	}
}

func TestWorkProjectFilterRejectsInvalid(t *testing.T) {
	svc := work.New(projectBox(), projectBox(), projectBox())
	for _, raw := range []string{"", "NONE", "abc", "bad"} {
		_, err := svc.List(context.Background(), work.RoleBuilder, "", "", &raw, nil)
		if !invalid(err, "projectId must be a project id or none") {
			t.Fatalf("%q %v", raw, err)
		}
	}
}

func projectBox() *box {
	return &box{
		names: map[string]string{ada: "Ada", uma: "Uma"},
		line:  []stations.Station{{ID: s1, Name: "Spec", Artifact: "Page"}, {ID: s2, Name: "Build", Artifact: "Code"}},
		cfg: map[string]stations.Config{
			s1: {Guidelines: "g", BuilderInstructions: "b", InspectorEnabled: true},
			s2: {Guidelines: "g", BuilderInstructions: "b"},
		},
	}
}

func projectRecord(id, projectID string, station *string, status string, at time.Time) items.Record {
	pid := projectID
	return items.Record{ID: id, Title: id, UserID: ada, CreatedAt: at, StationID: station, Status: status, StatusChangedAt: at, ProjectID: &pid}
}

func strPtr(s string) *string { return &s }
