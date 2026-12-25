package items

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/item" // pragma: allowlist secret
)

func TestSearchTitleOrDescription(t *testing.T) {
	svc, _ := listService(t)
	at := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	source := "https://example.com/revision"
	listCreate(t, svc, "Inbox flow", nil, &source, at)
	desc := "revision"
	listCreate(t, svc, "Edit items", &desc, nil, at.Add(time.Second))
	eqPage(t, mustPage(t, svc, nil, sp("REVISION"), nil, nil, nil), false, "Edit items")
	eqPage(t, mustPage(t, svc, nil, sp("flow"), nil, nil, nil), false, "Inbox flow")
}

func TestDigitsMatchItemNumber(t *testing.T) {
	svc, _ := listService(t)
	at := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	listCreate(t, svc, "Alpha", nil, nil, at)
	second := listCreate(t, svc, "Beta", nil, nil, at.Add(time.Second))
	page := mustPage(t, svc, nil, sp(fmt.Sprintf("%d", second.Number)), nil, nil, nil)
	if len(page.Items) != 1 || page.Items[0].ID != second.ID {
		t.Fatalf("%+v", titles(page.Items))
	}
	eqPage(t, mustPage(t, svc, nil, sp("02"), nil, nil, nil), false)
}

func TestStatusFilter(t *testing.T) {
	svc, store := listService(t)
	at := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	build := listCreate(t, svc, "Build", nil, nil, at)
	review := listCreate(t, svc, "Review", nil, nil, at.Add(time.Second))
	ship := listCreate(t, svc, "Ship", nil, nil, at.Add(2*time.Second))
	setPlace(store, build.ID, nil, StatusInProgress)
	setPlace(store, review.ID, nil, "awaiting_review")
	setPlace(store, ship.ID, nil, "done")
	eqPage(t, mustPage(t, svc, nil, nil, sp("awaiting_review,done"), nil, nil), false, "Ship", "Review")
}

func TestFiltersCombine(t *testing.T) {
	svc, store := listService(t)
	at := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	s1 := "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"
	s2 := "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	flow := listCreate(t, svc, "Inbox flow", nil, nil, at)
	other := listCreate(t, svc, "Edit items", nil, nil, at.Add(time.Second))
	done := listCreate(t, svc, "flow done", nil, nil, at.Add(2*time.Second))
	west := listCreate(t, svc, "flow west", nil, nil, at.Add(3*time.Second))
	note := "the flow chart"
	notes := listCreate(t, svc, "Notes", &note, nil, at.Add(4*time.Second))
	setPlace(store, flow.ID, &s1, StatusInProgress)
	setPlace(store, other.ID, &s1, StatusInProgress)
	setPlace(store, done.ID, &s1, "done")
	setPlace(store, west.ID, &s2, StatusInProgress)
	setPlace(store, notes.ID, &s1, StatusInProgress)
	eqPage(t, mustPage(t, svc, &s1, sp("flow"), sp("in_progress"), nil, nil), false, "Notes", "Inbox flow")
}

func TestLimitPage(t *testing.T) {
	svc := seedPages(t, 5)
	page := mustPage(t, svc, nil, nil, nil, sp("2"), nil)
	eqPage(t, page, true, "item-5", "item-4")
	eqPage(t, mustPage(t, svc, nil, nil, nil, nil, page.Next), false, "item-3", "item-2", "item-1")
}

func TestCursorStableWhenItemsAdded(t *testing.T) {
	svc := seedPages(t, 5)
	first := mustPage(t, svc, nil, nil, nil, sp("2"), nil)
	listCreate(t, svc, "item-6", nil, nil, time.Date(2026, 12, 11, 12, 0, 6, 0, time.UTC))
	second := mustPage(t, svc, nil, nil, nil, sp("2"), first.Next)
	eqPage(t, second, true, "item-3", "item-2")
	eqPage(t, mustPage(t, svc, nil, nil, nil, sp("2"), second.Next), false, "item-1")
}

func TestCursorBreaksCreatedAtTies(t *testing.T) {
	svc, _ := listService(t)
	at := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	listCreate(t, svc, "first", nil, nil, at)
	listCreate(t, svc, "second", nil, nil, at)
	page := mustPage(t, svc, nil, nil, nil, sp("1"), nil)
	eqPage(t, page, true, "second")
	eqPage(t, mustPage(t, svc, nil, nil, nil, sp("1"), page.Next), false, "first")
}

func TestDefaultListUnpaged(t *testing.T) {
	svc, _ := listService(t)
	at := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	for i := 0; i < MaxList+50; i++ {
		listCreate(t, svc, fmt.Sprintf("n-%03d", i), nil, nil, at.Add(time.Duration(i)*time.Millisecond))
	}
	page := mustPage(t, svc, nil, nil, nil, nil, nil)
	if len(page.Items) != MaxList || page.Next != nil || page.Items[0].Title != "n-249" || page.Items[MaxList-1].Title != "n-050" {
		t.Fatalf("len %d next %v %s..%s", len(page.Items), page.Next != nil, page.Items[0].Title, page.Items[len(page.Items)-1].Title)
	}
	listed, err := svc.List(context.Background(), Filter{})
	if err != nil || len(listed) != MaxList || listed[0].Title != "n-249" {
		t.Fatalf("list %v", err)
	}
}

func TestListRejectsBadParameters(t *testing.T) {
	svc, _ := listService(t)
	long := strings.Repeat("a", 201)
	cases := []struct {
		q, status, limit, cursor *string
		msg                      string
	}{
		{status: sp("finished"), msg: "unknown status finished"},
		{status: sp("done,finished"), msg: "unknown status finished"},
		{limit: sp("0"), msg: msgLimit},
		{limit: sp("201"), msg: msgLimit},
		{limit: sp("abc"), msg: msgLimit},
		{limit: sp(""), msg: msgLimit},
		{cursor: sp("@@@"), msg: msgCursor},
		{cursor: sp(""), msg: msgCursor},
		{q: &long, msg: msgQuery},
	}
	for _, raw := range []string{"", "NONE", "bad", "not-a-uuid"} {
		project := raw
		_, err := svc.ListPage(context.Background(), nil, nil, nil, nil, nil, &project)
		var invalid *item.Invalid
		if !errors.As(err, &invalid) || invalid.Message != msgProject {
			t.Fatalf("projectId %q got %v", raw, err)
		}
	}
	for _, tc := range cases {
		_, err := svc.ListPage(context.Background(), nil, tc.q, tc.status, tc.limit, tc.cursor, nil)
		var invalid *item.Invalid
		if !errors.As(err, &invalid) || invalid.Message != tc.msg {
			t.Fatalf("%q got %v", tc.msg, err)
		}
	}
}

func TestBlankQueryIsNotAFilter(t *testing.T) {
	svc, _ := listService(t)
	at := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	for i, title := range []string{"One", "Two", "Three"} {
		listCreate(t, svc, title, nil, nil, at.Add(time.Duration(i)*time.Second))
	}
	eqPage(t, mustPage(t, svc, nil, sp(" \t "), nil, nil, nil), false, "Three", "Two", "One")
}

func listService(t *testing.T) (*Service, *memStore) {
	t.Helper()
	store := newMem()
	store.setUser("user-a", "Ada Lovelace")
	return New(store, store.users), store
}

func seedPages(t *testing.T, n int) *Service {
	t.Helper()
	svc, _ := listService(t)
	at := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	for i := 1; i <= n; i++ {
		listCreate(t, svc, fmt.Sprintf("item-%d", i), nil, nil, at.Add(time.Duration(i)*time.Second))
	}
	return svc
}

func listCreate(t *testing.T, svc *Service, title string, description, source *string, at time.Time) Item {
	t.Helper()
	svc.SetClock(func() time.Time { return at })
	got, err := svc.Create(context.Background(), "user-a", item.Input{Title: title, Description: description, Source: source})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func setPlace(store *memStore, id string, station *string, status string) {
	store.mu.Lock()
	defer store.mu.Unlock()
	for i := range store.items {
		if store.items[i].rec.ID == id {
			store.items[i].rec.StationID = station
			store.items[i].rec.Status = status
		}
	}
}

func mustPage(t *testing.T, svc *Service, station, q, status, limit, cursor *string) Page {
	t.Helper()
	page, err := svc.ListPage(context.Background(), station, q, status, limit, cursor, nil)
	if err != nil {
		t.Fatal(err)
	}
	return page
}

func eqPage(t *testing.T, page Page, more bool, want ...string) {
	t.Helper()
	if (page.Next != nil) != more || len(page.Items) != len(want) {
		t.Fatalf("got %v more %v", titles(page.Items), page.Next != nil)
	}
	for i, title := range want {
		if page.Items[i].Title != title {
			t.Fatalf("got %v", titles(page.Items))
		}
	}
}

func titles(items []Item) []string {
	out := make([]string, len(items))
	for i := range items {
		out[i] = items[i].Title
	}
	return out
}

func sp(s string) *string { return &s }
