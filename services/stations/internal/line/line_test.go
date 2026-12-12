package line

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

func TestListEmpty(t *testing.T) {
	svc := New(NewMemory())
	rows, err := svc.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Fatalf("rows %d", len(rows))
	}
}

func TestAddAtEndAndAtPosition(t *testing.T) {
	svc := New(NewMemory())
	now := time.Date(2026, 12, 11, 21, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }

	first, err := svc.Add(context.Background(), Create{Name: "  Input  ", Artifact: " Input entry "})
	if err != nil {
		t.Fatal(err)
	}
	if first.Position != 1 || first.Name != "Input" || first.Artifact != "Input entry" || first.ID == "" {
		t.Fatalf("first %+v", first)
	}
	if !first.CreatedAt.Equal(now) || first.CreatedAt.Location() != time.UTC {
		t.Fatalf("created %s", first.CreatedAt)
	}

	_, err = svc.Add(context.Background(), Create{Name: "Proposed change", Artifact: "change"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.Add(context.Background(), Create{Name: "Spec", Artifact: "Spec page"})
	if err != nil {
		t.Fatal(err)
	}
	pos := 2
	got, err := svc.Add(context.Background(), Create{Name: "Implementation", Artifact: "Pull request", Position: &pos})
	if err != nil {
		t.Fatal(err)
	}
	if got.Position != 2 || got.Name != "Implementation" {
		t.Fatalf("created %+v", got)
	}
	assertLine(t, svc, []string{"Input", "Implementation", "Proposed change", "Spec"})

	end, err := svc.Add(context.Background(), Create{Name: "Review", Artifact: "Review notes"})
	if err != nil {
		t.Fatal(err)
	}
	if end.Position != 5 {
		t.Fatalf("end position %d", end.Position)
	}
}

func TestAddRejectsBadLabelsAndPositions(t *testing.T) {
	svc := New(NewMemory())
	if _, err := svc.Add(context.Background(), Create{Name: "Input", Artifact: "entry"}); err != nil {
		t.Fatal(err)
	}
	cases := []Create{
		{Name: "   ", Artifact: "entry"},
		{Name: "Name", Artifact: "  "},
		{Name: strings.Repeat("a", 65), Artifact: "entry"},
		{Name: "Name", Artifact: strings.Repeat("b", 65)},
		{Name: strings.Repeat("ü", 65), Artifact: "entry"},
		{Name: "Zero", Artifact: "entry", Position: ptr(0)},
		{Name: "Neg", Artifact: "entry", Position: ptr(-1)},
		{Name: "Far", Artifact: "entry", Position: ptr(3)},
	}
	for _, in := range cases {
		if _, err := svc.Add(context.Background(), in); !errors.Is(err, ErrInvalid) {
			t.Fatalf("add %#v: %v", in, err)
		}
	}
	assertLine(t, svc, []string{"Input"})

	long := strings.Repeat("ü", 64)
	got, err := svc.Add(context.Background(), Create{Name: long, Artifact: strings.Repeat("a", 64)})
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != long || utf8.RuneCountInString(got.Name) != 64 || got.Position != 2 {
		t.Fatalf("long %+v runes %d", got.Name, utf8.RuneCountInString(got.Name))
	}
}

func TestAddRejectsDuplicateName(t *testing.T) {
	svc := New(NewMemory())
	if _, err := svc.Add(context.Background(), Create{Name: "Spec", Artifact: "Spec page"}); err != nil {
		t.Fatal(err)
	}
	_, err := svc.Add(context.Background(), Create{Name: "  spec ", Artifact: "other"})
	if !errors.Is(err, ErrNameTaken) {
		t.Fatalf("err %v", err)
	}
	rows, err := svc.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Name != "Spec" {
		t.Fatalf("rows %+v", rows)
	}
}

func TestAddRejectsAFullLine(t *testing.T) {
	svc := New(NewMemory())
	for i := 0; i < MaxStations; i++ {
		if _, err := svc.Add(context.Background(), Create{Name: nameN(i), Artifact: "artifact"}); err != nil {
			t.Fatal(err)
		}
	}
	_, err := svc.Add(context.Background(), Create{Name: "Deploy", Artifact: "Release"})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("err %v", err)
	}
	rows, err := svc.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != MaxStations {
		t.Fatalf("len %d", len(rows))
	}
	for i, row := range rows {
		if row.Position != i+1 {
			t.Fatalf("position %d = %d", i, row.Position)
		}
	}
}

func TestConcurrentAddsKeepPositionsContiguous(t *testing.T) {
	svc := New(NewMemory())
	for i := 0; i < MaxStations-1; i++ {
		if _, err := svc.Add(context.Background(), Create{Name: nameN(i), Artifact: "artifact"}); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	start := make(chan struct{})
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, errs[i] = svc.Add(context.Background(), Create{Name: "Extra" + nameN(i), Artifact: "artifact"})
		}(i)
	}
	close(start)
	wg.Wait()
	var ok, bad int
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, ErrInvalid):
			bad++
		default:
			t.Fatalf("err %v", err)
		}
	}
	if ok != 1 || bad != 1 {
		t.Fatalf("ok %d bad %d errs %v", ok, bad, errs)
	}
	rows, err := svc.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != MaxStations {
		t.Fatalf("len %d", len(rows))
	}
	seen := map[string]bool{}
	for i, row := range rows {
		if row.Position != i+1 {
			t.Fatalf("position %d = %d", i, row.Position)
		}
		if seen[strings.ToLower(row.Name)] {
			t.Fatalf("duplicate %s", row.Name)
		}
		seen[strings.ToLower(row.Name)] = true
	}
}

func TestConcurrentInsertsInTheMiddleStayContiguous(t *testing.T) {
	svc := New(NewMemory())
	const n = 8
	var wg sync.WaitGroup
	errs := make([]error, n)
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			pos := 1
			_, errs[i] = svc.Add(context.Background(), Create{Name: nameN(i), Artifact: "artifact", Position: &pos})
		}(i)
	}
	close(start)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("add %d: %v", i, err)
		}
	}
	rows, err := svc.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != n {
		t.Fatalf("len %d", len(rows))
	}
	for i, row := range rows {
		if row.Position != i+1 {
			t.Fatalf("position %d = %d", i, row.Position)
		}
	}
}

func assertLine(t *testing.T, svc *Service, names []string) {
	t.Helper()
	rows, err := svc.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != len(names) {
		t.Fatalf("len %d want %d (%+v)", len(rows), len(names), rows)
	}
	for i, row := range rows {
		if row.Name != names[i] || row.Position != i+1 {
			t.Fatalf("row %d %+v want %s", i, row, names[i])
		}
	}
}

func TestUpdateValidationAndEmpty(t *testing.T) {
	svc := New(NewMemory())
	first := mustAdd(t, svc, "Input", "entry")
	mustAdd(t, svc, "Spec", "page")
	bad := []UpdateStation{
		{Name: sp(" ")},
		{Name: sp(strings.Repeat("a", 65))},
		{Name: sp(strings.Repeat("ü", 65))},
		{Artifact: sp("  ")},
		{Artifact: sp(strings.Repeat("b", 65))},
		{Position: ptr(0)},
		{Position: ptr(-1)},
		{Position: ptr(3)},
	}
	for _, in := range bad {
		if _, err := svc.Update(context.Background(), first.ID, in); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%+v: %v", in, err)
		}
	}
	if _, err := svc.Update(context.Background(), "missing", UpdateStation{}); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	got, err := svc.Update(context.Background(), first.ID, UpdateStation{})
	if err != nil {
		t.Fatal(err)
	}
	if got != first {
		t.Fatalf("empty %+v", got)
	}
	assertLine(t, svc, []string{"Input", "Spec"})
	if _, err := svc.Add(context.Background(), Create{Name: "Tail", Artifact: "t", Position: ptr(3)}); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateRenameMoveAndConflict(t *testing.T) {
	svc := New(NewMemory())
	now := time.Date(2026, 12, 12, 1, 2, 3, 0, time.UTC)
	svc.now = func() time.Time { return now }
	a := mustAdd(t, svc, "Alpha", "a")
	b := mustAdd(t, svc, "Bravo", "b")
	mustAdd(t, svc, "Charlie", "c")
	mustAdd(t, svc, "Delta", "d")
	pos := 4
	got, err := svc.Update(context.Background(), b.ID, UpdateStation{Position: &pos})
	if err != nil || got.Position != 4 || got.ID != b.ID || !got.CreatedAt.Equal(now) {
		t.Fatalf("down %+v %v", got, err)
	}
	assertLine(t, svc, []string{"Alpha", "Charlie", "Delta", "Bravo"})
	pos = 1
	name, art := "  bRaVo ", " renamed "
	got, err = svc.Update(context.Background(), b.ID, UpdateStation{Name: &name, Artifact: &art, Position: &pos})
	if err != nil || got.Name != "bRaVo" || got.Artifact != "renamed" || got.Position != 1 || got.ID != b.ID || !got.CreatedAt.Equal(a.CreatedAt) {
		t.Fatalf("up %+v %v", got, err)
	}
	assertLine(t, svc, []string{"bRaVo", "Alpha", "Charlie", "Delta"})
	taken, here := "alpha", 1
	if _, err := svc.Update(context.Background(), b.ID, UpdateStation{Name: &taken, Position: &here}); !errors.Is(err, ErrNameTaken) {
		t.Fatal(err)
	}
	draft, far := "Draft", 9
	if _, err := svc.Update(context.Background(), b.ID, UpdateStation{Name: &draft, Position: &far}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	assertLine(t, svc, []string{"bRaVo", "Alpha", "Charlie", "Delta"})
}

func TestRemoveClosesGapAndFreesName(t *testing.T) {
	svc := New(NewMemory())
	mustAdd(t, svc, "Alpha", "a")
	gone := mustAdd(t, svc, "Bravo", "b")
	mustAdd(t, svc, "Charlie", "c")
	if err := svc.Remove(context.Background(), gone.ID); err != nil {
		t.Fatal(err)
	}
	assertLine(t, svc, []string{"Alpha", "Charlie"})
	if err := svc.Remove(context.Background(), gone.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := svc.Update(context.Background(), gone.ID, UpdateStation{}); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := svc.Add(context.Background(), Create{Name: "bravo", Artifact: "again", Position: ptr(2)}); err != nil {
		t.Fatal(err)
	}
	assertLine(t, svc, []string{"Alpha", "bravo", "Charlie"})
}

func mustAdd(t *testing.T, svc *Service, name, artifact string) Station {
	t.Helper()
	got, err := svc.Add(context.Background(), Create{Name: name, Artifact: artifact})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func nameN(i int) string {
	return strings.Repeat("S", 1) + string(rune('A'+i%26)) + strings.Repeat("x", i%3)
}

func ptr(n int) *int { return &n }

func sp(s string) *string { return &s }
