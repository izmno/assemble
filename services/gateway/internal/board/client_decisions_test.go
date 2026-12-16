package board_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/inproc"                      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/board" // pragma: allowlist secret
)

func TestListDecisionsClient(t *testing.T) {
	var method, path, rawQuery, contentType string
	var status int
	var reply string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path, rawQuery = r.Method, r.URL.EscapedPath(), r.URL.RawQuery
		contentType = r.Header.Get("Content-Type")
		if r.Body != nil {
			buf, _ := io.ReadAll(r.Body)
			if len(buf) != 0 {
				t.Errorf("body %q", buf)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	})
	c := board.NewWithClient(inproc.BaseURL, inproc.Client(h))
	since := time.Date(2026, 12, 6, 16, 4, 5, 0, time.FixedZone("CET", 3600))
	at := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	status = http.StatusOK
	reply = `{"decisions":[{"itemId":"item-1","decision":"send_back","stationId":"s-from","targetStationId":null,"at":"2026-12-12T08:00:00Z"}],"nextCursor":"a b/c"}`
	page, err := c.ListDecisions(context.Background(), "send_back", since, nil)
	wantQuery := "decision=send_back&since=2026-12-06T15%3A04%3A05Z"
	if err != nil || method != http.MethodGet || path != "/v1/decisions" || rawQuery != wantQuery || contentType != "" {
		t.Fatalf("%s %s %q type %q err %v", method, path, rawQuery, contentType, err)
	}
	if len(page.Decisions) != 1 || page.Decisions[0].ItemID != "item-1" || page.Decisions[0].Decision != "send_back" || page.Decisions[0].StationID != "s-from" || page.Decisions[0].TargetStationID != nil || !page.Decisions[0].At.Equal(at) || page.NextCursor == nil || *page.NextCursor != "a b/c" {
		t.Fatalf("%+v", page)
	}

	cursor := "a b/c"
	reply = `{"decisions":[{"itemId":"item-2","decision":"send_back","stationId":"s-from","targetStationId":"s-to","at":"2026-12-12T08:00:00Z"}],"nextCursor":null}`
	page, err = c.ListDecisions(context.Background(), "send_back", since, &cursor)
	if err != nil || rawQuery != "cursor=a+b%2Fc&"+wantQuery || page.NextCursor != nil || len(page.Decisions) != 1 || page.Decisions[0].TargetStationID == nil || *page.Decisions[0].TargetStationID != "s-to" {
		t.Fatalf("%s err %v %+v", rawQuery, err, page)
	}

	for _, body := range []string{`{"decisions":null,"nextCursor":null}`, `{}`} {
		reply = body
		page, err = c.ListDecisions(context.Background(), "send_back", since, nil)
		if err != nil || page.Decisions == nil || len(page.Decisions) != 0 || page.NextCursor != nil {
			t.Fatalf("body %s %#v %v", body, page.Decisions, err)
		}
	}

	status, reply = http.StatusBadRequest, `{"error":{"code":"invalid_request","message":"since must be an RFC 3339 timestamp"}}`
	_, err = c.ListDecisions(context.Background(), "send_back", since, nil)
	if !board.IsStatus(err, http.StatusBadRequest) || !strings.Contains(err.Error(), "RFC 3339") {
		t.Fatal(err)
	}
	status, reply = http.StatusOK, `not-json`
	_, err = c.ListDecisions(context.Background(), "send_back", since, nil)
	if err == nil || board.IsStatus(err, http.StatusOK) || !strings.Contains(err.Error(), "decode") {
		t.Fatal(err)
	}
	status, reply = http.StatusBadGateway, `nope`
	_, err = c.ListDecisions(context.Background(), "send_back", since, nil)
	if !board.IsStatus(err, http.StatusBadGateway) || !strings.Contains(err.Error(), "board request failed") {
		t.Fatal(err)
	}
}

func TestListItemDecisionsClient(t *testing.T) {
	var path, rawQuery string
	reply := `{"decisions":[{"itemId":"item-1","decision":"request_changes","stationId":"s-1","targetStationId":null,"artifactVersion":4,"comment":"Add a test","decidedBy":"Grace Hopper","at":"2026-12-12T08:00:00Z"},{"itemId":"item-1","decision":"approve","stationId":"s-1","targetStationId":null,"artifactVersion":2,"comment":null,"decidedBy":"","at":"2026-12-11T08:00:00Z"}],"nextCursor":"next/1"}`
	status := http.StatusOK
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method %s", r.Method)
		}
		path, rawQuery = r.URL.EscapedPath(), r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	})
	c := board.NewWithClient(inproc.BaseURL, inproc.Client(h))
	page, err := c.ListItemDecisions(context.Background(), "item 1", nil)
	if err != nil || path != "/v1/decisions" || rawQuery != "itemId=item+1" {
		t.Fatalf("%s %q %v", path, rawQuery, err)
	}
	if len(page.Decisions) != 2 || page.NextCursor == nil || *page.NextCursor != "next/1" {
		t.Fatalf("%+v", page)
	}
	first, second := page.Decisions[0], page.Decisions[1]
	if first.ArtifactVersion != 4 || first.Comment == nil || *first.Comment != "Add a test" || first.DecidedBy != "Grace Hopper" || first.Decision != "request_changes" {
		t.Fatalf("first %+v", first)
	}
	if second.ArtifactVersion != 2 || second.Comment != nil || second.DecidedBy != "" || !second.At.Equal(time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC)) {
		t.Fatalf("second %+v", second)
	}

	cursor := "next/1"
	reply = `{"decisions":null,"nextCursor":null}`
	page, err = c.ListItemDecisions(context.Background(), "item-1", &cursor)
	if err != nil || rawQuery != "cursor=next%2F1&itemId=item-1" || page.Decisions == nil || len(page.Decisions) != 0 || page.NextCursor != nil {
		t.Fatalf("%q %v %+v", rawQuery, err, page)
	}

	status, reply = http.StatusBadRequest, `{"error":{"code":"invalid_request","message":"cursor is not valid"}}`
	if _, err = c.ListItemDecisions(context.Background(), "item-1", &cursor); !board.IsStatus(err, http.StatusBadRequest) {
		t.Fatal(err)
	}
}
