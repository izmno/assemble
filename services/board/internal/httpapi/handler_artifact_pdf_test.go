package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Izmno/assemble/services/board/internal/artifacts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/httpapi"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/work"      // pragma: allowlist secret
)

const pdfDocID = "b81f0000-0000-4000-8000-0000000000cc"

func TestBRDPDF01SubmitStoredPDFHTTP(t *testing.T) {
	h, mem, docs := pdfHandler(t)
	docs.putDoc(pdfDocID, 1, "application/pdf", "%PDF", "Pan the map\nDrag with one finger.")
	status, raw := postArt(t, h, artItem, `{"userId":"user-ada","artifactId":"`+pdfDocID+`","artifactVersion":1}`)
	if status != http.StatusCreated {
		t.Fatalf("%d %s", status, raw)
	}
	var got struct {
		Version         int    `json:"version"`
		Status          string `json:"status"`
		Content         string `json:"content"`
		ArtifactID      string `json:"artifactId"`
		ArtifactVersion int    `json:"artifactVersion"`
		MediaType       string `json:"mediaType"`
	}
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	if got.Version != 1 || got.Status != "current" || got.Content != "Pan the map\nDrag with one finger." || got.ArtifactID != pdfDocID || got.ArtifactVersion != 1 || got.MediaType != "application/pdf" {
		t.Fatalf("%+v %s", got, raw)
	}
	if mem.items[artItem].Status != "awaiting_review" {
		t.Fatalf("status %s", mem.items[artItem].Status)
	}
	one := getArt(t, h, "/v1/items/"+artItem+"/artifacts/1?stationId="+artStation)
	var read struct {
		Content string `json:"content"`
	}
	if one.Code != http.StatusOK || json.Unmarshal(one.Body.Bytes(), &read) != nil || read.Content != got.Content {
		t.Fatalf("get %d %s", one.Code, one.Body.String())
	}
}

func TestBRDPDF02PDFWordsAndLimitsHTTP(t *testing.T) {
	h, mem, docs := pdfHandler(t)
	docs.putDoc(pdfDocID, 1, "application/pdf", "%PDF", strings.Repeat("a", 150000))
	status, raw := postArt(t, h, artItem, `{"userId":"user-ada","artifactId":"`+pdfDocID+`","artifactVersion":1}`)
	var got struct {
		Content string `json:"content"`
	}
	if status != http.StatusCreated || json.Unmarshal([]byte(raw), &got) != nil || utf8.RuneCountInString(got.Content) > 100000 || !strings.HasSuffix(got.Content, "[Shortened to 100,000 characters.]") {
		t.Fatalf("%d %s", status, raw)
	}

	scanned := "b81f0000-0000-4000-8000-0000000000dd"
	docs.putDoc(scanned, 1, "application/pdf", "%PDF-scan", "")
	mem.set(artItem, &artStation, "changes_requested")
	status, raw = postArt(t, h, artItem, `{"userId":"user-ada","artifactId":"`+scanned+`","artifactVersion":1}`)
	if status != http.StatusCreated || !strings.Contains(raw, `"content":""`) {
		t.Fatalf("scanned %d %s", status, raw)
	}
}

func TestBRDPDF03ListPDFMediaTypeHTTP(t *testing.T) {
	h, _, docs := pdfHandler(t)
	docs.putDoc(pdfDocID, 1, "application/pdf", "%PDF", "words")
	status, raw := postArt(t, h, artItem, `{"userId":"user-ada","artifactId":"`+pdfDocID+`","artifactVersion":1}`)
	if status != http.StatusCreated {
		t.Fatalf("%d %s", status, raw)
	}
	list := getArt(t, h, "/v1/items/"+artItem+"/artifacts")
	listed := decodeSummaries(t, list.Body.Bytes())
	if list.Code != http.StatusOK || len(listed) != 1 || listed[0].MediaType == nil || *listed[0].MediaType != "application/pdf" {
		t.Fatalf("list %d %+v", list.Code, listed)
	}
}

func TestBRDPDF04UnreadablePDFHTTP(t *testing.T) {
	h, mem, docs := pdfHandler(t)
	docs.putDoc(pdfDocID, 1, "application/pdf", "%PDF-password", "")
	docs.markUnreadable(pdfDocID, 1)
	status, raw := postArt(t, h, artItem, `{"userId":"user-ada","artifactId":"`+pdfDocID+`","artifactVersion":1}`)
	if status != http.StatusCreated || !strings.Contains(raw, `"content":""`) {
		t.Fatalf("%d %s", status, raw)
	}
	one := getArt(t, h, "/v1/items/"+artItem+"/artifacts/1?stationId="+artStation)
	if one.Code != http.StatusOK || !strings.Contains(one.Body.String(), `"content":""`) {
		t.Fatalf("get %d %s", one.Code, one.Body.String())
	}

	damaged := "b81f0000-0000-4000-8000-0000000000ee"
	docs.putDoc(damaged, 1, "application/pdf", "%PDF-damaged", "")
	docs.markUnreadable(damaged, 1)
	mem.set(artItem, &artStation, "changes_requested")
	status, raw = postArt(t, h, artItem, `{"userId":"user-ada","artifactId":"`+damaged+`","artifactVersion":1}`)
	if status != http.StatusCreated || !strings.Contains(raw, `"content":""`) {
		t.Fatalf("damaged %d %s", status, raw)
	}
}

func TestBRDPDF05And06WorkListTimeoutThenSingleReadHTTP(t *testing.T) {
	at := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	store := newWorkRulesStore()
	docs := &stubDocs{ignoreCancel: true}
	ids := []string{"p1", "p2", "p3", "p4"}
	for i, id := range ids {
		itemID := fmt.Sprintf("item-%d", i+1)
		store.add(items.Record{ID: itemID, Title: itemID, UserID: workAda, CreatedAt: at.Add(time.Duration(i) * time.Minute), StationID: strPtr(workStation), Status: "in_progress", StatusChangedAt: at.Add(time.Duration(i) * time.Minute)})
		docs.putDoc(id, 1, "application/pdf", "%PDF", "words-"+id)
		docs.setDelay(id, 1, 2*time.Second)
		store.art[itemID+"/"+workStation] = artifacts.Record{ItemID: itemID, StationID: workStation, Version: 1, Type: "text", Status: "current", UserID: workAda, CreatedAt: at, ArtifactID: id, ArtifactVersion: 1, MediaType: "application/pdf"}
	}
	jobs := work.New(store, store, store)
	jobs.SetDocs(docs)
	h := httpapi.Router(httpapi.New(nil, nil, nil, nil, nil, nil, nil).WithWork(jobs))
	start := time.Now()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/work?role=builder", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if elapsed := time.Since(start); elapsed > 5500*time.Millisecond {
		t.Fatalf("list took %s", elapsed)
	}
	var listed struct {
		Work []struct {
			Item struct {
				ID string `json:"id"`
			} `json:"item"`
			Current *struct {
				Content   string `json:"content"`
				StationID string `json:"stationId"`
				Version   int    `json:"version"`
			} `json:"currentArtifact"`
		} `json:"work"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil || len(listed.Work) != 4 {
		t.Fatalf("%v %s", err, rec.Body.String())
	}
	var emptyID, emptyStation string
	empty := 0
	for _, entry := range listed.Work {
		if entry.Current == nil {
			t.Fatalf("missing current %s", rec.Body.String())
		}
		if entry.Current.Content == "" {
			empty++
			emptyID, emptyStation = entry.Item.ID, entry.Current.StationID
		}
	}
	if empty == 0 {
		t.Fatalf("expected a timed-out PDF %s", rec.Body.String())
	}

	mem := newArtMem()
	mem.names[artUser] = "Ada"
	station := emptyStation
	mem.add(emptyID, &station, "in_progress")
	artID := ""
	for i, id := range ids {
		if fmt.Sprintf("item-%d", i+1) == emptyID {
			artID = id
		}
	}
	mem.rows = []artifacts.Record{{
		ItemID: emptyID, StationID: station, Version: 1, Type: "text", Status: "current",
		UserID: artUser, CreatedAt: at, ArtifactID: artID, ArtifactVersion: 1, MediaType: "application/pdf",
	}}
	svc := artifacts.New(mem, mem)
	svc.SetDocs(docs)
	reader := httpapi.Router(httpapi.New(nil, nil, svc, nil, nil, nil, nil))
	one := getArt(t, reader, "/v1/items/"+emptyID+"/artifacts/1?stationId="+emptyStation)
	if one.Code != http.StatusOK || !strings.Contains(one.Body.String(), `"content":"words-`+artID+`"`) {
		t.Fatalf("single %d %s", one.Code, one.Body.String())
	}
}

func TestBRDPDF07UnreadablePDFWorkListHTTP(t *testing.T) {
	at := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	store := newWorkRulesStore()
	docs := &stubDocs{}
	store.add(items.Record{ID: "pdf-item", Title: "pdf", UserID: workAda, CreatedAt: at, StationID: strPtr(workStation), Status: "in_progress", StatusChangedAt: at})
	store.add(items.Record{ID: "md-item", Title: "md", UserID: workAda, CreatedAt: at.Add(time.Minute), StationID: strPtr(workStation), Status: "in_progress", StatusChangedAt: at.Add(time.Minute)})
	docs.putDoc("pdf-art", 1, "application/pdf", "%PDF-password", "")
	docs.markUnreadable("pdf-art", 1)
	docs.putDoc("md-art", 1, "text/markdown", "# Hello", "")
	store.art["pdf-item/"+workStation] = artifacts.Record{ItemID: "pdf-item", StationID: workStation, Version: 1, Type: "text", Status: "current", UserID: workAda, CreatedAt: at, ArtifactID: "pdf-art", ArtifactVersion: 1, MediaType: "application/pdf"}
	store.art["md-item/"+workStation] = artifacts.Record{ItemID: "md-item", StationID: workStation, Version: 1, Type: "text", Status: "current", UserID: workAda, CreatedAt: at, ArtifactID: "md-art", ArtifactVersion: 1, MediaType: "text/markdown"}
	jobs := work.New(store, store, store)
	jobs.SetDocs(docs)
	h := httpapi.Router(httpapi.New(nil, nil, nil, nil, nil, nil, nil).WithWork(jobs))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/work?role=builder", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"content":""`) || !strings.Contains(rec.Body.String(), `"content":"# Hello"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

func TestBRDPDF08PDFUnreachableHTTP(t *testing.T) {
	h, mem, docs := pdfHandler(t)
	docs.putDoc(pdfDocID, 1, "application/pdf", "%PDF", "words")
	docs.down = true
	status, raw := postArt(t, h, artItem, `{"userId":"user-ada","artifactId":"`+pdfDocID+`","artifactVersion":1}`)
	if status != http.StatusServiceUnavailable || !strings.Contains(raw, `"storage_unavailable"`) || len(mem.rows) != 0 || mem.items[artItem].Status != "in_progress" {
		t.Fatalf("submit %d %s rows %d status %s", status, raw, len(mem.rows), mem.items[artItem].Status)
	}

	docs.down = false
	status, raw = postArt(t, h, artItem, `{"userId":"user-ada","artifactId":"`+pdfDocID+`","artifactVersion":1}`)
	if status != http.StatusCreated {
		t.Fatalf("seed %d %s", status, raw)
	}
	docs.down = true
	one := getArt(t, h, "/v1/items/"+artItem+"/artifacts/1?stationId="+artStation)
	if one.Code != http.StatusServiceUnavailable || !strings.Contains(one.Body.String(), `"storage_unavailable"`) {
		t.Fatalf("get %d %s", one.Code, one.Body.String())
	}

	store := newWorkRulesStore()
	at := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	store.add(items.Record{ID: "held", Title: "held", UserID: workAda, CreatedAt: at, StationID: strPtr(workStation), Status: "in_progress", StatusChangedAt: at})
	store.art["held/"+workStation] = artifacts.Record{ItemID: "held", StationID: workStation, Version: 1, Type: "text", Status: "current", UserID: workAda, CreatedAt: at, ArtifactID: pdfDocID, ArtifactVersion: 1, MediaType: "application/pdf"}
	jobs := work.New(store, store, store)
	jobs.SetDocs(docs)
	wh := httpapi.Router(httpapi.New(nil, nil, nil, nil, nil, nil, nil).WithWork(jobs))
	rec := httptest.NewRecorder()
	wh.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/work?role=builder", nil))
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `"storage_unavailable"`) {
		t.Fatalf("work %d %s", rec.Code, rec.Body.String())
	}
}

func TestBRDPDF09PreservedSubmitAndInspectionHTTP(t *testing.T) {
	h, mem, docs := pdfHandler(t)
	htmlID := "9c2e0000-0000-4000-8000-0000000000aa"
	docs.putDoc(htmlID, 1, "text/html", "<p>Pan the map</p>", "Pan the map")
	status, raw := postArt(t, h, artItem, `{"userId":"user-ada","artifactId":"`+htmlID+`","artifactVersion":1}`)
	if status != http.StatusCreated || !strings.Contains(raw, `"content":"Pan the map"`) || !strings.Contains(raw, `"mediaType":"text/html"`) {
		t.Fatalf("html %d %s", status, raw)
	}

	status, raw = postArt(t, h, artItem, `{"userId":"user-ada","content":"hi","artifactId":"`+htmlID+`","artifactVersion":1}`)
	if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) {
		t.Fatalf("both %d %s", status, raw)
	}
	status, raw = postArt(t, h, artItem, `{"userId":"user-ada"}`)
	if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) {
		t.Fatalf("neither %d %s", status, raw)
	}

	docs.putDoc(pdfDocID, 1, "application/pdf", "%PDF", "Pan the map")
	other := "22222222-2222-4222-8222-222222222222"
	mem.add(other, &artStation, "in_progress")
	status, raw = postArt(t, h, other, `{"userId":"user-ada","artifactId":"`+pdfDocID+`","artifactVersion":1}`)
	if status != http.StatusCreated {
		t.Fatalf("pdf %d %s", status, raw)
	}
	mem.set(other, &artStation, "inspecting")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/items/"+other+"/artifacts/1/inspection", strings.NewReader(`{"userId":"user-ada","kind":"human","verdict":"pass"}`)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"content":"Pan the map"`) || mem.items[other].Status != "awaiting_review" {
		t.Fatalf("inspect %d %s status %s", rec.Code, rec.Body.String(), mem.items[other].Status)
	}

	status, raw = postArt(t, h, artItem, `{"userId":"user-ada","content":"# Hello"}`)
	if status != http.StatusConflict || !strings.Contains(raw, "not_accepting_artifact") {
		t.Fatalf("text after html %d %s", status, raw)
	}
	fresh := "33333333-3333-4333-8333-333333333333"
	mem.add(fresh, &artStation, "in_progress")
	status, raw = postArt(t, h, fresh, `{"userId":"user-ada","content":"# Hello"}`)
	if status != http.StatusCreated || !strings.Contains(raw, `"content":"# Hello"`) {
		t.Fatalf("text %d %s", status, raw)
	}
	md := "9c2e0000-0000-4000-8000-0000000000bb"
	docs.putDoc(md, 1, "text/markdown", "# Stored", "")
	mdItem := "44444444-4444-4444-8444-444444444444"
	mem.add(mdItem, &artStation, "in_progress")
	status, raw = postArt(t, h, mdItem, `{"userId":"user-ada","artifactId":"`+md+`","artifactVersion":1}`)
	if status != http.StatusCreated || !strings.Contains(raw, `"content":"# Stored"`) {
		t.Fatalf("markdown %d %s", status, raw)
	}
}

func pdfHandler(t *testing.T) (http.Handler, *artMem, *stubDocs) {
	t.Helper()
	mem := newArtMem()
	mem.names[artUser] = "Ada"
	mem.add(artItem, &artStation, "in_progress")
	docs := &stubDocs{}
	svc := artifacts.New(mem, mem)
	svc.SetDocs(docs)
	return httpapi.Router(httpapi.New(nil, nil, svc, nil, nil, nil, nil)), mem, docs
}
