package httpapi_test

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Izmno/assemble/services/board/internal/httpapi" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"   // pragma: allowlist secret
)

const (
	createUser  = "user-ada"
	createS1    = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	createS2    = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	createR     = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	createBuild = "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
)

func TestCreateItemAtStation(t *testing.T) {
	store := newAPIStore()
	store.users[createUser] = "Ada Lovelace"
	svc := items.New(store, store)
	svc.SetStations(stationIDs{createS1, createS2, createBuild})
	srv := httptest.NewServer(httpapi.Router(httpapi.New(svc, nil, nil, nil, nil, nil, nil)))
	t.Cleanup(srv.Close)

	status, raw := postRaw(t, srv.URL+"/v1/items", `{"title":"T","userId":"`+createUser+`","stationId":"`+createS2+`"}`)
	if status != http.StatusCreated || !strings.Contains(raw, `"stationId":"`+createS2+`"`) || !strings.Contains(raw, `"status":"in_progress"`) || !strings.Contains(raw, `"createdBy":"Ada Lovelace"`) {
		t.Fatalf("create %d %s", status, raw)
	}
	status, raw = postRaw(t, srv.URL+"/v1/items", `{"title":"Build","userId":"`+createUser+`","stationId":"`+createBuild+`"}`)
	if status != http.StatusCreated || !strings.Contains(raw, `"stationId":"`+createBuild+`"`) || !strings.Contains(raw, `"status":"in_progress"`) {
		t.Fatalf("later line %d %s", status, raw)
	}
	status, raw = postRaw(t, srv.URL+"/v1/items", `{"title":"T","userId":"`+createUser+`","stationId":"`+createR+`"}`)
	if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) || !strings.Contains(raw, "stationId must be a station on the line") {
		t.Fatalf("removed %d %s", status, raw)
	}
	status, raw = getRaw(t, srv.URL+"/v1/items")
	if status != http.StatusOK || strings.Count(raw, `"title"`) != 2 {
		t.Fatalf("stored %d %s", status, raw)
	}
	status, raw = postRaw(t, srv.URL+"/v1/items", `{"title":"Inbox","userId":"`+createUser+`"}`)
	if status != http.StatusCreated || !strings.Contains(raw, `"stationId":null`) || !strings.Contains(raw, `"status":"in_progress"`) {
		t.Fatalf("inbox %d %s", status, raw)
	}
	status, raw = postRaw(t, srv.URL+"/v1/items", `{"title":"Null","userId":"`+createUser+`","stationId":null}`)
	if status != http.StatusCreated || !strings.Contains(raw, `"stationId":null`) {
		t.Fatalf("null %d %s", status, raw)
	}
	upper := strings.ToUpper(createS2)
	status, raw = postRaw(t, srv.URL+"/v1/items", `{"title":"Upper","userId":"`+createUser+`","stationId":"`+upper+`"}`)
	if status != http.StatusCreated || !strings.Contains(raw, `"stationId":"`+createS2+`"`) || strings.Contains(raw, upper) {
		t.Fatalf("upper %d %s", status, raw)
	}
	status, raw = postRaw(t, srv.URL+"/v1/items", `{"title":"Bad","userId":"`+createUser+`","stationId":"inbox"}`)
	if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) || !strings.Contains(raw, "stationId must be a station id") {
		t.Fatalf("shape %d %s", status, raw)
	}
	status, raw = postRaw(t, srv.URL+"/v1/items", `{"title":"Empty","userId":"`+createUser+`","stationId":""}`)
	if status != http.StatusBadRequest || !strings.Contains(raw, "stationId must be a station id") {
		t.Fatalf("empty %d %s", status, raw)
	}
	status, raw = getRaw(t, srv.URL+"/v1/items")
	upperAt := strings.Index(raw, `"title":"Upper"`)
	nullAt := strings.Index(raw, `"title":"Null"`)
	inboxAt := strings.Index(raw, `"title":"Inbox"`)
	buildAt := strings.Index(raw, `"title":"Build"`)
	firstAt := strings.Index(raw, `"title":"T"`)
	if status != http.StatusOK || strings.Count(raw, `"title"`) != 5 || upperAt < 0 || upperAt >= nullAt || nullAt >= inboxAt || inboxAt >= buildAt || buildAt >= firstAt {
		t.Fatalf("order %d %s", status, raw)
	}
}

func TestCreateItemStationLineUnavailable(t *testing.T) {
	store := newAPIStore()
	store.users[createUser] = "Ada"
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))
	srv := httptest.NewServer(httpapi.Router(httpapi.New(items.New(store, store), nil, nil, nil, nil, nil, log)))
	t.Cleanup(srv.Close)

	status, raw := postRaw(t, srv.URL+"/v1/items", `{"title":"T","userId":"`+createUser+`","stationId":"`+createS1+`"}`)
	if status != http.StatusInternalServerError || !strings.Contains(raw, `"internal"`) || !strings.Contains(raw, "internal error") || strings.Contains(raw, "stations client") {
		t.Fatalf("%d %s", status, raw)
	}
	if !strings.Contains(logs.String(), "stations client is not configured") {
		t.Fatalf("log %s", logs.String())
	}
	status, raw = getRaw(t, srv.URL+"/v1/items")
	if status != http.StatusOK || !strings.Contains(raw, `"items":[]`) {
		t.Fatalf("stored %d %s", status, raw)
	}
	status, raw = postRaw(t, srv.URL+"/v1/items", `{"title":"Bad","userId":"`+createUser+`","stationId":"inbox"}`)
	if status != http.StatusBadRequest || !strings.Contains(raw, "stationId must be a station id") {
		t.Fatalf("shape %d %s", status, raw)
	}
	status, raw = getRaw(t, srv.URL+"/v1/items")
	if status != http.StatusOK || !strings.Contains(raw, `"items":[]`) {
		t.Fatalf("stored shape %d %s", status, raw)
	}
	status, raw = postRaw(t, srv.URL+"/v1/items", `{"title":"T","userId":"`+createUser+`"}`)
	if status != http.StatusCreated || !strings.Contains(raw, `"stationId":null`) {
		t.Fatalf("inbox %d %s", status, raw)
	}
}

type stationIDs []string

func (s stationIDs) Line(context.Context) ([]string, error) {
	return append([]string(nil), s...), nil
}
