package work_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/board/internal/artifacts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/stations"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/work"      // pragma: allowlist secret
)

func TestBRDPDF02WorkListPDFWords(t *testing.T) {
	listed := listPDFWork(t, pdfWorkDocs{words: map[string]string{"pdf-a": "Pan the map\nDrag with one finger."}}, []pdfWorkItem{
		{id: "held", art: "pdf-a", media: artifacts.MediaTypePDF},
	})
	if listed.Work[0].Current == nil || listed.Work[0].Current.Content != "Pan the map\nDrag with one finger." {
		t.Fatalf("%+v", listed.Work[0].Current)
	}
}

func TestBRDPDF05WorkListPDFTimeLimit(t *testing.T) {
	if work.PDFWordsBudget != 5*time.Second {
		t.Fatalf("budget %s", work.PDFWordsBudget)
	}
	docs := pdfWorkDocs{
		words:        map[string]string{"p1": "one", "p2": "two", "p3": "three", "p4": "four"},
		delay:        map[string]time.Duration{"p1": 2 * time.Second, "p2": 2 * time.Second, "p3": 2 * time.Second, "p4": 2 * time.Second},
		ignoreCancel: true,
	}
	start := time.Now()
	listed := listPDFWork(t, docs, []pdfWorkItem{
		{id: "a", art: "p1", media: artifacts.MediaTypePDF},
		{id: "b", art: "p2", media: artifacts.MediaTypePDF},
		{id: "c", art: "p3", media: artifacts.MediaTypePDF},
		{id: "d", art: "p4", media: artifacts.MediaTypePDF},
	})
	elapsed := time.Since(start)
	if elapsed > 5500*time.Millisecond {
		t.Fatalf("list took %s", elapsed)
	}
	empty := 0
	filled := 0
	for _, entry := range listed.Work {
		if entry.Current == nil {
			t.Fatalf("missing current %+v", entry)
		}
		if entry.Current.Content == "" {
			empty++
			continue
		}
		filled++
	}
	if filled == 0 || empty == 0 {
		t.Fatalf("filled %d empty %d %+v", filled, empty, listed.Work)
	}
}

func TestBRDPDF07UnreadablePDFDoesNotFailList(t *testing.T) {
	docs := pdfWorkDocs{
		words:      map[string]string{"md": "# Hello", "pdf": ""},
		unreadable: map[string]bool{"pdf": true},
	}
	listed := listPDFWork(t, docs, []pdfWorkItem{
		{id: "pdf-item", art: "pdf", media: artifacts.MediaTypePDF},
		{id: "md-item", art: "md", media: artifacts.MediaTypeMarkdown},
	})
	byID := map[string]string{}
	for _, entry := range listed.Work {
		if entry.Current == nil {
			t.Fatalf("missing %+v", entry)
		}
		byID[entry.Item.ID] = entry.Current.Content
	}
	if byID["pdf-item"] != "" || byID["md-item"] != "# Hello" {
		t.Fatalf("%+v", byID)
	}
}

func TestBRDPDF08WorkListUnreachable(t *testing.T) {
	b := pdfWorkBox([]pdfWorkItem{{id: "held", art: "pdf-a", media: artifacts.MediaTypePDF}})
	svc := work.New(b, b, b)
	svc.SetDocs(pdfWorkDocs{err: errors.New("down")})
	if _, err := svc.List(context.Background(), work.RoleBuilder, "", "", nil, nil); !errors.Is(err, artifacts.ErrStorageUnavailable) {
		t.Fatalf("%v", err)
	}
}

type pdfWorkItem struct {
	id, art, media string
}

func listPDFWork(t *testing.T, docs pdfWorkDocs, rows []pdfWorkItem) work.Listed {
	t.Helper()
	b := pdfWorkBox(rows)
	svc := work.New(b, b, b)
	svc.SetDocs(docs)
	listed, err := svc.List(context.Background(), work.RoleBuilder, "", "", nil, nil)
	if err != nil || len(listed.Work) != len(rows) {
		t.Fatalf("%v %+v", err, listed)
	}
	return listed
}

func pdfWorkBox(rows []pdfWorkItem) *box {
	at := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	b := &box{
		names: map[string]string{ada: "Ada"},
		line:  []stations.Station{{ID: s1, Name: "Spec", Artifact: "Spec page"}},
		cfg:   map[string]stations.Config{s1: {Guidelines: "g", BuilderInstructions: "b"}},
	}
	for i, row := range rows {
		b.add(items.Record{ID: row.id, Title: row.id, UserID: ada, CreatedAt: at.Add(time.Duration(i) * time.Minute), StationID: p(s1), Status: "in_progress", StatusChangedAt: at.Add(time.Duration(i) * time.Minute)})
		b.art[row.id+"/"+s1] = artifacts.Record{ItemID: row.id, StationID: s1, Version: 1, Type: "text", Status: "current", UserID: ada, CreatedAt: at, ArtifactID: row.art, ArtifactVersion: 1, MediaType: row.media}
	}
	return b
}

type pdfWorkDocs struct {
	words        map[string]string
	delay        map[string]time.Duration
	unreadable   map[string]bool
	ignoreCancel bool
	err          error
}

func (d pdfWorkDocs) StoreMarkdown(context.Context, string, string) (string, int, error) {
	return "99999999-9999-4999-8999-999999999999", 1, nil
}

func (d pdfWorkDocs) Raw(context.Context, string, int) (string, error) {
	return "", errors.New("unused")
}

func (d pdfWorkDocs) Version(_ context.Context, artifactID string, _ int) (string, error) {
	if d.err != nil {
		return "", d.err
	}
	if _, ok := d.words[artifactID]; ok {
		return artifacts.MediaTypePDF, nil
	}
	return artifacts.MediaTypeMarkdown, nil
}

func (d pdfWorkDocs) OpenPlain(ctx context.Context, artifactID string, _ int, mediaType string) (io.ReadCloser, error) {
	if d.err != nil {
		return nil, d.err
	}
	if mediaType == artifacts.MediaTypePDF && d.unreadable[artifactID] {
		return nil, artifacts.ErrUnreadable
	}
	if wait := d.delay[artifactID]; wait > 0 {
		if d.ignoreCancel {
			time.Sleep(wait)
		} else {
			timer := time.NewTimer(wait)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-timer.C:
			}
		}
	}
	return io.NopCloser(strings.NewReader(d.words[artifactID])), nil
}
