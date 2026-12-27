package lines

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

func TestListStartsWithMainLine(t *testing.T) {
	svc := New(NewMemory())
	rows, err := svc.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ID != FirstID || rows[0].Name != FirstName || !rows[0].First {
		t.Fatalf("first %+v", rows)
	}
	if rows[0].CreatedAt.IsZero() || rows[0].CreatedAt.Location() != time.UTC {
		t.Fatalf("created %s", rows[0].CreatedAt)
	}
}

func TestCreateTrimsNameAndKeepsOrder(t *testing.T) {
	mem := NewMemory()
	svc := New(mem)
	now := time.Date(2026, 12, 27, 9, 0, 0, 123456789, time.UTC)
	svc.SetClock(func() time.Time { return now })

	got, err := svc.Create(context.Background(), "  Discovery  ")
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Discovery" || got.ID == "" || got.ID == FirstID || got.First {
		t.Fatalf("got %+v", got)
	}
	want := now.UTC().Truncate(time.Microsecond)
	if !got.CreatedAt.Equal(want) || got.CreatedAt.Location() != time.UTC {
		t.Fatalf("createdAt %s want %s", got.CreatedAt, want)
	}

	svc.SetClock(func() time.Time { return now.Add(time.Second) })
	if _, err := svc.Create(context.Background(), "Delivery"); err != nil {
		t.Fatal(err)
	}
	rows, err := svc.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[0].Name != FirstName || rows[1].Name != "Discovery" || rows[2].Name != "Delivery" {
		t.Fatalf("order %+v", rows)
	}
}

func TestCreateNameBoundaries(t *testing.T) {
	svc := New(NewMemory())
	ctx := context.Background()
	if _, err := svc.Create(ctx, "A"); err != nil {
		t.Fatal(err)
	}
	ok64 := strings.Repeat("n", MaxName)
	if _, err := svc.Create(ctx, ok64); err != nil {
		t.Fatal(err)
	}
	uni64 := strings.Repeat("あ", MaxName)
	got, err := svc.Create(ctx, "  "+uni64+"  ")
	if err != nil || utf8.RuneCountInString(got.Name) != MaxName {
		t.Fatalf("unicode %+v %v", got, err)
	}
	for _, name := range []string{"", "   ", strings.Repeat("n", MaxName+1), strings.Repeat("ü", MaxName+1)} {
		if _, err := svc.Create(ctx, name); !errors.Is(err, ErrInvalid) {
			t.Fatalf("name %q: %v", name, err)
		}
	}
}

func TestCreateRejectsDuplicateNameIgnoringCase(t *testing.T) {
	svc := New(NewMemory())
	ctx := context.Background()
	if _, err := svc.Create(ctx, "Alpha"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, "  ALPHA "); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("dup %v", err)
	}
	if _, err := svc.Create(ctx, "  main line "); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("main %v", err)
	}
	list, err := svc.List(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("list %+v %v", list, err)
	}
}

func TestCreateRejectsTheTwentyFirst(t *testing.T) {
	svc := New(NewMemory())
	ctx := context.Background()
	for i := 1; i < MaxLines; i++ {
		if _, err := svc.Create(ctx, fmt.Sprintf("L%02d", i)); err != nil {
			t.Fatalf("fill %d: %v", i, err)
		}
	}
	if _, err := svc.Create(ctx, "overflow"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("limit %v", err)
	}
	if _, err := svc.Create(ctx, FirstName); !errors.Is(err, ErrInvalid) {
		t.Fatalf("limit before taken %v", err)
	}
	list, err := svc.List(ctx)
	if err != nil || len(list) != MaxLines {
		t.Fatalf("len %d %v", len(list), err)
	}
}

func TestListKeepsFirstLineAfterRename(t *testing.T) {
	svc := New(NewMemory())
	ctx := context.Background()
	if _, err := svc.Create(ctx, "Zebra"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, "Alpha"); err != nil {
		t.Fatal(err)
	}
	name := "Renamed"
	if _, err := svc.Update(ctx, FirstID, Patch{HasName: true, Name: &name}); err != nil {
		t.Fatal(err)
	}
	rows, err := svc.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[0].ID != FirstID || rows[0].Name != "Renamed" || rows[1].Name != "Zebra" || rows[2].Name != "Alpha" {
		t.Fatalf("order %+v", rows)
	}
}

func TestConcurrentCreatesKeepUniqueNamesAndCap(t *testing.T) {
	svc := New(NewMemory())
	ctx := context.Background()
	var wg sync.WaitGroup
	errs := make([]error, 2)
	start := make(chan struct{})
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, errs[i] = svc.Create(ctx, "SameName")
		}(i)
	}
	close(start)
	wg.Wait()
	var created, taken int
	for _, err := range errs {
		switch {
		case err == nil:
			created++
		case errors.Is(err, ErrNameTaken):
			taken++
		default:
			t.Fatalf("err %v", err)
		}
	}
	if created != 1 || taken != 1 {
		t.Fatalf("created %d taken %d %v", created, taken, errs)
	}

	for i := 2; i < MaxLines-1; i++ {
		if _, err := svc.Create(ctx, fmt.Sprintf("N%02d", i)); err != nil {
			t.Fatal(err)
		}
	}
	list, err := svc.List(ctx)
	if err != nil || len(list) != MaxLines-1 {
		t.Fatalf("filled %d %v", len(list), err)
	}
	errs = make([]error, 2)
	start = make(chan struct{})
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, errs[i] = svc.Create(ctx, fmt.Sprintf("Race%d", i))
		}(i)
	}
	close(start)
	wg.Wait()
	var ok, limit int
	for _, err := range errs {
		var invalid *Invalid
		switch {
		case err == nil:
			ok++
		case errors.As(err, &invalid):
			limit++
		default:
			t.Fatalf("err %v", err)
		}
	}
	if ok != 1 || limit != 1 {
		t.Fatalf("ok %d limit %d %v", ok, limit, errs)
	}
	list, err = svc.List(ctx)
	if err != nil || len(list) != MaxLines {
		t.Fatalf("len %d %v", len(list), err)
	}
}

func TestUpdateRenamesAndKeepsIdentity(t *testing.T) {
	svc := New(NewMemory())
	ctx := context.Background()
	created, err := svc.Create(ctx, "Discovery")
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.Update(ctx, created.ID, Patch{HasName: true, Name: sp("  Delivery  ")})
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != created.ID || got.Name != "Delivery" || !got.CreatedAt.Equal(created.CreatedAt) || got.First {
		t.Fatalf("got %+v created %+v", got, created)
	}
	list, err := svc.List(ctx)
	if err != nil || len(list) != 2 || list[1].Name != "Delivery" || list[1].ID != created.ID {
		t.Fatalf("list %+v %v", list, err)
	}
}

func TestUpdateRenamesTheFirstLine(t *testing.T) {
	svc := New(NewMemory())
	ctx := context.Background()
	if _, err := svc.Create(ctx, "Discovery"); err != nil {
		t.Fatal(err)
	}
	before, err := svc.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.Update(ctx, FirstID, Patch{HasName: true, Name: sp("Primary")})
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != FirstID || got.Name != "Primary" || !got.First || !got.CreatedAt.Equal(before[0].CreatedAt) {
		t.Fatalf("got %+v", got)
	}
	list, err := svc.List(ctx)
	if err != nil || len(list) != 2 || list[0].ID != FirstID || list[0].Name != "Primary" || list[1].Name != "Discovery" {
		t.Fatalf("list %+v %v", list, err)
	}
}

func TestUpdateAllowsOwnNameInAnotherCase(t *testing.T) {
	svc := New(NewMemory())
	ctx := context.Background()
	created, err := svc.Create(ctx, "Discovery")
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.Update(ctx, created.ID, Patch{HasName: true, Name: sp("DISCOVERY")})
	if err != nil || got.Name != "DISCOVERY" || got.ID != created.ID {
		t.Fatalf("got %+v %v", got, err)
	}
	first, err := svc.Update(ctx, FirstID, Patch{HasName: true, Name: sp("MAIN LINE")})
	if err != nil || first.Name != "MAIN LINE" {
		t.Fatalf("first %+v %v", first, err)
	}
}

func TestUpdateRejectsNameTakenByAnotherLine(t *testing.T) {
	svc := New(NewMemory())
	ctx := context.Background()
	created, err := svc.Create(ctx, "Discovery")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Update(ctx, created.ID, Patch{HasName: true, Name: sp("  MAIN LINE ")}); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("taken %v", err)
	}
	if _, err := svc.Update(ctx, FirstID, Patch{HasName: true, Name: sp("discovery")}); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("first taken %v", err)
	}
	list, err := svc.List(ctx)
	if err != nil || list[0].Name != FirstName || list[1].Name != "Discovery" {
		t.Fatalf("changed %+v %v", list, err)
	}
}

func TestUpdateNameRulesAndEmptyChange(t *testing.T) {
	svc := New(NewMemory())
	ctx := context.Background()
	created, err := svc.Create(ctx, "Discovery")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", "   ", strings.Repeat("n", MaxName+1), strings.Repeat("ü", MaxName+1)} {
		if _, err := svc.Update(ctx, created.ID, Patch{HasName: true, Name: sp(name)}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("name %q: %v", name, err)
		}
	}
	if _, err := svc.Update(ctx, created.ID, Patch{HasName: true}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nil name %v", err)
	}
	ok64 := strings.Repeat("n", MaxName)
	got, err := svc.Update(ctx, created.ID, Patch{HasName: true, Name: sp("  " + ok64 + "  ")})
	if err != nil || got.Name != ok64 {
		t.Fatalf("64 %+v %v", got, err)
	}
	uni64 := strings.Repeat("あ", MaxName)
	got, err = svc.Update(ctx, created.ID, Patch{HasName: true, Name: sp("  " + uni64 + "  ")})
	if err != nil || utf8.RuneCountInString(got.Name) != MaxName {
		t.Fatalf("unicode %+v %v", got, err)
	}
	empty, err := svc.Update(ctx, created.ID, Patch{})
	if err != nil || empty.Name != uni64 || empty.ID != created.ID || !empty.CreatedAt.Equal(created.CreatedAt) {
		t.Fatalf("empty %+v %v", empty, err)
	}
}

func TestUpdateUnknownAndMalformedIDs(t *testing.T) {
	svc := New(NewMemory())
	ctx := context.Background()
	missing := "00000000-0000-4000-8000-000000000000"
	if _, err := svc.Update(ctx, missing, Patch{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown empty %v", err)
	}
	if _, err := svc.Update(ctx, missing, Patch{HasName: true, Name: sp("Nope")}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown name %v", err)
	}
	if _, err := svc.Update(ctx, missing, Patch{HasName: true, Name: sp("   ")}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown invalid %v", err)
	}
	for _, id := range []string{"missing", "not-a-uuid", FirstID + "x", strings.ToUpper(FirstID) + "0"} {
		if _, err := svc.Update(ctx, id, Patch{HasName: true, Name: sp("Nope")}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("malformed %s: %v", id, err)
		}
	}
	got, err := svc.Update(ctx, strings.ToUpper(FirstID), Patch{HasName: true, Name: sp("Primary")})
	if err != nil || got.ID != FirstID || got.Name != "Primary" {
		t.Fatalf("upper %+v %v", got, err)
	}
}

func TestConcurrentUpdatesLastWriteWins(t *testing.T) {
	svc := New(NewMemory())
	ctx := context.Background()
	created, err := svc.Create(ctx, "Discovery")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	names := []string{"Alpha", "Beta"}
	start := make(chan struct{})
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, errs[i] = svc.Update(ctx, created.ID, Patch{HasName: true, Name: &names[i]})
		}(i)
	}
	close(start)
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatalf("err %v", err)
		}
	}
	list, err := svc.List(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("list %+v %v", list, err)
	}
	if list[1].Name != "Alpha" && list[1].Name != "Beta" {
		t.Fatalf("stored %s", list[1].Name)
	}

	other, err := svc.Create(ctx, "Delivery")
	if err != nil {
		t.Fatal(err)
	}
	errs = make([]error, 2)
	ids := []string{created.ID, other.ID}
	start = make(chan struct{})
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, errs[i] = svc.Update(ctx, ids[i], Patch{HasName: true, Name: sp("Same")})
		}(i)
	}
	close(start)
	wg.Wait()
	var ok, taken int
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, ErrNameTaken):
			taken++
		default:
			t.Fatalf("err %v", err)
		}
	}
	if ok != 1 || taken != 1 {
		t.Fatalf("ok %d taken %d %v", ok, taken, errs)
	}
}

func sp(s string) *string { return &s }
