package claims

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/board/internal/stations" // pragma: allowlist secret
)

const (
	proposalID   = "7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	specID       = "7a10bbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	proposalName = "Proposal writer"
	specName     = "Spec writer"
)

func TestClaimNamedAgent(t *testing.T) {
	st := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	r := newRig("in_progress", &st, true, false, nil, false)
	r.l.agents = []stations.Agent{{ID: proposalID, Name: proposalName}, {ID: specID, Name: specName}}
	ctx := context.Background()
	name := "  proposal WRITER "
	got, err := r.s.Claim(ctx, item, RoleBuilder, ada, &name)
	if err != nil || got.Agent == nil || got.Agent.ID != proposalID || got.Agent.Name != proposalName || got.By != "Ada" {
		t.Fatalf("%v %+v", err, got)
	}
	if r.m.rows[item].AgentID == nil || *r.m.rows[item].AgentID != proposalID || r.m.rows[item].AgentName == nil || *r.m.rows[item].AgentName != proposalName {
		t.Fatalf("stored %+v", r.m.rows[item])
	}
	active, err := r.s.Active(ctx, []State{r.m.items[item]})
	if err != nil || active[item].Agent == nil || active[item].Agent.Name != proposalName {
		t.Fatalf("active %v %+v", err, active)
	}
}

func TestClaimUnknownOrEmptyAgentLeavesItemUnclaimed(t *testing.T) {
	st := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	r := newRig("in_progress", &st, true, false, nil, false)
	r.l.agents = []stations.Agent{{ID: proposalID, Name: proposalName}}
	ctx := context.Background()
	for _, name := range []string{"Unknown bot", "", "   "} {
		_, err := r.s.Claim(ctx, item, RoleBuilder, ada, &name)
		var inv *Invalid
		if !errors.As(err, &inv) {
			t.Fatalf("%q %v", name, err)
		}
		if _, ok := r.m.rows[item]; ok {
			t.Fatalf("%q stored a claim", name)
		}
	}
	held := "Proposal writer"
	if _, err := r.s.Claim(ctx, item, RoleBuilder, ada, &held); err != nil {
		t.Fatal(err)
	}
	before := r.m.rows[item]
	unknown := "Unknown bot"
	if _, err := r.s.Claim(ctx, item, RoleBuilder, ada, &unknown); err == nil {
		t.Fatal("unknown")
	}
	if r.m.rows[item] != before {
		t.Fatalf("modified %+v", r.m.rows[item])
	}
}

func TestClaimWithoutAgentIsNull(t *testing.T) {
	st := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	r := newRig("in_progress", &st, true, false, nil, false)
	ctx := context.Background()
	got, err := r.s.Claim(ctx, item, RoleBuilder, ada, nil)
	if err != nil || got.Agent != nil || !got.ExpiresAt.Equal(r.c.t.Add(Lease)) {
		t.Fatalf("%v %+v", err, got)
	}
	if err := r.s.Release(ctx, item, ada); err != nil {
		t.Fatal(err)
	}
	var none *string
	got, err = r.s.Claim(ctx, item, RoleBuilder, ada, none)
	if err != nil || got.Agent != nil {
		t.Fatalf("null %v %+v", err, got)
	}
}

func TestRenewRequiresSameUserAgentAndRole(t *testing.T) {
	st := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	r := newRig("in_progress", &st, true, false, nil, false)
	r.l.agents = []stations.Agent{{ID: proposalID, Name: proposalName}, {ID: specID, Name: specName}}
	ctx := context.Background()
	held := proposalName
	first, err := r.s.Claim(ctx, item, RoleBuilder, ada, &held)
	if err != nil {
		t.Fatal(err)
	}
	other := specName
	if _, err := r.s.Claim(ctx, item, RoleBuilder, ada, &other); !errors.Is(err, ErrAlreadyClaimed) {
		t.Fatal(err)
	}
	if _, err := r.s.Claim(ctx, item, RoleBuilder, ada, nil); !errors.Is(err, ErrAlreadyClaimed) {
		t.Fatal(err)
	}
	if _, err := r.s.Claim(ctx, item, RoleInspector, ada, &held); !errors.Is(err, ErrAlreadyClaimed) {
		t.Fatal(err)
	}
	r.c.t = r.c.t.Add(10 * time.Minute)
	renewed, err := r.s.Claim(ctx, item, RoleBuilder, ada, &held)
	if err != nil || !renewed.ExpiresAt.Equal(first.ExpiresAt.Add(10*time.Minute)) || renewed.Agent == nil || renewed.Agent.ID != proposalID {
		t.Fatalf("%v %+v", err, renewed)
	}
	if err := r.s.Release(ctx, item, ada); err != nil {
		t.Fatal(err)
	}
	plain, err := r.s.Claim(ctx, item, RoleBuilder, ada, nil)
	if err != nil || plain.Agent != nil {
		t.Fatal(err)
	}
	if _, err := r.s.Claim(ctx, item, RoleBuilder, ada, &held); !errors.Is(err, ErrAlreadyClaimed) {
		t.Fatal(err)
	}
}

func TestSameUserSameAgentOppositeRole(t *testing.T) {
	st := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	r := newRig("inspecting", &st, true, false, nil, false)
	r.l.agents = []stations.Agent{{ID: proposalID, Name: proposalName}}
	ctx := context.Background()
	held := proposalName
	if _, err := r.s.Claim(ctx, item, RoleInspector, ada, &held); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.Claim(ctx, item, RoleBuilder, ada, &held); !errors.Is(err, ErrAlreadyClaimed) {
		t.Fatal(err)
	}
	r.m.items[item] = State{ID: item, Status: "in_progress", StationID: &st}
	r.m.rows[item] = Row{
		ItemID: item, StationID: st, Role: RoleInspector, UserID: ada,
		AgentID: strPtr(proposalID), AgentName: strPtr(proposalName),
		ExpiresAt: r.c.t.Add(Lease),
	}
	got, err := r.s.Claim(ctx, item, RoleBuilder, ada, &held)
	if err != nil || got.Role != RoleBuilder || got.Agent == nil || got.Agent.ID != proposalID {
		t.Fatalf("inactive inspector claim %v %+v", err, got)
	}
}

func TestClaimKeepsNameFromClaimTime(t *testing.T) {
	st := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	r := newRig("in_progress", &st, true, false, nil, false)
	r.l.agents = []stations.Agent{{ID: proposalID, Name: proposalName}}
	ctx := context.Background()
	held := proposalName
	if _, err := r.s.Claim(ctx, item, RoleBuilder, ada, &held); err != nil {
		t.Fatal(err)
	}
	r.l.agents = []stations.Agent{{ID: proposalID, Name: "CP author"}}
	got, err := r.s.Active(ctx, []State{r.m.items[item]})
	if err != nil || got[item].Agent == nil || got[item].Agent.Name != proposalName || got[item].Agent.ID != proposalID {
		t.Fatalf("%v %+v", err, got)
	}
	r.l.agents = nil
	got, err = r.s.Active(ctx, []State{r.m.items[item]})
	if err != nil || got[item].Agent == nil || got[item].Agent.Name != proposalName {
		t.Fatalf("removed %v %+v", err, got)
	}
	r.c.t = r.c.t.Add(5 * time.Minute)
	r.l.agents = []stations.Agent{{ID: proposalID, Name: "CP author"}}
	renamed := "CP author"
	renewed, err := r.s.Claim(ctx, item, RoleBuilder, ada, &renamed)
	if err != nil || renewed.Agent == nil || renewed.Agent.Name != proposalName {
		t.Fatalf("renew keeps snapshot %v %+v", err, renewed)
	}
}

func TestReleaseNamedAgentClaim(t *testing.T) {
	st := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	r := newRig("in_progress", &st, true, false, nil, false)
	r.l.agents = []stations.Agent{{ID: proposalID, Name: proposalName}}
	ctx := context.Background()
	held := proposalName
	if _, err := r.s.Claim(ctx, item, RoleBuilder, ada, &held); err != nil {
		t.Fatal(err)
	}
	if err := r.s.Release(ctx, item, grace); !errors.Is(err, ErrAlreadyClaimed) {
		t.Fatal(err)
	}
	if err := r.s.Release(ctx, item, ada); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.m.rows[item]; ok {
		t.Fatal("still claimed")
	}
}

func TestStationsUnavailableDuringAgentLookup(t *testing.T) {
	st := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	r := newRig("in_progress", &st, true, false, nil, false)
	r.l.agentsErr = errors.New("stations down")
	ctx := context.Background()
	held := proposalName
	if _, err := r.s.Claim(ctx, item, RoleBuilder, ada, &held); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if _, ok := r.m.rows[item]; ok {
		t.Fatal("stored")
	}
	plain, err := r.s.Claim(ctx, item, RoleBuilder, ada, nil)
	if err != nil || plain.Agent != nil {
		t.Fatalf("omit skips lookup %v %+v", err, plain)
	}
	none := newRig("in_progress", &st, true, false, nil, true)
	if _, err := none.s.Claim(ctx, item, RoleBuilder, ada, &held); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
}

func TestPreexistingClaimHasNullAgent(t *testing.T) {
	st := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	r := newRig("in_progress", &st, true, false, nil, false)
	r.m.rows[item] = Row{ItemID: item, StationID: st, Role: RoleBuilder, UserID: ada, ExpiresAt: r.c.t.Add(Lease)}
	got, err := r.s.Active(context.Background(), []State{r.m.items[item]})
	if err != nil || got[item].Agent != nil || got[item].By != "Ada" {
		t.Fatalf("%v %+v", err, got)
	}
}

func TestNamedAgentLookupSkippedWhenOmitted(t *testing.T) {
	st := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	r := newRig("in_progress", &st, true, false, nil, false)
	r.l.agentsErr = errors.New("should not be called")
	if _, err := r.s.Claim(context.Background(), item, RoleBuilder, ada, nil); err != nil {
		t.Fatal(err)
	}
}

func strPtr(s string) *string { return &s }
