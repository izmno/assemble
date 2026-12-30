package artifacts

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/board/internal/claims"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/review"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/stations" // pragma: allowlist secret
)

const otherStation = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"

func TestInboxSubmit(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		on           bool
	}{
		{"inspector off", statusAwaitingReview, false},
		{"inspector on", StatusInspecting, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newMem()
			m.names[userAda] = "Ada"
			m.add(itemID, nil, statusInProgress)
			m.line = []string{station, otherStation}
			m.inspector.Enabled = tc.on
			svc := ready(m, m)
			svc.SetStations(m)
			got, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "draft"})
			if err != nil || got.Version != 1 || got.StationID != station || got.Content != "draft" || got.Status != StatusCurrent {
				t.Fatalf("%v %+v", err, got)
			}
			st := m.items[itemID]
			if st.StationID == nil || *st.StationID != station || st.Status != tc.status || len(m.rows) != 1 {
				t.Fatalf("item %+v rows %d", st, len(m.rows))
			}
		})
	}
}

func TestInboxSubmitEntersFirstStationOfFirstLine(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, nil, statusInProgress)
	m.line = []string{station, otherStation}
	svc := ready(m, m)
	svc.SetStations(m)
	got, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "draft"})
	st := m.items[itemID]
	if err != nil || got.StationID != station || st.StationID == nil || *st.StationID != station {
		t.Fatalf("%v %+v item %+v", err, got, st)
	}
}

func TestInboxEmptyLine(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, nil, statusInProgress)
	m.msgs = []conv{{ID: "q", Kind: "question", Role: "human", Author: userAda}}
	svc := ready(m, m)
	svc.SetStations(m)
	_, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "draft"})
	if !errors.Is(err, ErrNoStations) || err.Error() != "the line has no stations" || m.items[itemID].StationID != nil || m.items[itemID].Status != statusInProgress || len(m.rows) != 0 || m.msgs[0].Station != nil {
		t.Fatalf("%v item %+v", err, m.items[itemID])
	}
}

func TestInboxClaimBlocksOtherSubmit(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.names["user-grace"] = "Grace"
	m.add(itemID, nil, statusInProgress)
	m.line = []string{station, otherStation}
	m.claim = &claims.Row{ItemID: itemID, StationID: station, Role: "builder", UserID: "user-grace", ExpiresAt: time.Now().Add(time.Hour)}
	svc := ready(m, m)
	svc.SetStations(m)
	_, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "draft"})
	if !errors.Is(err, ErrAlreadyClaimed) || m.items[itemID].StationID != nil || len(m.rows) != 0 || m.claim.UserID != "user-grace" {
		t.Fatalf("%v rows %d", err, len(m.rows))
	}
}

func TestInboxLineChanged(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, nil, statusInProgress)
	m.line = []string{otherStation, station}
	m.claim = &claims.Row{ItemID: itemID, StationID: station, Role: "builder", UserID: userAda, ExpiresAt: time.Now().Add(time.Hour)}
	svc := ready(m, m)
	svc.SetStations(m)
	got, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "draft"})
	if err != nil || got.Version != 1 || got.StationID != otherStation {
		t.Fatalf("%v %+v", err, got)
	}
	st := m.items[itemID]
	if st.StationID == nil || *st.StationID != otherStation || st.Status != statusAwaitingReview || m.claim != nil {
		t.Fatalf("item %+v claim %+v", st, m.claim)
	}
}

func TestInboxMessagesMove(t *testing.T) {
	q := "11111111-1111-4111-8111-111111111112"
	a := "11111111-1111-4111-8111-111111111113"
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, nil, statusInProgress)
	m.line = []string{station, otherStation}
	m.msgs = []conv{
		{ID: q, Kind: "question", Role: "human", Author: userAda},
		{ID: a, Kind: "answer", Role: "builder", Author: "user-grace", ReplyTo: &q},
	}
	svc := ready(m, m)
	svc.SetStations(m)
	if _, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "draft"}); err != nil {
		t.Fatal(err)
	}
	if len(m.msgs) != 2 || m.msgs[0].ID != q || m.msgs[1].ID != a || m.msgs[0].Role != "human" || m.msgs[1].Role != "builder" || m.msgs[0].Author != userAda || m.msgs[1].Author != "user-grace" {
		t.Fatalf("%+v", m.msgs)
	}
	if m.msgs[0].Station == nil || *m.msgs[0].Station != station || m.msgs[1].Station == nil || *m.msgs[1].Station != station || m.msgs[1].ReplyTo == nil || *m.msgs[1].ReplyTo != q {
		t.Fatalf("%+v", m.msgs)
	}
}

func TestInboxQuestionBlocksApproval(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, nil, statusInProgress)
	m.line = []string{station, otherStation}
	m.msgs = []conv{{ID: "11111111-1111-4111-8111-111111111112", Kind: "question", Role: "human", Author: userAda}}
	svc := ready(m, m)
	svc.SetStations(m)
	if _, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "draft"}); err != nil {
		t.Fatal(err)
	}
	_, err := review.New(approveMem{m}, m, gate{ids: m.line}).Decide(context.Background(), itemID, review.Input{UserID: userAda, Decision: review.DecisionApprove})
	if !errors.Is(err, review.ErrOpenQuestions) {
		t.Fatal(err)
	}
}

func TestStationItemBaseline(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.line = []string{station, otherStation}
	box := &claimBox{st: claims.State{ID: itemID, Status: statusInProgress}}
	jobs := claims.New(box, m, m)
	when := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	jobs.SetClock(func() time.Time { return when })
	at := otherStation
	box.st.StationID = &at
	got, err := jobs.Claim(context.Background(), itemID, claims.RoleBuilder, userAda, nil)
	if err != nil || got.By != "Ada" || got.Role != claims.RoleBuilder || !got.ExpiresAt.Equal(when.Add(claims.Lease)) || box.row == nil || box.row.StationID != otherStation || box.st.StationID == nil || *box.st.StationID != otherStation {
		t.Fatalf("%v %+v %+v", err, got, box.row)
	}
	m.add(itemID, &at, statusInProgress)
	art, err := ready(m, m).Create(context.Background(), itemID, Input{UserID: userAda, Content: "draft"})
	st := m.items[itemID]
	if err != nil || art.Version != 1 || art.StationID != otherStation || st.StationID == nil || *st.StationID != otherStation || st.Status != statusAwaitingReview {
		t.Fatalf("%v %+v item %+v", err, art, st)
	}
}

type claimBox struct {
	st  claims.State
	row *claims.Row
}

func (c *claimBox) Exists(context.Context, string) (bool, error) { return true, nil }

func (c *claimBox) Mutate(_ context.Context, _ string, apply func(claims.State, *claims.Row) (*claims.Row, error)) error {
	next, err := apply(c.st, c.row)
	if err != nil {
		return err
	}
	c.row = next
	return nil
}

func (c *claimBox) List(context.Context, []string) ([]claims.Row, error) {
	if c.row == nil {
		return nil, nil
	}
	return []claims.Row{*c.row}, nil
}

type approveMem struct{ m *mem }

func (a approveMem) GetItem(context.Context, string) (review.ItemRecord, error) {
	st := a.m.items[itemID]
	return review.ItemRecord{ID: itemID, UserID: userAda, Status: st.Status, StationID: st.StationID, Title: "Draft"}, nil
}

func (a approveMem) Decide(_ context.Context, id string, build func(review.State) (review.Plan, error)) (review.ItemRecord, error) {
	st := a.m.items[id]
	_, err := build(review.State{ID: id, Status: st.Status, StationID: st.StationID, CurrentVersion: 1, OpenQuestions: openAt(a.m, st.StationID)})
	return review.ItemRecord{ID: id, UserID: userAda, Status: st.Status, StationID: st.StationID}, err
}

func openAt(m *mem, stationID *string) int {
	if stationID == nil {
		return 0
	}
	n := 0
	for _, msg := range m.msgs {
		if msg.Kind != "question" || msg.Station == nil || *msg.Station != *stationID {
			continue
		}
		answered := false
		for _, other := range m.msgs {
			if other.ReplyTo != nil && *other.ReplyTo == msg.ID {
				answered = true
			}
		}
		if !answered {
			n++
		}
	}
	return n
}

type gate struct{ ids []string }

func (g gate) Line(context.Context) ([]string, error) { return g.ids, nil }

func (g gate) Stations(context.Context) ([]stations.Station, error) {
	out := make([]stations.Station, len(g.ids))
	for i, id := range g.ids {
		out[i] = stations.Station{ID: id, Position: i + 1}
	}
	return out, nil
}

func (g gate) SendBack(context.Context, string) (string, error) { return "any_earlier", nil }

func (g gate) Inspector(context.Context, string) (stations.Inspector, error) {
	return stations.Inspector{}, nil
}
