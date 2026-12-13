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

	"github.com/Izmno/assemble/services/gateway/internal/accounts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/board"    // pragma: allowlist secret
)

func reviewPath(id string) string { return "/api/items/" + id + "/review" }

func reviewErr(t *testing.T, srv *httptest.Server, method, path, body, auth, csrf, cookie string, status int, code, message string) {
	t.Helper()
	resp := keyCall(t, srv, method, path, body, auth, csrf, cookie)
	if resp.StatusCode != status {
		t.Fatalf("%s %s %d", method, path, resp.StatusCode)
	}
	assertExactError(t, resp, code, message)
}

func TestReviewDecisions(t *testing.T) {
	when := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
	items := &fakeBoard{}
	srv := artifactServer(t, adaUser(), items, nil)
	resp := keyCall(t, srv, http.MethodPost, reviewPath(artifactID), `{"decision":"approve","comment":"Looks good"}`, "", "assemble", "sess")
	raw := readBody(t, resp)
	if resp.StatusCode != http.StatusOK || items.reviews != 1 || items.reviewID != artifactID || items.reviewIn.UserID != "user-ada" || items.reviewIn.Decision != "approve" || items.reviewIn.Comment == nil || *items.reviewIn.Comment != "Looks good" || items.reviewIn.TargetStationID != nil {
		t.Fatalf("%d %+v %s", resp.StatusCode, items.reviewIn, raw)
	}
	for _, want := range []string{`"status":"in_progress"`, `"stationId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"`, `"title":"Rate limit"`, `"createdBy":"Ada Lovelace"`, `"description":null`, `"source":null`} {
		if !strings.Contains(raw, want) || strings.Contains(raw, "Looks good") {
			t.Fatalf("missing %s in %s", want, raw)
		}
	}
	for _, body := range []string{`{"decision":"approve"}`, `{"decision":"approve","comment":null}`, `{"decision":"approve","targetStationId":null}`} {
		got := keyCall(t, srv, http.MethodPost, reviewPath(artifactID), body, "", "assemble", "sess")
		got.Body.Close()
		if got.StatusCode != http.StatusOK || items.reviewIn.Comment != nil || items.reviewIn.UserID != "user-ada" || items.reviewIn.Decision != "approve" || items.reviewIn.TargetStationID != nil {
			t.Fatalf("%s %d %+v", body, got.StatusCode, items.reviewIn)
		}
	}
	changes := keyCall(t, srv, http.MethodPost, reviewPath(artifactID), `{"decision":"request_changes","comment":"Count per account, not per IP."}`, "", "assemble", "sess")
	raw = readBody(t, changes)
	if changes.StatusCode != http.StatusOK || items.reviewIn.Decision != "request_changes" || items.reviewIn.TargetStationID != nil || items.reviewIn.Comment == nil || *items.reviewIn.Comment != "Count per account, not per IP." || !strings.Contains(raw, `"status":"changes_requested"`) || strings.Contains(raw, "Count per account") {
		t.Fatalf("%d %+v %s", changes.StatusCode, items.reviewIn, raw)
	}
	station := stationA
	items.reviewReply = &board.Item{
		ID: artifactID, Title: "Rate limit", CreatedBy: "Ada Lovelace", CreatedAt: when,
		StationID: &station, Status: "done", StatusChangedAt: when,
	}
	done := keyCall(t, srv, http.MethodPost, reviewPath(artifactID), `{"decision":"approve","comment":"ship it"}`, "", "assemble", "sess")
	raw = readBody(t, done)
	if done.StatusCode != http.StatusOK || !strings.Contains(raw, `"status":"done"`) || !strings.Contains(raw, `"stationId":"`+stationA) || strings.Contains(raw, "ship it") || items.reviewIn.TargetStationID != nil || items.reviews != 6 {
		t.Fatalf("%d reviews %d %s", done.StatusCode, items.reviews, raw)
	}
	target := "7a20c1d4-0000-4000-8000-000000000001"
	note := "The proposal must cover per-account limits first."
	items.reviewReply = &board.Item{
		ID: artifactID, Title: "Rate limit", CreatedBy: "Ada Lovelace", CreatedAt: when,
		StationID: &target, Status: "changes_requested", StatusChangedAt: when,
	}
	sent := keyCall(t, srv, http.MethodPost, reviewPath(artifactID), `{"decision":"send_back","targetStationId":"`+target+`","comment":"`+note+`"}`, "", "assemble", "sess")
	raw = readBody(t, sent)
	in := items.reviewIn
	if sent.StatusCode != http.StatusOK || in.UserID != "user-ada" || in.Decision != "send_back" || in.TargetStationID == nil || *in.TargetStationID != target || in.Comment == nil || *in.Comment != note || !strings.Contains(raw, `"status":"changes_requested"`) || !strings.Contains(raw, `"stationId":"`+target) || strings.Contains(raw, "per-account") || items.reviews != 7 {
		t.Fatalf("%d %+v %s", sent.StatusCode, in, raw)
	}
}

func TestReviewAuth(t *testing.T) {
	items := &fakeBoard{}
	users := keyAccounts()
	users.bySession = map[string]accounts.User{"sess": {ID: "user-ada"}}
	srv := keyGateway(t, users, nil, items, nil)
	for _, header := range []string{"", "assemble", "nope"} {
		resp := keyCall(t, srv, http.MethodPost, reviewPath(artifactID), `{"decision":"approve"}`, bearer(apiKeySecret), header, "")
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || items.reviewIn.UserID != apiOwner || items.reviewIn.Decision != "approve" {
			t.Fatalf("header %q %d %+v", header, resp.StatusCode, items.reviewIn)
		}
	}
	if users.keyHits != 3 || users.sessions != 0 || users.lastKey != apiKeySecret {
		t.Fatalf("hits %d sessions %d", users.keyHits, users.sessions)
	}
	note := "Count per account, not per IP."
	changes := keyCall(t, srv, http.MethodPost, reviewPath(artifactID), `{"decision":"request_changes","comment":"`+note+`"}`, bearer(apiKeySecret), "", "")
	changes.Body.Close()
	if changes.StatusCode != http.StatusOK || items.reviewIn.UserID != apiOwner || items.reviewIn.Decision != "request_changes" || items.reviewIn.Comment == nil || *items.reviewIn.Comment != note || items.reviewIn.TargetStationID != nil {
		t.Fatalf("changes %d %+v", changes.StatusCode, items.reviewIn)
	}
	target := "7a20c1d4-0000-4000-8000-000000000001"
	back := "The proposal must cover per-account limits first."
	sent := keyCall(t, srv, http.MethodPost, reviewPath(artifactID), `{"decision":"send_back","targetStationId":"`+target+`","comment":"`+back+`"}`, bearer(apiKeySecret), "nope", "")
	sent.Body.Close()
	in := items.reviewIn
	if sent.StatusCode != http.StatusOK || in.UserID != apiOwner || in.Decision != "send_back" || in.TargetStationID == nil || *in.TargetStationID != target || in.Comment == nil || *in.Comment != back {
		t.Fatalf("send %d %+v", sent.StatusCode, in)
	}
	both := keyCall(t, srv, http.MethodPost, reviewPath(artifactID), `{"decision":"approve"}`, bearer(apiKeySecret), "", "sess")
	both.Body.Close()
	if both.StatusCode != http.StatusOK || items.reviewIn.UserID != apiOwner || users.sessions != 0 {
		t.Fatalf("both %d user %s sessions %d", both.StatusCode, items.reviewIn.UserID, users.sessions)
	}
	hits, sessions, reviews := users.keyHits, users.sessions, items.reviews
	// A blank token is trimmed on the wire, so the header is set on the request the handler sees.
	h := keyHandler(t, users, nil, items, nil)
	for _, token := range []string{"", "   "} {
		req := httptest.NewRequest(http.MethodPost, reviewPath(artifactID), strings.NewReader(`{"decision":"approve","comment":"secret note"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Requested-With", "nope")
		req.AddCookie(&http.Cookie{Name: "assemble_session", Value: "sess"})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		raw := rec.Body.String()
		if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") != "Bearer" || rec.Header().Get("Set-Cookie") != "" || !strings.Contains(raw, `"unauthenticated"`) || !strings.Contains(raw, "invalid API key") || strings.Contains(raw, "secret note") {
			t.Fatalf("blank %d %s", rec.Code, raw)
		}
	}
	for _, token := range []string{strings.Repeat("k", 513), "asm_" + strings.Repeat("b", 43)} {
		resp := keyCall(t, srv, http.MethodPost, reviewPath(artifactID), `{"decision":"approve","comment":"secret note"}`, bearer(token), "nope", "sess")
		if resp.StatusCode != http.StatusUnauthorized || resp.Header.Get("WWW-Authenticate") != "Bearer" || resp.Header.Get("Set-Cookie") != "" {
			t.Fatalf("rejected %d %q", resp.StatusCode, resp.Header.Get("WWW-Authenticate"))
		}
		assertExactError(t, resp, "unauthenticated", "invalid API key")
	}
	if items.reviews != reviews || users.sessions != sessions || users.keyHits != hits+1 {
		t.Fatalf("reviews %d sessions %d hits %d", items.reviews, users.sessions, users.keyHits)
	}
	cookieUsers := adaUser()
	cookieSrv := artifactServer(t, cookieUsers, items, nil)
	for _, tc := range []struct {
		cookie, header, code, message string
		status                        int
	}{
		{"sess", "", "forbidden", "missing X-Requested-With header", http.StatusForbidden},
		{"sess", "nope", "forbidden", "missing X-Requested-With header", http.StatusForbidden},
		{"", "", "forbidden", "missing X-Requested-With header", http.StatusForbidden},
		{"", "assemble", "unauthenticated", "authentication required", http.StatusUnauthorized},
	} {
		reviewErr(t, cookieSrv, http.MethodPost, reviewPath(artifactID), `{"decision":"approve"}`, "", tc.header, tc.cookie, tc.status, tc.code, tc.message)
	}
	staleUsers := adaUser()
	staleUsers.bySession = map[string]accounts.User{}
	stale := keyCall(t, artifactServer(t, staleUsers, items, nil), http.MethodPost, reviewPath(artifactID), `{"decision":"approve"}`, "", "assemble", "stale")
	if stale.StatusCode != http.StatusUnauthorized || !strings.Contains(stale.Header.Get("Set-Cookie"), "assemble_session=;") {
		t.Fatalf("stale %d %q", stale.StatusCode, stale.Header.Get("Set-Cookie"))
	}
	assertExactError(t, stale, "unauthenticated", "authentication required")
	basic := keyCall(t, cookieSrv, http.MethodPost, reviewPath(artifactID), `{"decision":"approve"}`, "Basic "+apiKeySecret, "assemble", "sess")
	basic.Body.Close()
	if basic.StatusCode != http.StatusOK || items.reviewIn.UserID != "user-ada" || cookieUsers.keyHits != 0 || cookieUsers.sessions != 1 || items.reviews != reviews+1 {
		t.Fatalf("basic %d user %s reviews %d", basic.StatusCode, items.reviewIn.UserID, items.reviews)
	}
	for _, tc := range []struct {
		status        int
		code, message string
	}{
		{http.StatusBadRequest, "invalid_request", "comment is required"},
		{http.StatusConflict, "not_reviewable", "item is not awaiting review"},
		{http.StatusConflict, "open_questions", "a question at this station is unanswered"},
		{http.StatusConflict, "inspection_blocking", "a major inspection finding blocks approval"},
		{http.StatusConflict, "send_back_not_allowed", "this station does not allow sending back to that station"},
	} {
		items.reviewErr = &board.APIError{Status: tc.status, Code: tc.code, Message: tc.message}
		before := items.reviews
		reviewErr(t, srv, http.MethodPost, reviewPath(artifactID), `{"decision":"approve"}`, bearer(apiKeySecret), "nope", "", tc.status, tc.code, tc.message)
		if items.reviewIn.UserID != apiOwner || items.reviews != before+1 {
			t.Fatalf("key %s %s reviews %d", tc.code, items.reviewIn.UserID, items.reviews)
		}
		reviewErr(t, cookieSrv, http.MethodPost, reviewPath(artifactID), `{"decision":"approve"}`, "", "assemble", "sess", tc.status, tc.code, tc.message)
		if items.reviewIn.UserID != "user-ada" || items.reviews != before+2 {
			t.Fatalf("session %s %s reviews %d", tc.code, items.reviewIn.UserID, items.reviews)
		}
	}
}

func TestReviewKeyLog(t *testing.T) {
	const sentinel = "SENTINEL-review-comment"
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	srv := keyGateway(t, keyAccounts(), nil, &fakeBoard{reviewErr: errors.New("connection refused")}, log)
	body := `{"decision":"approve","comment":"` + sentinel + `"}`
	bad := keyCall(t, srv, http.MethodPost, reviewPath(artifactID), body, bearer(apiKeySecret), "", "")
	bad.Body.Close()
	text := logs.String()
	if bad.StatusCode != http.StatusInternalServerError || !strings.Contains(text, `"key":"`+apiKeyID+`"`) || strings.Contains(text, apiKeySecret) || strings.Contains(text, sentinel) {
		t.Fatalf("status %d log %s", bad.StatusCode, text)
	}
}

func TestReviewRejectsBody(t *testing.T) {
	items := &fakeBoard{}
	srv := artifactServer(t, adaUser(), items, nil)
	for _, body := range []string{
		"not-json", "[]", `"text"`, "", "true",
		`{"decision":"approve","comment":1}`,
		`{"decision":1}`,
		`{"decision":"approve","userId":"user-ada"}`,
		`{"decision":"send_back","targetStationId":1}`,
		`{"decision":"approve","extra":true}`,
		`{"decision":"approve","comment":"` + strings.Repeat("a", 1<<20) + `"}`,
	} {
		reviewErr(t, srv, http.MethodPost, reviewPath(artifactID), body, "", "assemble", "sess", http.StatusBadRequest, "invalid_request", "invalid JSON body")
	}
	for _, body := range []string{
		`{}`,
		`{"comment":"x"}`,
		`{"decision":null}`,
		`{"decision":"APPROVE"}`,
		`{"decision":""}`,
		`{"decision":"approve "}`,
	} {
		reviewErr(t, srv, http.MethodPost, reviewPath(artifactID), body, "", "assemble", "sess", http.StatusBadRequest, "invalid_request", "decision must be approve, request_changes or send_back")
	}
	if items.reviews != 0 {
		t.Fatalf("reviews %d", items.reviews)
	}
}

func TestReviewBoardErrors(t *testing.T) {
	items := &fakeBoard{}
	srv := artifactServer(t, adaUser(), items, nil)
	before := items.reviews
	items.reviewErr = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "comment is required"}
	reviewErr(t, srv, http.MethodPost, reviewPath(artifactID), `{"decision":"request_changes"}`, "", "assemble", "sess", http.StatusBadRequest, "invalid_request", "comment is required")
	if items.reviews != before+1 || items.reviewIn.Comment != nil || items.reviewIn.TargetStationID != nil || items.reviewIn.Decision != "request_changes" || items.reviewIn.UserID != "user-ada" {
		t.Fatalf("%d %+v", items.reviews, items.reviewIn)
	}
	for _, message := range []string{"comment must be at most 2000 characters", "unknown user"} {
		items.reviewErr = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: message}
		reviewErr(t, srv, http.MethodPost, reviewPath(artifactID), `{"decision":"approve","comment":"x"}`, "", "assemble", "sess", http.StatusBadRequest, "invalid_request", message)
	}
	items.reviewErr = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request"}
	reviewErr(t, srv, http.MethodPost, reviewPath(artifactID), `{"decision":"approve"}`, "", "assemble", "sess", http.StatusBadRequest, "invalid_request", "invalid request")
	items.reviewErr = &board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "no such item"}
	for _, id := range []string{"not-a-uuid", "a%20b", "a%2Fb"} {
		reviewErr(t, srv, http.MethodPost, reviewPath(id), `{"decision":"approve"}`, "", "assemble", "sess", http.StatusNotFound, "not_found", "item not found")
	}
	if items.reviewID != "a/b" {
		t.Fatalf("id %q", items.reviewID)
	}
	for _, tc := range []struct{ code, message string }{
		{"not_reviewable", "item is not awaiting review"},
		{"not_reviewable", "item is not at a station on the line"},
		{"open_questions", "a question at this station is unanswered"},
		{"inspection_blocking", "a major inspection finding blocks approval"},
		{"send_back_not_allowed", "this station does not allow sending back to that station"},
	} {
		items.reviewErr = &board.APIError{Status: http.StatusConflict, Code: tc.code, Message: tc.message}
		reviewErr(t, srv, http.MethodPost, reviewPath(artifactID), `{"decision":"approve"}`, "", "assemble", "sess", http.StatusConflict, tc.code, tc.message)
	}
	for _, err := range []error{
		&board.APIError{Status: http.StatusConflict, Code: "other", Message: "no"},
		&board.APIError{Status: http.StatusInternalServerError, Code: "internal", Message: "board request failed"},
		&board.APIError{Status: http.StatusBadGateway, Code: "internal", Message: "board request failed"},
		errors.New("connection refused"),
		context.DeadlineExceeded,
		errors.New("decode board response: invalid character"),
	} {
		items.reviewErr = err
		reviewErr(t, srv, http.MethodPost, reviewPath(artifactID), `{"decision":"approve","comment":"hidden"}`, "", "assemble", "sess", http.StatusInternalServerError, "internal", "internal error")
	}
}

func TestReviewMethods(t *testing.T) {
	items := &fakeBoard{}
	srv := artifactServer(t, adaUser(), items, nil)
	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
		reviewErr(t, srv, method, reviewPath(artifactID), `{"decision":"approve"}`, "", "assemble", "sess", http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
	}
	reviewErr(t, srv, http.MethodPost, reviewPath(artifactID)+"/", `{"decision":"approve"}`, "", "assemble", "sess", http.StatusNotFound, "not_found", "not found")
	if items.reviews != 0 {
		t.Fatalf("reviews %d", items.reviews)
	}
}

func TestReviewSendBack(t *testing.T) {
	target := "7a20c1d4-0000-4000-8000-000000000001"
	items := &fakeBoard{}
	srv := artifactServer(t, adaUser(), items, nil)
	for _, tc := range []struct {
		body, decision, message, target string
		hasTarget, hasComment           bool
	}{
		{`{"decision":"send_back","comment":"back"}`, "send_back", "targetStationId is required for send_back", "", false, true},
		{`{"decision":"send_back","targetStationId":null,"comment":"back"}`, "send_back", "targetStationId is required for send_back", "", false, true},
		{`{"decision":"send_back","targetStationId":"","comment":"back"}`, "send_back", "targetStationId is required for send_back", "", true, true},
		{`{"decision":"send_back","targetStationId":"` + target + `"}`, "send_back", "comment is required", target, true, false},
		{`{"decision":"send_back","targetStationId":"` + target + `","comment":null}`, "send_back", "comment is required", target, true, false},
		{`{"decision":"approve","targetStationId":"` + target + `"}`, "approve", "targetStationId is only allowed with send_back", target, true, false},
		{`{"decision":"request_changes","targetStationId":"` + target + `"}`, "request_changes", "targetStationId is only allowed with send_back", target, true, false},
		{`{"decision":"send_back","targetStationId":"` + target + `","comment":"back"}`, "send_back", "target must be an earlier station on the line", target, true, true},
	} {
		items.reviewErr = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: tc.message}
		before := items.reviews
		reviewErr(t, srv, http.MethodPost, reviewPath(artifactID), tc.body, "", "assemble", "sess", http.StatusBadRequest, "invalid_request", tc.message)
		gotTarget, gotComment := items.reviewIn.TargetStationID != nil, items.reviewIn.Comment != nil
		if items.reviews != before+1 || items.reviewIn.UserID != "user-ada" || items.reviewIn.Decision != tc.decision || gotTarget != tc.hasTarget || gotComment != tc.hasComment || (tc.hasTarget && *items.reviewIn.TargetStationID != tc.target) || (tc.hasComment && *items.reviewIn.Comment != "back") {
			t.Fatalf("%s %+v", tc.body, items.reviewIn)
		}
	}
	before := items.reviews
	body := `{"decision":"send_back","targetStationId":"` + target + `","comment":"back"}`
	reviewErr(t, srv, http.MethodPost, reviewPath(artifactID), body, "", "", "sess", http.StatusForbidden, "forbidden", "missing X-Requested-With header")
	if items.reviews != before {
		t.Fatalf("reviews %d", items.reviews)
	}
}

func TestReviewLogsOmitComment(t *testing.T) {
	const sentinel = "SENTINEL-review-comment"
	const target = "7a20c1d4-0000-4000-8000-000000000099"
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	items := &fakeBoard{reviewErr: errors.New("connection refused")}
	srv := artifactServer(t, adaUser(), items, log)
	body := `{"decision":"send_back","targetStationId":"` + target + `","comment":"` + sentinel + `"}`
	bad := keyCall(t, srv, http.MethodPost, reviewPath(artifactID), body, "", "assemble", "sess")
	bad.Body.Close()
	if bad.StatusCode != http.StatusInternalServerError || strings.Contains(logs.String(), sentinel) || strings.Contains(logs.String(), target) || !strings.Contains(logs.String(), "connection refused") {
		t.Fatalf("status %d log %s", bad.StatusCode, logs.String())
	}
}
