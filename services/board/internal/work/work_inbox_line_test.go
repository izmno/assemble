package work_test

import (
	"context"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/board/internal/items"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/stations" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/work"     // pragma: allowlist secret
)

const (
	inlSpec     = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1"
	inlProposal = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa2"
	inlBuild    = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb1"
	inlRelease  = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb2"
	inlGround   = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	inlProject  = "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
	inlWriter   = "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee"
)

func linedBox() *box {
	return &box{
		names: map[string]string{ada: "Ada"},
		line: []stations.Station{
			{ID: inlSpec, LineID: "main", Name: "Spec", Artifact: "Spec page", Position: 1},
			{ID: inlProposal, LineID: "main", Name: "Change proposal", Artifact: "Note", Position: 2},
			{ID: inlBuild, LineID: inlGround, Name: "Build", Artifact: "Code", Position: 1, Worker: &stations.WorkerRef{ID: inlWriter, Name: "Builder"}},
			{ID: inlRelease, LineID: inlGround, Name: "Release", Artifact: "Ship", Position: 2},
		},
		cfg: map[string]stations.Config{
			inlSpec:     {Guidelines: "Be clear", BuilderInstructions: "Write the spec"},
			inlProposal: {Guidelines: "Propose", BuilderInstructions: "Write the proposal"},
			inlBuild:    {Guidelines: "Build it", BuilderInstructions: "Implement"},
			inlRelease:  {Guidelines: "Ship it", BuilderInstructions: "Release"},
		},
	}
}

func inboxOn(id, title string, at time.Time, line *string) items.Record {
	return items.Record{
		ID: id, Title: title, UserID: ada, CreatedAt: at, Status: "in_progress", StatusChangedAt: at,
		ProjectID: p(inlProject), Project: &items.ProjectRef{ID: inlProject, Name: "Groundwork"}, ProjectLineID: line,
	}
}

func TestBRD_INL_01_WaitingWorkReportsStartStation(t *testing.T) {
	at := time.Date(2026, 12, 28, 8, 0, 0, 0, time.UTC)
	b := linedBox()
	b.add(items.Record{ID: "held", Title: "held", UserID: ada, CreatedAt: at, StationID: p(inlBuild), Status: "in_progress", StatusChangedAt: at})
	b.add(inboxOn("logs", "Smaller logs", at.Add(time.Hour), p(inlGround)))
	got, err := work.New(b, b, b).List(context.Background(), work.RoleBuilder, "", "", nil, nil)
	if err != nil || join(got) != "held,logs" {
		t.Fatalf("%v %s", err, join(got))
	}
	entry := find(got, "logs")
	if entry.Station.ID != inlBuild || entry.Station.Name != "Build" || entry.Item.StationID == nil || *entry.Item.StationID != inlBuild {
		t.Fatalf("station %+v item %+v", entry.Station, entry.Item)
	}
	if entry.Worker == nil || entry.Worker.ID != inlWriter || entry.Worker.Name != "Builder" {
		t.Fatalf("worker %+v", entry.Worker)
	}
}

func TestBRD_INL_04_NoProjectOrNullLineUsesFirstLine(t *testing.T) {
	at := time.Date(2026, 12, 28, 8, 0, 0, 0, time.UTC)
	b := linedBox()
	b.add(items.Record{ID: "none", Title: "none", UserID: ada, CreatedAt: at, Status: "in_progress", StatusChangedAt: at})
	b.add(inboxOn("plain", "plain", at.Add(time.Hour), nil))
	got, err := work.New(b, b, b).List(context.Background(), work.RoleBuilder, "", "", nil, nil)
	if err != nil || join(got) != "none,plain" {
		t.Fatalf("%v %s", err, join(got))
	}
	if find(got, "none").Station.ID != inlSpec || find(got, "plain").Station.ID != inlSpec {
		t.Fatalf("none %+v plain %+v", find(got, "none").Station, find(got, "plain").Station)
	}
}

func TestBRD_INL_06_InboxFollowsNewLine(t *testing.T) {
	at := time.Date(2026, 12, 28, 8, 0, 0, 0, time.UTC)
	b := linedBox()
	b.add(inboxOn("logs", "Smaller logs", at, p(inlGround)))
	got, err := work.New(b, b, b).List(context.Background(), work.RoleBuilder, "", "", nil, nil)
	if err != nil || find(got, "logs").Station.ID != inlBuild {
		t.Fatalf("%v %+v", err, find(got, "logs").Station)
	}
	b.items[0].ProjectLineID = nil
	got, err = work.New(b, b, b).List(context.Background(), work.RoleBuilder, "", "", nil, nil)
	if err != nil || find(got, "logs").Station.ID != inlSpec {
		t.Fatalf("cleared %v %+v", err, find(got, "logs").Station)
	}
}

func TestBRD_INL_09_WorkOfOneStation(t *testing.T) {
	at := time.Date(2026, 12, 28, 8, 0, 0, 0, time.UTC)
	b := linedBox()
	b.add(inboxOn("logs", "Smaller logs", at, p(inlGround)))
	only, err := work.New(b, b, b).List(context.Background(), work.RoleBuilder, inlBuild, "", nil, nil)
	if err != nil || join(only) != "logs" {
		t.Fatalf("build %v %s", err, join(only))
	}
	other, err := work.New(b, b, b).List(context.Background(), work.RoleBuilder, inlProposal, "", nil, nil)
	if err != nil || len(other.Work) != 0 {
		t.Fatalf("proposal %v %s", err, join(other))
	}
}

func TestBRD_INL_10_EmptyStartLineOmitsInbox(t *testing.T) {
	at := time.Date(2026, 12, 28, 8, 0, 0, 0, time.UTC)
	b := linedBox()
	empty := "ffffffff-ffff-4fff-8fff-ffffffffffff"
	b.add(inboxOn("logs", "Smaller logs", at, &empty))
	got, err := work.New(b, b, b).List(context.Background(), work.RoleBuilder, "", "", nil, nil)
	if err != nil || len(got.Work) != 0 {
		t.Fatalf("%v %s", err, join(got))
	}
}

func TestBRD_INL_05_WorkInProgressStays(t *testing.T) {
	at := time.Date(2026, 12, 28, 8, 0, 0, 0, time.UTC)
	b := linedBox()
	b.add(items.Record{ID: "held", Title: "held", UserID: ada, CreatedAt: at, StationID: p(inlSpec), Status: "in_progress", StatusChangedAt: at, ProjectID: p(inlProject), Project: &items.ProjectRef{ID: inlProject, Name: "Groundwork"}, ProjectLineID: p(inlGround)})
	got, err := work.New(b, b, b).List(context.Background(), work.RoleBuilder, "", "", nil, nil)
	if err != nil || join(got) != "held" || find(got, "held").Station.ID != inlSpec || find(got, "held").Item.StationID == nil || *find(got, "held").Item.StationID != inlSpec {
		t.Fatalf("%v %s %+v", err, join(got), find(got, "held"))
	}
}

func TestBRD_INL_11_StationItemsStayListed(t *testing.T) {
	at := time.Date(2026, 12, 28, 8, 0, 0, 0, time.UTC)
	b := linedBox()
	b.add(items.Record{ID: "held", Title: "held", UserID: ada, CreatedAt: at, StationID: p(inlSpec), Status: "in_progress", StatusChangedAt: at, ProjectID: p(inlProject), Project: &items.ProjectRef{ID: inlProject, Name: "Groundwork"}, ProjectLineID: p(inlGround)})
	got, err := work.New(b, b, b).List(context.Background(), work.RoleBuilder, "", "", nil, nil)
	if err != nil || join(got) != "held" || find(got, "held").Station.ID != inlSpec {
		t.Fatalf("%v %s %+v", err, join(got), find(got, "held").Station)
	}
}
