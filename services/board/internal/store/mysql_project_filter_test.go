package store_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/item"                         // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/projects" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/store"    // pragma: allowlist secret
)

func TestMySQLListProjectFilter(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	users := &directory{names: map[string]string{"user-ada": "Ada Lovelace"}}
	svc := items.New(store.NewMySQL(db), users)
	proj := projects.New(store.NewProjects(db))
	p1, err := proj.Create(ctx, "Alpha", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	p2, err := proj.Create(ctx, "Beta", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	var n int
	svc.SetClock(func() time.Time {
		n++
		return at.Add(time.Duration(n) * time.Second)
	})
	if _, err := svc.CreateIn(ctx, "user-ada", item.Input{Title: "P1-old"}, nil, &p1.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateIn(ctx, "user-ada", item.Input{Title: "P2-a"}, nil, &p2.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, "user-ada", item.Input{Title: "free-a"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateIn(ctx, "user-ada", item.Input{Title: "P1-new"}, nil, &p1.ID); err != nil {
		t.Fatal(err)
	}

	page, err := svc.ListPage(ctx, nil, nil, nil, nil, nil, &p1.ID)
	if err != nil || len(page.Items) != 2 || page.Items[0].Title != "P1-new" || page.Items[1].Title != "P1-old" {
		t.Fatalf("p1 %v %v", err, itemTitles(page.Items))
	}
	upper := strings.ToUpper(p1.ID)
	page, err = svc.ListPage(ctx, nil, nil, nil, nil, nil, &upper)
	if err != nil || len(page.Items) != 2 || page.Items[0].Title != "P1-new" {
		t.Fatalf("upper %v %v", err, itemTitles(page.Items))
	}
	none := "none"
	page, err = svc.ListPage(ctx, nil, nil, nil, nil, nil, &none)
	if err != nil || len(page.Items) != 1 || page.Items[0].Title != "free-a" || page.Items[0].Project != nil {
		t.Fatalf("none %v %+v", err, page.Items)
	}
	unknown := "00000000-0000-4000-8000-000000000099"
	page, err = svc.ListPage(ctx, nil, nil, nil, nil, nil, &unknown)
	if err != nil || len(page.Items) != 0 || page.Next != nil {
		t.Fatalf("unknown %v %+v", err, page)
	}

	if _, err := svc.CreateIn(ctx, "user-ada", item.Input{Title: "quiet"}, nil, &p1.ID); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < items.MaxList+5; i++ {
		if _, err := svc.CreateIn(ctx, "user-ada", item.Input{Title: fmt.Sprintf("busy-%03d", i)}, nil, &p2.ID); err != nil {
			t.Fatal(err)
		}
	}
	page, err = svc.ListPage(ctx, nil, nil, nil, nil, nil, &p1.ID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, it := range page.Items {
		if it.Title == "quiet" {
			found = true
		}
		if it.Project == nil || it.Project.ID != p1.ID {
			t.Fatalf("leaked %+v", it)
		}
	}
	if !found {
		t.Fatalf("quiet crowded out %v", itemTitles(page.Items))
	}
}

func TestMySQLWorkProjectFilterBeforeCap(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	h := itemProjectMySQL(t, db)
	p1 := postProjectID(t, h, "Alpha")
	p2 := postProjectID(t, h, "Beta")
	station := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	var status int
	var raw string
	for i := 0; i < 201; i++ {
		status, raw = serveJSON(t, h, http.MethodPost, "/v1/items", fmt.Sprintf(`{"userId":"user-ada","title":"busy-%03d","projectId":"%s","stationId":"%s"}`, i, p2, station))
		if status != http.StatusCreated {
			t.Fatalf("busy %d %d %s", i, status, raw)
		}
	}
	status, raw = serveJSON(t, h, http.MethodPost, "/v1/items", `{"userId":"user-ada","title":"quiet","projectId":"`+p1+`","stationId":"`+station+`"}`)
	if status != http.StatusCreated {
		t.Fatalf("quiet %d %s", status, raw)
	}
	status, raw = serveJSON(t, h, http.MethodGet, "/v1/work?role=builder&projectId="+p1, "")
	if status != http.StatusOK || !strings.Contains(raw, `"title":"quiet"`) || strings.Contains(raw, `"title":"busy-`) {
		t.Fatalf("work %d %s", status, raw)
	}
	status, raw = serveJSON(t, h, http.MethodGet, "/v1/work?role=builder", "")
	if status != http.StatusOK || strings.Contains(raw, `"title":"quiet"`) {
		t.Fatalf("unfiltered should cap quiet out %d %s", status, raw)
	}
}
