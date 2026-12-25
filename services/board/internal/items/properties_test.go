package items

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/item" // pragma: allowlist secret
)

func TestSetProperties(t *testing.T) {
	svc, _, id := propItem(t)
	got, err := svc.SetProperties(context.Background(), id, "user-ada", propJSON(`{"component":"web","expectedSloc":90,"breaking":false}`))
	want := Properties{
		"component":    {Kind: KindText, Text: "web"},
		"expectedSloc": {Kind: KindNumber, Number: "90"},
		"breaking":     {Kind: KindBoolean, Bool: false},
	}
	if err != nil || !sameProps(got.Properties, want) {
		t.Fatalf("%v %+v", err, got.Properties)
	}
}

func TestMergeAndRemoveProperties(t *testing.T) {
	svc, _, id := propItem(t)
	if _, err := svc.SetProperties(context.Background(), id, "user-ada", propJSON(`{"component":"web","breaking":true}`)); err != nil {
		t.Fatal(err)
	}
	got, err := svc.SetProperties(context.Background(), id, "user-ada", propJSON(`{"breaking":null,"baseline":"abc123"}`))
	want := Properties{
		"component": {Kind: KindText, Text: "web"},
		"baseline":  {Kind: KindText, Text: "abc123"},
	}
	if err != nil || !sameProps(got.Properties, want) {
		t.Fatalf("%v %+v", err, got.Properties)
	}
}

func TestLinkProperty(t *testing.T) {
	svc, _, id := propItem(t)
	long := "https://example.com/" + strings.Repeat("a", 2000-len("https://example.com/"))
	body := `{"pr":{"url":"https://example.com/pull/1"},"doc":{"url":"` + long + `"},"mirror":{"url":"https://example.com:65535/a"}}`
	got, err := svc.SetProperties(context.Background(), id, "user-ada", propJSON(body))
	if err != nil || got.Properties["pr"].URL != "https://example.com/pull/1" || got.Properties["doc"].URL != long || got.Properties["mirror"].URL != "https://example.com:65535/a" {
		t.Fatalf("%v %+v", err, got.Properties)
	}
}

func TestInvalidPropertyKey(t *testing.T) {
	svc, _, id := propItem(t)
	_, err := svc.SetProperties(context.Background(), id, "user-ada", propJSON(`{"Bad-Key":1,"ok":2}`))
	if !propMessage(err, "property Bad-Key:") {
		t.Fatal(err)
	}
	got, getErr := svc.Get(context.Background(), id)
	if getErr != nil || len(got.Properties) != 0 {
		t.Fatalf("%v %+v", getErr, got.Properties)
	}
	longKey := "k" + strings.Repeat("a", 40)
	if _, err := svc.SetProperties(context.Background(), id, "user-ada", propJSON(`{"`+longKey+`":1}`)); !propMessage(err, "property "+longKey+":") {
		t.Fatal(err)
	}
}

func TestInvalidPropertyValue(t *testing.T) {
	svc, _, id := propItem(t)
	if _, err := svc.SetProperties(context.Background(), id, "user-ada", propJSON(`{"keep":"yes"}`)); err != nil {
		t.Fatal(err)
	}
	tooLongURL := "https://example.com/" + strings.Repeat("a", 2001-len("https://example.com/"))
	cases := []string{
		`{"pr":{"url":"ftp://example.com"}}`,
		`{"pr":""}`,
		`{"pr":"` + strings.Repeat("x", 501) + `"}`,
		`{"pr":["no"]}`,
		`{"pr":{"href":"https://example.com"}}`,
		`{"pr":{"url":"/pull/1"}}`,
		`{"pr":{"url":"` + tooLongURL + `"}}`,
		`{"pr":{"url":"https://example.com:65536/x"}}`,
		`{"pr":1e309}`,
	}
	for _, body := range cases {
		_, err := svc.SetProperties(context.Background(), id, "user-ada", propJSON(body))
		if !propMessage(err, "property pr:") {
			t.Fatalf("%s -> %v", body, err)
		}
		got, getErr := svc.Get(context.Background(), id)
		if getErr != nil || len(got.Properties) != 1 || got.Properties["keep"].Text != "yes" {
			t.Fatalf("%s %v %+v", body, getErr, got.Properties)
		}
	}
}

func TestAtMost30Properties(t *testing.T) {
	svc, _, id := propItem(t)
	first := map[string]any{}
	for i := 0; i < MaxProperties; i++ {
		first[propKey(i)] = "v"
	}
	if _, err := svc.SetProperties(context.Background(), id, "user-ada", mustRaw(t, first)); err != nil {
		t.Fatal(err)
	}
	_, err := svc.SetProperties(context.Background(), id, "user-ada", propJSON(`{"extra":"no"}`))
	if !propMessage(err, "at most 30 properties per item") {
		t.Fatal(err)
	}
	got, getErr := svc.Get(context.Background(), id)
	if getErr != nil || len(got.Properties) != MaxProperties || got.Properties["extra"].Kind != "" {
		t.Fatalf("%v %d", getErr, len(got.Properties))
	}
	swapped, err := svc.SetProperties(context.Background(), id, "user-ada", propJSON(`{"k00":null,"extra":"yes"}`))
	if err != nil || len(swapped.Properties) != MaxProperties || swapped.Properties["k00"].Kind != "" || swapped.Properties["extra"].Text != "yes" {
		t.Fatalf("%v %+v", err, swapped.Properties)
	}
}

func TestListItemWithoutProperties(t *testing.T) {
	svc, _, id := propItem(t)
	listed, err := svc.List(context.Background(), Filter{})
	if err != nil || len(listed) != 1 || listed[0].ID != id || listed[0].Properties == nil || len(listed[0].Properties) != 0 {
		t.Fatalf("%v %+v", err, listed)
	}
	got, err := svc.Get(context.Background(), id)
	if err != nil || got.Properties == nil || len(got.Properties) != 0 {
		t.Fatalf("%v %+v", err, got.Properties)
	}
}

func TestPropertiesUnknownItemOrUser(t *testing.T) {
	svc, _, id := propItem(t)
	_, err := svc.SetProperties(context.Background(), "missing", "user-ada", propJSON(`{"component":"web"}`))
	if !errors.Is(err, ErrItemNotFound) {
		t.Fatal(err)
	}
	_, err = svc.SetProperties(context.Background(), id, "missing", propJSON(`{"component":"web"}`))
	if !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	_, err = svc.SetProperties(context.Background(), id, "", propJSON(`{"component":"web"}`))
	if !propMessage(err, "user is required") {
		t.Fatal(err)
	}
	_, err = svc.SetProperties(context.Background(), id, "user-ada", nil)
	if !propMessage(err, "properties is required") {
		t.Fatal(err)
	}
}

func TestPropertyChangeFeed(t *testing.T) {
	svc, store, id := propItem(t)
	if _, err := svc.SetProperties(context.Background(), id, "user-ada", propJSON(`{"component":"web"}`)); err != nil {
		t.Fatal(err)
	}
	before := propChanges(store, id)
	got, err := svc.SetProperties(context.Background(), id, "user-ada", propJSON(`{"component":"web"}`))
	if err != nil || got.Properties["component"].Text != "web" || propChanges(store, id) != before {
		t.Fatalf("%v changes %d", err, propChanges(store, id))
	}
	if _, err := svc.SetProperties(context.Background(), id, "user-ada", propJSON(`{"component":"api"}`)); err != nil || propChanges(store, id) != before+1 {
		t.Fatalf("%v changes %d", err, propChanges(store, id))
	}
}

func TestPropertiesKeepOtherFields(t *testing.T) {
	svc, store, id := propItem(t)
	desc := "notes"
	station := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	store.mu.Lock()
	for i := range store.items {
		if store.items[i].rec.ID != id {
			continue
		}
		store.items[i].rec.Status = "awaiting_review"
		store.items[i].rec.Description = &desc
		store.items[i].rec.StationID = &station
	}
	store.mu.Unlock()
	got, err := svc.SetProperties(context.Background(), id, "user-ada", propJSON(`{"component":"web"}`))
	if err != nil || got.Status != "awaiting_review" || got.Title != "Dark mode" || got.Description == nil || *got.Description != "notes" || got.StationID == nil || *got.StationID != station || got.Revision != 1 || got.Source != nil {
		t.Fatalf("%v %+v", err, got)
	}
}

func propItem(t *testing.T) (*Service, *memStore, string) {
	t.Helper()
	store := newMem()
	store.setUser("user-ada", "Ada Lovelace")
	svc := New(store, store.users)
	svc.ids = func() string { return "11111111-1111-4111-8111-111111111111" }
	got, err := svc.Create(context.Background(), "user-ada", item.Input{Title: "Dark mode"})
	if err != nil {
		t.Fatal(err)
	}
	return svc, store, got.ID
}

func propJSON(body string) map[string]json.RawMessage {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(body), &raw); err != nil {
		panic(err)
	}
	return raw
}

func mustRaw(t *testing.T, v any) map[string]json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return propJSON(string(b))
}

func propKey(i int) string {
	return "k" + string(rune('0'+i/10)) + string(rune('0'+i%10))
}

func sameProps(got, want Properties) bool {
	if len(got) != len(want) {
		return false
	}
	for key, value := range want {
		if got[key] != value {
			return false
		}
	}
	return true
}

func propMessage(err error, prefix string) bool {
	var invalid *item.Invalid
	return errors.As(err, &invalid) && invalid != nil && strings.HasPrefix(invalid.Message, prefix)
}

func propChanges(m *memStore, id string) int {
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

func (m *memStore) MergeProperties(_ context.Context, id string, _ time.Time, patch map[string]*Value) (Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	idx := m.index(id)
	if idx < 0 {
		return Record{}, ErrItemNotFound
	}
	cur := m.items[idx].rec
	next, changed, err := ApplyProperties(cur.Properties, patch)
	if err != nil {
		return Record{}, err
	}
	cur.Properties = next
	if changed {
		m.items[idx].rec = cur
		m.changes = append(m.changes, memChange{kind: "item.changed", itemID: id})
	}
	return m.fillProject(cur), nil
}

func (m *memStore) ListProperties(_ context.Context, ids []string) (map[string]Properties, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	want := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		want[id] = struct{}{}
	}
	out := map[string]Properties{}
	for _, it := range m.items {
		if _, ok := want[it.rec.ID]; !ok || len(it.rec.Properties) == 0 {
			continue
		}
		out[it.rec.ID] = copyProperties(it.rec.Properties)
	}
	return out, nil
}
