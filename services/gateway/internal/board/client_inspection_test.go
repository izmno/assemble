package board_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/inproc"                      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/board" // pragma: allowlist secret
)

func TestRecordInspectionClient(t *testing.T) {
	var method, path, raw string
	var status int
	var reply string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.EscapedPath()
		buf, _ := io.ReadAll(r.Body)
		raw = string(buf)
		if r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("content-type %q", r.Header.Get("Content-Type"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	})
	c := board.NewWithClient(inproc.BaseURL, inproc.Client(h))
	when := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	status = http.StatusOK
	reply = `{
		"version":2,"stationId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","type":"text","status":"current",
		"content":"# spec","note":null,"createdBy":"Ada","createdAt":"2026-12-13T08:00:00Z",
		"inspections":[
			{"by":"Ada","userId":"user-ada","kind":"human","verdict":"findings","findings":[{"text":"Spec has no error case for 429.","severity":"major"}],"summary":"One gap.","at":"2026-12-13T08:00:00Z"},
			{"by":"Grace","userId":"user-grace","kind":"agent","verdict":"pass","findings":null,"summary":null,"at":"2026-12-13T08:00:00Z"}
		]
	}`
	summary := "One gap against the guidelines."
	findings := []board.FindingInput{{Text: "Spec has no error case for 429.", Severity: "major"}}
	got, err := c.RecordInspection(context.Background(), "item-1", 2, board.NewInspection{
		UserID: "user-ada", Kind: "human", Verdict: "findings", Findings: &findings, Summary: &summary,
	})
	if err != nil {
		t.Fatal(err)
	}
	if method != http.MethodPost || path != "/v1/items/item-1/artifacts/2/inspection" {
		t.Fatalf("%s %s", method, path)
	}
	var sent map[string]any
	if err := json.Unmarshal([]byte(raw), &sent); err != nil {
		t.Fatal(err)
	}
	rows, _ := sent["findings"].([]any)
	if sent["userId"] != "user-ada" || sent["kind"] != "human" || sent["verdict"] != "findings" || sent["summary"] != summary || len(rows) != 1 {
		t.Fatalf("body %s", raw)
	}
	if got.Version != 2 || got.CreatedBy != "Ada" || !got.CreatedAt.Equal(when) || len(got.Inspections) != 2 {
		t.Fatalf("artifact %+v", got)
	}
	if len(got.Inspections[0].Findings) != 1 || got.Inspections[0].Findings[0].Text != "Spec has no error case for 429." || got.Inspections[0].Findings[0].Severity != "major" {
		t.Fatalf("findings %+v", got.Inspections[0].Findings)
	}
	if got.Inspections[1].Findings == nil || len(got.Inspections[1].Findings) != 0 || got.Inspections[1].Summary != nil {
		t.Fatalf("empty findings %+v", got.Inspections[1])
	}

	reply = `{"version":3,"stationId":"s","type":"text","status":"current","content":"x","note":null,"createdBy":"Ada","createdAt":"2026-12-13T08:00:00Z","inspections":null}`
	got, err = c.RecordInspection(context.Background(), "a/b", 3, board.NewInspection{UserID: "user-ada", Kind: "agent", Verdict: "pass"})
	if err != nil {
		t.Fatal(err)
	}
	if path != "/v1/items/a%2Fb/artifacts/3/inspection" {
		t.Fatal(path)
	}
	sent = map[string]any{}
	if err := json.Unmarshal([]byte(raw), &sent); err != nil {
		t.Fatal(err)
	}
	if _, ok := sent["findings"]; ok {
		t.Fatalf("findings present %s", raw)
	}
	if _, ok := sent["summary"]; ok {
		t.Fatalf("summary present %s", raw)
	}
	if sent["userId"] != "user-ada" || sent["kind"] != "agent" || sent["verdict"] != "pass" || got.Inspections == nil || len(got.Inspections) != 0 {
		t.Fatalf("optional %s inspections %#v", raw, got.Inspections)
	}

	cases := []struct {
		status int
		body   string
		code   string
		msg    string
	}{
		{http.StatusBadRequest, `{"error":{"code":"invalid_request","message":"verdict must be pass or findings"}}`, "invalid_request", "verdict must be pass or findings"},
		{http.StatusNotFound, `{"error":{"code":"not_found","message":"artifact not found"}}`, "not_found", "artifact not found"},
		{http.StatusConflict, `{"error":{"code":"not_inspectable","message":"item is not open for inspection"}}`, "not_inspectable", "item is not open for inspection"},
		{http.StatusConflict, `{"error":{"code":"already_claimed","message":"item is claimed by someone else"}}`, "already_claimed", "item is claimed by someone else"},
		{http.StatusInternalServerError, `nope`, "internal", "board request failed"},
	}
	for _, tc := range cases {
		status, reply = tc.status, tc.body
		_, err := c.RecordInspection(context.Background(), "item-1", 2, board.NewInspection{UserID: "user-ada", Kind: "human", Verdict: "pass"})
		var api *board.APIError
		if !errors.As(err, &api) || api.Status != tc.status || api.Code != tc.code || api.Message != tc.msg {
			t.Fatalf("status %d err %v", tc.status, err)
		}
	}
}
