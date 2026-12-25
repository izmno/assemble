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

func TestListProjectFilter(t *testing.T) {
	svc, store := listService(t)
	p1 := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1"
	p2 := "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb2"
	store.projects[p1] = "P1"
	store.projects[p2] = "P2"
	at := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	listCreateIn(t, svc, "P1-old", at, p1)
	listCreateIn(t, svc, "P2-a", at.Add(time.Second), p2)
	listCreate(t, svc, "free-a", nil, nil, at.Add(2*time.Second))
	listCreateIn(t, svc, "P1-new", at.Add(3*time.Second), p1)
	listCreateIn(t, svc, "P2-b", at.Add(4*time.Second), p2)
	listCreate(t, svc, "free-b", nil, nil, at.Add(5*time.Second))
	listCreateIn(t, svc, "P2-c", at.Add(6*time.Second), p2)

	eqPage(t, mustPageProject(t, svc, &p1), false, "P1-new", "P1-old")
	upper := strings.ToUpper(p1)
	eqPage(t, mustPageProject(t, svc, &upper), false, "P1-new", "P1-old")
	none := "none"
	eqPage(t, mustPageProject(t, svc, &none), false, "free-b", "free-a")
	unknown := "00000000-0000-4000-8000-000000000099"
	page := mustPageProject(t, svc, &unknown)
	if len(page.Items) != 0 || page.Next != nil {
		t.Fatalf("unknown %+v", page)
	}
	eqPage(t, mustPage(t, svc, nil, nil, nil, nil, nil), false, "P2-c", "free-b", "P2-b", "P1-new", "free-a", "P2-a", "P1-old")
}

func TestListProjectFilterCombinesAndCapsAfterFilter(t *testing.T) {
	svc, store := listService(t)
	p1 := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1"
	p2 := "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb2"
	store.projects[p1] = "P1"
	store.projects[p2] = "P2"
	at := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	held := listCreateIn(t, svc, "map held", at, p1)
	inboxA := listCreateIn(t, svc, "map inbox a", at.Add(time.Second), p1)
	inboxB := listCreateIn(t, svc, "map inbox b", at.Add(2*time.Second), p1)
	inboxC := listCreateIn(t, svc, "map inbox c", at.Add(3*time.Second), p1)
	other := listCreateIn(t, svc, "other inbox", at.Add(4*time.Second), p1)
	station := "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"
	setPlace(store, held.ID, &station, StatusInProgress)
	setPlace(store, inboxA.ID, nil, StatusInProgress)
	setPlace(store, inboxB.ID, nil, StatusInProgress)
	setPlace(store, inboxC.ID, nil, StatusInProgress)
	setPlace(store, other.ID, nil, StatusInProgress)

	inbox := "inbox"
	q := "map"
	status := StatusInProgress
	limit := "2"
	page, err := svc.ListPage(context.Background(), &inbox, &q, &status, &limit, nil, &p1)
	if err != nil {
		t.Fatal(err)
	}
	eqPage(t, page, true, "map inbox c", "map inbox b")

	listCreateIn(t, svc, "quiet", at.Add(5*time.Second), p1)
	for i := 0; i < MaxList+5; i++ {
		listCreateIn(t, svc, fmt.Sprintf("busy-%03d", i), at.Add(time.Duration(6+i)*time.Second), p2)
	}
	quiet := mustPageProject(t, svc, &p1)
	found := false
	for _, it := range quiet.Items {
		if it.Title == "quiet" {
			found = true
		}
		if it.Project == nil || it.Project.ID != p1 {
			t.Fatalf("leaked %+v", it)
		}
	}
	if !found {
		t.Fatalf("quiet project crowded out: %v", titles(quiet.Items))
	}
}

func TestParseProjectID(t *testing.T) {
	none, id, err := parseProjectID(nil)
	if err != nil || none || id != "" {
		t.Fatalf("omit %v %v %v", none, id, err)
	}
	raw := "none"
	none, id, err = parseProjectID(&raw)
	if err != nil || !none || id != "" {
		t.Fatalf("none %v %v %v", none, id, err)
	}
	raw = "AAAAAAAA-AAAA-4AAA-8AAA-AAAAAAAAAAA1"
	none, id, err = parseProjectID(&raw)
	if err != nil || none || id != "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1" {
		t.Fatalf("uuid %v %v %v", none, id, err)
	}
	for _, raw := range []string{"", "NONE", "None", "inbox"} {
		_, _, err := parseProjectID(&raw)
		var invalid *item.Invalid
		if !errors.As(err, &invalid) || invalid.Message != msgProject {
			t.Fatalf("%q %v", raw, err)
		}
	}
}

func listCreateIn(t *testing.T, svc *Service, title string, at time.Time, projectID string) Item {
	t.Helper()
	svc.SetClock(func() time.Time { return at })
	got, err := svc.CreateIn(context.Background(), "user-a", item.Input{Title: title}, nil, &projectID)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func mustPageProject(t *testing.T, svc *Service, projectID *string) Page {
	t.Helper()
	page, err := svc.ListPage(context.Background(), nil, nil, nil, nil, nil, projectID)
	if err != nil {
		t.Fatal(err)
	}
	return page
}
