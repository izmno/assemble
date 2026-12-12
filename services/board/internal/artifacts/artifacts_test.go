package artifacts

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Izmno/assemble/pkg/item" // pragma: allowlist secret
)

const (
	userAda = "user-ada"
	itemID  = "11111111-1111-4111-8111-111111111111"
)

var station = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"

func TestRejectsFields(t *testing.T) {
	m := newMem()
	m.add(itemID, &station, statusInProgress)
	m.names[userAda] = "Ada"
	svc := New(m, m)
	longNote := strings.Repeat("á", MaxNote+1)
	cases := []struct {
		name string
		in   Input
		want string
	}{
		{"user", Input{Content: "x"}, "user is required"},
		{"user before content", Input{}, "user is required"},
		{"content", Input{UserID: userAda, Content: " \t\n "}, "content is required"},
		{"content before type", Input{UserID: userAda, Content: " ", Type: ptr("")}, "content is required"},
		{"long", Input{UserID: userAda, Content: strings.Repeat("á", MaxContent+1)}, "content must be at most 100000 characters"},
		{"note", Input{UserID: userAda, Content: "x", Note: &longNote}, "note must be at most 2000 characters"},
		{"note before type", Input{UserID: userAda, Content: "x", Note: &longNote, Type: ptr("link")}, "note must be at most 2000 characters"},
		{"empty type", Input{UserID: userAda, Content: "x", Type: ptr("")}, "type must be text"},
		{"Text", Input{UserID: userAda, Content: "x", Type: ptr("Text")}, "type must be text"},
		{"link", Input{UserID: userAda, Content: "x", Type: ptr("link")}, "type must be text"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := m.exists
			_, err := svc.Create(context.Background(), itemID, tc.in)
			if invalidMessage(err) != tc.want || m.exists != before || m.submits != 0 {
				t.Fatalf("%v exists %d submits %d", err, m.exists, m.submits)
			}
		})
	}
}

func TestCreateOrder(t *testing.T) {
	m := newMem()
	svc := New(m, m)
	in := Input{UserID: userAda, Content: "hello"}
	if _, err := svc.Create(context.Background(), itemID, Input{Content: "x"}); invalidMessage(err) != "user is required" || m.exists != 0 {
		t.Fatalf("field %v exists %d", err, m.exists)
	}
	if _, err := svc.Create(context.Background(), itemID, in); !errors.Is(err, ErrItemNotFound) || m.lookups != 0 {
		t.Fatalf("missing %v lookups %d", err, m.lookups)
	}
	m.add(itemID, &station, statusInProgress)
	if _, err := svc.Create(context.Background(), itemID, in); !errors.Is(err, ErrUnknownUser) || m.submits != 0 {
		t.Fatalf("user %v submits %d", err, m.submits)
	}
	m.userErr = errors.New("accounts down")
	m.names[userAda] = "Ada"
	if _, err := svc.Create(context.Background(), itemID, in); !errors.Is(err, m.userErr) || m.submits != 0 {
		t.Fatalf("down %v submits %d", err, m.submits)
	}
}

func TestNotAccepting(t *testing.T) {
	cases := []struct {
		name    string
		station *string
		status  string
	}{
		{"inbox", nil, statusInProgress},
		{"awaiting_review", &station, "awaiting_review"},
		{"done", &station, "done"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newMem()
			m.names[userAda] = "Ada"
			m.add(itemID, tc.station, tc.status)
			_, err := New(m, m).Create(context.Background(), itemID, Input{UserID: userAda, Content: "x"})
			if !errors.Is(err, ErrNotAccepting) || len(m.rows) != 0 {
				t.Fatalf("%v rows %d", err, len(m.rows))
			}
		})
	}
}

func TestVersions(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, &station, statusInProgress)
	svc := New(m, m)
	raw := time.Date(2026, 12, 12, 15, 4, 5, 123456789, time.FixedZone("X", 3600))
	svc.SetClock(func() time.Time { return raw })
	got, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: " hello "})
	wantAt := raw.UTC().Truncate(time.Microsecond)
	if err != nil || got.Version != 1 || got.Type != TypeText || got.Status != StatusCurrent || got.Content != " hello " || got.Note != nil || got.CreatedBy != "Ada" || got.StationID != station || !got.CreatedAt.Equal(wantAt) {
		t.Fatalf("%v %+v", err, got)
	}
	if m.rows[0].UserID != userAda || m.rows[0].Status != StatusCurrent || m.items[itemID].Status != "awaiting_review" {
		t.Fatalf("stored %+v state %+v", m.rows[0], m.items[itemID])
	}
	other := "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	m.rows = append(m.rows, Record{ItemID: itemID, StationID: other, Version: 1, Status: StatusCurrent, Content: "other"})
	m.setStatus(itemID, statusChangesRequested)
	note := "  keep  "
	typ := TypeText
	second, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "v2", Type: &typ, Note: &note})
	if err != nil || second.Version != 2 || second.Type != TypeText || second.Note == nil || *second.Note != "keep" || second.Status != StatusCurrent {
		t.Fatalf("%v %+v", err, second)
	}
	if m.rows[0].Status != StatusSuperseded || m.rows[1].Status != StatusCurrent || m.rows[1].StationID != other || m.rows[1].Content != "other" || m.rows[2].Version != 2 || m.rows[2].StationID != station {
		t.Fatalf("%+v", m.rows)
	}
}

func TestLimits(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, &station, statusInProgress)
	svc := New(m, m)
	exact := strings.Repeat("á", MaxContent)
	got, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: exact})
	if err != nil || got.Content != exact || utf8.RuneCountInString(got.Content) != MaxContent {
		t.Fatalf("%v runes %d", err, utf8.RuneCountInString(got.Content))
	}
	m.setStatus(itemID, statusInProgress)
	if _, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: exact + "á"}); invalidMessage(err) != "content must be at most 100000 characters" || len(m.rows) != 1 {
		t.Fatalf("%v rows %d", err, len(m.rows))
	}
	note := "  " + strings.Repeat("á", MaxNote) + "  "
	m.setStatus(itemID, statusInProgress)
	got, err = svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "n", Note: &note})
	if err != nil || got.Note == nil || *got.Note != strings.Repeat("á", MaxNote) {
		t.Fatalf("%v %#v", err, got.Note)
	}
	too := strings.Repeat("á", MaxNote+1)
	m.setStatus(itemID, statusInProgress)
	if _, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "n", Note: &too}); invalidMessage(err) != "note must be at most 2000 characters" {
		t.Fatal(err)
	}
	blank := " \t "
	m.setStatus(itemID, statusChangesRequested)
	got, err = svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "n", Note: &blank})
	if err != nil || got.Note != nil || got.Version != 3 {
		t.Fatalf("%v %+v", err, got)
	}
}

func invalidMessage(err error) string {
	var inv *item.Invalid
	if !errors.As(err, &inv) || inv == nil {
		return ""
	}
	return inv.Message
}

type mem struct {
	items   map[string]ItemState
	rows    []Record
	names   map[string]string
	userErr error
	exists  int
	lookups int
	submits int
}

func newMem() *mem {
	return &mem{items: map[string]ItemState{}, names: map[string]string{}}
}

func (m *mem) add(id string, stationID *string, status string) {
	m.items[id] = ItemState{ID: id, StationID: stationID, Status: status}
}

func (m *mem) setStatus(id, status string) {
	st := m.items[id]
	st.Status = status
	m.items[id] = st
}

func (m *mem) ItemExists(_ context.Context, id string) (bool, error) {
	m.exists++
	_, ok := m.items[id]
	return ok, nil
}

func (m *mem) Submit(_ context.Context, itemID string, build func(ItemState, int) (Record, error)) (Record, error) {
	m.submits++
	state, ok := m.items[itemID]
	if !ok {
		return Record{}, ErrItemNotFound
	}
	latest := 0
	if state.StationID != nil {
		for _, row := range m.rows {
			if row.ItemID == state.ID && row.StationID == *state.StationID && row.Version > latest {
				latest = row.Version
			}
		}
	}
	rec, err := build(state, latest)
	if err != nil {
		return Record{}, err
	}
	for i := range m.rows {
		if m.rows[i].ItemID == rec.ItemID && m.rows[i].StationID == rec.StationID && m.rows[i].Status == StatusCurrent {
			m.rows[i].Status = StatusSuperseded
		}
	}
	m.rows = append(m.rows, rec)
	state.Status = "awaiting_review"
	m.items[itemID] = state
	return rec, nil
}

func (m *mem) DisplayNames(_ context.Context, ids []string) (map[string]string, error) {
	m.lookups++
	if m.userErr != nil {
		return nil, m.userErr
	}
	out := map[string]string{}
	for _, id := range ids {
		if name, ok := m.names[id]; ok {
			out[id] = name
		}
	}
	return out, nil
}

func ptr(s string) *string { return &s }
