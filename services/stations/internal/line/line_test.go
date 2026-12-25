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
		{Name: "ZeroLimit", Artifact: "entry", WipLimit: ptr(0)},
		{Name: "NegLimit", Artifact: "entry", WipLimit: ptr(-1)},
		{Name: "BigLimit", Artifact: "entry", WipLimit: ptr(100)},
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
		{WipLimit: OptionalInt{Set: true, Value: ptr(0)}},
		{WipLimit: OptionalInt{Set: true, Value: ptr(-1)}},
		{WipLimit: OptionalInt{Set: true, Value: ptr(100)}},
		{Name: sp("Renamed"), WipLimit: OptionalInt{Set: true, Value: ptr(0)}},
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

func TestWipLimitStoredClearedAndReused(t *testing.T) {
	svc := New(unopenedStore{})
	for _, n := range []int{0, -1, 100} {
		_, err := svc.Add(context.Background(), Create{Name: "Spec", Artifact: "page", WipLimit: ptr(n)})
		var invalid *Invalid
		if !errors.As(err, &invalid) || invalid.Message != "wipLimit must be 1 to 99" {
			t.Fatalf("add %d: %v", n, err)
		}
		_, err = svc.Update(context.Background(), "missing", UpdateStation{Name: sp("Other"), WipLimit: OptionalInt{Set: true, Value: ptr(n)}})
		if !errors.As(err, &invalid) || invalid.Message != "wipLimit must be 1 to 99" {
			t.Fatalf("update %d: %v", n, err)
		}
	}

	svc = New(NewMemory())
	omitted, err := svc.Add(context.Background(), Create{Name: "Input", Artifact: "entry"})
	if err != nil || omitted.WipLimit != nil {
		t.Fatalf("omitted %+v %v", omitted, err)
	}
	limit := 1
	low, err := svc.Add(context.Background(), Create{Name: "Spec", Artifact: "page", WipLimit: &limit})
	if err != nil || low.WipLimit == nil || *low.WipLimit != 1 {
		t.Fatalf("one %+v %v", low, err)
	}
	limit = 0
	if low.WipLimit == nil || *low.WipLimit != 1 {
		t.Fatal("caller pointer alias")
	}
	high := 99
	top, err := svc.Add(context.Background(), Create{Name: "Review", Artifact: "notes", WipLimit: &high, Position: ptr(1)})
	if err != nil || top.WipLimit == nil || *top.WipLimit != 99 || top.Position != 1 {
		t.Fatalf("ninety-nine %+v %v", top, err)
	}

	kept, err := svc.Update(context.Background(), low.ID, UpdateStation{Artifact: sp("  page  ")})
	if err != nil || kept.Artifact != "page" || kept.WipLimit == nil || *kept.WipLimit != 1 {
		t.Fatalf("preserve %+v %v", kept, err)
	}
	empty, err := svc.Update(context.Background(), low.ID, UpdateStation{})
	if err != nil || empty != kept {
		t.Fatalf("empty %+v %+v %v", empty, kept, err)
	}
	pos := 2
	moved, err := svc.Update(context.Background(), low.ID, UpdateStation{Position: &pos})
	if err != nil || moved.Position != 2 || moved.WipLimit == nil || *moved.WipLimit != 1 {
		t.Fatalf("move %+v %v", moved, err)
	}
	cleared, err := svc.Update(context.Background(), low.ID, UpdateStation{WipLimit: OptionalInt{Set: true}})
	if err != nil || cleared.WipLimit != nil || cleared.Position != 2 {
		t.Fatalf("clear %+v %v", cleared, err)
	}
	next := 4
	set, err := svc.Update(context.Background(), top.ID, UpdateStation{Name: sp("  Review  "), WipLimit: OptionalInt{Set: true, Value: &next}})
	if err != nil || set.Name != "Review" || set.WipLimit == nil || *set.WipLimit != 4 {
		t.Fatalf("set %+v %v", set, err)
	}
	next = 100
	if set.WipLimit == nil || *set.WipLimit != 4 {
		t.Fatal("update pointer alias")
	}
	rows, err := svc.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].Name != "Review" || rows[0].WipLimit == nil || *rows[0].WipLimit != 4 || rows[1].Name != "Spec" || rows[1].WipLimit != nil || rows[2].Name != "Input" || rows[2].WipLimit != nil {
		t.Fatalf("list %+v", rows)
	}

	if err := svc.Remove(context.Background(), top.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Update(context.Background(), top.ID, UpdateStation{WipLimit: OptionalInt{Set: true, Value: ptr(2)}}); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	again, err := svc.Add(context.Background(), Create{Name: "review", Artifact: "fresh"})
	if err != nil || again.ID == top.ID || again.WipLimit != nil {
		t.Fatalf("reuse %+v %v", again, err)
	}
}

// unopenedStore fails when a transaction starts. Invalid limits must be
// rejected before the service asks the store to open one.
type unopenedStore struct{}

func (unopenedStore) List(context.Context) ([]Station, error) {
	return nil, errors.New("list")
}

func (unopenedStore) Update(context.Context, func(Tx) error) error {
	return errors.New("transaction opened")
}

func (unopenedStore) ReadConfig(context.Context, string) (Config, bool, error) {
	return Config{}, false, errors.New("config")
}

func (unopenedStore) SaveConfig(context.Context, string, int, Config, *string) error {
	return errors.New("config")
}

func (unopenedStore) ListRevisions(context.Context, string) ([]Revision, bool, error) {
	return nil, false, errors.New("revisions")
}

func (unopenedStore) ReadRevision(context.Context, string, int) (Config, bool, bool, error) {
	return Config{}, false, false, errors.New("revision")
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

func TestWorkerAssignReplaceClearAndLiveName(t *testing.T) {
	mem := NewMemory()
	names := map[string]string{
		"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa": "Writer",
		"bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb": "Reader",
	}
	mem.SetAgents(func(id string) (string, bool) {
		name, ok := names[id]
		return name, ok
	})
	svc := New(mem)
	spec := mustAdd(t, svc, "Spec", "page")
	review := mustAdd(t, svc, "Review", "notes")
	if spec.Worker != nil || review.Worker != nil {
		t.Fatalf("created %+v %+v", spec, review)
	}

	writer, reader := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	assigned, err := svc.Update(context.Background(), spec.ID, UpdateStation{HasWorkerID: true, WorkerID: sp(writer)})
	if err != nil || assigned.Worker == nil || assigned.Worker.ID != writer || assigned.Worker.Name != "Writer" {
		t.Fatalf("assign %+v %v", assigned, err)
	}
	shared, err := svc.Update(context.Background(), review.ID, UpdateStation{HasWorkerID: true, WorkerID: sp(writer)})
	if err != nil || shared.Worker == nil || shared.Worker.ID != writer {
		t.Fatalf("shared %+v %v", shared, err)
	}
	kept, err := svc.Update(context.Background(), spec.ID, UpdateStation{WipLimit: OptionalInt{Set: true, Value: ptr(2)}})
	if err != nil || kept.Worker == nil || kept.Worker.ID != writer || kept.WipLimit == nil || *kept.WipLimit != 2 {
		t.Fatalf("omit %+v %v", kept, err)
	}
	replaced, err := svc.Update(context.Background(), spec.ID, UpdateStation{HasWorkerID: true, WorkerID: sp(reader)})
	if err != nil || replaced.Worker == nil || replaced.Worker.ID != reader || replaced.Worker.Name != "Reader" {
		t.Fatalf("replace %+v %v", replaced, err)
	}
	cleared, err := svc.Update(context.Background(), spec.ID, UpdateStation{HasWorkerID: true})
	if err != nil || cleared.Worker != nil {
		t.Fatalf("clear %+v %v", cleared, err)
	}

	if _, err := svc.Update(context.Background(), spec.ID, UpdateStation{HasWorkerID: true, WorkerID: sp(writer)}); err != nil {
		t.Fatal(err)
	}
	names[writer] = "Lead writer"
	rows, err := svc.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].Worker == nil || rows[0].Worker.Name != "Lead writer" || rows[1].Worker == nil || rows[1].Worker.Name != "Lead writer" {
		t.Fatalf("live %+v", rows)
	}

	unknown := "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	if _, err := svc.Update(context.Background(), spec.ID, UpdateStation{Name: sp("Nope"), HasWorkerID: true, WorkerID: sp(unknown)}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown %v", err)
	}
	if _, err := svc.Update(context.Background(), spec.ID, UpdateStation{Name: sp("Nope"), HasWorkerID: true, WorkerID: sp("not-a-uuid")}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("malformed %v", err)
	}
	if _, err := svc.Update(context.Background(), spec.ID, UpdateStation{Name: sp("Nope"), HasWorkerID: true, WorkerID: sp("")}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty %v", err)
	}
	rows, err = svc.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].Name != "Spec" || rows[0].Worker == nil || rows[0].Worker.ID != writer {
		t.Fatalf("unchanged %+v", rows[0])
	}
	if _, err := svc.Update(context.Background(), "missing", UpdateStation{HasWorkerID: true, WorkerID: sp(writer)}); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}
