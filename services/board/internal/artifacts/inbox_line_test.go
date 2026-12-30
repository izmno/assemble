package artifacts

import (
	"context"
	"errors"
	"testing"

	"github.com/Izmno/assemble/services/board/internal/stations" // pragma: allowlist secret
)

const (
	buildStation   = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb1"
	groundLine     = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	projectGround  = "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
	emptyStartLine = "ffffffff-ffff-4fff-8fff-ffffffffffff"
)

func linedMem() *mem {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, nil, statusInProgress)
	m.line = []string{station, otherStation}
	m.stations = []stations.Station{
		{ID: station, LineID: "main", Position: 1},
		{ID: otherStation, LineID: "main", Position: 2},
		{ID: buildStation, LineID: groundLine, Position: 1},
	}
	pid, lid := projectGround, groundLine
	m.projectID[itemID] = &pid
	m.projectLine[itemID] = &lid
	return m
}

func TestBRD_INL_02_FirstSubmitGoesToStartStation(t *testing.T) {
	m := linedMem()
	svc := ready(m, m)
	svc.SetStations(m)
	got, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "draft"})
	st := m.items[itemID]
	if err != nil || got.Version != 1 || got.StationID != buildStation || st.StationID == nil || *st.StationID != buildStation {
		t.Fatalf("%v %+v item %+v", err, got, st)
	}
}

func TestBRD_INL_04_SubmitWithoutProjectUsesFirstLine(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, nil, statusInProgress)
	m.line = []string{station, otherStation}
	svc := ready(m, m)
	svc.SetStations(m)
	got, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "draft"})
	if err != nil || got.StationID != station {
		t.Fatalf("%v %+v", err, got)
	}
}

func TestBRD_INL_07_SubmitAfterStartChanges(t *testing.T) {
	m := linedMem()
	svc := ready(m, m)
	svc.SetStations(m)
	m.projectLine[itemID] = nil
	got, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "draft"})
	if err != nil || got.Version != 1 || got.StationID != station {
		t.Fatalf("%v %+v", err, got)
	}
}

func TestBRD_INL_10_SubmitEmptyStartLine(t *testing.T) {
	m := linedMem()
	empty := emptyStartLine
	m.projectLine[itemID] = &empty
	svc := ready(m, m)
	svc.SetStations(m)
	_, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "draft"})
	if !errors.Is(err, ErrNoStations) || m.items[itemID].StationID != nil || len(m.rows) != 0 {
		t.Fatalf("%v item %+v", err, m.items[itemID])
	}
}

func TestBRD_INL_11_ChosenStationUnchanged(t *testing.T) {
	m := linedMem()
	at := buildStation
	m.add(itemID, &at, statusInProgress)
	svc := ready(m, m)
	svc.SetStations(m)
	got, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "draft"})
	st := m.items[itemID]
	if err != nil || got.StationID != buildStation || st.StationID == nil || *st.StationID != buildStation {
		t.Fatalf("%v %+v item %+v", err, got, st)
	}
}
