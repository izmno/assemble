package httpapi_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/board/internal/changes" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/httpapi" // pragma: allowlist secret
)

func TestListChangesHTTP(t *testing.T) {
	logs := &bytes.Buffer{}
	log := slog.New(slog.NewTextHandler(logs, nil))
	station := "4f1c0000-0000-4000-8000-000000000001"
	stub := &changeStub{page: changes.Page{Changes: []changes.Entry{
		{Seq: 3, Kind: changes.KindItemChanged, ItemID: "9a3e0000-0000-4000-8000-000000000001", At: time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)},
		{Seq: 4, Kind: changes.KindMessageCreated, ItemID: "9a3e0000-0000-4000-8000-000000000001", StationID: &station, At: time.Date(2026, 12, 13, 12, 0, 1, 0, time.UTC)},
	}, Next: 4}}
	h := httpapi.Router(httpapi.New(nil, nil, nil, nil, nil, nil, log).WithChanges(stub))
	status, raw := getChanges(t, h, "/v1/changes?after=2&limit=2")
	if status != http.StatusOK || stub.after == nil || *stub.after != "2" || stub.limit == nil || *stub.limit != "2" || !strings.Contains(raw, `"stationId":null`) || !strings.Contains(raw, `"kind":"message.created"`) || !strings.Contains(raw, `"next":4`) || !strings.Contains(raw, `"at":"2026-12-13T12:00:00Z"`) {
		t.Fatalf("forward %d %s", status, raw)
	}
	stub.page = changes.Page{}
	status, raw = getChanges(t, h, "/v1/changes")
	if status != http.StatusOK || stub.after != nil || stub.limit != nil || !strings.Contains(raw, `"changes":[]`) || !strings.Contains(raw, `"next":0`) {
		t.Fatalf("empty %d %s", status, raw)
	}
	checked := httpapi.Router(httpapi.New(nil, nil, nil, nil, nil, nil, log).WithChanges(changes.New(okFeed{})))
	status, raw = getChanges(t, checked, "/v1/changes?after=latest&limit=10")
	if status != http.StatusOK || !strings.Contains(raw, `"changes":[]`) || !strings.Contains(raw, `"next":7`) {
		t.Fatalf("latest %d %s", status, raw)
	}
	for _, query := range []string{"after=latest&after=latest", "after=latest&limit=1&limit=2"} {
		status, raw = getChanges(t, checked, "/v1/changes?"+query)
		if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) {
			t.Fatalf("%s -> %d %s", query, status, raw)
		}
	}
	for _, query := range []string{
		"after=-1", "after=abc", "after=", "after=+1", "after=1&after=2",
		"limit=0", "limit=501", "limit=", "limit=abc", "limit=1&limit=2",
	} {
		status, raw = getChanges(t, checked, "/v1/changes?"+query)
		if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) || !strings.Contains(raw, `"invalid request"`) {
			t.Fatalf("%s -> %d %s", query, status, raw)
		}
	}
	before := stub.calls
	rec := httptest.NewRecorder()
	httpapi.New(nil, nil, nil, nil, nil, nil, log).WithChanges(stub).ListChanges(rec, httptest.NewRequest(http.MethodGet, "/v1/changes?after=1&after=2", nil), httpapi.ListChangesParams{})
	if rec.Code != http.StatusBadRequest || stub.calls != before {
		t.Fatalf("repeated %d", rec.Code)
	}
	stub.err = changes.ErrCursorExpired
	status, raw = getChanges(t, h, "/v1/changes?after=6")
	if status != http.StatusGone || !strings.Contains(raw, `"cursor_expired"`) || !strings.Contains(raw, `"cursor expired"`) {
		t.Fatalf("expired %d %s", status, raw)
	}
	stub.err = errors.New("disk full")
	logs.Reset()
	status, raw = getChanges(t, h, "/v1/changes")
	if status != http.StatusInternalServerError || !strings.Contains(raw, `"internal"`) || strings.Contains(raw, "disk") || !strings.Contains(logs.String(), "disk full") {
		t.Fatalf("leak %d %s log %s", status, raw, logs.String())
	}
	logs.Reset()
	status, raw = getChanges(t, httpapi.Router(httpapi.New(nil, nil, nil, nil, nil, nil, log)), "/v1/changes")
	if status != http.StatusInternalServerError || strings.Contains(raw, "configured") || !strings.Contains(logs.String(), "not configured") {
		t.Fatalf("unconfigured %d %s log %s", status, raw, logs.String())
	}
}

func getChanges(t *testing.T, h http.Handler, path string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec.Code, rec.Body.String()
}

type changeStub struct {
	page         changes.Page
	err          error
	after, limit *string
	calls        int
}

func (s *changeStub) List(_ context.Context, after, limit *string) (changes.Page, error) {
	s.calls++
	s.after, s.limit = after, limit
	return s.page, s.err
}

type okFeed struct{}

func (okFeed) Read(context.Context, int64, int, time.Time) (int64, []changes.Entry, error) {
	return 0, nil, nil
}

func (okFeed) Latest(context.Context, time.Time) (int64, error) {
	return 7, nil
}
