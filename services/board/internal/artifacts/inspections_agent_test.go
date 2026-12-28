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
	sizeID     = "51d0aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	factID     = "c3f8bbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	sizeName   = "Size checker"
	factName   = "Fact checker"
	lengthName = "Length checker"
)

func TestInspectNamedAgentsKeepOwnRows(t *testing.T) {
	m, svc := inspectAgentReady(t)
	size := "  size CHECKER  "
	first, err := svc.Inspect(context.Background(), itemID, 1, InspectionInput{UserID: userAda, Kind: KindAgent, Verdict: VerdictPass, Agent: &size})
	if err != nil || len(first.Inspections) != 1 || first.Inspections[0].Agent == nil || first.Inspections[0].Agent.ID != sizeID || first.Inspections[0].Agent.Name != sizeName || first.Inspections[0].By != "Ada" {
		t.Fatalf("first %v %+v", err, first)
	}
	fact := factName
	second, err := svc.Inspect(context.Background(), itemID, 1, InspectionInput{UserID: userAda, Kind: KindAgent, Verdict: VerdictPass, Agent: &fact})
	if err != nil || len(second.Inspections) != 2 || second.Inspections[0].Agent == nil || second.Inspections[0].Agent.ID != sizeID || second.Inspections[1].Agent == nil || second.Inspections[1].Agent.ID != factID {
		t.Fatalf("second %v %+v", err, second)
	}
	if m.items[itemID].Status != statusAwaitingReview {
		t.Fatalf("status %s", m.items[itemID].Status)
	}
}

func TestInspectSameAgentReplacesAfterRename(t *testing.T) {
	m, svc := inspectAgentReady(t)
	size, fact := sizeName, factName
	if _, err := svc.Inspect(context.Background(), itemID, 1, InspectionInput{UserID: userAda, Kind: KindAgent, Verdict: VerdictFindings, Findings: []Finding{{Text: "gap", Severity: SeverityMajor}}, Agent: &size}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Inspect(context.Background(), itemID, 1, InspectionInput{UserID: userAda, Kind: KindAgent, Verdict: VerdictPass, Agent: &fact}); err != nil {
		t.Fatal(err)
	}
	m.agents = []stations.Agent{{ID: sizeID, Name: lengthName}, {ID: factID, Name: factName}}
	renamed := "length checker"
	got, err := svc.Inspect(context.Background(), itemID, 1, InspectionInput{UserID: userAda, Kind: KindAgent, Verdict: VerdictPass, Agent: &renamed})
	if err != nil || len(got.Inspections) != 2 {
		t.Fatalf("%v %+v", err, got)
	}
	var sizeRow, factRow *Inspection
	for i := range got.Inspections {
		switch got.Inspections[i].Agent.ID {
		case sizeID:
			sizeRow = &got.Inspections[i]
		case factID:
			factRow = &got.Inspections[i]
		}
	}
	if sizeRow == nil || sizeRow.Agent.Name != lengthName || sizeRow.Verdict != VerdictPass || factRow == nil || factRow.Agent.Name != factName || factRow.Verdict != VerdictPass {
		t.Fatalf("%+v", got.Inspections)
	}
	active := 0
	for _, row := range m.kept {
		if row.active {
			active++
		}
	}
	if active != 2 || len(m.kept) != 3 {
		t.Fatalf("kept %d active %d", len(m.kept), active)
	}
}

func TestInspectAgentlessIsolatedFromNamed(t *testing.T) {
	m, svc := inspectAgentReady(t)
	m.kept = append(m.kept, keptInspection{
		item: itemID, station: station, user: userAda, version: 1, active: true,
		rec: InspectionRecord{UserID: userAda, Kind: KindHuman, Verdict: VerdictPass, Findings: []Finding{}, At: time.Date(2026, 12, 13, 1, 0, 0, 0, time.UTC)},
	})
	size := sizeName
	got, err := svc.Inspect(context.Background(), itemID, 1, InspectionInput{UserID: userAda, Kind: KindAgent, Verdict: VerdictPass, Agent: &size})
	if err != nil || len(got.Inspections) != 2 || got.Inspections[0].Agent != nil || got.Inspections[1].Agent == nil || got.Inspections[1].Agent.ID != sizeID {
		t.Fatalf("named %v %+v", err, got)
	}
	again, err := svc.Inspect(context.Background(), itemID, 1, InspectionInput{UserID: userAda, Kind: KindHuman, Verdict: VerdictFindings, Findings: []Finding{{Text: "nit", Severity: SeverityMinor}}})
	if err != nil || len(again.Inspections) != 2 || again.Inspections[0].Agent == nil || again.Inspections[1].Agent != nil || again.Inspections[1].Verdict != VerdictFindings {
		t.Fatalf("agentless %v %+v", err, again)
	}
	var none *string
	nullAgain, err := svc.Inspect(context.Background(), itemID, 1, InspectionInput{UserID: userAda, Kind: KindAgent, Verdict: VerdictPass, Agent: none})
	if err != nil || len(nullAgain.Inspections) != 2 || nullAgain.Inspections[0].Agent == nil || nullAgain.Inspections[1].Agent != nil || nullAgain.Inspections[1].Kind != KindAgent {
		t.Fatalf("null %v %+v", err, nullAgain)
	}
}

func TestInspectRejectsHumanOrUnknownAgent(t *testing.T) {
	m, svc := inspectAgentReady(t)
	size, empty, blank, ghost := sizeName, "", "   ", "Ghost"
	cases := []InspectionInput{
		{UserID: userAda, Kind: KindHuman, Verdict: VerdictPass, Agent: &size},
		{UserID: userAda, Kind: KindAgent, Verdict: VerdictPass, Agent: &empty},
		{UserID: userAda, Kind: KindAgent, Verdict: VerdictPass, Agent: &blank},
		{UserID: userAda, Kind: KindAgent, Verdict: VerdictPass, Agent: &ghost},
	}
	for _, in := range cases {
		_, err := svc.Inspect(context.Background(), itemID, 1, in)
		var inv *item.Invalid
		if !errors.As(err, &inv) || len(m.kept) != 0 || m.items[itemID].Status != StatusInspecting {
			t.Fatalf("%+v %v kept %d status %s", in, err, len(m.kept), m.items[itemID].Status)
		}
	}
}

func TestInspectClaimBlocksOtherNamedAgent(t *testing.T) {
	m, svc := inspectAgentReady(t)
	agentA, agentAName := sizeID, sizeName
	m.claim = &claims.Row{
		ItemID: itemID, StationID: station, Role: claims.RoleInspector, UserID: userAda,
		AgentID: &agentA, AgentName: &agentAName, ExpiresAt: time.Now().Add(time.Hour),
	}
	fact := factName
	_, err := svc.Inspect(context.Background(), itemID, 1, InspectionInput{UserID: userAda, Kind: KindAgent, Verdict: VerdictPass, Agent: &fact})
	if !errors.Is(err, ErrAlreadyClaimed) || len(m.kept) != 0 || m.claim == nil {
		t.Fatalf("other named %v kept %d claim %+v", err, len(m.kept), m.claim)
	}
	got, err := svc.Inspect(context.Background(), itemID, 1, InspectionInput{UserID: userAda, Kind: KindHuman, Verdict: VerdictPass})
	if err != nil || got.Inspections[0].Agent != nil || m.claim != nil {
		t.Fatalf("agentless %v %+v claim %+v", err, got, m.claim)
	}

	m, svc = inspectAgentReady(t)
	m.claim = &claims.Row{
		ItemID: itemID, StationID: station, Role: claims.RoleInspector, UserID: userAda,
		ExpiresAt: time.Now().Add(time.Hour),
	}
	size := sizeName
	named, err := svc.Inspect(context.Background(), itemID, 1, InspectionInput{UserID: userAda, Kind: KindAgent, Verdict: VerdictPass, Agent: &size})
	if err != nil || named.Inspections[0].Agent == nil || named.Inspections[0].Agent.Name != sizeName || m.claim != nil {
		t.Fatalf("named on agentless claim %v %+v claim %+v", err, named, m.claim)
	}

	m, svc = inspectAgentReady(t)
	m.claim = &claims.Row{
		ItemID: itemID, StationID: station, Role: claims.RoleInspector, UserID: userAda,
		AgentID: &agentA, AgentName: &agentAName, ExpiresAt: time.Now().Add(time.Hour),
	}
	same, err := svc.Inspect(context.Background(), itemID, 1, InspectionInput{UserID: userAda, Kind: KindAgent, Verdict: VerdictPass, Agent: &size})
	if err != nil || same.Inspections[0].By != "Ada" || same.Inspections[0].Agent == nil || same.Inspections[0].Agent.ID != sizeID || m.claim != nil || m.items[itemID].Status != statusAwaitingReview {
		t.Fatalf("same agent %v %+v claim %+v status %s", err, same, m.claim, m.items[itemID].Status)
	}
}

func TestInspectNamedAgentKeepsVerdictRules(t *testing.T) {
	_, svc := inspectAgentReady(t)
	size := sizeName
	_, err := svc.Inspect(context.Background(), itemID, 1, InspectionInput{
		UserID: userAda, Kind: KindAgent, Verdict: VerdictPass, Agent: &size,
		Findings: []Finding{{Text: "gap", Severity: SeverityMajor}},
	})
	if invalidMessage(err) != "a pass cannot have a major finding" {
		t.Fatal(err)
	}
}

func inspectAgentReady(t *testing.T) (*mem, *Service) {
	t.Helper()
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, &station, StatusInspecting)
	docs := &stubDocs{}
	m.rows = []Record{referencedRow(Record{ItemID: itemID, StationID: station, Version: 1, Type: TypeText, Status: StatusCurrent, Content: "body", UserID: userAda}, docs)}
	m.agents = []stations.Agent{{ID: sizeID, Name: sizeName}, {ID: factID, Name: factName}}
	svc := New(m, m)
	svc.SetDocs(docs)
	svc.SetStations(m)
	return m, svc
}
