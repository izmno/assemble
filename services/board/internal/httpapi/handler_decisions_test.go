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

	"github.com/Izmno/assemble/services/board/internal/decisions" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/httpapi"   // pragma: allowlist secret
)

func TestListDecisionsHTTP(t *testing.T) {
	logs := &bytes.Buffer{}
	log := slog.New(slog.NewTextHandler(logs, nil))
	h := httpapi.Router(httpapi.New(nil, nil, nil, nil, nil, nil, log).WithDecisions(decisions.New(emptyDecisions{}, noUsers{})))
	status, raw := getDec(t, h, "/v1/decisions")
	if status != http.StatusOK || !strings.Contains(raw, `"decisions":[]`) || !strings.Contains(raw, `"nextCursor":null`) {
		t.Fatalf("empty %d %s", status, raw)
	}
	target := "7a20c1d4-0000-4000-8000-000000000001"
	cursor := "MTc2NTQ4MDgwMDAwMDAwMC40Mg"
	stub := &decisionStub{page: decisions.Page{
		Decisions: []decisions.Decision{
			{
				ItemID: "9a3e1f00-0000-4000-8000-000000000001", Decision: decisions.DecisionSendBack,
				StationID: "9b000000-0000-4000-8000-000000000003", TargetStationID: &target,
				At: time.Date(2026, 12, 11, 20, 0, 0, 42*int(time.Microsecond), time.UTC),
			},
			{
				ItemID: "9a3e1f00-0000-4000-8000-000000000001", Decision: decisions.DecisionApprove,
				StationID: "9b000000-0000-4000-8000-000000000003",
				At:        time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
			},
		},
		Next: &cursor,
	}}
	listed := httpapi.Router(httpapi.New(nil, nil, nil, nil, nil, nil, log).WithDecisions(stub))
	status, raw = getDec(t, listed, "/v1/decisions?decision=send_back&since=2026-12-05T00:00:00Z&cursor="+cursor)
	if status != http.StatusOK || stub.got.Decision == nil || *stub.got.Decision != "send_back" || stub.got.Since == nil || stub.got.Cursor == nil || *stub.got.Cursor != cursor {
		t.Fatalf("forward %d %s %+v", status, raw, stub.got)
	}
	for _, part := range []string{
		`"itemId":"9a3e1f00-0000-4000-8000-000000000001"`,
		`"decision":"send_back"`,
		`"stationId":"9b000000-0000-4000-8000-000000000003"`,
		`"targetStationId":"7a20c1d4-0000-4000-8000-000000000001"`,
		`"targetStationId":null`,
		`"decision":"approve"`,
		`"at":"2026-12-11T20:00:00.000042Z"`,
		`"nextCursor":"` + cursor + `"`,
	} {
		if !strings.Contains(raw, part) {
			t.Fatalf("missing %s in %s", part, raw)
		}
	}

	h = httpapi.Router(httpapi.New(nil, nil, nil, nil, nil, nil, log).WithDecisions(decisions.New(emptyDecisions{}, noUsers{})))
	for _, tc := range []struct{ query, want string }{
		{"decision=", "decision must be approve, request_changes or send_back"},
		{"decision=approved", "decision must be approve, request_changes or send_back"},
		{"since=", "since must be an RFC 3339 timestamp"},
		{"since=2026-12-05", "since must be an RFC 3339 timestamp"},
		{"since=0999-12-31T23:59:59Z", "since must be an RFC 3339 timestamp"},
		{"cursor=", "cursor is not valid"},
		{"cursor=@@@", "cursor is not valid"},
		{"decision=approve&decision=send_back", "invalid request"},
		{"since=2026-12-05T00:00:00Z&since=2026-12-05T00:00:00Z", "invalid request"},
		{"cursor=abc&cursor=abc", "invalid request"},
		{"itemId=abc", "itemId must be an item id"},
		{"itemId=", "itemId must be an item id"},
		{"itemId=9a3e1f00-0000-4000-8000-000000000001&itemId=9a3e1f00-0000-4000-8000-000000000001", "invalid request"},
	} {
		status, raw = getDec(t, h, "/v1/decisions?"+tc.query)
		if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) || !strings.Contains(raw, tc.want) {
			t.Fatalf("%s -> %d %s", tc.query, status, raw)
		}
	}
	before := stub.calls
	req := httptest.NewRequest(http.MethodGet, "/v1/decisions?decision=approve&decision=send_back", nil)
	rec := httptest.NewRecorder()
	httpapi.New(nil, nil, nil, nil, nil, nil, log).WithDecisions(stub).ListDecisions(rec, req, httpapi.ListDecisionsParams{})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"message":"invalid request"`) || stub.calls != before {
		t.Fatalf("repeated %d %s calls %d", rec.Code, rec.Body.String(), stub.calls)
	}

	stub.err = errors.New("disk full")
	logs.Reset()
	status, raw = getDec(t, listed, "/v1/decisions")
	if status != http.StatusInternalServerError || !strings.Contains(raw, `"internal"`) || strings.Contains(raw, "disk") || !strings.Contains(logs.String(), "disk full") {
		t.Fatalf("leak %d %s log %s", status, raw, logs.String())
	}

	logs.Reset()
	bare := httpapi.Router(httpapi.New(nil, nil, nil, nil, nil, nil, log))
	status, raw = getDec(t, bare, "/v1/decisions")
	if status != http.StatusInternalServerError || !strings.Contains(raw, "internal error") || strings.Contains(raw, "configured") || !strings.Contains(logs.String(), "not configured") {
		t.Fatalf("unconfigured %d %s log %s", status, raw, logs.String())
	}
}

func getDec(t *testing.T, h http.Handler, path string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec.Code, rec.Body.String()
}

type emptyDecisions struct{}

func (emptyDecisions) List(context.Context, decisions.Filter, *time.Time, uint64, int) ([]decisions.Record, error) {
	return nil, nil
}

type decisionStub struct {
	page  decisions.Page
	err   error
	got   decisions.Query
	calls int
}

func (s *decisionStub) List(_ context.Context, q decisions.Query) (decisions.Page, error) {
	s.calls++
	s.got = q
	if s.err != nil {
		return decisions.Page{}, s.err
	}
	return s.page, nil
}

func TestListDecisionsByItemHTTP(t *testing.T) {
	log := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	empty := httpapi.Router(httpapi.New(nil, nil, nil, nil, nil, nil, log).WithDecisions(decisions.New(emptyDecisions{}, noUsers{})))
	status, raw := getDec(t, empty, "/v1/decisions?itemId=9a3e1f00-0000-4000-8000-0000000000ff")
	if status != http.StatusOK || raw != `{"decisions":[],"nextCursor":null}`+"\n" {
		t.Fatalf("unknown item %d %q", status, raw)
	}

	comment := "Split it"
	stub := &decisionStub{page: decisions.Page{Decisions: []decisions.Decision{
		{
			ItemID: "9a3e1f00-0000-4000-8000-000000000001", Decision: decisions.DecisionRequestChanges,
			StationID: "9b000000-0000-4000-8000-000000000003", ArtifactVersion: 2,
			Comment: &comment, DecidedBy: "Ada Lovelace",
			At: time.Date(2026, 12, 11, 20, 0, 0, 0, time.UTC),
		},
		{
			ItemID: "9a3e1f00-0000-4000-8000-000000000001", Decision: decisions.DecisionApprove,
			StationID: "9b000000-0000-4000-8000-000000000003", ArtifactVersion: 1,
			At: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
		},
	}}}
	listed := httpapi.Router(httpapi.New(nil, nil, nil, nil, nil, nil, log).WithDecisions(stub))
	status, raw = getDec(t, listed, "/v1/decisions?itemId=9a3e1f00-0000-4000-8000-000000000001&decision=request_changes")
	if status != http.StatusOK || stub.got.ItemID == nil || *stub.got.ItemID != "9a3e1f00-0000-4000-8000-000000000001" || stub.got.Decision == nil || *stub.got.Decision != "request_changes" {
		t.Fatalf("forward %d %s %+v", status, raw, stub.got)
	}
	for _, part := range []string{
		`"artifactVersion":2,"at":"2026-12-11T20:00:00Z","comment":"Split it","decidedBy":"Ada Lovelace"`,
		`"artifactVersion":1,"at":"2026-12-05T00:00:00Z","comment":null,"decidedBy":""`,
	} {
		if !strings.Contains(raw, part) {
			t.Fatalf("missing %s in %s", part, raw)
		}
	}
}

type noUsers struct{}

func (noUsers) DisplayNames(context.Context, []string) (map[string]string, error) {
	return map[string]string{}, nil
}
