package items

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/item" // pragma: allowlist secret
)

var rejectStation = "11111111-1111-4111-8111-111111111111"

func TestRejectKeepsStationAndPostsReason(t *testing.T) {
	svc, store, when := rejectSvc()
	id := seed(t, svc, store, "in_progress", &rejectStation)
	store.claims[id] = true
	before := store.changed(id)

	got, err := svc.Reject(context.Background(), id, "user-u", "Out of scope")
	if err != nil || got.Status != StatusRejected || got.StationID == nil || *got.StationID != rejectStation || got.RejectedAt == nil || !got.RejectedAt.Equal(when) {
		t.Fatalf("%v %+v", err, got)
	}
	notes := store.conversation(id, &rejectStation)
	if len(notes) != 1 || notes[0].kind != "comment" || notes[0].role != "human" || notes[0].note.UserID != "user-u" || notes[0].note.Body != "Rejected: Out of scope" {
		t.Fatalf("%+v", notes)
	}
	if store.claims[id] || store.changed(id) != before+1 {
		t.Fatalf("claim %v changes %d", store.claims[id], store.changed(id))
	}
}

func TestRejectInboxPostsInInbox(t *testing.T) {
	svc, store, _ := rejectSvc()
	id := seed(t, svc, store, StatusInProgress, nil)
	if _, err := svc.Reject(context.Background(), id, "user-u", "Out of scope"); err != nil {
		t.Fatal(err)
	}
	notes := store.conversation(id, nil)
	if len(notes) != 1 || notes[0].stationID != nil || notes[0].note.Body != "Rejected: Out of scope" {
		t.Fatalf("%+v", notes)
	}
}

func TestRejectedItemTakesNoFurtherReject(t *testing.T) {
	svc, store, _ := rejectSvc()
	id := seed(t, svc, store, StatusInProgress, &rejectStation)
	if _, err := svc.Reject(context.Background(), id, "user-u", "Out of scope"); err != nil {
		t.Fatal(err)
	}
	notes := len(store.notes)
	changes := store.changed(id)
	if _, err := svc.Reject(context.Background(), id, "user-u", "Again"); !errors.Is(err, ErrAlreadyRejected) || err.Error() != "item is already rejected" || len(store.notes) != notes || store.changed(id) != changes {
		t.Fatal(err)
	}
}

func TestReopenRestoresStatus(t *testing.T) {
	svc, store, _ := rejectSvc()
	id := seed(t, svc, store, "awaiting_review", &rejectStation)
	if _, err := svc.Reject(context.Background(), id, "user-u", "Out of scope"); err != nil {
		t.Fatal(err)
	}
	before := store.changed(id)
	got, err := svc.Reopen(context.Background(), id, "user-u")
	if err != nil || got.Status != "awaiting_review" || got.StationID == nil || *got.StationID != rejectStation || got.RejectedAt != nil || store.changed(id) != before+1 {
		t.Fatalf("%v %+v changes %d", err, got, store.changed(id))
	}
	open, err := svc.Reopen(context.Background(), seed(t, svc, store, StatusInProgress, &rejectStation), "user-u")
	if open.ID != "" || !errors.Is(err, ErrNotRejected) || err.Error() != "item is not rejected" {
		t.Fatalf("%v %+v", err, open)
	}
}

func TestDeleteWithoutHistoryRemovesMessagesAndClaims(t *testing.T) {
	svc, store, _ := rejectSvc()
	id := seed(t, svc, store, StatusInProgress, nil)
	store.notes = append(store.notes,
		memNote{itemID: id, kind: "comment", role: "human", note: Note{Body: "one"}},
		memNote{itemID: id, kind: "question", role: "human", note: Note{Body: "two"}},
	)
	store.claims[id] = true
	before := store.changed(id)
	if err := svc.Delete(context.Background(), id, "user-u"); err != nil || store.changed(id) != before+1 {
		t.Fatalf("%v changes %d", err, store.changed(id))
	}
	if _, err := svc.Get(context.Background(), id); !errors.Is(err, ErrItemNotFound) || len(store.conversation(id, nil)) != 0 || store.claims[id] {
		t.Fatal(err)
	}
}

func TestDeleteWithHistoryRemovesNothing(t *testing.T) {
	svc, store, _ := rejectSvc()
	id := seed(t, svc, store, StatusInProgress, &rejectStation)
	store.history[id] = true
	store.notes = append(store.notes, memNote{itemID: id, note: Note{Body: "kept"}})
	changes := store.changed(id)
	if err := svc.Delete(context.Background(), id, "user-u"); !errors.Is(err, ErrHasHistory) || err.Error() != "item has history; reject it instead" || store.changed(id) != changes {
		t.Fatal(err)
	}
	got, err := svc.Get(context.Background(), id)
	if err != nil || got.ID != id || len(store.notes) != 1 || store.notes[0].note.Body != "kept" {
		t.Fatalf("%v %+v", err, got)
	}
}

func TestRejectValidationChangesNothing(t *testing.T) {
	svc, store, _ := rejectSvc()
	id := seed(t, svc, store, StatusInProgress, &rejectStation)
	long := strings.Repeat("a", maxReason+1)
	for _, reason := range []string{"", "  ", long} {
		if _, err := svc.Reject(context.Background(), id, "user-u", reason); !errors.As(err, new(*item.Invalid)) || store.changed(id) != 0 || len(store.notes) != 0 {
			t.Fatalf("%q %v", reason, err)
		}
	}
	ok := strings.Repeat("b", maxReason)
	if _, err := svc.Reject(context.Background(), id, "user-u", ok); err != nil {
		t.Fatal(err)
	}
	fresh := seed(t, svc, store, StatusInProgress, &rejectStation)
	if _, err := svc.Reject(context.Background(), fresh, "  ", "Out of scope"); !errors.As(err, new(*item.Invalid)) {
		t.Fatal(err)
	}
	if _, err := svc.Reject(context.Background(), fresh, "user-nope", "Out of scope"); !errors.Is(err, ErrNotFound) || store.changed(fresh) != 0 {
		t.Fatal(err)
	}
	got, err := svc.Get(context.Background(), fresh)
	if err != nil || got.Status != StatusInProgress || got.RejectedAt != nil {
		t.Fatalf("%v %+v", err, got)
	}
}

func TestDispositionUnknownItem(t *testing.T) {
	svc, _, _ := rejectSvc()
	if _, err := svc.Reject(context.Background(), "missing", "user-u", "Out of scope"); !errors.Is(err, ErrItemNotFound) {
		t.Fatal(err)
	}
	if _, err := svc.Reopen(context.Background(), "missing", "user-u"); !errors.Is(err, ErrItemNotFound) {
		t.Fatal(err)
	}
	if err := svc.Delete(context.Background(), "missing", "user-u"); !errors.Is(err, ErrItemNotFound) {
		t.Fatal(err)
	}
}

func TestListReturnsRejectedAndNullRejectedAt(t *testing.T) {
	svc, store, when := rejectSvc()
	rejected := seed(t, svc, store, StatusInProgress, &rejectStation)
	normal := seed(t, svc, store, StatusInProgress, &rejectStation)
	if _, err := svc.Reject(context.Background(), rejected, "user-u", "Out of scope"); err != nil {
		t.Fatal(err)
	}
	listed, err := svc.List(context.Background(), Filter{})
	if err != nil || len(listed) != 2 {
		t.Fatalf("%v %+v", err, listed)
	}
	var sawRejected, sawNormal bool
	for _, it := range listed {
		switch it.ID {
		case rejected:
			sawRejected = it.Status == StatusRejected && it.RejectedAt != nil && it.RejectedAt.Equal(when)
		case normal:
			sawNormal = it.Status == StatusInProgress && it.RejectedAt == nil
		}
	}
	if !sawRejected || !sawNormal {
		t.Fatalf("%+v", listed)
	}
}

func rejectSvc() (*Service, *memStore, time.Time) {
	store := newMem()
	store.setUser("user-u", "Ada Lovelace")
	store.claims = map[string]bool{}
	store.history = map[string]bool{}
	svc := New(store, store.users)
	when := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return when }
	n := 0
	svc.ids = func() string {
		n++
		return "id-" + itoa(n)
	}
	return svc, store, when
}

func seed(t *testing.T, svc *Service, store *memStore, status string, station *string) string {
	t.Helper()
	got, err := svc.Create(context.Background(), "user-u", item.Input{Title: "Dark mode"})
	if err != nil {
		t.Fatal(err)
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	for i := range store.items {
		if store.items[i].rec.ID != got.ID {
			continue
		}
		store.items[i].rec.Status = status
		if station != nil {
			kept := *station
			store.items[i].rec.StationID = &kept
		}
	}
	return got.ID
}

func (m *memStore) Reject(_ context.Context, id string, note Note) (Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	idx := m.index(id)
	if idx < 0 {
		return Record{}, ErrItemNotFound
	}
	cur := m.items[idx].rec
	if cur.Status == StatusRejected {
		return Record{}, ErrAlreadyRejected
	}
	if m.prior == nil {
		m.prior = map[string]string{}
	}
	m.prior[id] = cur.Status
	at := note.At.UTC()
	cur.Status = StatusRejected
	cur.StatusChangedAt = at
	cur.RejectedAt = &at
	m.items[idx].rec = cur
	delete(m.claims, id)
	m.notes = append(m.notes, memNote{itemID: id, stationID: cloneString(cur.StationID), kind: "comment", role: "human", note: note})
	m.changes = append(m.changes, memChange{kind: "item.changed", itemID: id}, memChange{kind: "message.created", itemID: id})
	return m.fillProject(cur), nil
}

func (m *memStore) Reopen(_ context.Context, id string, at time.Time) (Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	idx := m.index(id)
	if idx < 0 {
		return Record{}, ErrItemNotFound
	}
	cur := m.items[idx].rec
	if cur.Status != StatusRejected {
		return Record{}, ErrNotRejected
	}
	cur.Status = m.prior[id]
	cur.RejectedAt = nil
	cur.StatusChangedAt = at.UTC()
	delete(m.prior, id)
	m.items[idx].rec = cur
	m.changes = append(m.changes, memChange{kind: "item.changed", itemID: id})
	return m.fillProject(cur), nil
}

func (m *memStore) Delete(_ context.Context, id string, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.index(id) < 0 {
		return ErrItemNotFound
	}
	if m.history[id] {
		return ErrHasHistory
	}
	kept := make([]memItem, 0, len(m.items))
	for _, it := range m.items {
		if it.rec.ID != id {
			kept = append(kept, it)
		}
	}
	m.items = kept
	notes := m.notes[:0]
	for _, note := range m.notes {
		if note.itemID != id {
			notes = append(notes, note)
		}
	}
	m.notes = notes
	revs := m.revs[:0]
	for _, rev := range m.revs {
		if rev.itemID != id {
			revs = append(revs, rev)
		}
	}
	m.revs = revs
	delete(m.claims, id)
	delete(m.prior, id)
	m.changes = append(m.changes, memChange{kind: "item.changed", itemID: id})
	return nil
}

func (m *memStore) index(id string) int {
	for i := range m.items {
		if m.items[i].rec.ID == id {
			return i
		}
	}
	return -1
}

func (m *memStore) changed(id string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, change := range m.changes {
		if change.itemID == id && change.kind == "item.changed" {
			n++
		}
	}
	return n
}

func (m *memStore) conversation(id string, station *string) []memNote {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]memNote, 0)
	for _, note := range m.notes {
		if note.itemID != id || !sameStation(note.stationID, station) {
			continue
		}
		out = append(out, note)
	}
	return out
}

func sameStation(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
