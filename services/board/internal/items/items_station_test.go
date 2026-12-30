package items

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/item" // pragma: allowlist secret
)

var (
	stationS1 = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	stationS2 = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	stationR  = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
)

func TestCreateAtStation(t *testing.T) {
	store := newMem()
	store.setUser("user-ada", "Ada Lovelace")
	line := &stationList{ids: []string{stationS1, stationS2}}
	svc := New(store, store.users)
	svc.SetStations(line)
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	svc.SetClock(func() time.Time { return now })

	got, err := svc.Create(context.Background(), "user-ada", item.Input{Title: "T"}, &stationS2)
	if err != nil || got.Title != "T" || got.CreatedBy != "Ada Lovelace" || got.StationID == nil || *got.StationID != stationS2 || got.Status != StatusInProgress || !got.StatusChangedAt.Equal(got.CreatedAt) || line.calls != 1 {
		t.Fatalf("%v %+v calls %d", err, got, line.calls)
	}
	same, err := svc.Create(context.Background(), "user-ada", item.Input{Title: "Same"}, &stationS2)
	if err != nil || same.StationID == nil || *same.StationID != stationS2 || !same.CreatedAt.Equal(got.CreatedAt) || line.calls != 2 {
		t.Fatalf("same %v %+v calls %d", err, same, line.calls)
	}
	svc.SetClock(func() time.Time { return now.Add(time.Minute) })
	later, err := svc.Create(context.Background(), "user-ada", item.Input{Title: "Later"}, &stationS2)
	if err != nil || later.StationID == nil || *later.StationID != stationS2 || !later.CreatedAt.After(got.CreatedAt) || !later.StatusChangedAt.Equal(later.CreatedAt) || line.calls != 3 {
		t.Fatalf("later %v %+v calls %d", err, later, line.calls)
	}
	atFirst, err := svc.Create(context.Background(), "user-ada", item.Input{Title: "First"}, &stationS1)
	if err != nil || atFirst.StationID == nil || *atFirst.StationID != stationS1 || atFirst.Status != StatusInProgress || line.calls != 4 {
		t.Fatalf("%v %+v calls %d", err, atFirst, line.calls)
	}
	placed, err := svc.List(context.Background(), Filter{StationID: stationS2})
	if err != nil || len(placed) != 3 || placed[0].Title != "Later" || placed[1].Title != "Same" || placed[2].Title != "T" {
		t.Fatalf("placed %v %+v", err, placed)
	}
	inbox, err := svc.List(context.Background(), Filter{Inbox: true})
	if err != nil || len(inbox) != 0 {
		t.Fatalf("inbox %v %+v", err, inbox)
	}
}

func TestCreateAtStationOnLaterLine(t *testing.T) {
	store := newMem()
	store.setUser("user-ada", "Ada Lovelace")
	build := "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
	line := &stationList{ids: []string{stationS1, stationS2, build}}
	svc := New(store, store.users)
	svc.SetStations(line)

	got, err := svc.Create(context.Background(), "user-ada", item.Input{Title: "Groundwork"}, &build)
	if err != nil || got.StationID == nil || *got.StationID != build || got.Status != StatusInProgress {
		t.Fatalf("%v %+v", err, got)
	}
}

func TestCreateWithoutStationStaysInInbox(t *testing.T) {
	store := newMem()
	store.setUser("user-ada", "Ada")
	line := &stationList{ids: []string{stationS1, stationS2}, err: errors.New("stations down")}
	svc := New(store, store.users)
	svc.SetStations(line)

	got, err := svc.Create(context.Background(), "user-ada", item.Input{Title: "T"})
	if err != nil || got.StationID != nil || got.Status != StatusInProgress || line.calls != 0 {
		t.Fatalf("%v %+v calls %d", err, got, line.calls)
	}
	got, err = svc.Create(context.Background(), "user-ada", item.Input{Title: "Also"}, nil)
	if err != nil || got.StationID != nil || line.calls != 0 {
		t.Fatalf("nil %v %+v calls %d", err, got, line.calls)
	}
}

func TestCreateStationIDShape(t *testing.T) {
	store := newMem()
	store.setUser("user-ada", "Ada")
	lineID := strings.ToUpper(stationS2)
	line := &stationList{ids: []string{stationS1, lineID}}
	svc := New(store, store.users)
	svc.SetStations(line)

	raw := strings.ToLower(lineID)
	got, err := svc.Create(context.Background(), "user-ada", item.Input{Title: "T"}, &raw)
	if err != nil || got.StationID == nil || *got.StationID != lineID || line.calls != 1 {
		t.Fatalf("%v %+v calls %d", err, got, line.calls)
	}
	missing := strings.ToUpper(stationR)
	_, err = svc.Create(context.Background(), "user-ada", item.Input{Title: "No"}, &missing)
	var invalid *item.Invalid
	if !errors.As(err, &invalid) || invalid.Message != "stationId must be a station on the line" || line.calls != 2 {
		t.Fatalf("missing %v calls %d", err, line.calls)
	}
	calls := line.calls
	for _, bad := range []string{"", "inbox", "not-a-uuid", "urn:uuid:" + stationS1} {
		_, err = svc.Create(context.Background(), "user-ada", item.Input{Title: "T"}, &bad)
		if !errors.As(err, &invalid) || invalid.Message != "stationId must be a station id" || line.calls != calls {
			t.Fatalf("%q %v calls %d", bad, err, line.calls)
		}
	}
	listed, err := svc.List(context.Background(), Filter{})
	if err != nil || len(listed) != 1 || listed[0].StationID == nil || *listed[0].StationID != lineID {
		t.Fatalf("stored %v %+v", err, listed)
	}
}

func TestCreateRejectsStationOffTheLine(t *testing.T) {
	store := newMem()
	store.setUser("user-ada", "Ada")
	line := &stationList{ids: []string{stationS1, stationS2}}
	svc := New(store, store.users)
	svc.SetStations(line)
	removed := stationR

	_, err := svc.Create(context.Background(), "user-ada", item.Input{Title: "T"}, &removed)
	var invalid *item.Invalid
	if !errors.As(err, &invalid) || invalid.Message != "stationId must be a station on the line" || line.calls != 1 {
		t.Fatalf("%v calls %d", err, line.calls)
	}
	listed, err := svc.List(context.Background(), Filter{})
	if err != nil || len(listed) != 0 {
		t.Fatalf("stored %v %+v", err, listed)
	}

	line.ids = nil
	_, err = svc.Create(context.Background(), "user-ada", item.Input{Title: "T"}, &stationS1)
	if !errors.As(err, &invalid) || invalid.Message != "stationId must be a station on the line" {
		t.Fatal(err)
	}
	calls := line.calls
	if _, err := svc.Create(context.Background(), "user-ada", item.Input{Title: "  "}, &stationS1); !errors.Is(err, item.ErrInvalid) || line.calls != calls {
		t.Fatalf("title %v calls %d", err, line.calls)
	}
	listed, err = svc.List(context.Background(), Filter{})
	if err != nil || len(listed) != 0 {
		t.Fatalf("still stored %v %+v", err, listed)
	}
}

func TestCreateAtStationNeedsTheLine(t *testing.T) {
	store := newMem()
	store.setUser("user-ada", "Ada")
	svc := New(store, store.users)

	_, err := svc.Create(context.Background(), "user-ada", item.Input{Title: "T"}, &stationS1)
	var invalid *item.Invalid
	if err == nil || err.Error() != "stations client is not configured" || errors.As(err, &invalid) {
		t.Fatal(err)
	}
	listed, err := svc.List(context.Background(), Filter{})
	if err != nil || len(listed) != 0 {
		t.Fatalf("stored %v %+v", err, listed)
	}

	line := &stationList{ids: []string{stationS1}, err: errors.New("stations down")}
	svc.SetStations(line)
	_, err = svc.Create(context.Background(), "user-ada", item.Input{Title: "T"}, &stationS1)
	if err == nil || err.Error() != "stations down" || line.calls != 1 {
		t.Fatalf("%v calls %d", err, line.calls)
	}
	listed, err = svc.List(context.Background(), Filter{})
	if err != nil || len(listed) != 0 {
		t.Fatalf("stored after down %v %+v", err, listed)
	}
	got, err := svc.Create(context.Background(), "user-ada", item.Input{Title: "Inbox"})
	if err != nil || got.StationID != nil || line.calls != 1 {
		t.Fatalf("inbox %v %+v calls %d", err, got, line.calls)
	}
}

type stationList struct {
	ids   []string
	err   error
	calls int
}

func (s *stationList) Line(context.Context) ([]string, error) {
	s.calls++
	if s.err != nil {
		return nil, s.err
	}
	return append([]string(nil), s.ids...), nil
}
