package artifacts

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestBRDPDF01SubmitStoredPDF(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, &station, statusInProgress)
	docs := &stubDocs{}
	words := "Pan the map\nDrag with one finger."
	docs.putDoc(pdfDoc, 1, MediaTypePDF, "%PDF", words)
	svc := New(m, m)
	svc.SetDocs(docs)
	id, ver := pdfDoc, 1
	got, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, ArtifactID: &id, ArtifactVersion: &ver})
	if err != nil || got.Version != 1 || got.Status != StatusCurrent || got.ArtifactID != pdfDoc || got.ArtifactVersion != 1 || got.MediaType != MediaTypePDF || got.Content != words {
		t.Fatalf("%v %+v", err, got)
	}
	if docs.calls != 0 || len(m.rows) != 1 || m.rows[0].ArtifactID != pdfDoc || m.rows[0].ArtifactVersion != 1 || m.rows[0].MediaType != MediaTypePDF {
		t.Fatalf("stored %+v calls %d", m.rows, docs.calls)
	}
	if m.items[itemID].Status != statusAwaitingReview {
		t.Fatalf("status %s", m.items[itemID].Status)
	}
}

func TestBRDPDF02PDFWordsShortenedAndScanned(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, &station, statusInProgress)
	docs := &stubDocs{}
	docs.putDoc(pdfDoc, 1, MediaTypePDF, "%PDF", strings.Repeat("á", 150000))
	svc := New(m, m)
	svc.SetDocs(docs)
	id, ver := pdfDoc, 1
	got, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, ArtifactID: &id, ArtifactVersion: &ver})
	if err != nil || utf8.RuneCountInString(got.Content) > MaxContent || !strings.HasSuffix(got.Content, ShortenedMark) {
		t.Fatalf("%v len %d", err, utf8.RuneCountInString(got.Content))
	}
	read, err := svc.Get(context.Background(), itemID, station, 1)
	if err != nil || read.Content != got.Content {
		t.Fatalf("get %v", err)
	}

	scanned := "b81f0000-0000-4000-8000-0000000000dd"
	docs.putDoc(scanned, 1, MediaTypePDF, "%PDF-scan", "")
	m.setStatus(itemID, statusChangesRequested)
	empty, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, ArtifactID: &scanned, ArtifactVersion: &ver})
	if err != nil || empty.Content != "" || empty.MediaType != MediaTypePDF {
		t.Fatalf("scanned %v %+v", err, empty)
	}
	read, err = svc.Get(context.Background(), itemID, station, empty.Version)
	if err != nil || read.Content != "" {
		t.Fatalf("scanned get %v %+v", err, read)
	}
}

func TestBRDPDF03ListPDFMediaType(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, &station, statusInProgress)
	docs := &stubDocs{}
	docs.putDoc(pdfDoc, 1, MediaTypePDF, "%PDF", "Pan the map")
	svc := New(m, m)
	svc.SetDocs(docs)
	id, ver := pdfDoc, 1
	if _, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, ArtifactID: &id, ArtifactVersion: &ver}); err != nil {
		t.Fatal(err)
	}
	listed, err := svc.List(context.Background(), itemID)
	if err != nil || len(listed) != 1 || listed[0].MediaType != MediaTypePDF || listed[0].ArtifactID != pdfDoc {
		t.Fatalf("%v %+v", err, listed)
	}
}

func TestBRDPDF04UnreadablePDFStillSubmits(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, &station, statusInProgress)
	docs := &stubDocs{}
	docs.putDoc(pdfDoc, 1, MediaTypePDF, "%PDF-password", "")
	docs.markUnreadable(pdfDoc, 1)
	svc := New(m, m)
	svc.SetDocs(docs)
	id, ver := pdfDoc, 1
	got, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, ArtifactID: &id, ArtifactVersion: &ver})
	if err != nil || got.Content != "" || got.MediaType != MediaTypePDF || m.items[itemID].Status != statusAwaitingReview {
		t.Fatalf("%v %+v status %s", err, got, m.items[itemID].Status)
	}
	read, err := svc.Get(context.Background(), itemID, station, 1)
	if err != nil || read.Content != "" {
		t.Fatalf("get %v %+v", err, read)
	}

	damaged := "b81f0000-0000-4000-8000-0000000000ee"
	docs.putDoc(damaged, 1, MediaTypePDF, "%PDF-damaged", "")
	docs.markUnreadable(damaged, 1)
	m.setStatus(itemID, statusChangesRequested)
	got, err = svc.Create(context.Background(), itemID, Input{UserID: userAda, ArtifactID: &damaged, ArtifactVersion: &ver})
	if err != nil || got.Content != "" {
		t.Fatalf("damaged %v %+v", err, got)
	}
}

func TestBRDPDF08PDFSubmitUnreachable(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, &station, statusInProgress)
	docs := &stubDocs{}
	docs.putDoc(pdfDoc, 1, MediaTypePDF, "%PDF", "words")
	docs.down = true
	svc := New(m, m)
	svc.SetDocs(docs)
	id, ver := pdfDoc, 1
	if _, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, ArtifactID: &id, ArtifactVersion: &ver}); !errors.Is(err, ErrStorageUnavailable) || len(m.rows) != 0 {
		t.Fatalf("%v rows %d", err, len(m.rows))
	}
	if m.items[itemID].Status != statusInProgress {
		t.Fatalf("status %s", m.items[itemID].Status)
	}
	docs.down = false
	if _, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, ArtifactID: &id, ArtifactVersion: &ver}); err != nil {
		t.Fatal(err)
	}
	docs.down = true
	if _, err := svc.Get(context.Background(), itemID, station, 1); !errors.Is(err, ErrStorageUnavailable) {
		t.Fatalf("get down %v", err)
	}
}

func TestBRDPDF09HTMLSubmitUnchanged(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, &station, statusInProgress)
	docs := &stubDocs{}
	docs.putDoc(htmlDoc, 1, MediaTypeHTML, "<p>Pan the map</p>", "Pan the map")
	svc := New(m, m)
	svc.SetDocs(docs)
	id, ver := htmlDoc, 1
	got, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, ArtifactID: &id, ArtifactVersion: &ver})
	if err != nil || got.Content != "Pan the map" || got.MediaType != MediaTypeHTML {
		t.Fatalf("%v %+v", err, got)
	}
}
