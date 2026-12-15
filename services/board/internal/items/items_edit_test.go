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

func TestEditKeepsAbsentFields(t *testing.T) {
	svc, _ := newEditService(t)
	desc := "d"
	source := "https://example.com/a"
	if _, err := svc.Create(context.Background(), "user-ada", item.Input{Title: "A", Description: &desc, Source: &source}); err != nil {
		t.Fatal(err)
	}
	title := "B"
	got, err := svc.Edit(context.Background(), "item-1", Edit{UserID: "user-ada", Revision: 1, Title: &title})
	if err != nil || got.Title != "B" || got.Description == nil || *got.Description != "d" || got.Source == nil || *got.Source != source || got.Revision != 2 || got.CreatedBy != "Ada Lovelace" {
		t.Fatalf("%v %+v", err, got)
	}
}

func TestEditKeepsPreviousText(t *testing.T) {
	svc, _ := newEditService(t)
	desc := "d"
	if _, err := svc.Create(context.Background(), "user-ada", item.Input{Title: "A", Description: &desc}); err != nil {
		t.Fatal(err)
	}
	title := "B"
	if _, err := svc.Edit(context.Background(), "item-1", Edit{UserID: "user-ada", Revision: 1, Title: &title}); err != nil {
		t.Fatal(err)
	}
	revs, err := svc.Revisions(context.Background(), "item-1")
	when := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	if err != nil || len(revs) != 1 || revs[0].Revision != 1 || revs[0].Title != "A" || revs[0].Description == nil || *revs[0].Description != "d" || revs[0].Source != nil || revs[0].EditedBy != "Ada Lovelace" || !revs[0].EditedAt.Equal(when) {
		t.Fatalf("%v %+v", err, revs)
	}
	svc.users.(*memUsers).remove("user-ada")
	revs, err = svc.Revisions(context.Background(), "item-1")
	if err != nil || len(revs) != 1 || revs[0].EditedBy != "" {
		t.Fatalf("unknown editor %v %+v", err, revs)
	}
}

func TestEditStaleRevision(t *testing.T) {
	svc, store := newEditService(t)
	desc := "d"
	if _, err := svc.Create(context.Background(), "user-ada", item.Input{Title: "A", Description: &desc}); err != nil {
		t.Fatal(err)
	}
	title := "B"
	if _, err := svc.Edit(context.Background(), "item-1", Edit{UserID: "user-ada", Revision: 1, Title: &title}); err != nil {
		t.Fatal(err)
	}
	next := "C"
	if _, err := svc.Edit(context.Background(), "item-1", Edit{UserID: "user-ada", Revision: 1, Title: &next}); !errors.Is(err, ErrStaleRevision) {
		t.Fatal(err)
	}
	got, err := svc.Get(context.Background(), "item-1")
	revs, revErr := svc.Revisions(context.Background(), "item-1")
	if err != nil || revErr != nil || got.Title != "B" || got.Revision != 2 || len(revs) != 1 {
		t.Fatalf("%v %v %+v %+v", err, revErr, got, revs)
	}
	if store.items[0].rec.Title != "B" {
		t.Fatalf("stored %+v", store.items[0].rec)
	}
}

func TestEditValidation(t *testing.T) {
	svc, _ := newEditService(t)
	if _, err := svc.Create(context.Background(), "user-ada", item.Input{Title: "A"}); err != nil {
		t.Fatal(err)
	}
	blank := ""
	bad := "notaurl"
	cases := []struct {
		in   Edit
		want string
	}{
		{Edit{UserID: "user-ada", Revision: 2, Title: &blank}, "title is required"},
		{Edit{UserID: "user-ada", Title: strPtr("B")}, "revision is required"},
		{Edit{Revision: 1, Title: strPtr("B")}, "user is required"},
		{Edit{UserID: "missing", Revision: 1, Title: strPtr("B")}, ""},
		{Edit{UserID: "user-ada", Revision: 1, Source: &bad, HasSource: true}, "source must be an absolute http or https URL"},
	}
	for _, tc := range cases {
		_, err := svc.Edit(context.Background(), "item-1", tc.in)
		if tc.want == "" {
			if !errors.Is(err, ErrNotFound) {
				t.Fatalf("%+v %v", tc.in, err)
			}
			continue
		}
		var invalid *item.Invalid
		if !errors.As(err, &invalid) || invalid.Error() != tc.want {
			t.Fatalf("%+v %v", tc.in, err)
		}
	}
	got, err := svc.Get(context.Background(), "item-1")
	revs, revErr := svc.Revisions(context.Background(), "item-1")
	if err != nil || revErr != nil || got.Title != "A" || got.Revision != 1 || len(revs) != 0 {
		t.Fatalf("%v %v %+v %+v", err, revErr, got, revs)
	}
}

func TestEditClearsOptionalFields(t *testing.T) {
	svc, _ := newEditService(t)
	desc := "d"
	source := "https://example.com/a"
	if _, err := svc.Create(context.Background(), "user-ada", item.Input{Title: "A", Description: &desc, Source: &source}); err != nil {
		t.Fatal(err)
	}
	got, err := svc.Edit(context.Background(), "item-1", Edit{UserID: "user-ada", Revision: 1, HasDescription: true})
	if err != nil || got.Description != nil || got.Source == nil || *got.Source != source || got.Revision != 2 {
		t.Fatalf("null %v %+v", err, got)
	}
	empty := ""
	got, err = svc.Edit(context.Background(), "item-1", Edit{UserID: "user-ada", Revision: 2, Source: &empty, HasSource: true})
	if err != nil || got.Source != nil || got.Description != nil || got.Revision != 3 {
		t.Fatalf("empty %v %+v", err, got)
	}
}

func TestEditNoop(t *testing.T) {
	svc, _ := newEditService(t)
	if _, err := svc.Create(context.Background(), "user-ada", item.Input{Title: "A"}); err != nil {
		t.Fatal(err)
	}
	title := "B"
	if _, err := svc.Edit(context.Background(), "item-1", Edit{UserID: "user-ada", Revision: 1, Title: &title}); err != nil {
		t.Fatal(err)
	}
	again := " B "
	got, err := svc.Edit(context.Background(), "item-1", Edit{UserID: "user-ada", Revision: 2, Title: &again})
	revs, revErr := svc.Revisions(context.Background(), "item-1")
	if err != nil || revErr != nil || got.Title != "B" || got.Revision != 2 || len(revs) != 1 || revs[0].Revision != 1 {
		t.Fatalf("%v %v %+v %+v", err, revErr, got, revs)
	}
}

func TestEditUnknownItem(t *testing.T) {
	svc, _ := newEditService(t)
	title := "B"
	if _, err := svc.Edit(context.Background(), "missing", Edit{UserID: "user-ada", Revision: 1, Title: &title}); !errors.Is(err, ErrItemNotFound) {
		t.Fatal(err)
	}
	if _, err := svc.Revisions(context.Background(), "missing"); !errors.Is(err, ErrItemNotFound) {
		t.Fatal(err)
	}
}

func TestRevisionsNewestFirstAtMost100(t *testing.T) {
	svc, _ := newEditService(t)
	if _, err := svc.Create(context.Background(), "user-ada", item.Input{Title: "A"}); err != nil {
		t.Fatal(err)
	}
	empty, err := svc.Revisions(context.Background(), "item-1")
	if err != nil || len(empty) != 0 {
		t.Fatalf("new %v %+v", err, empty)
	}
	for i := 0; i < 101; i++ {
		title := fmt.Sprintf("t%03d", i)
		got, err := svc.Edit(context.Background(), "item-1", Edit{UserID: "user-ada", Revision: i + 1, Title: &title})
		if err != nil || got.Revision != i+2 {
			t.Fatalf("edit %d %v %+v", i, err, got)
		}
	}
	revs, err := svc.Revisions(context.Background(), "item-1")
	if err != nil || len(revs) != MaxRevisions || revs[0].Revision != 101 || revs[0].Title != "t099" || revs[len(revs)-1].Revision != 2 || revs[len(revs)-1].Title != "t000" {
		t.Fatalf("%v len %d first %+v last %+v", err, len(revs), revs[0], revs[len(revs)-1])
	}
	for i := 1; i < len(revs); i++ {
		if revs[i].Revision > revs[i-1].Revision {
			t.Fatalf("order %d then %d", revs[i-1].Revision, revs[i].Revision)
		}
	}
}

func TestEditAnyStatus(t *testing.T) {
	svc, store := newEditService(t)
	if _, err := svc.Create(context.Background(), "user-ada", item.Input{Title: "A"}); err != nil {
		t.Fatal(err)
	}
	store.mu.Lock()
	store.items[0].rec.Status = "done"
	store.mu.Unlock()
	title := "B"
	got, err := svc.Edit(context.Background(), "item-1", Edit{UserID: "user-ada", Revision: 1, Title: &title})
	if err != nil || got.Title != "B" || got.Status != "done" || got.Revision != 2 {
		t.Fatalf("%v %+v", err, got)
	}
}

func TestEditRejectsLongDescription(t *testing.T) {
	svc, _ := newEditService(t)
	long := strings.Repeat("d", 50001)
	if _, err := svc.Create(context.Background(), "user-ada", item.Input{Title: "A", Description: &long}); !invalidIs(err, "description must be at most 50000 characters") {
		t.Fatal(err)
	}
	if _, err := svc.Create(context.Background(), "user-ada", item.Input{Title: "A"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Edit(context.Background(), "item-1", Edit{UserID: "user-ada", Revision: 1, Description: &long, HasDescription: true}); !invalidIs(err, "description must be at most 50000 characters") {
		t.Fatal(err)
	}
	got, err := svc.Get(context.Background(), "item-1")
	if err != nil || got.Description != nil || got.Revision != 1 {
		t.Fatalf("%v %+v", err, got)
	}
}

func newEditService(t *testing.T) (*Service, *memStore) {
	t.Helper()
	store := newMem()
	store.setUser("user-ada", "Ada Lovelace")
	svc := New(store, store.users)
	svc.now = func() time.Time { return time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC) }
	svc.ids = func() string { return "item-1" }
	return svc, store
}

func strPtr(s string) *string { return &s }

func invalidIs(err error, message string) bool {
	var invalid *item.Invalid
	return errors.As(err, &invalid) && invalid.Error() == message
}
