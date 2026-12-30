package claims

import (
	"context"
	"testing"
	"time"
)

func TestClaimUsesItemStationOnLaterLine(t *testing.T) {
	later := "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
	r := newRig("in_progress", &later, true, false, nil, false)
	r.l.ids = []string{"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"}
	got, err := r.s.Claim(context.Background(), item, RoleBuilder, ada, nil)
	if err != nil || got.By != "Ada" || got.Role != RoleBuilder || r.m.rows[item].StationID != later {
		t.Fatalf("%v %+v %+v", err, got, r.m.rows[item])
	}
}

func TestInboxClaimStillUsesFirstLine(t *testing.T) {
	first := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	r := newRig("in_progress", nil, true, false, nil, false)
	r.l.ids = []string{first}
	when := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	r.s.SetClock(func() time.Time { return when })
	got, err := r.s.Claim(context.Background(), item, RoleBuilder, ada, nil)
	if err != nil || got.Role != RoleBuilder || r.m.rows[item].StationID != first || r.m.items[item].StationID != nil {
		t.Fatalf("%v %+v %+v", err, got, r.m.rows[item])
	}
}
