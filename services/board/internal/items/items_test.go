package items

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/item" // pragma: allowlist secret
)

func TestCreateAndListReadsCurrentName(t *testing.T) {
	store := newMem()
	store.setUser("user-a", "Ada Lovelace")
	svc := New(store)
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }
	svc.ids = func() string { return "item-1" }

	desc := "Too many tries on the login form."
	source := "https://example.com/x"
	got, err := svc.Create(context.Background(), "user-a", item.Input{
		Title:       "  Rate-limit login  ",
		Description: &desc,
		Source:      &source,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "item-1" || got.Title != "Rate-limit login" || got.CreatedBy != "Ada Lovelace" {
		t.Fatalf("item %+v", got)
	}
	if !got.CreatedAt.Equal(now) {
		t.Fatalf("createdAt %s", got.CreatedAt)
	}
	if got.Description == nil || *got.Description != desc || got.Source == nil || *got.Source != source {
		t.Fatalf("fields %+v", got)
	}

	store.setUser("user-a", "Ada King")
	listed, err := svc.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].CreatedBy != "Ada King" || listed[0].Title != "Rate-limit login" {
		t.Fatalf("list %+v", listed)
	}
}

func TestOptionalFieldsAreNil(t *testing.T) {
	store := newMem()
	store.setUser("user-a", "Ada")
	svc := New(store)
	got, err := svc.Create(context.Background(), "user-a", item.Input{Title: "Dark mode for the board"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Description != nil || got.Source != nil {
		t.Fatalf("optional %+v", got)
	}
	empty := ""
	got, err = svc.Create(context.Background(), "user-a", item.Input{
		Title: "Also empty", Description: &empty, Source: &empty,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Description != nil || got.Source != nil {
		t.Fatalf("empty %+v", got)
	}
}

func TestInvalidTitleIsNotStored(t *testing.T) {
	store := newMem()
	store.setUser("user-a", "Ada")
	svc := New(store)
	if _, err := svc.Create(context.Background(), "user-a", item.Input{Title: "   "}); !errors.Is(err, item.ErrInvalid) {
		t.Fatal(err)
	}
	listed, err := svc.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 0 {
		t.Fatalf("stored %+v", listed)
	}
}

func TestSharedListOrdersNewestFirstAndCaps(t *testing.T) {
	store := newMem()
	store.setUser("user-a", "Ada")
	store.setUser("user-b", "Grace")
	svc := New(store)
	start := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	var n int
	svc.now = func() time.Time {
		n++
		return start.Add(time.Duration(n) * time.Millisecond)
	}
	var seq int
	svc.ids = func() string {
		seq++
		return time.Duration(seq).String()
	}

	if _, err := svc.Create(context.Background(), "user-a", item.Input{Title: "from-a"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(context.Background(), "user-b", item.Input{Title: "from-b"}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < MaxList-1; i++ {
		if _, err := svc.Create(context.Background(), "user-a", item.Input{Title: "more"}); err != nil {
			t.Fatal(err)
		}
	}
	listed, err := svc.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != MaxList {
		t.Fatalf("len %d", len(listed))
	}
	if listed[0].Title != "more" || listed[0].CreatedBy != "Ada" {
		t.Fatalf("newest %+v", listed[0])
	}
	var sawA, sawB, sawOldest bool
	for _, it := range listed {
		switch it.Title {
		case "from-a":
			sawOldest = true
			if it.CreatedBy != "Ada" {
				t.Fatalf("a %+v", it)
			}
		case "from-b":
			sawB = true
			if it.CreatedBy != "Grace" {
				t.Fatalf("b %+v", it)
			}
		}
		if it.CreatedBy == "Ada" {
			sawA = true
		}
	}
	if !sawA || !sawB || sawOldest {
		t.Fatalf("a %v b %v oldest present %v", sawA, sawB, sawOldest)
	}
	if !listed[0].CreatedAt.After(listed[1].CreatedAt) {
		t.Fatal("order")
	}
}

func TestSameTimestampUsesInsertionOrder(t *testing.T) {
	store := newMem()
	store.setUser("user-a", "Ada")
	svc := New(store)
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }
	var n int
	svc.ids = func() string {
		n++
		if n == 1 {
			return "first"
		}
		return "second"
	}
	if _, err := svc.Create(context.Background(), "user-a", item.Input{Title: "older"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(context.Background(), "user-a", item.Input{Title: "newer"}); err != nil {
		t.Fatal(err)
	}
	listed, err := svc.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 2 || listed[0].ID != "second" || listed[1].ID != "first" {
		t.Fatalf("order %+v", listed)
	}
	if !listed[0].CreatedAt.Equal(listed[1].CreatedAt) {
		t.Fatal("timestamps differ")
	}
}

func TestConcurrentCreatesBothSucceed(t *testing.T) {
	store := newMem()
	store.setUser("user-a", "Ada")
	store.setUser("user-b", "Grace")
	svc := New(store)
	var wg sync.WaitGroup
	errCh := make(chan error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, err := svc.Create(context.Background(), "user-a", item.Input{Title: "one"})
		errCh <- err
	}()
	go func() {
		defer wg.Done()
		_, err := svc.Create(context.Background(), "user-b", item.Input{Title: "two"})
		errCh <- err
	}()
	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			t.Fatal(err)
		}
	}
	listed, err := svc.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 2 {
		t.Fatalf("len %d", len(listed))
	}
}

func TestEmptyList(t *testing.T) {
	listed, err := New(newMem()).List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if listed == nil || len(listed) != 0 {
		t.Fatalf("%#v", listed)
	}
}

func TestUnknownUser(t *testing.T) {
	svc := New(newMem())
	_, err := svc.Create(context.Background(), "missing", item.Input{Title: "Hello"})
	if !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

type memItem struct {
	rec Record
	seq int64
}

type memStore struct {
	mu    sync.Mutex
	users map[string]string
	items []memItem
	seq   int64
}

func newMem() *memStore {
	return &memStore{users: map[string]string{}}
}

func (m *memStore) setUser(id, name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.users[id] = name
}

func (m *memStore) Insert(_ context.Context, rec Record) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.users[rec.UserID]; !ok {
		return ErrNotFound
	}
	m.seq++
	m.items = append(m.items, memItem{rec: rec, seq: m.seq})
	return nil
}

func (m *memStore) Get(_ context.Context, id string) (Item, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, row := range m.items {
		if row.rec.ID == id {
			return m.toItem(row)
		}
	}
	return Item{}, ErrNotFound
}

func (m *memStore) List(context.Context) ([]Item, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rows := append([]memItem(nil), m.items...)
	for i := 1; i < len(rows); i++ {
		for j := i; j > 0; j-- {
			if newer(rows[j], rows[j-1]) {
				rows[j], rows[j-1] = rows[j-1], rows[j]
			}
		}
	}
	out := make([]Item, 0, len(rows))
	for _, row := range rows {
		item, err := m.toItem(row)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

func newer(a, b memItem) bool {
	if !a.rec.CreatedAt.Equal(b.rec.CreatedAt) {
		return a.rec.CreatedAt.After(b.rec.CreatedAt)
	}
	return a.seq > b.seq
}

func (m *memStore) toItem(row memItem) (Item, error) {
	name, ok := m.users[row.rec.UserID]
	if !ok {
		return Item{}, ErrNotFound
	}
	return Item{
		ID:          row.rec.ID,
		Title:       row.rec.Title,
		Description: row.rec.Description,
		Source:      row.rec.Source,
		CreatedBy:   name,
		CreatedAt:   row.rec.CreatedAt,
	}, nil
}
