package agents

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestCreateTrimsNameAndDefaultsInstructions(t *testing.T) {
	svc := New(NewMemory())
	now := time.Date(2026, 12, 28, 9, 0, 0, 123456789, time.UTC)
	svc.SetClock(func() time.Time { return now })

	got, err := svc.Create(context.Background(), "  Proposal writer  ", "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Proposal writer" || got.Instructions != "" || got.Revision != 1 || got.ID == "" {
		t.Fatalf("got %+v", got)
	}
	want := now.UTC().Truncate(time.Microsecond)
	if !got.UpdatedAt.Equal(want) || got.UpdatedAt.Location() != time.UTC {
		t.Fatalf("updatedAt %s want %s", got.UpdatedAt, want)
	}
}

func TestCreateNameBoundaries(t *testing.T) {
	svc := New(NewMemory())
	ctx := context.Background()
	if _, err := svc.Create(ctx, "A", ""); err != nil {
		t.Fatal(err)
	}
	ok80 := strings.Repeat("n", MaxName)
	if _, err := svc.Create(ctx, ok80, ""); err != nil {
		t.Fatal(err)
	}
	uni80 := strings.Repeat("あ", MaxName)
	got, err := svc.Create(ctx, "  "+uni80+"  ", "")
	if err != nil || utf8.RuneCountInString(got.Name) != MaxName {
		t.Fatalf("unicode %+v %v", got, err)
	}
	for _, name := range []string{"", "   ", strings.Repeat("n", MaxName+1), strings.Repeat("ü", MaxName+1)} {
		if _, err := svc.Create(ctx, name, ""); !errors.Is(err, ErrInvalid) {
			t.Fatalf("name %q: %v", name, err)
		}
	}
}

func TestCreateInstructionsBoundaries(t *testing.T) {
	svc := New(NewMemory())
	ctx := context.Background()
	ok := strings.Repeat("i", MaxInstructions)
	got, err := svc.Create(ctx, "Max", ok)
	if err != nil || got.Instructions != ok {
		t.Fatalf("max %+v %v", got, err)
	}
	spaced := " " + strings.Repeat("i", MaxInstructions-2) + " "
	got, err = svc.Create(ctx, "Spaced", spaced)
	if err != nil || got.Instructions != spaced {
		t.Fatalf("verbatim %+v %v", got, err)
	}
	if _, err := svc.Create(ctx, "TooLong", strings.Repeat("i", MaxInstructions+1)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("too long %v", err)
	}
}

func TestCreateRejectsDuplicateNameIgnoringCase(t *testing.T) {
	svc := New(NewMemory())
	ctx := context.Background()
	if _, err := svc.Create(ctx, "Alpha", "one"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, "  ALPHA ", "two"); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("dup %v", err)
	}
	list, err := svc.List(ctx)
	if err != nil || len(list) != 1 || list[0].Name != "Alpha" {
		t.Fatalf("list %+v %v", list, err)
	}
}

func TestCreateRejectsTheHundredAndFirst(t *testing.T) {
	svc := New(NewMemory())
	ctx := context.Background()
	for i := 0; i < MaxAgents; i++ {
		if _, err := svc.Create(ctx, fmt.Sprintf("A%03d", i), ""); err != nil {
			t.Fatalf("fill %d: %v", i, err)
		}
	}
	if _, err := svc.Create(ctx, "overflow", ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("limit %v", err)
	}
	if _, err := svc.Create(ctx, "A000", ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("limit before taken %v", err)
	}
	list, err := svc.List(ctx)
	if err != nil || len(list) != MaxAgents {
		t.Fatalf("len %d %v", len(list), err)
	}
}

func TestListSortsByNameIgnoringCase(t *testing.T) {
	svc := New(NewMemory())
	ctx := context.Background()
	empty, err := svc.List(ctx)
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("empty %+v %v", empty, err)
	}
	for _, name := range []string{"zebra", "Alpha", "beta"} {
		if _, err := svc.Create(ctx, name, ""); err != nil {
			t.Fatal(err)
		}
	}
	list, err := svc.List(ctx)
	if err != nil || len(list) != 3 {
		t.Fatalf("list %+v %v", list, err)
	}
	want := []string{"Alpha", "beta", "zebra"}
	for i, row := range list {
		if row.Name != want[i] {
			t.Fatalf("order %+v", list)
		}
	}
}

func TestUpdatePartialNoopAndCaseRename(t *testing.T) {
	svc := New(NewMemory())
	ctx := context.Background()
	created, err := svc.Create(ctx, "proposal writer", "draft")
	if err != nil {
		t.Fatal(err)
	}
	named, err := svc.Update(ctx, created.ID, Patch{Revision: 1, HasName: true, Name: ptr("Lead writer")})
	if err != nil || named.Name != "Lead writer" || named.Instructions != "draft" || named.Revision != 2 {
		t.Fatalf("name %+v %v", named, err)
	}
	if named.UpdatedAt.Location() != time.UTC || named.UpdatedAt != named.UpdatedAt.Truncate(time.Microsecond) {
		t.Fatalf("updatedAt %s", named.UpdatedAt)
	}
	inst, err := svc.Update(ctx, created.ID, Patch{Revision: 2, HasInstructions: true, Instructions: ptr("revise")})
	if err != nil || inst.Name != "Lead writer" || inst.Instructions != "revise" || inst.Revision != 3 {
		t.Fatalf("instructions %+v %v", inst, err)
	}
	both, err := svc.Update(ctx, created.ID, Patch{Revision: 3, HasName: true, Name: ptr("  Writer  "), HasInstructions: true, Instructions: ptr("final")})
	if err != nil || both.Name != "Writer" || both.Instructions != "final" || both.Revision != 4 {
		t.Fatalf("both %+v %v", both, err)
	}
	cased, err := svc.Update(ctx, created.ID, Patch{Revision: 4, HasName: true, Name: ptr("writer")})
	if err != nil || cased.Name != "writer" || cased.Revision != 5 {
		t.Fatalf("case %+v %v", cased, err)
	}
	cleared, err := svc.Update(ctx, created.ID, Patch{Revision: 5, HasInstructions: true})
	if err != nil || cleared.Instructions != "" || cleared.Revision != 6 {
		t.Fatalf("clear %+v %v", cleared, err)
	}
	same, err := svc.Update(ctx, created.ID, Patch{Revision: 6, HasName: true, Name: ptr("  writer  "), HasInstructions: true, Instructions: ptr("")})
	if err != nil || same.Revision != 6 || !same.UpdatedAt.Equal(cleared.UpdatedAt) || same.Name != "writer" {
		t.Fatalf("noop %+v %v", same, err)
	}
	empty, err := svc.Update(ctx, created.ID, Patch{Revision: 6})
	if err != nil || empty.Revision != 6 || !empty.UpdatedAt.Equal(cleared.UpdatedAt) {
		t.Fatalf("empty %+v %v", empty, err)
	}
}

func TestUpdateRevisionNameAndValidation(t *testing.T) {
	svc := New(NewMemory())
	ctx := context.Background()
	a, err := svc.Create(ctx, "Alpha", "one")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, "Beta", "two"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Update(ctx, a.ID, Patch{Revision: 1, HasName: true, Name: ptr("beta")}); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("taken %v", err)
	}
	if _, err := svc.Update(ctx, a.ID, Patch{Revision: 2, HasName: true, Name: ptr("Gamma")}); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("future %v", err)
	}
	if _, err := svc.Update(ctx, a.ID, Patch{Revision: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Update(ctx, a.ID, Patch{Revision: 1, HasName: true, Name: ptr("Beta")}); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("taken after match %v", err)
	}
	stale, err := svc.Update(ctx, a.ID, Patch{Revision: 1, HasName: true, Name: ptr("Alpha"), HasInstructions: true, Instructions: ptr("one")})
	if err != nil || stale.Revision != 1 {
		t.Fatalf("same values %+v %v", stale, err)
	}
	if _, err := svc.Update(ctx, a.ID, Patch{Revision: 0, HasName: true, Name: ptr("Nope")}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("rev0 %v", err)
	}
	for _, name := range []string{"", "   ", strings.Repeat("n", MaxName+1), strings.Repeat("ü", MaxName+1)} {
		if _, err := svc.Update(ctx, a.ID, Patch{Revision: 1, HasName: true, Name: ptr(name)}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("name %q: %v", name, err)
		}
	}
	ok80 := strings.Repeat("n", MaxName)
	got, err := svc.Update(ctx, a.ID, Patch{Revision: 1, HasName: true, Name: ptr("  " + ok80 + "  ")})
	if err != nil || got.Name != ok80 || got.Revision != 2 {
		t.Fatalf("max name %+v %v", got, err)
	}
	if _, err := svc.Update(ctx, a.ID, Patch{Revision: 1, HasInstructions: true, Instructions: ptr("late")}); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("stale %v", err)
	}
	okInst := strings.Repeat("i", MaxInstructions)
	got, err = svc.Update(ctx, a.ID, Patch{Revision: 2, HasInstructions: true, Instructions: ptr(okInst)})
	if err != nil || got.Instructions != okInst {
		t.Fatalf("max inst %+v %v", got, err)
	}
	if _, err := svc.Update(ctx, a.ID, Patch{Revision: 3, HasInstructions: true, Instructions: ptr(strings.Repeat("i", MaxInstructions+1))}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("long inst %v", err)
	}
	if _, err := svc.Update(ctx, "00000000-0000-4000-8000-000000000000", Patch{Revision: 1, HasName: true, Name: ptr("X")}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing %v", err)
	}
	if _, err := svc.Update(ctx, "missing", Patch{Revision: 1}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("malformed %v", err)
	}
	if _, err := svc.Update(ctx, "missing", Patch{Revision: 1, HasName: true, Name: ptr("   ")}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid before missing %v", err)
	}
	list, err := svc.List(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("list %+v %v", list, err)
	}
}

func ptr(s string) *string { return &s }
