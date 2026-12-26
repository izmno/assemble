package artifacts

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestReadReferencedVersionFromArtifacts(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, &station, statusInProgress)
	docs := &stubDocs{}
	exact := "  <hi> &\n\tcafé  "
	m.rows = []Record{referencedRow(Record{
		ItemID: itemID, StationID: station, Version: 1, Type: TypeText, Status: StatusCurrent,
		Content: exact, UserID: userAda, CreatedAt: time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC),
	}, docs)}
	svc := New(m, m)
	svc.SetDocs(docs)
	got, err := svc.Get(context.Background(), itemID, station, 1)
	if err != nil || got.Content != exact || docs.raws != 1 {
		t.Fatalf("%v %+v raws %d", err, got, docs.raws)
	}
}

func TestReadSupersededAndOutdatedFromArtifacts(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, &station, statusInProgress)
	docs := &stubDocs{}
	m.rows = []Record{
		referencedRow(Record{ItemID: itemID, StationID: station, Version: 1, Type: TypeText, Status: StatusSuperseded, Content: "old", UserID: userAda}, docs),
		referencedRow(Record{ItemID: itemID, StationID: station, Version: 2, Type: TypeText, Status: StatusOutdated, Content: "left", UserID: userAda}, docs),
	}
	svc := New(m, m)
	svc.SetDocs(docs)
	old, err := svc.Get(context.Background(), itemID, station, 1)
	if err != nil || old.Content != "old" || old.Status != StatusSuperseded {
		t.Fatalf("superseded %v %+v", err, old)
	}
	left, err := svc.Get(context.Background(), itemID, station, 2)
	if err != nil || left.Content != "left" || left.Status != StatusOutdated {
		t.Fatalf("outdated %v %+v", err, left)
	}
}

func TestReadLegacyVersionIsNotFound(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, &station, statusInProgress)
	docs := &stubDocs{}
	m.rows = []Record{{ItemID: itemID, StationID: station, Version: 1, Type: TypeText, Status: StatusCurrent, Content: "legacy", UserID: userAda}}
	svc := New(m, m)
	svc.SetDocs(docs)
	if _, err := svc.Get(context.Background(), itemID, station, 1); !errors.Is(err, ErrNotFound) || docs.raws != 0 {
		t.Fatalf("%v raws %d", err, docs.raws)
	}
}

func TestReadBaselineChecksSkipArtifacts(t *testing.T) {
	m := newMem()
	m.add(itemID, &station, statusInProgress)
	docs := &stubDocs{}
	svc := New(m, m)
	svc.SetDocs(docs)
	if _, err := svc.Get(context.Background(), itemID, "inbox", 1); invalidMessage(err) != "stationId must be a station id" || docs.raws != 0 || m.gets != 0 {
		t.Fatalf("station %v raws %d gets %d", err, docs.raws, m.gets)
	}
	if _, err := svc.Get(context.Background(), itemID, station, 0); invalidMessage(err) != "version must be a positive integer" || docs.raws != 0 {
		t.Fatalf("version %v raws %d", err, docs.raws)
	}
	if _, err := svc.Get(context.Background(), "55555555-5555-4555-8555-555555555555", station, 1); !errors.Is(err, ErrItemNotFound) || docs.raws != 0 {
		t.Fatalf("item %v raws %d", err, docs.raws)
	}
	if _, err := svc.Get(context.Background(), itemID, station, 1); !errors.Is(err, ErrNotFound) || docs.raws != 0 {
		t.Fatalf("missing %v raws %d", err, docs.raws)
	}
}

func TestReadArtifactsFailureIsUnavailable(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, &station, statusInProgress)
	docs := &stubDocs{rawErr: errors.New("down")}
	m.rows = []Record{referencedRow(Record{ItemID: itemID, StationID: station, Version: 1, Type: TypeText, Status: StatusCurrent, Content: "secret-body", UserID: userAda}, docs)}
	svc := New(m, m)
	svc.SetDocs(docs)
	if _, err := svc.Get(context.Background(), itemID, station, 1); !errors.Is(err, ErrStorageUnavailable) {
		t.Fatal(err)
	}
	svc.SetDocs(nil)
	if _, err := svc.Get(context.Background(), itemID, station, 1); !errors.Is(err, ErrStorageUnavailable) {
		t.Fatal(err)
	}
}

func TestListDoesNotCallArtifacts(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, &station, statusInProgress)
	docs := &stubDocs{}
	m.rows = []Record{
		{ItemID: itemID, StationID: station, Version: 1, Type: TypeText, Status: StatusCurrent, Content: "legacy", UserID: userAda},
		referencedRow(Record{ItemID: itemID, StationID: station, Version: 2, Type: TypeText, Status: StatusSuperseded, Content: "ref", UserID: userAda}, docs),
	}
	svc := New(m, m)
	svc.SetDocs(docs)
	listed, err := svc.List(context.Background(), itemID)
	if err != nil || len(listed) != 2 || listed[0].Content != "" || listed[1].Content != "" || docs.raws != 0 {
		t.Fatalf("%v %+v raws %d", err, listed, docs.raws)
	}
}

func TestInspectLegacyCurrentIsNotFound(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, &station, StatusInspecting)
	docs := &stubDocs{}
	m.rows = []Record{{ItemID: itemID, StationID: station, Version: 1, Type: TypeText, Status: StatusCurrent, Content: "legacy", UserID: userAda}}
	svc := New(m, m)
	svc.SetDocs(docs)
	pass := InspectionInput{UserID: userAda, Kind: KindHuman, Verdict: VerdictPass}
	if _, err := svc.Inspect(context.Background(), itemID, 1, pass); !errors.Is(err, ErrNotFound) || len(m.kept) != 0 || docs.raws != 0 {
		t.Fatalf("%v kept %d raws %d", err, len(m.kept), docs.raws)
	}
}

func TestInspectLegacyNonCurrentIsNotInspectable(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, &station, StatusInspecting)
	docs := &stubDocs{}
	m.rows = []Record{{ItemID: itemID, StationID: station, Version: 1, Type: TypeText, Status: StatusSuperseded, Content: "legacy", UserID: userAda}}
	svc := New(m, m)
	svc.SetDocs(docs)
	pass := InspectionInput{UserID: userAda, Kind: KindHuman, Verdict: VerdictPass}
	if _, err := svc.Inspect(context.Background(), itemID, 1, pass); !errors.Is(err, ErrNotInspectable) || err.Error() != "only the current version can be inspected" || len(m.kept) != 0 || docs.raws != 0 {
		t.Fatalf("%v kept %d raws %d", err, len(m.kept), docs.raws)
	}
}

func TestInspectReferencedCurrentReadsArtifacts(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, &station, StatusInspecting)
	docs := &stubDocs{}
	m.rows = []Record{referencedRow(Record{ItemID: itemID, StationID: station, Version: 1, Type: TypeText, Status: StatusCurrent, Content: "pinned", UserID: userAda}, docs)}
	svc := New(m, m)
	svc.SetDocs(docs)
	got, err := svc.Inspect(context.Background(), itemID, 1, InspectionInput{UserID: userAda, Kind: KindHuman, Verdict: VerdictPass})
	if err != nil || got.Content != "pinned" || len(m.kept) != 1 || docs.raws != 1 {
		t.Fatalf("%v %+v kept %d raws %d", err, got, len(m.kept), docs.raws)
	}
}

func TestInspectBaselineChecksSkipArtifacts(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, &station, StatusInspecting)
	docs := &stubDocs{}
	m.rows = []Record{referencedRow(Record{ItemID: itemID, StationID: station, Version: 1, Type: TypeText, Status: StatusCurrent, Content: "pinned", UserID: userAda}, docs)}
	svc := New(m, m)
	svc.SetDocs(docs)
	if _, err := svc.Inspect(context.Background(), itemID, 1, InspectionInput{Kind: KindHuman, Verdict: VerdictPass}); invalidMessage(err) != "user is required" || docs.raws != 0 || m.inspectCalls != 0 {
		t.Fatalf("fields %v raws %d", err, docs.raws)
	}
	if _, err := svc.Inspect(context.Background(), itemID, 1, InspectionInput{UserID: "user-grace", Kind: KindHuman, Verdict: VerdictPass}); !errors.Is(err, ErrUnknownUser) || docs.raws != 0 {
		t.Fatalf("user %v raws %d", err, docs.raws)
	}
	m.add(itemID, &station, statusInProgress)
	if _, err := svc.Inspect(context.Background(), itemID, 1, InspectionInput{UserID: userAda, Kind: KindHuman, Verdict: VerdictPass}); !errors.Is(err, ErrNotInspectable) || docs.raws != 0 || len(m.kept) != 0 {
		t.Fatalf("closed %v raws %d", err, docs.raws)
	}
}

func TestInspectArtifactsFailureIsUnavailable(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, &station, StatusInspecting)
	docs := &stubDocs{rawErr: errors.New("down")}
	m.rows = []Record{referencedRow(Record{ItemID: itemID, StationID: station, Version: 1, Type: TypeText, Status: StatusCurrent, Content: "pinned", UserID: userAda}, docs)}
	svc := New(m, m)
	svc.SetDocs(docs)
	if _, err := svc.Inspect(context.Background(), itemID, 1, InspectionInput{UserID: userAda, Kind: KindHuman, Verdict: VerdictPass}); !errors.Is(err, ErrStorageUnavailable) || len(m.kept) != 1 {
		t.Fatalf("%v kept %d", err, len(m.kept))
	}
}

func TestSubmitReturnsContentWithoutReadingArtifacts(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, &station, statusInProgress)
	docs := &stubDocs{}
	svc := New(m, m)
	svc.SetDocs(docs)
	got, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "submitted"})
	if err != nil || got.Content != "submitted" || docs.raws != 0 || m.rows[0].Content != "submitted" {
		t.Fatalf("%v %+v raws %d", err, got, docs.raws)
	}
}
