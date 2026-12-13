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

	"github.com/Izmno/assemble/services/board/internal/artifacts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/httpapi"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/messages"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/stations"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/work"      // pragma: allowlist secret
)

func TestListWorkHTTP(t *testing.T) {
	logs := &bytes.Buffer{}
	log := slog.New(slog.NewTextHandler(logs, nil))
	h := httpapi.Router(httpapi.New(nil, nil, nil, nil, nil, nil, log).WithWork(work.New(quiet{}, quiet{}, quiet{})))
	for _, tc := range []struct{ query, want string }{
		{"", "role must be builder or inspector"},
		{"role=reviewer", "role must be builder or inspector"},
		{"role=builder&stationId=inbox", "stationId must be a station id"},
		{"role=builder&stationId=abc", "stationId must be a station id"},
		{"role=inspector", "userId is required for inspector"},
		{"role=inspector&userId=", "userId is required for inspector"},
		{"role=builder&role=inspector", "invalid request"},
		{"role=builder&stationId=a&stationId=b", "invalid request"},
		{"role=inspector&userId=u&userId=v", "invalid request"},
	} {
		status, raw := getWork(t, h, "/v1/work?"+tc.query)
		if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) || !strings.Contains(raw, tc.want) {
			t.Fatalf("%s -> %d %s", tc.query, status, raw)
		}
	}
	status, raw := getWork(t, h, "/v1/work?role=builder&userId=user-ada&stationId=")
	if status != http.StatusOK || !strings.Contains(raw, `"work":[]`) {
		t.Fatalf("empty %d %s", status, raw)
	}
	when := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	station := "7a20c1d4-0000-4000-8000-000000000001"
	fixed := &fixedWork{entries: []work.Entry{{
		Item:    items.Item{ID: "9a3e1f00-0000-4000-8000-000000000001", Title: "Dark mode", CreatedBy: "Ada", CreatedAt: when, StationID: &station, Status: "awaiting_review", StatusChangedAt: when},
		Station: work.Station{ID: station, Name: "Spec", Artifact: "Spec page"}, Instructions: work.Instructions{Guidelines: "Be clear", Role: "Check"},
		Current:  &artifacts.Artifact{Version: 2, StationID: station, Type: "text", Status: "current", Content: "v2", CreatedBy: "Ada", CreatedAt: when, Inspections: []artifacts.Inspection{{By: "Vera", UserID: "4f1c2b00-0000-4000-8000-000000000008", Kind: "human", Verdict: "pass", Findings: []artifacts.Finding{}, At: when}}},
		Feedback: []messages.Message{{ID: "m1", ItemID: "9a3e1f00-0000-4000-8000-000000000001", StationID: &station, Kind: "question", Role: "human", CreatedBy: "user-ada", Author: "Ada", Body: "why", CreatedAt: when}},
	}}}
	listed := httpapi.Router(httpapi.New(nil, nil, nil, nil, nil, nil, log).WithWork(fixed))
	status, raw = getWork(t, listed, "/v1/work?role=inspector&userId=4f1c2b00-0000-4000-8000-000000000007")
	for _, part := range []string{`"title":"Dark mode"`, `"name":"Spec"`, `"artifact":"Spec page"`, `"guidelines":"Be clear"`, `"role":"Check"`, `"version":2`, `"inspections":[`, `"findings":[]`, `"kind":"question"`} {
		if status != http.StatusOK || !strings.Contains(raw, part) {
			t.Fatalf("missing %s in %d %s", part, status, raw)
		}
	}
	rec := httptest.NewRecorder()
	httpapi.New(nil, nil, nil, nil, nil, nil, log).WithWork(fixed).ListWork(rec, httptest.NewRequest(http.MethodGet, "/v1/work?role=builder&role=builder", nil), httpapi.ListWorkParams{})
	if rec.Code != http.StatusBadRequest || fixed.calls != 1 {
		t.Fatalf("repeat %d %d", rec.Code, fixed.calls)
	}
	fixed.err = errors.New("disk full")
	logs.Reset()
	status, raw = getWork(t, listed, "/v1/work?role=builder")
	if status != http.StatusInternalServerError || strings.Contains(raw, "disk") || !strings.Contains(logs.String(), "disk full") {
		t.Fatalf("leak %d %s", status, raw)
	}
	logs.Reset()
	status, raw = getWork(t, httpapi.Router(httpapi.New(nil, nil, nil, nil, nil, nil, log)), "/v1/work?role=builder")
	if status != http.StatusInternalServerError || strings.Contains(raw, "configured") || !strings.Contains(logs.String(), "not configured") {
		t.Fatalf("bare %d %s", status, raw)
	}
	logs.Reset()
	status, raw = getWork(t, httpapi.Router(httpapi.New(nil, nil, nil, nil, nil, nil, log).WithWork(work.New(quiet{}, downLine{}, quiet{}))), "/v1/work?role=builder")
	if status != http.StatusInternalServerError || strings.Contains(raw, "stations down") || !strings.Contains(logs.String(), "stations down") {
		t.Fatalf("stations %d %s", status, raw)
	}
}

func getWork(t *testing.T, h http.Handler, url string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, url, nil))
	return rec.Code, rec.Body.String()
}

type quiet struct{}

func (quiet) ListBuilder(context.Context, string) ([]items.Record, error)   { return nil, nil }
func (quiet) ListInspector(context.Context, string) ([]items.Record, error) { return nil, nil }
func (quiet) Current(context.Context, string, string) (artifacts.Record, bool, error) {
	return artifacts.Record{}, false, nil
}
func (quiet) Inspections(context.Context, string, string, int) ([]artifacts.InspectionRecord, error) {
	return nil, nil
}
func (quiet) Messages(context.Context, string, string) ([]messages.Record, error) { return nil, nil }
func (quiet) Stations(context.Context) ([]stations.Station, error)                { return nil, nil }
func (quiet) Config(context.Context, string) (stations.Config, error)             { return stations.Config{}, nil }
func (quiet) DisplayNames(context.Context, []string) (map[string]string, error) {
	return map[string]string{}, nil
}

type downLine struct{ quiet }

func (downLine) Stations(context.Context) ([]stations.Station, error) {
	return nil, errors.New("stations down")
}

type fixedWork struct {
	entries []work.Entry
	err     error
	calls   int
}

func (f *fixedWork) List(context.Context, string, string, string) ([]work.Entry, error) {
	f.calls++
	return f.entries, f.err
}
