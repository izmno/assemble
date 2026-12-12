package messages

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

const (
	userAda = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	userBob = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	itemID  = "11111111-1111-4111-8111-111111111111"
	otherID = "33333333-3333-4333-8333-333333333333"
)

func TestCreateRejectsFields(t *testing.T) {
	m := newMem()
	m.add(itemID, nil)
	svc := newSvc(m)
	reply := ptr("22222222-2222-4222-8222-222222222222")
	cases := []struct {
		name string
		in   Input
		want string
	}{
		{"kind", Input{Kind: "note", Role: "nope", CreatedBy: "nope", Body: ""}, "kind must be"},
		{"role", Input{Kind: KindComment, Role: "guest", CreatedBy: userAda, Body: "Hi"}, "role must be"},
		{"body", Input{Kind: KindComment, Role: RoleHuman, CreatedBy: "nope", Body: " \t "}, "body is required"},
		{"long", Input{Kind: KindQuestion, Role: RoleInspector, CreatedBy: userAda, Body: strings.Repeat("á", maxBodyRunes+1)}, "at most 10000"},
		{"user", Input{Kind: KindAnswer, Role: RoleBuilder, CreatedBy: "ada", Body: "Hi"}, "createdBy must be"},
		{"user before reply", Input{Kind: KindAnswer, Role: RoleHuman, CreatedBy: "0123456789abcdef0123456789abcdef", Body: "Hi"}, "createdBy must be"},
		{"comment reply", Input{Kind: KindComment, Role: RoleHuman, CreatedBy: userAda, Body: "Hi", ReplyTo: reply}, "only allowed"},
		{"question reply", Input{Kind: KindQuestion, Role: RoleHuman, CreatedBy: userAda, Body: "Hi", ReplyTo: reply}, "only allowed"},
		{"answer missing", Input{Kind: KindAnswer, Role: RoleHuman, CreatedBy: userAda, Body: "Hi"}, "replyTo is required"},
		{"answer bad", Input{Kind: KindAnswer, Role: RoleHuman, CreatedBy: userAda, Body: "Hi", ReplyTo: ptr("not-a-uuid")}, "question id"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.Create(context.Background(), itemID, tc.in)
			if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("%v", err)
			}
			if m.placements != 0 || len(m.rows) != 0 {
				t.Fatalf("stored %d placements %d", len(m.rows), m.placements)
			}
		})
	}
}

func TestCreateChecksInOrder(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	svc := newSvc(m)
	comment := Input{Kind: KindComment, Role: RoleHuman, CreatedBy: userAda, Body: "Hi"}
	if _, err := svc.Create(context.Background(), itemID, comment); !errors.Is(err, ErrNotFound) || m.lookups != 0 {
		t.Fatalf("missing item %v lookups %d", err, m.lookups)
	}
	m.add(itemID, nil)
	unknown := Input{Kind: KindAnswer, Role: RoleHuman, CreatedBy: userBob, Body: "Hi", ReplyTo: ptr("22222222-2222-4222-8222-222222222222")}
	if _, err := svc.Create(context.Background(), itemID, unknown); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "unknown user") || m.gets != 0 {
		t.Fatalf("unknown %v gets %d", err, m.gets)
	}
	m.userErr = errors.New("accounts down")
	if _, err := svc.Create(context.Background(), itemID, comment); !errors.Is(err, m.userErr) || len(m.rows) != 0 {
		t.Fatalf("users %v rows %d", err, len(m.rows))
	}
	m.userErr = nil

	got, err := svc.Create(context.Background(), itemID, comment)
	if err != nil {
		t.Fatal(err)
	}
	answer := Input{Kind: KindAnswer, Role: RoleBuilder, CreatedBy: userAda, Body: "Because", ReplyTo: ptr(got.ID)}
	if _, err := svc.Create(context.Background(), itemID, answer); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "question on this item") {
		t.Fatal(err)
	}
	missing := answer
	missing.ReplyTo = ptr("22222222-2222-4222-8222-222222222222")
	if _, err := svc.Create(context.Background(), itemID, missing); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	m.add(otherID, nil)
	otherQ, err := svc.Create(context.Background(), otherID, Input{Kind: KindQuestion, Role: RoleHuman, CreatedBy: userAda, Body: "There?"})
	if err != nil {
		t.Fatal(err)
	}
	answer.ReplyTo = ptr(otherQ.ID)
	if _, err := svc.Create(context.Background(), itemID, answer); !errors.Is(err, ErrInvalid) || len(m.rows) != 2 {
		t.Fatalf("%v rows %d", err, len(m.rows))
	}
}

func TestConversationFollowsStation(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.names[userBob] = "Grace"
	stationA := "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	stationB := "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
	m.add(itemID, &stationA)
	svc := newSvc(m)
	when := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	m.now = when

	q, err := svc.Create(context.Background(), strings.ToUpper(itemID), Input{
		Kind: KindQuestion, Role: RoleHuman, CreatedBy: strings.ToUpper(userAda), Body: "  Ship it?  ",
	})
	if err != nil {
		t.Fatal(err)
	}
	if q.ItemID != itemID || q.StationID == nil || *q.StationID != stationA || q.Body != "Ship it?" || q.CreatedBy != userAda || q.Author != "Ada" || q.ReplyTo != nil || q.Resolved || !q.CreatedAt.Equal(when) {
		t.Fatalf("%+v", q)
	}
	m.set(itemID, &stationB)
	ans, err := svc.Create(context.Background(), itemID, Input{
		Kind: KindAnswer, Role: RoleBuilder, CreatedBy: userBob, Body: "Yes", ReplyTo: ptr(strings.ToUpper(q.ID)),
	})
	if err != nil {
		t.Fatal(err)
	}
	if ans.StationID == nil || *ans.StationID != stationA || ans.ReplyTo == nil || *ans.ReplyTo != q.ID || ans.Resolved {
		t.Fatalf("%+v", ans)
	}
	again, err := svc.Create(context.Background(), itemID, Input{
		Kind: KindAnswer, Role: RoleInspector, CreatedBy: userAda, Body: "Agreed", ReplyTo: &q.ID,
	})
	if err != nil || again.StationID == nil || *again.StationID != stationA {
		t.Fatalf("%v %+v", err, again)
	}
	comment, err := svc.Create(context.Background(), itemID, Input{
		Kind: KindComment, Role: RoleHuman, CreatedBy: userAda, Body: "  👍  ", ReplyTo: nil,
	})
	if err != nil || comment.StationID == nil || *comment.StationID != stationB || comment.Body != "👍" {
		t.Fatalf("%v %+v", err, comment)
	}

	m.set(itemID, nil)
	open, err := svc.Create(context.Background(), itemID, Input{Kind: KindQuestion, Role: RoleHuman, CreatedBy: userAda, Body: "Inbox?"})
	if err != nil || open.StationID != nil {
		t.Fatalf("%v %+v", err, open)
	}
	m.set(itemID, &stationB)
	inboxAns, err := svc.Create(context.Background(), itemID, Input{
		Kind: KindAnswer, Role: RoleBuilder, CreatedBy: userBob, Body: "Still here", ReplyTo: &open.ID,
	})
	if err != nil || inboxAns.StationID != nil {
		t.Fatalf("%v %+v", err, inboxAns)
	}

	inbox := "inbox"
	got, err := svc.List(context.Background(), itemID, &inbox)
	if err != nil || len(got) != 2 || got[0].ID != open.ID || !got[0].Resolved || got[1].ID != inboxAns.ID || got[1].Resolved || got[1].Author != "Grace" {
		t.Fatalf("%v %+v", err, got)
	}
	upper := strings.ToUpper(stationA)
	got, err = svc.List(context.Background(), itemID, &upper)
	if err != nil || len(got) != 3 || got[0].ID != q.ID || !got[0].Resolved || got[1].ID != ans.ID || got[2].ID != again.ID || got[1].Resolved || got[2].Resolved {
		t.Fatalf("%v %+v", err, got)
	}
	got, err = svc.List(context.Background(), itemID, nil)
	if err != nil || len(got) != 1 || got[0].ID != comment.ID || got[0].Resolved {
		t.Fatalf("current %v %+v", err, got)
	}
	m.names[userAda] = "Ada King"
	delete(m.names, userBob)
	got, err = svc.List(context.Background(), itemID, &upper)
	if err != nil || got[0].Author != "Ada King" || got[1].Author != "" {
		t.Fatalf("%v %+v", err, got)
	}
	m.userErr = errors.New("accounts down")
	if _, err := svc.List(context.Background(), itemID, nil); !errors.Is(err, m.userErr) {
		t.Fatal(err)
	}
}

func TestListStation(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	svc := newSvc(m)
	bad := []string{"", "Inbox", "first", "0123456789abcdef0123456789abcdef", "urn:uuid:" + userAda}
	for _, raw := range bad {
		_, err := svc.List(context.Background(), "missing", &raw)
		if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "stationId must be a station id or inbox") || m.placements != 0 {
			t.Fatalf("%q %v placements %d", raw, err, m.placements)
		}
	}
	inbox := "inbox"
	if _, err := svc.List(context.Background(), "missing", &inbox); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := svc.List(context.Background(), "missing", nil); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	m.add(itemID, nil)
	got, err := svc.List(context.Background(), itemID, nil)
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("%v %#v", err, got)
	}
	long := strings.Repeat("á", maxBodyRunes)
	msg, err := svc.Create(context.Background(), itemID, Input{Kind: KindComment, Role: RoleHuman, CreatedBy: userAda, Body: long})
	if err != nil || msg.Body != long {
		t.Fatalf("%v len %d", err, utfLen(msg.Body))
	}
}

func TestResolvedOnlyForAnsweredQuestions(t *testing.T) {
	author := "Ada"
	if toMessage(Record{Kind: KindComment, HasReply: true}, author).Resolved {
		t.Fatal("comment")
	}
	if !toMessage(Record{Kind: KindQuestion, HasReply: true}, author).Resolved {
		t.Fatal("answered")
	}
	if toMessage(Record{Kind: KindQuestion}, author).Resolved || toMessage(Record{Kind: KindAnswer, HasReply: true}, author).Resolved {
		t.Fatal("open or answer")
	}
}

func utfLen(s string) int { return len([]rune(s)) }

func ptr(s string) *string { return &s }

func newSvc(m *mem) *Service {
	svc := New(m, m)
	var n int
	svc.now = func() time.Time { return m.now }
	svc.ids = func() string {
		n++
		return fmt.Sprintf("00000000-0000-4000-8000-%012d", n)
	}
	return svc
}

type placed struct{ station *string }

type mem struct {
	items      map[string]placed
	rows       []Record
	names      map[string]string
	now        time.Time
	userErr    error
	placements int
	lookups    int
	gets       int
}

func newMem() *mem {
	return &mem{items: map[string]placed{}, names: map[string]string{}, now: time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)}
}

func (m *mem) add(id string, station *string) { m.items[id] = placed{station: station} }

func (m *mem) set(id string, station *string) { m.items[id] = placed{station: cloneString(station)} }

func (m *mem) GetItemPlacement(_ context.Context, id string) (Placement, error) {
	m.placements++
	for stored, p := range m.items {
		if strings.EqualFold(stored, id) {
			return Placement{ID: stored, StationID: p.station}, nil
		}
	}
	return Placement{}, sql.ErrNoRows
}

func (m *mem) Get(_ context.Context, id string) (Record, error) {
	m.gets++
	for _, rec := range m.rows {
		if rec.ID == id {
			rec.HasReply = m.hasReply(id)
			return rec, nil
		}
	}
	return Record{}, sql.ErrNoRows
}

func (m *mem) Insert(_ context.Context, rec Record) error {
	m.rows = append(m.rows, rec)
	return nil
}

func (m *mem) ListInbox(_ context.Context, itemID string) ([]Record, error) {
	return m.list(itemID, true, ""), nil
}

func (m *mem) ListStation(_ context.Context, itemID, stationID string) ([]Record, error) {
	return m.list(itemID, false, stationID), nil
}

func (m *mem) list(itemID string, inbox bool, stationID string) []Record {
	out := make([]Record, 0)
	for _, rec := range m.rows {
		if rec.ItemID != itemID {
			continue
		}
		if inbox && rec.StationID != nil {
			continue
		}
		if !inbox && (rec.StationID == nil || *rec.StationID != stationID) {
			continue
		}
		rec.HasReply = m.hasReply(rec.ID)
		out = append(out, rec)
	}
	return out
}

func (m *mem) hasReply(id string) bool {
	for _, rec := range m.rows {
		if rec.ReplyTo != nil && *rec.ReplyTo == id {
			return true
		}
	}
	return false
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
