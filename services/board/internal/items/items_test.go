package items

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/item" // pragma: allowlist secret
)

func TestCreateAndListReadsCurrentName(t *testing.T) {
	store := newMem()
	store.setUser("user-a", "Ada Lovelace")
	svc := New(store, store.users)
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
	if got.StationID != nil || got.Status != StatusInProgress || !got.StatusChangedAt.Equal(got.CreatedAt) || got.Revision != 1 {
		t.Fatalf("station %+v", got)
	}

	store.setUser("user-a", "Ada King")
	listed, err := svc.List(context.Background(), Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].CreatedBy != "Ada King" || listed[0].Title != "Rate-limit login" {
		t.Fatalf("list %+v", listed)
	}
	if listed[0].StationID != nil || listed[0].Status != StatusInProgress || !listed[0].StatusChangedAt.Equal(listed[0].CreatedAt) {
		t.Fatalf("listed station %+v", listed[0])
	}
}

func TestGet(t *testing.T) {
	store := newMem()
	store.setUser("user-ada", "Ada Lovelace")
	svc := New(store, store.users)
	now := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }
	svc.ids = func() string { return "item-1" }
	source := "https://example.com/board"
	if _, err := svc.Create(context.Background(), "user-ada", item.Input{Title: "Dark mode", Source: &source}); err != nil {
		t.Fatal(err)
	}
	store.setUser("user-ada", "Ada King")
	got, err := svc.Get(context.Background(), "item-1")
	if err != nil || got.CreatedBy != "Ada King" || got.Title != "Dark mode" || got.Source == nil || *got.Source != source || got.StationID != nil || got.Status != StatusInProgress || !got.CreatedAt.Equal(now) {
		t.Fatalf("%v %+v", err, got)
	}
	store.users.remove("user-ada")
	got, err = svc.Get(context.Background(), "item-1")
	if err != nil || got.CreatedBy != "" || got.Title != "Dark mode" {
		t.Fatalf("name %v %+v", err, got)
	}
	calls := store.users.calls
	if _, err := svc.Get(context.Background(), "missing"); !errors.Is(err, ErrItemNotFound) || store.users.calls != calls {
		t.Fatalf("missing %v calls %d", err, store.users.calls)
	}
	store.users.err = errors.New("accounts down")
	if _, err := svc.Get(context.Background(), "item-1"); !errors.Is(err, store.users.err) {
		t.Fatal(err)
	}
}

func TestOptionalFieldsAreNil(t *testing.T) {
	store := newMem()
	store.setUser("user-a", "Ada")
	svc := New(store, store.users)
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
	svc := New(store, store.users)
	if _, err := svc.Create(context.Background(), "user-a", item.Input{Title: "   "}); !errors.Is(err, item.ErrInvalid) {
		t.Fatal(err)
	}
	listed, err := svc.List(context.Background(), Filter{})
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
	svc := New(store, store.users)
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
	listed, err := svc.List(context.Background(), Filter{})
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
	svc := New(store, store.users)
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
	listed, err := svc.List(context.Background(), Filter{})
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
	svc := New(store, store.users)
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
	listed, err := svc.List(context.Background(), Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 2 {
		t.Fatalf("len %d", len(listed))
	}
}

func TestEmptyList(t *testing.T) {
	listed, err := New(newMem(), newUsers()).List(context.Background(), Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if listed == nil || len(listed) != 0 {
		t.Fatalf("%#v", listed)
	}
}

func TestUnknownUser(t *testing.T) {
	store := newMem()
	svc := New(store, store.users)
	_, err := svc.Create(context.Background(), "missing", item.Input{Title: "Hello"})
	if !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if len(store.items) != 0 {
		t.Fatalf("stored %+v", store.items)
	}
}

func TestListToleratesRemovedCreator(t *testing.T) {
	store := newMem()
	store.setUser("user-a", "Ada")
	store.setUser("user-b", "Grace")
	svc := New(store, store.users)
	for _, user := range []string{"user-a", "user-b", "user-a"} {
		if _, err := svc.Create(context.Background(), user, item.Input{Title: "from " + user}); err != nil {
			t.Fatal(err)
		}
	}
	store.users.remove("user-b")
	listed, err := svc.List(context.Background(), Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 3 {
		t.Fatalf("len %d", len(listed))
	}
	for _, it := range listed {
		want := "Ada"
		if it.Title == "from user-b" {
			want = ""
		}
		if it.CreatedBy != want {
			t.Fatalf("%s by %q", it.Title, it.CreatedBy)
		}
	}
	if store.users.calls != 4 || store.users.lastAsked != 2 {
		t.Fatalf("lookups %d, last asked %d ids", store.users.calls, store.users.lastAsked)
	}
}

func TestUsersErrorFailsCreateAndList(t *testing.T) {
	store := newMem()
	store.setUser("user-a", "Ada")
	svc := New(store, store.users)
	if _, err := svc.Create(context.Background(), "user-a", item.Input{Title: "kept"}); err != nil {
		t.Fatal(err)
	}
	store.users.err = errors.New("accounts down")
	if _, err := svc.Create(context.Background(), "user-a", item.Input{Title: "lost"}); err == nil {
		t.Fatal("create succeeded")
	}
	if len(store.items) != 1 {
		t.Fatalf("stored %d", len(store.items))
	}
	if _, err := svc.List(context.Background(), Filter{}); err == nil {
		t.Fatal("list succeeded")
	}
}

func TestParseFilter(t *testing.T) {
	got, err := ParseFilter(nil)
	if err != nil || got != (Filter{}) {
		t.Fatalf("%+v %v", got, err)
	}
	inbox := "inbox"
	got, err = ParseFilter(&inbox)
	if err != nil || got != (Filter{Inbox: true}) {
		t.Fatalf("%+v %v", got, err)
	}
	upper := "AAAAAAAA-BBBB-4CCC-8DDD-EEEEEEEEEEEE"
	lower := "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"
	got, err = ParseFilter(&upper)
	if err != nil || got != (Filter{StationID: lower}) {
		t.Fatalf("upper %+v %v", got, err)
	}
	mixed := "AaAaAaAa-BbBb-4CcC-8DdD-EeEeEeEeEeEe"
	got, err = ParseFilter(&mixed)
	if err != nil || got.StationID != lower {
		t.Fatalf("mixed %+v %v", got, err)
	}
	for _, raw := range []string{
		"",
		"Inbox",
		"first",
		"0123456789abcdef0123456789abcdef",
		"urn:uuid:" + lower,
	} {
		_, err := ParseFilter(&raw)
		var invalid *item.Invalid
		if !errors.As(err, &invalid) || invalid.Message != "stationId must be a station id or inbox" {
			t.Fatalf("%q %v", raw, err)
		}
	}
}

func TestListFilterInboxAndStation(t *testing.T) {
	store := newMem()
	store.setUser("user-a", "Ada")
	svc := New(store, store.users)
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }
	if _, err := svc.Create(context.Background(), "user-a", item.Input{Title: "inbox"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(context.Background(), "user-a", item.Input{Title: "placed"}); err != nil {
		t.Fatal(err)
	}
	station := "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"
	store.mu.Lock()
	store.items[1].rec.StationID = &station
	store.mu.Unlock()

	inbox, err := svc.List(context.Background(), Filter{Inbox: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(inbox) != 1 || inbox[0].Title != "inbox" || inbox[0].StationID != nil {
		t.Fatalf("inbox %+v", inbox)
	}
	placed, err := svc.List(context.Background(), Filter{StationID: station})
	if err != nil {
		t.Fatal(err)
	}
	if len(placed) != 1 || placed[0].Title != "placed" || placed[0].StationID == nil || *placed[0].StationID != station {
		t.Fatalf("station %+v", placed)
	}
	unknown, err := svc.List(context.Background(), Filter{StationID: "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"})
	if err != nil {
		t.Fatal(err)
	}
	if len(unknown) != 0 {
		t.Fatalf("unknown %+v", unknown)
	}
	all, err := svc.List(context.Background(), Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || all[0].Title != "placed" || all[1].Title != "inbox" {
		t.Fatalf("all %+v", all)
	}
}

type memItem struct {
	rec Record
	seq int64
}

// memStore keeps records only. Names live in memUsers, as they live in
// accounts outside the tests.
type memStore struct {
	mu       sync.Mutex
	users    *memUsers
	items    []memItem
	revs     []memRevision
	notes    []memNote
	changes  []memChange
	claims   map[string]bool
	history  map[string]bool
	prior    map[string]string
	projects map[string]string
	seq      int64
}

type memNote struct {
	itemID    string
	stationID *string
	kind      string
	role      string
	note      Note
}

type memChange struct {
	kind   string
	itemID string
}

type memRevision struct {
	itemID string
	row    StoredRevision
}

func newMem() *memStore {
	return &memStore{users: newUsers(), projects: map[string]string{}}
}

func (m *memStore) setUser(id, name string) {
	m.users.set(id, name)
}

func (m *memStore) Insert(_ context.Context, rec Record) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if rec.ProjectID != nil {
		if _, ok := m.projects[*rec.ProjectID]; !ok {
			return 0, &item.Invalid{Message: "projectId must name a stored project"}
		}
	}
	m.seq++
	rec.Number = m.seq
	m.items = append(m.items, memItem{rec: rec, seq: m.seq})
	return m.seq, nil
}

func (m *memStore) LookupProject(_ context.Context, id string) (ProjectRef, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	name, ok := m.projects[id]
	if !ok {
		return ProjectRef{}, false, nil
	}
	return ProjectRef{ID: id, Name: name}, true, nil
}

func (m *memStore) fillProject(rec Record) Record {
	rec.Project = nil
	if rec.ProjectID == nil {
		return rec
	}
	if name, ok := m.projects[*rec.ProjectID]; ok {
		rec.Project = &ProjectRef{ID: *rec.ProjectID, Name: name}
	}
	return rec
}

func (m *memStore) Get(_ context.Context, id string) (Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.items {
		if m.items[i].rec.ID == id {
			return m.fillProject(m.items[i].rec), nil
		}
	}
	return Record{}, ErrItemNotFound
}

func (m *memStore) GetByNumber(_ context.Context, number int64) (Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.items {
		if m.items[i].rec.Number == number {
			return m.fillProject(m.items[i].rec), nil
		}
	}
	return Record{}, ErrItemNotFound
}

func (m *memStore) UpdateText(_ context.Context, id string, expect int, editor string, at time.Time, apply func(Record) (EditResult, error)) (Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	idx := -1
	for i := range m.items {
		if m.items[i].rec.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return Record{}, ErrItemNotFound
	}
	cur := m.fillProject(m.items[idx].rec)
	if cur.Revision != expect {
		return Record{}, ErrStaleRevision
	}
	next, err := apply(cur)
	if err != nil {
		return Record{}, err
	}
	projectID := cur.ProjectID
	projectChanged := false
	if next.HasProject {
		if next.ProjectID != nil {
			if _, ok := m.projects[*next.ProjectID]; !ok {
				return Record{}, &item.Invalid{Message: "projectId must name a stored project"}
			}
		}
		projectChanged = !sameProjectID(cur.ProjectID, next.ProjectID)
		projectID = next.ProjectID
	}
	if !next.TextChanged && !projectChanged {
		return cur, nil
	}
	if next.TextChanged {
		m.revs = append(m.revs, memRevision{itemID: id, row: StoredRevision{
			Revision: cur.Revision, Title: cur.Title,
			Description: cloneString(cur.Description), Source: cloneString(cur.Source),
			UserID: editor, EditedAt: at.UTC(),
		}})
		cur.Title = next.Text.Title
		cur.Description = cloneString(next.Text.Description)
		cur.Source = cloneString(next.Text.Source)
		cur.Revision++
	}
	if projectChanged {
		cur.ProjectID = cloneString(projectID)
		m.changes = append(m.changes, memChange{kind: "item.changed", itemID: id})
	} else if next.TextChanged {
		m.changes = append(m.changes, memChange{kind: "item.changed", itemID: id})
	}
	cur.Project = nil
	m.items[idx].rec = cur
	return m.fillProject(cur), nil
}

func sameProjectID(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func (m *memStore) ListRevisions(_ context.Context, id string) ([]StoredRevision, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	found := false
	for i := range m.items {
		if m.items[i].rec.ID == id {
			found = true
			break
		}
	}
	if !found {
		return nil, ErrItemNotFound
	}
	out := make([]StoredRevision, 0)
	for i := len(m.revs) - 1; i >= 0; i-- {
		if m.revs[i].itemID == id {
			out = append(out, m.revs[i].row)
		}
	}
	return out, nil
}

func cloneString(s *string) *string {
	if s == nil {
		return nil
	}
	v := *s
	return &v
}

func (m *memStore) List(_ context.Context, sel Selection) ([]Record, error) {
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
	out := make([]Record, 0, len(rows))
	for _, row := range rows {
		if matchSelection(row.rec, sel) {
			out = append(out, m.fillProject(row.rec))
			if sel.Limit > 0 && len(out) == sel.Limit {
				break
			}
		}
	}
	return out, nil
}

func matchSelection(rec Record, sel Selection) bool {
	if sel.Inbox {
		if rec.StationID != nil {
			return false
		}
	} else if sel.StationID != "" && (rec.StationID == nil || *rec.StationID != sel.StationID) {
		return false
	}
	if !listedStatus(rec.Status, sel.Statuses) || !listedText(rec.Title, rec.Description, rec.Number, sel) {
		return false
	}
	if !listedProject(rec, sel) {
		return false
	}
	if sel.BeforeAt.IsZero() {
		return true
	}
	at := rec.CreatedAt.UTC().Truncate(time.Microsecond)
	bound := sel.BeforeAt.UTC().Truncate(time.Microsecond)
	return at.Before(bound) || (at.Equal(bound) && uint64(rec.Number) < sel.BeforeSeq)
}

func listedProject(rec Record, sel Selection) bool {
	if sel.ProjectNone {
		return rec.ProjectID == nil
	}
	if sel.ProjectID == "" {
		return true
	}
	return rec.ProjectID != nil && strings.EqualFold(*rec.ProjectID, sel.ProjectID)
}

func listedStatus(status string, want []string) bool {
	if len(want) == 0 {
		return true
	}
	for _, s := range want {
		if s == status {
			return true
		}
	}
	return false
}

func listedText(title string, description *string, number int64, sel Selection) bool {
	if sel.Text == "" {
		return true
	}
	needle := strings.ToLower(sel.Text)
	if strings.Contains(strings.ToLower(title), needle) {
		return true
	}
	if description != nil && strings.Contains(strings.ToLower(*description), needle) {
		return true
	}
	return sel.MatchNumber && number == sel.Number
}

func newer(a, b memItem) bool {
	if !a.rec.CreatedAt.Equal(b.rec.CreatedAt) {
		return a.rec.CreatedAt.After(b.rec.CreatedAt)
	}
	return a.seq > b.seq
}

type memUsers struct {
	mu        sync.Mutex
	names     map[string]string
	err       error
	calls     int
	lastAsked int
}

func newUsers() *memUsers {
	return &memUsers{names: map[string]string{}}
}

func (u *memUsers) set(id, name string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.names[id] = name
}

func (u *memUsers) remove(id string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	delete(u.names, id)
}

func (u *memUsers) DisplayNames(_ context.Context, ids []string) (map[string]string, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.calls++
	u.lastAsked = len(ids)
	if u.err != nil {
		return nil, u.err
	}
	out := map[string]string{}
	for _, id := range ids {
		if name, ok := u.names[id]; ok {
			out[id] = name
		}
	}
	return out, nil
}
