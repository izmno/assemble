package store_test

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/item"                      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/store" // pragma: allowlist secret
)

func TestMySQLListSearchFilterAndPage(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	users := &directory{names: map[string]string{"user-ada": "Ada Lovelace"}}
	svc := items.New(store.NewMySQL(db), users)
	at := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	var n int
	svc.SetClock(func() time.Time {
		n++
		return at.Add(time.Duration(n) * time.Second)
	})

	source := "https://example.com/revision"
	inbox, err := svc.Create(ctx, "user-ada", item.Input{Title: "Inbox flow", Source: &source})
	if err != nil {
		t.Fatal(err)
	}
	desc := "revision"
	edit, err := svc.Create(ctx, "user-ada", item.Input{Title: "Edit items", Description: &desc})
	if err != nil {
		t.Fatal(err)
	}
	percent, err := svc.Create(ctx, "user-ada", item.Input{Title: "100% done"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, "user-ada", item.Input{Title: "100 items"}); err != nil {
		t.Fatal(err)
	}
	quote, err := svc.Create(ctx, "user-ada", item.Input{Title: "O'Hara"})
	if err != nil {
		t.Fatal(err)
	}
	s1 := "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"
	s2 := "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	setItemRow(ctx, t, db, inbox.ID, &s1, items.StatusInProgress)
	setItemRow(ctx, t, db, edit.ID, &s1, "awaiting_review")
	other, err := svc.Create(ctx, "user-ada", item.Input{Title: "flow west"})
	if err != nil {
		t.Fatal(err)
	}
	setItemRow(ctx, t, db, other.ID, &s2, items.StatusInProgress)

	q := "REVISION"
	page, err := svc.ListPage(ctx, nil, &q, nil, nil, nil, nil)
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != edit.ID || page.Next != nil {
		t.Fatalf("search %v %+v", err, page.Items)
	}
	needle := "100%"
	page, err = svc.ListPage(ctx, nil, &needle, nil, nil, nil, nil)
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != percent.ID {
		t.Fatalf("percent %v %+v", err, page.Items)
	}
	name := "O'Hara"
	page, err = svc.ListPage(ctx, nil, &name, nil, nil, nil, nil)
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != quote.ID {
		t.Fatalf("quote %v %+v", err, page.Items)
	}
	number := fmt.Sprintf("%d", edit.Number)
	page, err = svc.ListPage(ctx, nil, &number, nil, nil, nil, nil)
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != edit.ID {
		t.Fatalf("number %v %+v", err, page.Items)
	}

	status := "awaiting_review,done"
	page, err = svc.ListPage(ctx, nil, nil, &status, nil, nil, nil)
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != edit.ID {
		t.Fatalf("status %v %+v", err, page.Items)
	}
	flow := "flow"
	progress := items.StatusInProgress
	page, err = svc.ListPage(ctx, &s1, &flow, &progress, nil, nil, nil)
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != inbox.ID {
		t.Fatalf("combine %v %+v", err, page.Items)
	}

	for i := 1; i <= 5; i++ {
		if _, err := svc.Create(ctx, "user-ada", item.Input{Title: fmt.Sprintf("page-%d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	limit := "2"
	first, err := svc.ListPage(ctx, nil, nil, nil, &limit, nil, nil)
	if err != nil || len(first.Items) != 2 || first.Next == nil || first.Items[0].Title != "page-5" || first.Items[1].Title != "page-4" {
		t.Fatalf("page %v %v", err, itemTitles(first.Items))
	}
	if _, err := svc.Create(ctx, "user-ada", item.Input{Title: "page-6"}); err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, it := range first.Items {
		got[it.Title]++
	}
	cursor := first.Next
	for steps := 0; cursor != nil && steps < 20; steps++ {
		next, err := svc.ListPage(ctx, nil, nil, nil, &limit, cursor, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range next.Items {
			got[it.Title]++
		}
		if next.Next != nil && len(next.Items) == 0 {
			t.Fatal("cursor did not advance")
		}
		cursor = next.Next
	}
	if cursor != nil {
		t.Fatal("pages did not end")
	}
	for _, title := range []string{"page-1", "page-2", "page-3", "page-4", "page-5"} {
		if got[title] != 1 {
			t.Fatalf("count %v", got)
		}
	}
	if got["page-6"] != 0 {
		t.Fatalf("new item leaked into the list %v", got)
	}
}

func setItemRow(ctx context.Context, t *testing.T, db *sql.DB, id string, station *string, status string) {
	t.Helper()
	var stationID any
	if station != nil {
		stationID = *station
	}
	if _, err := db.ExecContext(ctx, `UPDATE board_items SET station_id = ?, status = ? WHERE id = ?`, stationID, status, id); err != nil {
		t.Fatal(err)
	}
}

func itemTitles(list []items.Item) []string {
	out := make([]string, len(list))
	for i := range list {
		out[i] = list[i].Title
	}
	return out
}
