package artifacts

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Izmno/assemble/pkg/item" // pragma: allowlist secret
)

const (
	htmlDoc = "9c2e0000-0000-4000-8000-0000000000aa"
	mdDoc   = "9c2e0000-0000-4000-8000-0000000000bb"
	pdfDoc  = "b81f0000-0000-4000-8000-0000000000cc"
	itemTwo = "22222222-2222-4222-8222-222222222222"
)

func TestSubmitHTMLByReference(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, &station, statusInProgress)
	docs := &stubDocs{}
	docs.putDoc(htmlDoc, 1, MediaTypeHTML, "<p>Pan the map</p><p>Drag with one finger.</p>", "Pan the map\n\nDrag with one finger.")
	svc := New(m, m)
	svc.SetDocs(docs)
	note := "Layout as printed."
	id, ver := htmlDoc, 1
	got, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, ArtifactID: &id, ArtifactVersion: &ver, Note: &note})
	if err != nil || got.ArtifactID != htmlDoc || got.ArtifactVersion != 1 || got.MediaType != MediaTypeHTML || got.Content != "Pan the map\n\nDrag with one finger." || got.Note == nil || *got.Note != note {
		t.Fatalf("%v %+v", err, got)
	}
	if docs.calls != 0 || len(m.rows) != 1 || m.rows[0].ArtifactID != htmlDoc || m.rows[0].ArtifactVersion != 1 || m.rows[0].MediaType != MediaTypeHTML {
		t.Fatalf("stored %+v calls %d", m.rows, docs.calls)
	}
	read, err := svc.Get(context.Background(), itemID, station, 1)
	if err != nil || read.Content != got.Content || read.ArtifactID != htmlDoc || read.MediaType != MediaTypeHTML {
		t.Fatalf("get %v %+v", err, read)
	}
}

func TestSubmitMarkdownByReference(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, &station, statusInProgress)
	docs := &stubDocs{}
	docs.putDoc(mdDoc, 1, MediaTypeMarkdown, "# Hello", "")
	svc := New(m, m)
	svc.SetDocs(docs)
	id, ver := mdDoc, 1
	got, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, ArtifactID: &id, ArtifactVersion: &ver})
	if err != nil || got.Content != "# Hello" || got.MediaType != MediaTypeMarkdown || got.ArtifactID != mdDoc {
		t.Fatalf("%v %+v", err, got)
	}
}

func TestSubmitReferenceRejectsBothNeitherAndPartial(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, &station, statusInProgress)
	docs := &stubDocs{}
	docs.putDoc(htmlDoc, 1, MediaTypeHTML, "<p>x</p>", "x")
	svc := New(m, m)
	svc.SetDocs(docs)
	id, ver, zero := htmlDoc, 1, 0
	cases := []Input{
		{UserID: userAda, Content: "hi", ContentSet: true, ArtifactID: &id, ArtifactVersion: &ver},
		{UserID: userAda},
		{UserID: userAda, ArtifactID: &id},
		{UserID: userAda, ArtifactVersion: &ver},
		{UserID: userAda, ArtifactID: &id, ArtifactVersion: &zero},
	}
	for _, in := range cases {
		_, err := svc.Create(context.Background(), itemID, in)
		if invalidMessage(err) == "" || len(m.rows) != 0 || docs.calls != 0 {
			t.Fatalf("%+v -> %v rows %d", in, err, len(m.rows))
		}
	}
}

func TestSubmitReferenceMissingAndDown(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, &station, statusInProgress)
	docs := &stubDocs{}
	svc := New(m, m)
	svc.SetDocs(docs)
	unknown := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	ver, missingVer := 1, 9
	if _, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, ArtifactID: &unknown, ArtifactVersion: &ver}); invalidMessage(err) == "" || len(m.rows) != 0 {
		t.Fatalf("missing doc %v", err)
	}
	docs.putDoc(htmlDoc, 1, MediaTypeHTML, "<p>x</p>", "x")
	html := htmlDoc
	if _, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, ArtifactID: &html, ArtifactVersion: &missingVer}); invalidMessage(err) == "" || len(m.rows) != 0 {
		t.Fatalf("missing version %v", err)
	}
	docs.putDoc(pdfDoc, 1, MediaTypePDF, "%PDF", "words")
	pdf := pdfDoc
	if _, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, ArtifactID: &pdf, ArtifactVersion: &missingVer}); invalidMessage(err) == "" || len(m.rows) != 0 {
		t.Fatalf("missing pdf version %v", err)
	}
	docs.down = true
	if _, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, ArtifactID: &html, ArtifactVersion: &ver}); !errors.Is(err, ErrStorageUnavailable) || len(m.rows) != 0 {
		t.Fatalf("down %v rows %d", err, len(m.rows))
	}
	if m.items[itemID].Status != statusInProgress {
		t.Fatalf("status %s", m.items[itemID].Status)
	}
}

func TestSubmitReferenceShortensAndKeepsPin(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, &station, statusInProgress)
	m.add(itemTwo, &station, statusInProgress)
	docs := &stubDocs{}
	long := strings.Repeat("á", 150000)
	docs.putDoc(htmlDoc, 1, MediaTypeHTML, strings.Repeat("<p>x</p>", 100), long)
	svc := New(m, m)
	svc.SetDocs(docs)
	id, ver := htmlDoc, 1
	got, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, ArtifactID: &id, ArtifactVersion: &ver})
	if err != nil || utf8.RuneCountInString(got.Content) > MaxContent || !strings.HasSuffix(got.Content, ShortenedMark) || !strings.Contains(got.Content, "\n"+ShortenedMark) {
		t.Fatalf("%v len %d", err, utf8.RuneCountInString(got.Content))
	}
	read, err := svc.Get(context.Background(), itemID, station, 1)
	if err != nil || read.Content != got.Content {
		t.Fatalf("get %v", err)
	}
	docs.putDoc(htmlDoc, 2, MediaTypeHTML, "<p>later</p>", "later")
	listed, err := svc.List(context.Background(), itemID)
	if err != nil || len(listed) != 1 || listed[0].ArtifactVersion != 1 || listed[0].ArtifactID != htmlDoc {
		t.Fatalf("pin %v %+v", err, listed)
	}
	second, err := svc.Create(context.Background(), itemTwo, Input{UserID: userAda, ArtifactID: &id, ArtifactVersion: &ver})
	if err != nil || second.ArtifactID != htmlDoc || second.ArtifactVersion != 1 {
		t.Fatalf("reuse %v %+v", err, second)
	}
}

func TestInlineSubmitStillRejectsLongContent(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.add(itemID, &station, statusInProgress)
	svc := ready(m, m)
	_, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: strings.Repeat("a", MaxContent+1)})
	var invalid *item.Invalid
	if !errors.As(err, &invalid) || invalid.Message != "content must be at most 100000 characters" || len(m.rows) != 0 {
		t.Fatalf("%v", err)
	}
	got, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "# Hello"})
	if err != nil || got.Content != "# Hello" || got.MediaType != MediaTypeMarkdown {
		t.Fatalf("inline %v %+v", err, got)
	}
}
