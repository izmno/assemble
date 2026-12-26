package artifacts

import (
	"context"
	"errors"
	"testing"
)

func TestSubmitStoresArtifactReference(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, &station, statusInProgress)
	docs := &stubDocs{}
	svc := New(m, m)
	svc.SetDocs(docs)
	got, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "  keep  "})
	if err != nil || got.Content != "  keep  " || docs.calls != 1 || docs.userID != userAda || docs.content != "  keep  " {
		t.Fatalf("%v %+v docs %+v", err, got, docs)
	}
	if len(m.rows) != 1 || m.rows[0].ArtifactID != "99999999-9999-4999-8999-999999999999" || m.rows[0].ArtifactVersion != 1 || m.rows[0].Content != "  keep  " {
		t.Fatalf("%+v", m.rows)
	}
	listed, err := svc.List(context.Background(), itemID)
	if err != nil || len(listed) != 1 || listed[0].Content != "" {
		t.Fatalf("list %v %+v", err, listed)
	}
	read, err := svc.Get(context.Background(), itemID, station, 1)
	if err != nil || read.Content != "  keep  " {
		t.Fatalf("get %v %+v", err, read)
	}
}

func TestUnlockedChecksSkipArtifacts(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, &station, statusInProgress)
	docs := &stubDocs{}
	svc := New(m, m)
	svc.SetDocs(docs)
	if _, err := svc.Create(context.Background(), itemID, Input{Content: "x"}); invalidMessage(err) != "user is required" || docs.calls != 0 {
		t.Fatalf("user %v calls %d", err, docs.calls)
	}
	if _, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "  "}); invalidMessage(err) != "content is required" || docs.calls != 0 {
		t.Fatalf("content %v calls %d", err, docs.calls)
	}
	if _, err := svc.Create(context.Background(), "55555555-5555-4555-8555-555555555555", Input{UserID: userAda, Content: "x"}); !errors.Is(err, ErrItemNotFound) || docs.calls != 0 {
		t.Fatalf("item %v calls %d", err, docs.calls)
	}
	if _, err := svc.Create(context.Background(), itemID, Input{UserID: "user-grace", Content: "x"}); !errors.Is(err, ErrUnknownUser) || docs.calls != 0 {
		t.Fatalf("unknown %v calls %d", err, docs.calls)
	}
	inbox := newMem()
	inbox.names[userAda] = "Ada"
	inbox.add(itemID, nil, statusInProgress)
	inboxSvc := New(inbox, inbox)
	inboxSvc.SetDocs(docs)
	inboxSvc.SetStations(inbox)
	if _, err := inboxSvc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "x"}); !errors.Is(err, ErrNoStations) || docs.calls != 0 {
		t.Fatalf("line %v calls %d", err, docs.calls)
	}
}

func TestLockedChecksRunAfterArtifacts(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, &station, "done")
	docs := &stubDocs{}
	svc := New(m, m)
	svc.SetDocs(docs)
	if _, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "x"}); !errors.Is(err, ErrNotAccepting) || docs.calls != 1 || len(m.rows) != 0 {
		t.Fatalf("done %v calls %d rows %d", err, docs.calls, len(m.rows))
	}
}

func TestStorageUnavailableStoresNothing(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, &station, statusInProgress)
	svc := New(m, m)
	svc.SetDocs(&stubDocs{err: errors.New("down")})
	if _, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "x"}); !errors.Is(err, ErrStorageUnavailable) || len(m.rows) != 0 || m.submits != 0 {
		t.Fatalf("%v rows %d submits %d", err, len(m.rows), m.submits)
	}
	svc.SetDocs(nil)
	if _, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "x"}); !errors.Is(err, ErrStorageUnavailable) || len(m.rows) != 0 {
		t.Fatalf("nil docs %v", err)
	}
}

func TestEachSubmitCreatesANewArtifact(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, &station, statusInProgress)
	docs := &stubDocs{}
	svc := New(m, m)
	svc.SetDocs(docs)
	if _, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "v1"}); err != nil {
		t.Fatal(err)
	}
	m.setStatus(itemID, statusChangesRequested)
	docs.id = "88888888-8888-4888-8888-888888888888"
	if _, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "v2"}); err != nil {
		t.Fatal(err)
	}
	if docs.calls != 2 || m.rows[0].ArtifactID == m.rows[1].ArtifactID || m.rows[1].ArtifactVersion != 1 {
		t.Fatalf("calls %d rows %+v", docs.calls, m.rows)
	}
}
