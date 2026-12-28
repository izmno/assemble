package artifacts

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/item"                         // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/claims"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/stations" // pragma: allowlist secret
)

const (
	proposalID   = "7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	specID       = "7a10bbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	proposalName = "Proposal writer"
	specName     = "Spec writer"
)

func TestSubmitNamedAgent(t *testing.T) {
	m := agentMem()
	svc := ready(m, m)
	svc.SetStations(m)
	name := "  proposal WRITER  "
	got, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "# Draft", Agent: &name})
	if err != nil || got.Agent == nil || got.Agent.ID != proposalID || got.Agent.Name != proposalName || got.CreatedBy != "Ada" {
		t.Fatalf("%v %+v", err, got)
	}
	if len(m.rows) != 1 || m.rows[0].AgentID == nil || *m.rows[0].AgentID != proposalID || m.rows[0].AgentName == nil || *m.rows[0].AgentName != proposalName {
		t.Fatalf("stored %+v", m.rows)
	}
}

func TestSubmitUnknownOrEmptyAgentStoresNothing(t *testing.T) {
	m := agentMem()
	svc := ready(m, m)
	svc.SetStations(m)
	docs := &stubDocs{}
	svc.SetDocs(docs)
	for _, name := range []string{"Ghost", "", "   "} {
		_, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "# Draft", Agent: &name})
		var inv *item.Invalid
		if !errors.As(err, &inv) || len(m.rows) != 0 || docs.calls != 0 || m.items[itemID].Status != statusInProgress {
			t.Fatalf("%q %v rows %d docs %d status %s", name, err, len(m.rows), docs.calls, m.items[itemID].Status)
		}
	}
}

func TestSubmitWithoutAgentIsNull(t *testing.T) {
	m := agentMem()
	svc := ready(m, m)
	svc.SetStations(m)
	first, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "v1"})
	if err != nil || first.Agent != nil {
		t.Fatalf("omitted %v %+v", err, first)
	}
	m.setStatus(itemID, statusChangesRequested)
	var none *string
	second, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "v2", Agent: none})
	if err != nil || second.Agent != nil {
		t.Fatalf("null %v %+v", err, second)
	}
	listed, err := svc.List(context.Background(), itemID)
	if err != nil || len(listed) != 2 || listed[0].Agent != nil || listed[1].Agent != nil {
		t.Fatalf("list %v %+v", err, listed)
	}
}

func TestSubmitAgentNameSurvivesRename(t *testing.T) {
	m := agentMem()
	svc := ready(m, m)
	svc.SetStations(m)
	name := proposalName
	if _, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "v1", Agent: &name}); err != nil {
		t.Fatal(err)
	}
	m.agents = []stations.Agent{{ID: proposalID, Name: "Spec writer"}}
	listed, err := svc.List(context.Background(), itemID)
	if err != nil || len(listed) != 1 || listed[0].Agent == nil || listed[0].Agent.Name != proposalName {
		t.Fatalf("list %v %+v", err, listed)
	}
	got, err := svc.Get(context.Background(), itemID, station, 1)
	if err != nil || got.Agent == nil || got.Agent.ID != proposalID || got.Agent.Name != proposalName {
		t.Fatalf("get %v %+v", err, got)
	}
}

func TestSubmitOtherNamedAgentIsClaimed(t *testing.T) {
	m := agentMem()
	svc := ready(m, m)
	svc.SetStations(m)
	agentA := proposalID
	agentAName := proposalName
	m.claim = &claims.Row{
		ItemID: itemID, StationID: station, Role: claims.RoleBuilder, UserID: userAda,
		AgentID: &agentA, AgentName: &agentAName, ExpiresAt: time.Now().Add(time.Hour),
	}
	other := specName
	_, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "# Draft", Agent: &other})
	if !errors.Is(err, ErrAlreadyClaimed) || len(m.rows) != 0 || m.claim == nil {
		t.Fatalf("%v rows %d claim %+v", err, len(m.rows), m.claim)
	}
}

func TestSubmitAgentlessAndAgentlessClaim(t *testing.T) {
	m := agentMem()
	svc := ready(m, m)
	svc.SetStations(m)
	agentA := proposalID
	agentAName := proposalName
	m.claim = &claims.Row{
		ItemID: itemID, StationID: station, Role: claims.RoleBuilder, UserID: userAda,
		AgentID: &agentA, AgentName: &agentAName, ExpiresAt: time.Now().Add(time.Hour),
	}
	got, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "# Draft"})
	if err != nil || got.Agent != nil || m.claim != nil {
		t.Fatalf("agentless %v %+v claim %+v", err, got, m.claim)
	}

	m = agentMem()
	svc = ready(m, m)
	svc.SetStations(m)
	m.claim = &claims.Row{
		ItemID: itemID, StationID: station, Role: claims.RoleBuilder, UserID: userAda,
		ExpiresAt: time.Now().Add(time.Hour),
	}
	named := proposalName
	got, err = svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "# Draft", Agent: &named})
	if err != nil || got.Agent == nil || got.Agent.Name != proposalName || m.claim != nil {
		t.Fatalf("named on agentless claim %v %+v claim %+v", err, got, m.claim)
	}
}

func TestSubmitSameNamedAgentKeepsSideEffects(t *testing.T) {
	m := agentMem()
	svc := ready(m, m)
	svc.SetStations(m)
	when := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	svc.SetClock(func() time.Time { return when })
	if _, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "v1"}); err != nil {
		t.Fatal(err)
	}
	m.setStatus(itemID, statusChangesRequested)
	agentA := proposalID
	agentAName := proposalName
	m.claim = &claims.Row{
		ItemID: itemID, StationID: station, Role: claims.RoleBuilder, UserID: userAda,
		AgentID: &agentA, AgentName: &agentAName, ExpiresAt: when.Add(time.Hour),
	}
	name := "proposal writer"
	got, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "v2", Agent: &name})
	if err != nil || got.Version != 2 || got.CreatedBy != "Ada" || got.Agent == nil || got.Agent.ID != proposalID || m.claim != nil || m.items[itemID].Status != statusAwaitingReview {
		t.Fatalf("%v %+v claim %+v status %s", err, got, m.claim, m.items[itemID].Status)
	}
}

func TestSubmitNamedAgentOnStoredContent(t *testing.T) {
	m := agentMem()
	docs := &stubDocs{}
	svc := New(m, m)
	svc.SetDocs(docs)
	svc.SetStations(m)
	name := proposalName
	got, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "  keep  ", Agent: &name})
	if err != nil || got.Agent == nil || got.Agent.Name != proposalName || docs.calls != 1 || docs.content != "  keep  " {
		t.Fatalf("%v %+v docs %+v", err, got, docs)
	}
	if len(m.rows) != 1 || m.rows[0].ArtifactID == "" || m.rows[0].AgentID == nil || *m.rows[0].AgentID != proposalID {
		t.Fatalf("%+v", m.rows)
	}
}

func TestSubmitOtherUserStillClaimed(t *testing.T) {
	m := agentMem()
	m.names["user-grace"] = "Grace"
	svc := ready(m, m)
	svc.SetStations(m)
	m.claim = &claims.Row{
		ItemID: itemID, StationID: station, Role: claims.RoleBuilder, UserID: userAda,
		ExpiresAt: time.Now().Add(time.Hour),
	}
	_, err := svc.Create(context.Background(), itemID, Input{UserID: "user-grace", Content: "# Draft"})
	if !errors.Is(err, ErrAlreadyClaimed) || len(m.rows) != 0 {
		t.Fatalf("%v rows %d", err, len(m.rows))
	}
}

func agentMem() *mem {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, &station, statusInProgress)
	m.agents = []stations.Agent{{ID: proposalID, Name: proposalName}, {ID: specID, Name: specName}}
	return m
}
