package httpapi_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/gateway/internal/board" // pragma: allowlist secret
)

func TestRecordInspectionSession(t *testing.T) {
	when := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	summary := "One gap against the guidelines."
	items := &fakeBoard{inspectReply: &board.Artifact{
		Version: 2, StationID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", Type: "text", Status: "current",
		Content: "# spec", CreatedBy: "Ada Lovelace", CreatedAt: when,
		Inspections: []board.Inspection{{
			By: "Ada Lovelace", UserID: "user-ada", Kind: "human", Verdict: "findings",
			Findings: []board.Finding{{Text: "Spec has no error case for 429.", Severity: "major"}},
			Summary:  &summary, At: when,
		}},
	}}
	srv := artifactServer(t, adaUser(), items, nil)
	body := `{"verdict":"findings","findings":[{"text":"Spec has no error case for 429.","severity":"major"}],"summary":"One gap against the guidelines."}`
	resp := keyCall(t, srv, http.MethodPost, inspectionPath(artifactID, "2"), body, "", "assemble", "sess")
	raw := readBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%d %s", resp.StatusCode, raw)
	}
	in := items.inspectIn
	if items.inspects != 1 || items.inspectItem != artifactID || items.inspectVer != 2 || in.UserID != "user-ada" || in.Kind != "human" || in.Verdict != "findings" {
		t.Fatalf("call item %s v%d %+v", items.inspectItem, items.inspectVer, in)
	}
	if in.Summary == nil || *in.Summary != summary || in.Findings == nil || len(*in.Findings) != 1 || (*in.Findings)[0].Text != "Spec has no error case for 429." || (*in.Findings)[0].Severity != "major" {
		t.Fatalf("forwarded summary %#v findings %+v", in.Summary, in.Findings)
	}
	for _, want := range []string{`"inspections":[`, `"by":"Ada Lovelace"`, `"userId":"user-ada"`, `"kind":"human"`, `"verdict":"findings"`, `"severity":"major"`, `"summary":"One gap against the guidelines."`} {
		if !strings.Contains(raw, want) {
			t.Fatalf("missing %s in %s", want, raw)
		}
	}
	if strings.Contains(raw, `"inspections":null`) || strings.Contains(raw, `"findings":null`) {
		t.Fatalf("null slice %s", raw)
	}
}

func TestRecordInspectionKind(t *testing.T) {
	items := &fakeBoard{}
	srv := keyGateway(t, keyAccounts(), nil, items, nil)
	type row struct {
		auth, header, cookie, body, kind, message string
		status                                    int
	}
	pass := `{"verdict":"pass"}`
	cases := []row{
		{bearer(apiKeySecret), "", "", pass, "agent", "", http.StatusOK},
		{bearer(apiKeySecret), "nope", "", `{"verdict":"pass","kind":"human"}`, "human", "", http.StatusOK},
		{bearer(apiKeySecret), "", "", `{"verdict":"pass","kind":"agent"}`, "agent", "", http.StatusOK},
		{"", "assemble", "sess", `{"verdict":"pass","kind":"human"}`, "human", "", http.StatusOK},
		{"", "assemble", "sess", `{"verdict":"pass","kind":"agent"}`, "", "kind must be human for a browser session", http.StatusBadRequest},
		{"", "assemble", "sess", `{"verdict":"pass","kind":null}`, "", "kind must be human for a browser session", http.StatusBadRequest},
		{bearer(apiKeySecret), "", "", `{"verdict":"pass","kind":"robot"}`, "", "kind must be human or agent", http.StatusBadRequest},
		{bearer(apiKeySecret), "", "", `{"verdict":"pass","kind":null}`, "", "kind must be human or agent", http.StatusBadRequest},
	}
	calls := 0
	for _, tc := range cases {
		resp := keyCall(t, srv, http.MethodPost, inspectionPath(artifactID, "2"), tc.body, tc.auth, tc.header, tc.cookie)
		if resp.StatusCode != tc.status {
			t.Fatalf("%s %d %s", tc.body, resp.StatusCode, readBody(t, resp))
		}
		if tc.status == http.StatusOK {
			calls++
			resp.Body.Close()
			if items.inspects != calls || items.inspectIn.Kind != tc.kind || items.inspectIn.UserID != apiOwner {
				t.Fatalf("%s kind %s user %s calls %d", tc.body, items.inspectIn.Kind, items.inspectIn.UserID, items.inspects)
			}
			continue
		}
		assertExactError(t, resp, "invalid_request", tc.message)
		if items.inspects != calls {
			t.Fatalf("%s called the board", tc.body)
		}
	}
	nulls := keyCall(t, srv, http.MethodPost, inspectionPath(artifactID, "2"), `{"verdict":"pass","findings":null,"summary":null}`, bearer(apiKeySecret), "", "")
	nulls.Body.Close()
	if nulls.StatusCode != http.StatusOK || items.inspectIn.Findings != nil || items.inspectIn.Summary != nil || items.inspectIn.Kind != "agent" {
		t.Fatalf("nulls %d findings %#v summary %#v", nulls.StatusCode, items.inspectIn.Findings, items.inspectIn.Summary)
	}
}

func TestRecordInspectionRejectsBadJSON(t *testing.T) {
	items := &fakeBoard{}
	srv := artifactServer(t, adaUser(), items, nil)
	bodies := []string{
		`{"verdict":"pass","userId":"user-ada"}`,
		`{"verdict":1}`,
		`{"verdict":"pass","kind":1}`,
		"not-json",
		"",
		"[]",
		`{"verdict":"` + strings.Repeat("a", 1<<20) + `"}`,
	}
	for _, body := range bodies {
		resp := keyCall(t, srv, http.MethodPost, inspectionPath(artifactID, "2"), body, "", "assemble", "sess")
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("body len %d status %d", len(body), resp.StatusCode)
		}
		assertExactError(t, resp, "invalid_request", "invalid JSON body")
	}
	if items.inspects != 0 {
		t.Fatalf("inspects %d", items.inspects)
	}
}

func TestRecordInspectionBoardErrors(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	items := &fakeBoard{}
	srv := artifactServer(t, adaUser(), items, log)
	items.inspectErr = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "verdict must be pass or findings"}
	missing := keyCall(t, srv, http.MethodPost, inspectionPath(artifactID, "2"), `{}`, "", "assemble", "sess")
	if missing.StatusCode != http.StatusBadRequest || items.inspectIn.Verdict != "" || items.inspectIn.Kind != "human" || items.inspectIn.UserID != "user-ada" {
		t.Fatalf("missing %d verdict %q kind %s", missing.StatusCode, items.inspectIn.Verdict, items.inspectIn.Kind)
	}
	assertExactError(t, missing, "invalid_request", "verdict must be pass or findings")

	messages := []string{
		"a findings verdict needs at least one finding",
		"a pass cannot have a major finding",
		"findings must have at most 50 entries",
		"finding text is required",
		"finding text must be at most 2000 characters",
		"severity must be minor or major",
		"summary must be at most 2000 characters",
		"version must be a positive integer",
		"unknown user",
	}
	for _, message := range messages {
		items.inspectErr = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: message}
		resp := keyCall(t, srv, http.MethodPost, inspectionPath(artifactID, "2"), `{"verdict":"findings"}`, "", "assemble", "sess")
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s status %d", message, resp.StatusCode)
		}
		assertExactError(t, resp, "invalid_request", message)
	}
	items.inspectErr = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request"}
	empty := keyCall(t, srv, http.MethodPost, inspectionPath(artifactID, "2"), `{"verdict":"pass"}`, "", "assemble", "sess")
	assertExactError(t, empty, "invalid_request", "invalid request")

	for _, message := range []string{"item not found", "artifact not found", "gone"} {
		items.inspectErr = &board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: message}
		resp := keyCall(t, srv, http.MethodPost, inspectionPath(artifactID, "2"), `{"verdict":"pass"}`, "", "assemble", "sess")
		want := message
		if message == "gone" {
			want = "item not found"
		}
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("%s status %d", message, resp.StatusCode)
		}
		assertExactError(t, resp, "not_found", want)
	}
	conflicts := []struct{ code, message string }{
		{"not_inspectable", "item is not open for inspection"},
		{"not_inspectable", "only the current version can be inspected"},
		{"already_claimed", "item is claimed by someone else"},
	}
	for _, tc := range conflicts {
		items.inspectErr = &board.APIError{Status: http.StatusConflict, Code: tc.code, Message: tc.message}
		resp := keyCall(t, srv, http.MethodPost, inspectionPath(artifactID, "2"), `{"verdict":"pass"}`, "", "assemble", "sess")
		if resp.StatusCode != http.StatusConflict {
			t.Fatalf("%s status %d", tc.code, resp.StatusCode)
		}
		assertExactError(t, resp, tc.code, tc.message)
	}

	const sentinel = "SENTINEL-finding-text"
	const summarySentinel = "SENTINEL-summary"
	logs.Reset()
	internal := []error{
		&board.APIError{Status: http.StatusConflict, Code: "other", Message: "nope"},
		&board.APIError{Status: http.StatusInternalServerError, Code: "internal", Message: "board request failed"},
		context.DeadlineExceeded,
		errors.New("connection refused"),
	}
	body := `{"verdict":"findings","findings":[{"text":"` + sentinel + `","severity":"major"}],"summary":"` + summarySentinel + `"}`
	for _, err := range internal {
		items.inspectErr = err
		resp := keyCall(t, srv, http.MethodPost, inspectionPath(artifactID, "2"), body, "", "assemble", "sess")
		if resp.StatusCode != http.StatusInternalServerError {
			t.Fatalf("%v status %d", err, resp.StatusCode)
		}
		assertExactError(t, resp, "internal", "internal error")
	}
	if strings.Contains(logs.String(), sentinel) || strings.Contains(logs.String(), summarySentinel) || !strings.Contains(logs.String(), "connection refused") {
		t.Fatalf("log %s", logs.String())
	}
}

func TestRecordInspectionAuth(t *testing.T) {
	items := &fakeBoard{}
	srv := artifactServer(t, adaUser(), items, nil)
	body := `{"verdict":"pass"}`
	noHeader := keyCall(t, srv, http.MethodPost, inspectionPath(artifactID, "2"), body, "", "", "sess")
	if noHeader.StatusCode != http.StatusForbidden {
		t.Fatalf("csrf %d", noHeader.StatusCode)
	}
	assertExactError(t, noHeader, "forbidden", "missing X-Requested-With header")
	none := keyCall(t, srv, http.MethodPost, inspectionPath(artifactID, "2"), body, "", "assemble", "")
	if none.StatusCode != http.StatusUnauthorized {
		t.Fatalf("auth %d", none.StatusCode)
	}
	assertExactError(t, none, "unauthenticated", "authentication required")
	badVer := keyCall(t, srv, http.MethodPost, inspectionPath(artifactID, "abc"), body, "", "assemble", "sess")
	if badVer.StatusCode != http.StatusBadRequest {
		t.Fatalf("version %d", badVer.StatusCode)
	}
	assertExactError(t, badVer, "invalid_request", "invalid request")
	if items.inspects != 0 {
		t.Fatalf("inspects %d", items.inspects)
	}

	keyed := &fakeBoard{}
	keys := keyGateway(t, keyAccounts(), nil, keyed, nil)
	badKey := keyCall(t, keys, http.MethodPost, inspectionPath(artifactID, "2"), body, bearer("asm_"+strings.Repeat("b", 43)), "", "sess")
	if badKey.StatusCode != http.StatusUnauthorized || badKey.Header.Get("WWW-Authenticate") != "Bearer" {
		t.Fatalf("key %d www %q", badKey.StatusCode, badKey.Header.Get("WWW-Authenticate"))
	}
	assertExactError(t, badKey, "unauthenticated", "invalid API key")
	if keyed.inspects != 0 {
		t.Fatalf("inspects %d", keyed.inspects)
	}
}

func inspectionPath(id, version string) string {
	return "/api/items/" + id + "/artifacts/" + version + "/inspection"
}

func (*lineBoard) RecordInspection(context.Context, string, int, board.NewInspection) (board.Artifact, error) {
	return board.Artifact{}, nil
}

func (*lineBoard) ListDecisions(context.Context, string, time.Time, *string) (board.DecisionPage, error) {
	return board.DecisionPage{Decisions: []board.Decision{}}, nil
}

func (*lineBoard) ListItemDecisions(context.Context, string, *string) (board.DecisionPage, error) {
	return board.DecisionPage{Decisions: []board.Decision{}}, nil
}
