package claims

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/board/internal/stations" // pragma: allowlist secret
)

const (
	inlSpecID     = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1"
	inlProposalID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa2"
	inlBuildID    = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb1"
	inlGroundID   = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	inlProjectID  = "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
	inlEmptyID    = "ffffffff-ffff-4fff-8fff-ffffffffffff"
)

func linedRig() *rig {
	r := newRig("in_progress", nil, true, false, nil, false)
	r.l.ids = []string{inlSpecID, inlProposalID}
	r.l.stations = []stations.Station{
		{ID: inlSpecID, LineID: "main", Position: 1},
		{ID: inlProposalID, LineID: "main", Position: 2},
		{ID: inlBuildID, LineID: inlGroundID, Position: 1},
	}
	r.m.items[item] = State{ID: item, Status: "in_progress", ProjectID: strPtr(inlProjectID), ProjectLineID: strPtr(inlGroundID)}
	r.s.SetProjectLines(staticLines{inlGroundID: inlGroundID})
	return r
}

type staticLines map[string]string

func (s staticLines) LineIDs(_ context.Context, ids []string) (map[string]*string, error) {
	out := map[string]*string{}
	for _, id := range ids {
		if line, ok := s[id]; ok {
			v := line
			out[id] = &v
		}
	}
	return out, nil
}

func TestBRD_INL_03_ClaimRecordedForStartStation(t *testing.T) {
	r := linedRig()
	when := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	r.s.SetClock(func() time.Time { return when })
	got, err := r.s.Claim(context.Background(), item, RoleBuilder, ada, nil)
	if err != nil || got.Role != RoleBuilder || r.m.rows[item].StationID != inlBuildID || r.m.items[item].StationID != nil {
		t.Fatalf("%v %+v %+v", err, got, r.m.rows[item])
	}
}

func TestBRD_INL_07_ClaimEndsWhenStartChanges(t *testing.T) {
	r := linedRig()
	ctx := context.Background()
	if _, err := r.s.Claim(ctx, item, RoleBuilder, ada, nil); err != nil {
		t.Fatal(err)
	}
	r.m.items[item] = State{ID: item, Status: "in_progress", ProjectID: strPtr(inlProjectID)}
	got, err := r.s.Active(ctx, []State{r.m.items[item]})
	if err != nil || len(got) != 0 {
		t.Fatalf("active %v %+v", err, got)
	}
	next, err := r.s.Claim(ctx, item, RoleBuilder, grace, nil)
	if err != nil || next.By != "Grace" || r.m.rows[item].StationID != inlSpecID {
		t.Fatalf("%v %+v %+v", err, next, r.m.rows[item])
	}
}

func TestBRD_INL_08_ClaimShownAndReleasedOnOtherLine(t *testing.T) {
	r := linedRig()
	ctx := context.Background()
	if _, err := r.s.Claim(ctx, item, RoleBuilder, ada, nil); err != nil {
		t.Fatal(err)
	}
	got, err := r.s.Active(ctx, []State{r.m.items[item]})
	if err != nil || got[item].By != "Ada" || got[item].Role != RoleBuilder {
		t.Fatalf("shown %v %+v", err, got)
	}
	if err := r.s.Release(ctx, item, ada); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.m.rows[item]; ok {
		t.Fatal("still claimed")
	}
}

func TestBRD_INL_10_ClaimEmptyStartLine(t *testing.T) {
	r := linedRig()
	r.m.items[item] = State{ID: item, Status: "in_progress", ProjectID: strPtr(inlProjectID), ProjectLineID: strPtr(inlEmptyID)}
	_, err := r.s.Claim(context.Background(), item, RoleBuilder, ada, nil)
	if !errors.Is(err, ErrNoStations) || err.Error() != "the line has no stations" {
		t.Fatalf("%v", err)
	}
}

func TestBRD_INL_04_ClaimWithoutProjectUsesFirstLine(t *testing.T) {
	r := newRig("in_progress", nil, true, false, nil, false)
	r.l.ids = []string{inlSpecID, inlProposalID}
	got, err := r.s.Claim(context.Background(), item, RoleBuilder, ada, nil)
	if err != nil || r.m.rows[item].StationID != inlSpecID || got.Role != RoleBuilder {
		t.Fatalf("%v %+v %+v", err, got, r.m.rows[item])
	}
}
