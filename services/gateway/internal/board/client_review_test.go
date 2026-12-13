package board_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/inproc"                      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/board" // pragma: allowlist secret
)

func TestReviewItemClient(t *testing.T) {
	var method, path, raw, contentType string
	var status int
	var reply string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path, contentType = r.Method, r.URL.EscapedPath(), r.Header.Get("Content-Type")
		buf, _ := io.ReadAll(r.Body)
		raw = string(buf)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	})
	c := board.NewWithClient(inproc.BaseURL, inproc.Client(h))
	when := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
	station := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	status = http.StatusOK
	reply = `{"id":"item-1","title":"Rate limit","description":null,"source":null,"createdBy":"Ada","createdAt":"2026-12-13T09:00:00Z","stationId":"` + station + `","status":"in_progress","statusChangedAt":"2026-12-13T09:00:00Z"}`
	comment := "Looks good"
	got, err := c.ReviewItem(context.Background(), "a/b", board.ReviewDecision{UserID: "user-ada", Decision: "approve", Comment: &comment})
	if err != nil || method != http.MethodPost || path != "/v1/items/a%2Fb/review" || contentType != "application/json" {
		t.Fatalf("%s %s type %q err %v", method, path, contentType, err)
	}
	var sent map[string]any
	if err = json.Unmarshal([]byte(raw), &sent); err != nil || sent["userId"] != "user-ada" || sent["decision"] != "approve" || sent["comment"] != "Looks good" {
		t.Fatalf("body %s err %v", raw, err)
	}
	if _, ok := sent["targetStationId"]; ok || got.ID != "item-1" || got.Title != "Rate limit" || got.CreatedBy != "Ada" || got.StationID == nil || *got.StationID != station || got.Status != "in_progress" || !got.CreatedAt.Equal(when) || !got.StatusChangedAt.Equal(when) {
		t.Fatalf("sent %s item %+v", raw, got)
	}
	if _, err = c.ReviewItem(context.Background(), "item-1", board.ReviewDecision{UserID: "user-ada", Decision: "approve"}); err != nil {
		t.Fatal(err)
	}
	sent = map[string]any{}
	if err = json.Unmarshal([]byte(raw), &sent); err != nil || path != "/v1/items/item-1/review" {
		t.Fatalf("%s %s", path, raw)
	}
	_, hasComment := sent["comment"]
	_, hasTarget := sent["targetStationId"]
	if hasComment || hasTarget || sent["decision"] != "approve" {
		t.Fatalf("omitted %s", raw)
	}
	blank := ""
	if _, err = c.ReviewItem(context.Background(), "item-1", board.ReviewDecision{UserID: "user-ada", Decision: "request_changes", Comment: &blank}); err != nil {
		t.Fatal(err)
	}
	sent = map[string]any{}
	if err = json.Unmarshal([]byte(raw), &sent); err != nil || sent["comment"] != "" || sent["decision"] != "request_changes" {
		t.Fatalf("blank %s %v", raw, err)
	}
	note := "Count per account, not per IP."
	reply = `{"id":"item-1","title":"Rate limit","createdBy":"Ada","createdAt":"2026-12-13T09:00:00Z","stationId":"` + station + `","status":"changes_requested","statusChangedAt":"2026-12-13T09:00:00Z"}`
	got, err = c.ReviewItem(context.Background(), "item-1", board.ReviewDecision{UserID: "user-ada", Decision: "request_changes", Comment: &note})
	if err != nil || got.Status != "changes_requested" || got.StationID == nil || *got.StationID != station {
		t.Fatalf("%+v %v", got, err)
	}
	sent = map[string]any{}
	if err = json.Unmarshal([]byte(raw), &sent); err != nil || sent["comment"] != note {
		t.Fatalf("comment %s %v", raw, err)
	}
	back := "7a20c1d4-0000-4000-8000-000000000001"
	if _, err = c.ReviewItem(context.Background(), "item-1", board.ReviewDecision{UserID: "user-ada", Decision: "send_back", Comment: &note, TargetStationID: &back}); err != nil {
		t.Fatal(err)
	}
	sent = map[string]any{}
	if err = json.Unmarshal([]byte(raw), &sent); err != nil || sent["userId"] != "user-ada" || sent["decision"] != "send_back" || sent["comment"] != note || sent["targetStationId"] != back || len(sent) != 4 {
		t.Fatalf("target %s %v", raw, err)
	}
	emptyTarget := ""
	if _, err = c.ReviewItem(context.Background(), "item-1", board.ReviewDecision{UserID: "user-ada", Decision: "send_back", TargetStationID: &emptyTarget}); err != nil {
		t.Fatal(err)
	}
	sent = map[string]any{}
	if err = json.Unmarshal([]byte(raw), &sent); err != nil || sent["targetStationId"] != "" || sent["decision"] != "send_back" {
		t.Fatalf("empty target %s %v", raw, err)
	}
	if _, ok := sent["comment"]; ok {
		t.Fatalf("comment sent %s", raw)
	}
	slash := board.NewWithClient(inproc.BaseURL+"/", inproc.Client(h))
	if _, err = slash.ReviewItem(context.Background(), "item 1%", board.ReviewDecision{UserID: "user-ada", Decision: "approve"}); err != nil || path != "/v1/items/item%201%25/review" {
		t.Fatalf("slash %s err %v", path, err)
	}
}

func TestReviewItemClientErrors(t *testing.T) {
	var status int
	var reply string
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	})
	c := board.NewWithClient(inproc.BaseURL, inproc.Client(h))
	for _, tc := range []struct {
		status     int
		body, want string
	}{
		{http.StatusBadRequest, `{"error":{"code":"invalid_request","message":"comment is required"}}`, "comment is required"},
		{http.StatusBadRequest, `{"error":{"code":"invalid_request","message":"comment must be at most 2000 characters"}}`, "comment must be at most 2000 characters"},
		{http.StatusBadRequest, `{"error":{"code":"invalid_request","message":"unknown user"}}`, "unknown user"},
		{http.StatusNotFound, `{"error":{"code":"not_found","message":"item not found"}}`, "item not found"},
		{http.StatusConflict, `{"error":{"code":"not_reviewable","message":"item is not awaiting review"}}`, "not_reviewable"},
		{http.StatusConflict, `{"error":{"code":"open_questions","message":"a question at this station is unanswered"}}`, "open_questions"},
		{http.StatusConflict, `{"error":{"code":"inspection_blocking","message":"a major inspection finding blocks approval"}}`, "inspection_blocking"},
		{http.StatusInternalServerError, `{"error":{"code":"internal","message":"board request failed"}}`, "board request failed"},
		{http.StatusBadGateway, `nope`, "board request failed"},
	} {
		status, reply = tc.status, tc.body
		_, err := c.ReviewItem(context.Background(), "item-1", board.ReviewDecision{UserID: "user-ada", Decision: "approve"})
		if !board.IsStatus(err, tc.status) || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("status %d err %v", tc.status, err)
		}
	}
	status, reply = http.StatusOK, `not-json`
	if _, err := c.ReviewItem(context.Background(), "item-1", board.ReviewDecision{Decision: "approve"}); err == nil || board.IsStatus(err, http.StatusOK) || !strings.Contains(err.Error(), "decode") {
		t.Fatal(err)
	}
	down := board.NewWithClient(inproc.BaseURL, &http.Client{Transport: errTrip{errors.New("connection refused")}})
	if _, err := down.ReviewItem(context.Background(), "item-1", board.ReviewDecision{Decision: "approve"}); err == nil || !strings.Contains(err.Error(), "connection refused") {
		t.Fatal(err)
	}
	slow := board.NewWithClient(inproc.BaseURL, &http.Client{Transport: errTrip{context.DeadlineExceeded}})
	if _, err := slow.ReviewItem(context.Background(), "item-1", board.ReviewDecision{Decision: "approve"}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}
