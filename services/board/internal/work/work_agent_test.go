package work_test

import (
	"context"
	"errors"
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
	sizeAgent = "51d0aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	factAgent = "c3f8bbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	proposal  = "7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
)

func TestWorkAgentFilter(t *testing.T) {
	b := agentBox()
	at := time.Date(2026, 12, 28, 8, 0, 0, 0, time.UTC)
	size, fact := "Size checker", "Fact checker"
	b.add(items.Record{ID: "open", Title: "open", UserID: ada, CreatedAt: at, StationID: p(s1), Status: "inspecting", StatusChangedAt: at})
	b.add(items.Record{ID: "review", Title: "review", UserID: ada, CreatedAt: at.Add(time.Minute), StationID: p(s1), Status: "awaiting_review", StatusChangedAt: at.Add(time.Minute)})
	b.add(items.Record{ID: "sized", Title: "sized", UserID: ada, CreatedAt: at.Add(2 * time.Minute), StationID: p(s1), Status: "awaiting_review", StatusChangedAt: at.Add(2 * time.Minute)})
	b.add(items.Record{ID: "plain", Title: "plain", UserID: ada, CreatedAt: at.Add(3 * time.Minute), StationID: p(s1), Status: "awaiting_review", StatusChangedAt: at.Add(3 * time.Minute)})
	b.add(items.Record{ID: "other", Title: "other", UserID: ada, CreatedAt: at.Add(4 * time.Minute), StationID: p(s1), Status: "awaiting_review", StatusChangedAt: at.Add(4 * time.Minute)})
	b.add(items.Record{ID: "moved", Title: "moved", UserID: ada, CreatedAt: at.Add(5 * time.Minute), StationID: p(s2), Status: "in_progress", StatusChangedAt: at.Add(5 * time.Minute)})
	b.add(items.Record{ID: "done", Title: "done", UserID: ada, CreatedAt: at.Add(6 * time.Minute), StationID: p(s1), Status: "done", StatusChangedAt: at.Add(6 * time.Minute)})
	b.add(items.Record{ID: "fresh", Title: "fresh", UserID: ada, CreatedAt: at.Add(7 * time.Minute), StationID: p(s1), Status: "inspecting", StatusChangedAt: at.Add(7 * time.Minute)})
	for _, id := range []string{"open", "review", "sized", "plain", "other"} {
		b.art[id+"/"+s1] = artifacts.Record{ItemID: id, StationID: s1, Version: 2, Type: "text", Status: "current", UserID: ada, CreatedAt: at}
	}
	b.art["fresh/"+s1] = artifacts.Record{ItemID: "fresh", StationID: s1, Version: 2, Type: "text", Status: "current", UserID: ada, CreatedAt: at}
	b.insp["sized/"+s1+"/2"] = []artifacts.InspectionRecord{{UserID: uma, Kind: "agent", Verdict: "pass", At: at, AgentID: p(sizeAgent), AgentName: &size}}
	b.insp["plain/"+s1+"/2"] = []artifacts.InspectionRecord{{UserID: uma, Kind: "human", Verdict: "pass", At: at}}
	b.insp["other/"+s1+"/2"] = []artifacts.InspectionRecord{{UserID: vera, Kind: "agent", Verdict: "pass", At: at, AgentID: p(factAgent), AgentName: &fact}}
	b.insp["fresh/"+s1+"/1"] = []artifacts.InspectionRecord{{UserID: uma, Kind: "agent", Verdict: "pass", At: at, AgentID: p(factAgent), AgentName: &fact}}

	svc := work.New(b, b, b)
	ctx := context.Background()
	factName := "  fact checker  "
	got, err := svc.List(ctx, work.RoleInspector, "", uma, nil, &factName)
	if err != nil || join(got) != "open,review,sized,plain,other,fresh" || b.agentCalls != 1 {
		t.Fatalf("fact %v %s agents %d", err, join(got), b.agentCalls)
	}
	sizeName := "Size checker"
	got, err = svc.List(ctx, work.RoleInspector, "", uma, nil, &sizeName)
	if err != nil || join(got) != "open,review,plain,other,fresh" {
		t.Fatalf("size %v %s", err, join(got))
	}
	got, err = svc.List(ctx, work.RoleInspector, "", uma, nil, nil)
	if err != nil || join(got) != "open,review,other,fresh" {
		t.Fatalf("user %v %s", err, join(got))
	}
	if strings.Contains(join(got), "moved") || strings.Contains(join(got), "done") {
		t.Fatalf("left station %s", join(got))
	}
}

func TestWorkAgentRejectsEmptyUnknownAndBuilder(t *testing.T) {
	b := agentBox()
	svc := work.New(b, b, b)
	ctx := context.Background()
	empty, blank, typo, writerName := "", "  ", "Typo", "Proposal writer"
	if _, err := svc.List(ctx, work.RoleInspector, "", uma, nil, &empty); !invalid(err, "agent name is empty") {
		t.Fatalf("empty %v", err)
	}
	if _, err := svc.List(ctx, work.RoleInspector, "", uma, nil, &blank); !invalid(err, "agent name is empty") {
		t.Fatalf("blank %v", err)
	}
	if _, err := svc.List(ctx, work.RoleInspector, "", uma, nil, &typo); !invalid(err, "unknown agent") {
		t.Fatalf("unknown %v", err)
	}
	if _, err := svc.List(ctx, work.RoleBuilder, "", uma, nil, &writerName); !invalid(err, "agent is only allowed for inspector") {
		t.Fatalf("builder %v", err)
	}
	if _, err := svc.List(ctx, work.RoleBuilder, "", "", nil, &empty); !invalid(err, "agent is only allowed for inspector") {
		t.Fatalf("builder empty %v", err)
	}
	b.agentErr = errors.New("stations down")
	if _, err := svc.List(ctx, work.RoleInspector, "", uma, nil, &writerName); !errors.Is(err, work.ErrUnavailable) {
		t.Fatalf("down %v", err)
	}
}

func TestWorkAgentKeepsStationProjectOrderAndCap(t *testing.T) {
	b := agentBox()
	base := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	p1, p2 := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1", "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb2"
	b.add(projectRecord("s1-open", p1, p(s1), "inspecting", base))
	b.add(projectRecord("s2-open", p1, p(s2), "awaiting_review", base.Add(time.Minute)))
	b.add(projectRecord("p2-open", p2, p(s1), "inspecting", base.Add(2*time.Minute)))
	b.cfg[s2] = stations.Config{InspectorEnabled: true}
	for _, id := range []string{"s1-open", "p2-open"} {
		b.art[id+"/"+s1] = artifacts.Record{ItemID: id, StationID: s1, Version: 1, Type: "text", Status: "current", UserID: ada, CreatedAt: base}
	}
	b.art["s2-open/"+s2] = artifacts.Record{ItemID: "s2-open", StationID: s2, Version: 1, Type: "text", Status: "current", UserID: ada, CreatedAt: base}
	fact := "Fact checker"
	got, err := work.New(b, b, b).List(context.Background(), work.RoleInspector, s1, uma, strPtr(p1), &fact)
	if err != nil || join(got) != "s1-open" {
		t.Fatalf("filters %v %s", err, join(got))
	}

	b = agentBox()
	for i := 0; i < 201; i++ {
		id := fmt.Sprintf("seen-%03d", i)
		at := base.Add(time.Duration(i) * time.Millisecond)
		b.add(items.Record{ID: id, Title: id, UserID: ada, StationID: p(s1), Status: "awaiting_review", StatusChangedAt: at, CreatedAt: at})
		b.art[id+"/"+s1] = artifacts.Record{ItemID: id, StationID: s1, Version: 1, Type: "text", Status: "current", UserID: ada, CreatedAt: at}
		b.insp[id+"/"+s1+"/1"] = []artifacts.InspectionRecord{{UserID: uma, Kind: "agent", Verdict: "pass", At: at, AgentID: p(factAgent), AgentName: &fact}}
	}
	quietAt := base.Add(time.Second)
	b.add(items.Record{ID: "quiet", Title: "quiet", UserID: ada, StationID: p(s1), Status: "inspecting", StatusChangedAt: quietAt, CreatedAt: quietAt})
	b.art["quiet/"+s1] = artifacts.Record{ItemID: "quiet", StationID: s1, Version: 1, Type: "text", Status: "current", UserID: ada, CreatedAt: quietAt}
	got, err = work.New(b, b, b).List(context.Background(), work.RoleInspector, "", uma, nil, &fact)
	if err != nil || join(got) != "quiet" || b.agentCalls != 1 {
		t.Fatalf("cap %v %s agents %d", err, join(got), b.agentCalls)
	}

	b = agentBox()
	for i := 0; i < 201; i++ {
		id := fmt.Sprintf("wait-%03d", i)
		at := base.Add(time.Duration(i) * time.Millisecond)
		b.add(items.Record{ID: id, Title: id, UserID: ada, StationID: p(s1), Status: "inspecting", StatusChangedAt: at, CreatedAt: at})
		b.art[id+"/"+s1] = artifacts.Record{ItemID: id, StationID: s1, Version: 1, Type: "text", Status: "current", UserID: ada, CreatedAt: at}
	}
	got, err = work.New(b, b, b).List(context.Background(), work.RoleInspector, "", uma, nil, &fact)
	if err != nil || len(got.Work) != 200 || got.Work[0].Item.ID != "wait-000" || got.Work[199].Item.ID != "wait-199" {
		t.Fatalf("limit %v %d", err, len(got.Work))
	}
}

func TestWorkAgentHTTP(t *testing.T) {
	b := agentBox()
	at := time.Date(2026, 12, 28, 8, 0, 0, 0, time.UTC)
	size := "Size checker"
	b.add(items.Record{ID: "review", Title: "review", UserID: ada, CreatedAt: at, StationID: p(s1), Status: "awaiting_review", StatusChangedAt: at})
	b.art["review/"+s1] = artifacts.Record{ItemID: "review", StationID: s1, Version: 2, Type: "text", Status: "current", UserID: ada, CreatedAt: at}
	b.insp["review/"+s1+"/2"] = []artifacts.InspectionRecord{{UserID: uma, Kind: "agent", Verdict: "pass", At: at, AgentID: p(sizeAgent), AgentName: &size}}
	h := httpapi.Router(httpapi.New(nil, nil, nil, nil, nil, nil, nil).WithWork(work.New(b, b, b)))

	status, raw := workGET(t, h, "/v1/work?role=inspector&userId="+uma+"&agent=Fact%20checker")
	if status != http.StatusOK || !strings.Contains(raw, `"id":"review"`) {
		t.Fatalf("fact %d %s", status, raw)
	}
	status, raw = workGET(t, h, "/v1/work?role=inspector&userId="+uma+"&agent=Size%20checker")
	if status != http.StatusOK || strings.Contains(raw, `"id":"review"`) {
		t.Fatalf("size %d %s", status, raw)
	}
	status, raw = workGET(t, h, "/v1/work?role=inspector&userId="+uma)
	if status != http.StatusOK || strings.Contains(raw, `"id":"review"`) {
		t.Fatalf("omitted %d %s", status, raw)
	}
	for _, tc := range []struct{ query, want string }{
		{"role=inspector&userId=" + uma + "&agent=Typo", "unknown agent"},
		{"role=inspector&userId=" + uma + "&agent=", "agent name is empty"},
		{"role=inspector&userId=" + uma + "&agent=%20%20", "agent name is empty"},
		{"role=builder&userId=" + uma + "&agent=Proposal%20writer", "agent is only allowed for inspector"},
		{"role=builder&agent=", "agent is only allowed for inspector"},
		{"role=inspector&userId=" + uma + "&agent=Fact%20checker&agent=Size%20checker", "invalid request"},
	} {
		status, raw = workGET(t, h, "/v1/work?"+tc.query)
		if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) || !strings.Contains(raw, tc.want) {
			t.Fatalf("%s -> %d %s", tc.query, status, raw)
		}
	}
	b.agentErr = errors.New("stations down")
	status, raw = workGET(t, h, "/v1/work?role=inspector&userId="+uma+"&agent=Fact%20checker")
	if status != http.StatusServiceUnavailable || !strings.Contains(raw, `"unavailable"`) || strings.Contains(raw, "stations down") {
		t.Fatalf("down %d %s", status, raw)
	}
}

func agentBox() *box {
	b := &box{
		names: map[string]string{ada: "Ada", uma: "Uma", vera: "Vera"},
		line:  []stations.Station{{ID: s1, Name: "Spec", Artifact: "Spec page"}, {ID: s2, Name: "Build", Artifact: "Code"}},
		cfg:   map[string]stations.Config{s1: {InspectorEnabled: true}, s2: {InspectorEnabled: false}},
		agents: []stations.Agent{
			{ID: sizeAgent, Name: "Size checker"},
			{ID: factAgent, Name: "Fact checker"},
			{ID: proposal, Name: "Proposal writer"},
		},
	}
	return b
}
