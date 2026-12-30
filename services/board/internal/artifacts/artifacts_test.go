package artifacts

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Izmno/assemble/pkg/item"                         // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/claims"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/stations" // pragma: allowlist secret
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
	svc := ready(m, m)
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
	svc := ready(m, m)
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
		{"awaiting_review", &station, "awaiting_review"},
		{"inspecting", &station, StatusInspecting},
		{"done", &station, "done"},
		{"rejected", &station, "rejected"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newMem()
			m.names[userAda] = "Ada"
			m.add(itemID, tc.station, tc.status)
			_, err := ready(m, m).Create(context.Background(), itemID, Input{UserID: userAda, Content: "x"})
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
	svc := ready(m, m)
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
	svc := ready(m, m)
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

func TestListAndGet(t *testing.T) {
	m := newMem()
	m.add(itemID, &station, statusInProgress)
	const grace = "user-grace"
	other := "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	otherItem := "22222222-2222-4222-8222-222222222222"
	emptyID := "33333333-3333-4333-8333-333333333333"
	m.add(otherItem, &station, statusInProgress)
	m.add(emptyID, &station, statusInProgress)
	m.names[userAda] = "Ada"
	m.names[grace] = "Grace"
	when := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	note := "keep"
	docs := &stubDocs{}
	m.rows = []Record{
		referencedRow(Record{ItemID: itemID, StationID: other, Version: 2, Type: TypeText, Status: StatusSuperseded, Content: "hidden", Note: &note, UserID: grace, CreatedAt: when}, docs),
		referencedRow(Record{ItemID: itemID, StationID: station, Version: 1, Type: TypeText, Status: StatusOutdated, Content: "body", UserID: userAda, CreatedAt: when.Add(-time.Hour)}, docs),
		referencedRow(Record{ItemID: otherItem, StationID: station, Version: 7, Type: TypeText, Status: StatusCurrent, Content: "else", UserID: userAda, CreatedAt: when.Add(time.Hour)}, docs),
	}
	svc := New(m, m)
	svc.SetDocs(docs)
	listed, err := svc.List(context.Background(), itemID)
	if err != nil || len(listed) != 2 || listed[0].Version != 2 || listed[0].StationID != other || listed[0].CreatedBy != "Grace" || listed[0].Content != "" || listed[0].Note == nil || *listed[0].Note != note || listed[0].Status != StatusSuperseded || listed[1].Version != 1 || listed[1].StationID != station || listed[1].CreatedBy != "Ada" || listed[1].Status != StatusOutdated || listed[1].Content != "" {
		t.Fatalf("%v %+v", err, listed)
	}
	if len(m.asked) != 2 || m.asked[0] != grace || m.asked[1] != userAda {
		t.Fatalf("asked %v", m.asked)
	}
	delete(m.names, grace)
	listed, err = svc.List(context.Background(), itemID)
	if err != nil || listed[0].CreatedBy != "" {
		t.Fatalf("name %v %+v", err, listed)
	}
	lookups := m.lookups
	empty, err := svc.List(context.Background(), emptyID)
	if err != nil || len(empty) != 0 || empty == nil || m.lookups != lookups {
		t.Fatalf("empty %v %#v lookups %d", err, empty, m.lookups)
	}
	lists := m.lists
	if _, err := svc.List(context.Background(), "missing"); !errors.Is(err, ErrItemNotFound) || m.lists != lists || m.lookups != lookups {
		t.Fatalf("missing item %v lists %d", err, m.lists)
	}
	got, err := svc.Get(context.Background(), itemID, strings.ToUpper(station), 1)
	if err != nil || got.Status != StatusOutdated || got.Content != "body" || got.StationID != station || got.CreatedBy != "Ada" || got.Note != nil {
		t.Fatalf("%v %+v", err, got)
	}
	if _, err := svc.Get(context.Background(), itemID, other, 1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other station %v", err)
	}
	if _, err := svc.Get(context.Background(), itemID, station, 7); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other item version %v", err)
	}
	if _, err := svc.Get(context.Background(), otherItem, station, 1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other item %v", err)
	}
	exists, gets, lookups := m.exists, m.gets, m.lookups
	cases := []struct {
		station string
		version int
		want    string
	}{
		{"inbox", 1, "stationId must be a station id"},
		{"", 1, "stationId must be a station id"},
		{"text", 1, "stationId must be a station id"},
		{station, 0, "version must be a positive integer"},
		{station, -1, "version must be a positive integer"},
		{station, maxVersion + 1, "version must be a positive integer"},
		{"inbox", 0, "stationId must be a station id"},
	}
	for _, tc := range cases {
		_, err := svc.Get(context.Background(), "missing", tc.station, tc.version)
		if invalidMessage(err) != tc.want || m.exists != exists || m.gets != gets || m.lookups != lookups {
			t.Fatalf("%+v %v exists %d gets %d", tc, err, m.exists, m.gets)
		}
	}
	if _, err := svc.Get(context.Background(), "missing", station, maxVersion); !errors.Is(err, ErrItemNotFound) || m.gets != gets {
		t.Fatalf("max %v gets %d", err, m.gets)
	}
	m.userErr = errors.New("accounts down")
	if _, err := svc.List(context.Background(), itemID); !errors.Is(err, m.userErr) {
		t.Fatal(err)
	}
	if _, err := svc.Get(context.Background(), itemID, station, 1); !errors.Is(err, m.userErr) {
		t.Fatal(err)
	}
	m.userErr = nil
	m.storeErr = errors.New("db down")
	if _, err := svc.List(context.Background(), itemID); !errors.Is(err, m.storeErr) {
		t.Fatal(err)
	}
	if _, err := svc.Get(context.Background(), itemID, station, 1); !errors.Is(err, m.storeErr) {
		t.Fatal(err)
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
	items          map[string]ItemState
	rows           []Record
	names          map[string]string
	userErr        error
	exists         int
	lookups        int
	submits        int
	lists          int
	gets           int
	asked          []string
	storeErr       error
	inspector      stations.Inspector
	inspectErr     error
	inspects       int
	inspected      string
	useLock        bool
	lockStation    *string
	statusAt       time.Time
	inspectCalls   int
	kept           []keptInspection
	bodies         []string
	failNamesAfter int
	line           []string
	stations       []stations.Station
	projectID      map[string]*string
	projectLine    map[string]*string
	lineErr        error
	claim          *claims.Row
	msgs           []conv
	agents         []stations.Agent
	agentsErr      error
}

type conv struct {
	ID, Kind, Role, Author string
	ReplyTo, Station       *string
}

type keptInspection struct {
	item, station, user string
	version             int
	active              bool
	rec                 InspectionRecord
}

func newMem() *mem {
	return &mem{items: map[string]ItemState{}, names: map[string]string{}, projectID: map[string]*string{}, projectLine: map[string]*string{}}
}

func (m *mem) add(id string, stationID *string, status string) {
	m.items[id] = ItemState{ID: id, StationID: stationID, Status: status}
}

func (m *mem) setStatus(id, status string) {
	st := m.items[id]
	st.Status = status
	m.items[id] = st
}

func (m *mem) ItemStation(_ context.Context, id string) (bool, *string, error) {
	if m.storeErr != nil {
		return false, nil, m.storeErr
	}
	st, ok := m.items[id]
	if !ok {
		return false, nil, nil
	}
	return true, st.StationID, nil
}

func (m *mem) ItemExists(_ context.Context, id string) (bool, error) {
	m.exists++
	if m.storeErr != nil {
		return false, m.storeErr
	}
	_, ok := m.items[id]
	return ok, nil
}

func (m *mem) List(_ context.Context, itemID string) ([]Record, error) {
	m.lists++
	if m.storeErr != nil {
		return nil, m.storeErr
	}
	out := make([]Record, 0)
	for _, row := range m.rows {
		if row.ItemID == itemID {
			row.Content = ""
			out = append(out, row)
		}
	}
	return out, nil
}

func (m *mem) Get(_ context.Context, itemID, stationID string, version int) (Record, error) {
	m.gets++
	if m.storeErr != nil {
		return Record{}, m.storeErr
	}
	for _, row := range m.rows {
		if row.ItemID == itemID && row.StationID == stationID && row.Version == version {
			return row, nil
		}
	}
	return Record{}, ErrNotFound
}

func (m *mem) ListInspections(_ context.Context, itemID, stationID string, version int) ([]InspectionRecord, error) {
	if m.storeErr != nil {
		return nil, m.storeErr
	}
	return m.active(itemID, stationID, version), nil
}

func (m *mem) Submit(_ context.Context, itemID string, sub Submission, build func(ItemState, int) (Record, error)) (Record, error) {
	m.submits++
	state, ok := m.items[itemID]
	if !ok {
		return Record{}, ErrItemNotFound
	}
	locked := state.StationID
	if m.useLock {
		locked = m.lockStation
	}
	if !sameStation(locked, sub.StationID) {
		return Record{}, ErrNotAccepting
	}
	state.StationID = locked
	taking := locked == nil && sub.Take != nil
	dest := state.StationID
	if taking {
		dest = sub.Take
	}
	latest := 0
	if dest != nil {
		for _, row := range m.rows {
			if row.ItemID == state.ID && row.StationID == *dest && row.Version > latest {
				latest = row.Version
			}
		}
	}
	rec, err := build(state, latest)
	if err != nil {
		return Record{}, err
	}
	if claims.BlocksSubmit(m.claim, claims.State{ID: state.ID, Status: state.Status, StationID: dest}, "builder", rec.UserID, rec.AgentID, time.Now()) {
		return Record{}, ErrAlreadyClaimed
	}
	for i := range m.rows {
		if m.rows[i].ItemID == rec.ItemID && m.rows[i].StationID == rec.StationID && m.rows[i].Status == StatusCurrent {
			m.rows[i].Status = StatusSuperseded
		}
	}
	m.rows = append(m.rows, rec)
	if taking {
		id := *dest
		state.StationID = &id
		for i := range m.msgs {
			if m.msgs[i].Station == nil {
				sid := id
				m.msgs[i].Station = &sid
			}
		}
	}
	m.claim = nil
	state.Status = sub.Status
	m.statusAt = rec.CreatedAt
	m.items[itemID] = state
	return rec, nil
}

func (m *mem) Line(context.Context) ([]string, error) {
	if m.lineErr != nil {
		return nil, m.lineErr
	}
	return append([]string(nil), m.line...), nil
}

func (m *mem) Stations(context.Context) ([]stations.Station, error) {
	if m.lineErr != nil {
		return nil, m.lineErr
	}
	if len(m.stations) > 0 {
		return append([]stations.Station(nil), m.stations...), nil
	}
	out := make([]stations.Station, len(m.line))
	for i, id := range m.line {
		out[i] = stations.Station{ID: id, Position: i + 1}
	}
	return out, nil
}

func (m *mem) ItemProject(_ context.Context, id string) (*string, *string, error) {
	return m.projectID[id], m.projectLine[id], nil
}

func (m *mem) Inspect(_ context.Context, itemID string, version int, build func(Locked) (Plan, error)) (Record, []InspectionRecord, error) {
	m.inspectCalls++
	if m.storeErr != nil {
		return Record{}, nil, m.storeErr
	}
	st, ok := m.items[itemID]
	if !ok {
		return Record{}, nil, ErrItemNotFound
	}
	locked := Locked{ID: st.ID, StationID: st.StationID, Status: st.Status}
	if st.StationID != nil {
		for i := range m.rows {
			row := m.rows[i]
			if row.ItemID == itemID && row.StationID == *st.StationID && row.Version == version {
				locked.Artifact = &row
				break
			}
		}
	}
	plan, err := build(locked)
	if err != nil {
		return Record{}, nil, err
	}
	if locked.Artifact == nil {
		return Record{}, nil, ErrNotFound
	}
	if locked.Artifact.ArtifactID == "" || locked.Artifact.ArtifactVersion < 1 {
		return Record{}, nil, ErrNotFound
	}
	if claims.BlocksInspect(m.claim, claims.State{ID: st.ID, Status: st.Status, StationID: st.StationID}, plan.UserID, plan.AgentID, time.Now()) {
		return Record{}, nil, ErrAlreadyClaimed
	}
	m.keep(plan)
	m.claim = nil
	if plan.NextStatus != "" {
		st.Status = plan.NextStatus
		m.statusAt = plan.At
		m.items[itemID] = st
	}
	return *locked.Artifact, m.active(plan.ItemID, plan.StationID, plan.Version), nil
}

func (m *mem) keep(plan Plan) {
	for i := range m.kept {
		if m.kept[i].active && m.kept[i].item == plan.ItemID && m.kept[i].station == plan.StationID && m.kept[i].version == plan.Version && m.kept[i].user == plan.UserID && sameAgentID(m.kept[i].rec.AgentID, plan.AgentID) {
			m.kept[i].active = false
		}
	}
	m.kept = append(m.kept, keptInspection{
		item: plan.ItemID, station: plan.StationID, user: plan.UserID, version: plan.Version, active: true,
		rec: InspectionRecord{UserID: plan.UserID, Kind: plan.Kind, Verdict: plan.Verdict, Findings: append([]Finding{}, plan.Findings...), Summary: plan.Summary, At: plan.At, AgentID: plan.AgentID, AgentName: plan.AgentName},
	})
	m.bodies = append(m.bodies, plan.Body)
}

func sameAgentID(a, b *string) bool {
	if a == nil || *a == "" {
		return b == nil || *b == ""
	}
	return b != nil && *a == *b
}

func (m *mem) active(itemID, stationID string, version int) []InspectionRecord {
	out := make([]InspectionRecord, 0)
	for _, row := range m.kept {
		if row.active && row.item == itemID && row.station == stationID && row.version == version {
			out = append(out, row.rec)
		}
	}
	return out
}

func (m *mem) Agents(context.Context) ([]stations.Agent, error) {
	if m.agentsErr != nil {
		return nil, m.agentsErr
	}
	return append([]stations.Agent(nil), m.agents...), nil
}

func (m *mem) Inspector(_ context.Context, id string) (stations.Inspector, error) {
	m.inspects++
	m.inspected = id
	if m.inspectErr != nil {
		return stations.Inspector{}, m.inspectErr
	}
	return m.inspector, nil
}

func sameStation(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func (m *mem) DisplayNames(_ context.Context, ids []string) (map[string]string, error) {
	m.lookups++
	m.asked = append([]string(nil), ids...)
	if m.userErr != nil {
		return nil, m.userErr
	}
	if m.failNamesAfter > 0 && m.lookups >= m.failNamesAfter {
		return nil, errors.New("accounts down")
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
