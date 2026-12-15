package items

import (
	"context"
	"errors"
	"testing"

	"github.com/Izmno/assemble/pkg/item" // pragma: allowlist secret
)

func TestItemNumberIsStableAndUnique(t *testing.T) {
	store := newMem()
	store.setUser("user-ada", "Ada Lovelace")
	svc := New(store, store.users)
	first, err := svc.Create(context.Background(), "user-ada", item.Input{Title: "First"})
	second, err2 := svc.Create(context.Background(), "user-ada", item.Input{Title: "Second"})
	listed, err3 := svc.List(context.Background(), Filter{})
	if err != nil || err2 != nil || err3 != nil || first.Number < 1 || second.Number <= first.Number || len(listed) != 2 {
		t.Fatalf("%v %v %v %+v %+v %+v", err, err2, err3, first, second, listed)
	}
	seen := map[string]int64{listed[0].ID: listed[0].Number, listed[1].ID: listed[1].Number}
	if seen[first.ID] != first.Number || seen[second.ID] != second.Number {
		t.Fatalf("list %+v", listed)
	}
	for _, want := range []Item{first, second} {
		one, err := svc.Get(context.Background(), want.ID)
		two, err2 := svc.Get(context.Background(), want.ID)
		if err != nil || err2 != nil || one.Number != want.Number || two.Number != want.Number {
			t.Fatalf("%v %v %+v %+v", err, err2, one, two)
		}
	}
}

func TestCreateNumberIsGreaterThanExisting(t *testing.T) {
	store := newMem()
	store.setUser("user-ada", "Ada Lovelace")
	store.seq = 41
	store.items = append(store.items, memItem{rec: Record{ID: "old", Number: 41, Title: "old", UserID: "user-ada"}, seq: 41})
	got, err := New(store, store.users).Create(context.Background(), "user-ada", item.Input{Title: "Next"})
	if err != nil || got.Number <= 41 {
		t.Fatalf("%v %d", err, got.Number)
	}
}

func TestReadItemByNumber(t *testing.T) {
	store := newMem()
	store.setUser("user-ada", "Ada Lovelace")
	store.seq = 21
	svc := New(store, store.users)
	created, err := svc.Create(context.Background(), "user-ada", item.Input{Title: "Twenty two"})
	got, err2 := svc.Read(context.Background(), "22")
	title := "Nope"
	_, err3 := svc.Edit(context.Background(), "22", Edit{UserID: "user-ada", Revision: 1, Title: &title})
	if err != nil || err2 != nil || created.Number != 22 || got.ID != created.ID || got.Number != 22 || !errors.Is(err3, ErrItemNotFound) {
		t.Fatalf("%v %v %v %+v %+v", err, err2, err3, created, got)
	}
}

func TestReadUnknownItemNumber(t *testing.T) {
	if _, err := New(newMem(), newUsers()).Read(context.Background(), "999"); !errors.Is(err, ErrItemNotFound) {
		t.Fatal(err)
	}
}

func TestReadBadItemNumber(t *testing.T) {
	svc := New(newMem(), newUsers())
	for _, ref := range []string{"0", "007"} {
		_, err := svc.Read(context.Background(), ref)
		var invalid *item.Invalid
		if !errors.As(err, &invalid) || invalid.Message != "item number must be a positive integer without leading zeros" {
			t.Fatalf("%s %v", ref, err)
		}
	}
}

func TestReadItemByIDIncludesNumber(t *testing.T) {
	store := newMem()
	store.setUser("user-ada", "Ada Lovelace")
	svc := New(store, store.users)
	const id = "11111111-1111-4111-8111-111111111111"
	svc.ids = func() string { return id }
	created, err := svc.Create(context.Background(), "user-ada", item.Input{Title: "By id"})
	got, err2 := svc.Read(context.Background(), id)
	if err != nil || err2 != nil || got.ID != id || got.Number != created.Number || got.Number < 1 || got.Title != "By id" {
		t.Fatalf("%v %v %+v %+v", err, err2, created, got)
	}
}
