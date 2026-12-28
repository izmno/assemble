package artifacts

import (
	"context"
	"testing"
	"time"
)

func TestListIncludesStoredDocumentReference(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, &station, statusInProgress)
	docs := &stubDocs{}
	when := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	m.rows = []Record{
		referencedRow(Record{
			ItemID: itemID, StationID: station, Version: 2, Type: TypeText, Status: StatusCurrent,
			Content: "next", UserID: userAda, CreatedAt: when, ArtifactID: "9c2e0000-0000-4000-8000-000000000001", ArtifactVersion: 1, MediaType: MediaTypeMarkdown,
		}, docs),
		{ItemID: itemID, StationID: station, Version: 1, Type: TypeText, Status: StatusSuperseded, Content: "legacy", UserID: userAda, CreatedAt: when.Add(-time.Hour)},
	}
	svc := New(m, m)
	svc.SetDocs(docs)
	listed, err := svc.List(context.Background(), itemID)
	if err != nil || len(listed) != 2 || docs.raws != 0 {
		t.Fatalf("%v %+v raws %d", err, listed, docs.raws)
	}
	if listed[0].Version != 2 || listed[0].ArtifactID != "9c2e0000-0000-4000-8000-000000000001" || listed[0].ArtifactVersion != 1 || listed[0].MediaType != MediaTypeMarkdown || listed[0].Content != "" {
		t.Fatalf("stored %+v", listed[0])
	}
	if listed[1].Version != 1 || listed[1].ArtifactID != "" || listed[1].ArtifactVersion != 0 || listed[1].MediaType != "" {
		t.Fatalf("legacy %+v", listed[1])
	}
}

func TestCreateRecordsMarkdownMediaType(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, &station, statusInProgress)
	svc := ready(m, m)
	if _, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "# Draft"}); err != nil {
		t.Fatal(err)
	}
	if len(m.rows) != 1 || m.rows[0].MediaType != MediaTypeMarkdown || m.rows[0].ArtifactVersion != 1 {
		t.Fatalf("%+v", m.rows)
	}
	listed, err := svc.List(context.Background(), itemID)
	if err != nil || len(listed) != 1 || listed[0].MediaType != MediaTypeMarkdown || listed[0].ArtifactID == "" {
		t.Fatalf("list %v %+v", err, listed)
	}
}
