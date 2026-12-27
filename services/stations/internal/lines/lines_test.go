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
	mem := NewMemory()
	svc := New(mem)
	ctx := context.Background()
	if _, err := svc.Create(ctx, "Zebra"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, "Alpha"); err != nil {
		t.Fatal(err)
	}
	mem.Rename(FirstID, "Renamed")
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
