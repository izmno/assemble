package work_test

import (
	"context"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/board/internal/items"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/stations" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/work"     // pragma: allowlist secret
)

func TestWorkListIncludesEveryLine(t *testing.T) {
	const (
		spec  = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1"
		build = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb2"
	)
	at := time.Date(2026, 12, 28, 8, 0, 0, 0, time.UTC)
	b := &box{
		names: map[string]string{ada: "Ada"},
		line: []stations.Station{
			{ID: spec, LineID: "main", Name: "Spec", Artifact: "Spec page", Position: 1},
			{ID: build, LineID: "ground", Name: "Build", Artifact: "Code", Position: 1},
		},
		cfg: map[string]stations.Config{
			spec:  {Guidelines: "Be clear", BuilderInstructions: "Write the spec"},
			build: {Guidelines: "Build it", BuilderInstructions: "Implement"},
		},
	}
	b.add(items.Record{ID: "main-item", Number: 10, Title: "main-item", UserID: ada, CreatedAt: at, StationID: p(spec), Status: "in_progress", StatusChangedAt: at})
	b.add(items.Record{ID: "ground-item", Number: 11, Title: "ground-item", UserID: ada, CreatedAt: at.Add(time.Hour), StationID: p(build), Status: "in_progress", StatusChangedAt: at.Add(time.Hour)})
	b.add(items.Record{ID: "inbox", Title: "inbox", UserID: ada, CreatedAt: at.Add(2 * time.Hour), Status: "in_progress", StatusChangedAt: at.Add(2 * time.Hour)})

	svc := work.New(b, b, b)
	got, err := svc.List(context.Background(), work.RoleBuilder, "", "u-1", nil, nil)
	if err != nil || join(got) != "main-item,inbox,ground-item" {
		t.Fatalf("all %v %s", err, join(got))
	}
	if find(got, "main-item").Station.Name != "Spec" || find(got, "main-item").Instructions.Role != "Write the spec" {
		t.Fatalf("main %+v", find(got, "main-item"))
	}
	if find(got, "ground-item").Station.Name != "Build" || find(got, "ground-item").Instructions.Role != "Implement" {
		t.Fatalf("ground %+v", find(got, "ground-item"))
	}
	if find(got, "inbox").Station.ID != spec {
		t.Fatalf("inbox %+v", find(got, "inbox"))
	}

	only, err := svc.List(context.Background(), work.RoleBuilder, build, "u-1", nil, nil)
	if err != nil || join(only) != "ground-item" {
		t.Fatalf("filter %v %s", err, join(only))
	}
}
