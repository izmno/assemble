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

func messagePath(id string) string { return "/api/items/" + id + "/messages" }

func messageErr(t *testing.T, srv *httptest.Server, method, path, body, auth, csrf, cookie string, status int, code, message string) {
	t.Helper()
	resp := keyCall(t, srv, method, path, body, auth, csrf, cookie)
	if resp.StatusCode != status {
		t.Fatalf("%s %s %d", method, path, resp.StatusCode)
	}
	assertExactError(t, resp, code, message)
}

func TestListMessages(t *testing.T) {
	when := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	station := stationA
	question := "55555555-5555-4555-8555-555555555555"
	items := &fakeBoard{msgList: []board.Message{
		{ID: "m1", Kind: "comment", Role: "human", Author: "Ada", Body: "first", CreatedAt: when},
		{ID: "m2", StationID: &station, Kind: "question", Role: "builder", Author: "Grace", Body: "second", Resolved: true, CreatedAt: when.Add(time.Minute)},
		{ID: "m3", StationID: &station, Kind: "answer", Role: "inspector", Author: "Ada", Body: "third", ReplyTo: &question, CreatedAt: when.Add(2 * time.Minute)},
	}}
	srv := artifactServer(t, adaUser(), items, nil)
	resp := keyCall(t, srv, http.MethodGet, messagePath(artifactID), "", "", "", "sess")
	raw := readBody(t, resp)
	i1, i2, i3 := strings.Index(raw, `"id":"m1"`), strings.Index(raw, `"id":"m2"`), strings.Index(raw, `"id":"m3"`)
	if resp.StatusCode != http.StatusOK || items.msgLists != 1 || items.msgListID != artifactID || items.msgStation != nil || strings.Contains(raw, `"itemId"`) || strings.Contains(raw, `"createdBy"`) || i1 < 0 || i1 >= i2 || i2 >= i3 {
		t.Fatalf("%d station %v order %d %d %d %s", resp.StatusCode, items.msgStation, i1, i2, i3, raw)
	}
	for _, want := range []string{`"stationId":null`, `"replyTo":null`, `"stationId":"` + station, `"replyTo":"` + question + `"`, `"resolved":false`, `"resolved":true`, `"kind":"comment"`, `"role":"inspector"`} {
		if !strings.Contains(raw, want) {
			t.Fatalf("missing %s in %s", want, raw)
		}
	}
	for _, q := range []string{"inbox", stationA, "Inbox", ""} {
		got := keyCall(t, srv, http.MethodGet, messagePath(artifactID)+"?stationId="+q, "", "", "nope", "sess")
		got.Body.Close()
		if got.StatusCode != http.StatusOK || items.msgStation == nil || *items.msgStation != q {
			t.Fatalf("q %q %d %v", q, got.StatusCode, items.msgStation)
		}
	}
	before := items.msgLists
	repeated := keyCall(t, srv, http.MethodGet, messagePath(artifactID)+"?stationId=inbox&stationId="+stationA, "", "", "", "sess")
	if repeated.StatusCode != http.StatusBadRequest || items.msgLists != before {
		t.Fatalf("repeated %d lists %d", repeated.StatusCode, items.msgLists)
	}
	assertExactError(t, repeated, "invalid_request", "invalid request")
	none := keyCall(t, artifactServer(t, adaUser(), &fakeBoard{}, nil), http.MethodGet, messagePath(artifactID), "", "", "", "sess")
	if none.StatusCode != http.StatusOK || strings.TrimSpace(readBody(t, none)) != `{"messages":[]}` {
		t.Fatalf("empty %d", none.StatusCode)
	}
	users := keyAccounts()
	keyed := keyCall(t, keyGateway(t, users, nil, items, nil), http.MethodGet, messagePath(artifactID)+"?stationId=inbox", "", bearer(apiKeySecret), "", "")
	keyed.Body.Close()
	if keyed.StatusCode != http.StatusOK || users.sessions != 0 || items.msgStation == nil || *items.msgStation != "inbox" {
		t.Fatalf("key %d sessions %d", keyed.StatusCode, users.sessions)
	}
}

func TestCreateMessage(t *testing.T) {
	items := &fakeBoard{}
	srv := artifactServer(t, adaUser(), items, nil)
	resp := keyCall(t, srv, http.MethodPost, messagePath(artifactID), `{"kind":"comment","body":"  hello  "}`, "", "assemble", "sess")
	raw := readBody(t, resp)
	if resp.StatusCode != http.StatusCreated || items.msgCreates != 1 || items.msgItem != artifactID || items.msgIn.CreatedBy != "user-ada" || items.msgIn.Role != "human" || items.msgIn.Kind != "comment" || items.msgIn.Body != "  hello  " || items.msgIn.ReplyTo != nil || strings.Contains(raw, `"itemId"`) || strings.Contains(raw, `"createdBy"`) {
		t.Fatalf("%d %+v %s", resp.StatusCode, items.msgIn, raw)
	}
	for _, want := range []string{`"id":"44444444-4444-4444-8444-444444444444"`, `"author":"Ada Lovelace"`, `"stationId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"`, `"replyTo":null`, `"resolved":false`, `"body":"  hello  "`} {
		if !strings.Contains(raw, want) {
			t.Fatalf("missing %s in %s", want, raw)
		}
	}
	for _, body := range []string{`{"kind":"question","body":"why"}`, `{"kind":"question","role":"human","body":"why"}`, `{"kind":"comment","role":null,"body":"why","replyTo":null}`} {
		got := keyCall(t, srv, http.MethodPost, messagePath(artifactID), body, "", "assemble", "sess")
		got.Body.Close()
		if got.StatusCode != http.StatusCreated || items.msgIn.Role != "human" || items.msgIn.ReplyTo != nil || items.msgIn.CreatedBy != "user-ada" {
			t.Fatalf("%s %d %+v", body, got.StatusCode, items.msgIn)
		}
	}
	reply := "55555555-5555-4555-8555-555555555555"
	users := keyAccounts()
	keySrv := keyGateway(t, users, nil, items, nil)
	answer := keyCall(t, keySrv, http.MethodPost, messagePath(artifactID), `{"kind":"answer","role":"inspector","body":"Per account.","replyTo":"`+reply+`"}`, bearer(apiKeySecret), "", "")
	answer.Body.Close()
	if answer.StatusCode != http.StatusCreated || users.sessions != 0 || items.msgIn.CreatedBy != apiOwner || items.msgIn.Role != "inspector" || items.msgIn.Kind != "answer" || items.msgIn.Body != "Per account." || items.msgIn.ReplyTo == nil || *items.msgIn.ReplyTo != reply {
		t.Fatalf("answer %d %+v", answer.StatusCode, items.msgIn)
	}
	for _, role := range []string{"builder", "inspector", "human"} {
		got := keyCall(t, keySrv, http.MethodPost, messagePath(artifactID), `{"kind":"comment","role":"`+role+`","body":"x"}`, bearer(apiKeySecret), "nope", "")
		got.Body.Close()
		if got.StatusCode != http.StatusCreated || items.msgIn.Role != role || items.msgIn.CreatedBy != apiOwner {
			t.Fatalf("role %s %d %s", role, got.StatusCode, items.msgIn.Role)
		}
	}
	omitted := keyCall(t, keySrv, http.MethodPost, messagePath(artifactID), `{"kind":"comment","body":"x"}`, bearer(apiKeySecret), "", "")
	omitted.Body.Close()
	if omitted.StatusCode != http.StatusCreated || items.msgIn.Role != "human" {
		t.Fatalf("omitted %d %s", omitted.StatusCode, items.msgIn.Role)
	}
	items.msgErr = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "role must be human, builder, or inspector"}
	unknown := keyCall(t, keySrv, http.MethodPost, messagePath(artifactID), `{"kind":"comment","role":"robot","body":"x"}`, bearer(apiKeySecret), "", "")
	if unknown.StatusCode != http.StatusBadRequest || items.msgIn.Role != "robot" {
		t.Fatalf("unknown %d %s", unknown.StatusCode, items.msgIn.Role)
	}
	assertExactError(t, unknown, "invalid_request", "role must be human, builder, or inspector")
	items.msgErr = nil
	before := items.msgCreates
	for _, role := range []string{"builder", "inspector", "robot", ""} {
		messageErr(t, srv, http.MethodPost, messagePath(artifactID), `{"kind":"comment","role":"`+role+`","body":"x"}`, "", "assemble", "sess", http.StatusBadRequest, "invalid_request", "role must be human for a browser session")
	}
	if items.msgCreates != before {
		t.Fatalf("creates %d", items.msgCreates)
	}
}

func TestMessageAuthAndCSRF(t *testing.T) {
	items := &fakeBoard{}
	users := adaUser()
	srv := artifactServer(t, users, items, nil)
	for _, tc := range []struct {
		cookie, header, code, message string
		status                        int
	}{
		{"sess", "", "forbidden", "missing X-Requested-With header", http.StatusForbidden},
		{"sess", "nope", "forbidden", "missing X-Requested-With header", http.StatusForbidden},
		{"", "", "forbidden", "missing X-Requested-With header", http.StatusForbidden},
		{"", "assemble", "unauthenticated", "authentication required", http.StatusUnauthorized},
	} {
		messageErr(t, srv, http.MethodPost, messagePath(artifactID), `{"kind":"comment","body":"x"}`, "", tc.header, tc.cookie, tc.status, tc.code, tc.message)
	}
	messageErr(t, srv, http.MethodGet, messagePath(artifactID), "", "", "", "", http.StatusUnauthorized, "unauthenticated", "authentication required")
	if items.msgCreates != 0 || items.msgLists != 0 || users.sessions != 0 {
		t.Fatalf("creates %d lists %d sessions %d", items.msgCreates, items.msgLists, users.sessions)
	}
	users.bySession = map[string]accounts.User{}
	for _, call := range []struct{ method, header string }{{http.MethodGet, ""}, {http.MethodPost, "assemble"}} {
		stale := keyCall(t, srv, call.method, messagePath(artifactID), `{"kind":"comment","body":"x"}`, "", call.header, "stale")
		if stale.StatusCode != http.StatusUnauthorized || !strings.Contains(stale.Header.Get("Set-Cookie"), "assemble_session=;") {
			t.Fatalf("%s %d %q", call.method, stale.StatusCode, stale.Header.Get("Set-Cookie"))
		}
		assertExactError(t, stale, "unauthenticated", "authentication required")
	}
	keys := keyAccounts()
	h := keyHandler(t, keys, nil, items, nil)
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		req := httptest.NewRequest(method, messagePath(artifactID), strings.NewReader(`{"kind":"comment","body":"x"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer ")
		req.AddCookie(&http.Cookie{Name: "assemble_session", Value: "sess"})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") != "Bearer" || rec.Header().Get("Set-Cookie") != "" || !strings.Contains(rec.Body.String(), `"invalid API key"`) {
			t.Fatalf("%s %d %s", method, rec.Code, rec.Body.String())
		}
	}
	badSrv := httptest.NewServer(h)
	t.Cleanup(badSrv.Close)
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		resp := keyCall(t, badSrv, method, messagePath(artifactID), `{"kind":"comment","body":"x"}`, bearer("asm_"+strings.Repeat("b", 43)), "assemble", "sess")
		if resp.StatusCode != http.StatusUnauthorized || resp.Header.Get("Set-Cookie") != "" {
			t.Fatalf("%s %d %q", method, resp.StatusCode, resp.Header.Get("Set-Cookie"))
		}
		assertExactError(t, resp, "unauthenticated", "invalid API key")
	}
	if items.msgCreates != 0 || items.msgLists != 0 || keys.sessions != 0 {
		t.Fatalf("creates %d lists %d sessions %d", items.msgCreates, items.msgLists, keys.sessions)
	}
}

func TestMessageRejectsBadJSON(t *testing.T) {
	items := &fakeBoard{}
	srv := artifactServer(t, adaUser(), items, nil)
	for _, body := range []string{
		"not-json", "[]", `"text"`, "", `{"kind":"comment","body":1}`, `{"kind":1,"body":"x"}`, "true",
		`{"kind":"comment","body":"` + strings.Repeat("a", 1<<20) + `"}`,
		`{"kind":"comment","body":"x","createdBy":"user-ada"}`,
		`{"kind":"comment","body":"x","userId":"user-ada"}`,
		`{"kind":"comment","body":"x","extra":true}`,
	} {
		messageErr(t, srv, http.MethodPost, messagePath(artifactID), body, "", "assemble", "sess", http.StatusBadRequest, "invalid_request", "invalid JSON body")
	}
	if items.msgCreates != 0 {
		t.Fatalf("creates %d", items.msgCreates)
	}
}

func TestMessageBoardErrors(t *testing.T) {
	items := &fakeBoard{}
	srv := artifactServer(t, adaUser(), items, nil)
	for _, message := range []string{"body is required", "body must be at most 10000 characters", "replyTo is required", "replyTo must be a question id", "replyTo must be a question on this item", "replyTo is only allowed on an answer", "kind must be comment, question, or answer", "unknown user"} {
		items.msgErr = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: message}
		messageErr(t, srv, http.MethodPost, messagePath(artifactID), `{"kind":"answer","body":"x"}`, "", "assemble", "sess", http.StatusBadRequest, "invalid_request", message)
	}
	items.msgListErr = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "stationId must be a station id or inbox"}
	station := keyCall(t, srv, http.MethodGet, messagePath(artifactID)+"?stationId=Inbox", "", "", "", "sess")
	if station.StatusCode != http.StatusBadRequest || items.msgStation == nil || *items.msgStation != "Inbox" {
		t.Fatalf("station %d %v", station.StatusCode, items.msgStation)
	}
	assertExactError(t, station, "invalid_request", "stationId must be a station id or inbox")
	items.msgErr = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request"}
	messageErr(t, srv, http.MethodPost, messagePath(artifactID), `{"kind":"comment","body":""}`, "", "assemble", "sess", http.StatusBadRequest, "invalid_request", "invalid request")
	missing := &board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "no such item"}
	items.msgErr, items.msgListErr = missing, missing
	for _, call := range []struct{ method, path string }{
		{http.MethodGet, messagePath("not-a-uuid")},
		{http.MethodPost, messagePath("not-a-uuid")},
		{http.MethodGet, messagePath("a%20b")},
		{http.MethodPost, messagePath("a%20b")},
	} {
		header := ""
		if call.method == http.MethodPost {
			header = "assemble"
		}
		messageErr(t, srv, call.method, call.path, `{"kind":"comment","body":"x"}`, "", header, "sess", http.StatusNotFound, "not_found", "item not found")
	}
	if items.msgItem != "a b" || items.msgListID != "a b" {
		t.Fatalf("item %q list %q", items.msgItem, items.msgListID)
	}
	for _, err := range []error{
		&board.APIError{Status: http.StatusInternalServerError, Code: "internal", Message: "board request failed"},
		&board.APIError{Status: http.StatusBadGateway, Code: "internal", Message: "bad gateway"},
		&board.APIError{Status: http.StatusConflict, Code: "other", Message: "nope"},
		context.DeadlineExceeded,
		errors.New("connection refused"),
		errors.New("decode board response: invalid character"),
	} {
		items.msgErr, items.msgListErr = err, err
		messageErr(t, srv, http.MethodPost, messagePath(artifactID), `{"kind":"comment","body":"x"}`, "", "assemble", "sess", http.StatusInternalServerError, "internal", "internal error")
		messageErr(t, srv, http.MethodGet, messagePath(artifactID), "", "", "", "sess", http.StatusInternalServerError, "internal", "internal error")
	}
}

func TestMessageMethodAndTrailingSlash(t *testing.T) {
	items := &fakeBoard{}
	srv := artifactServer(t, adaUser(), items, nil)
	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		messageErr(t, srv, method, messagePath(artifactID), `{"kind":"comment","body":"x"}`, "", "assemble", "sess", http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
	}
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		header := ""
		if method == http.MethodPost {
			header = "assemble"
		}
		messageErr(t, srv, method, messagePath(artifactID)+"/", `{"kind":"comment","body":"x"}`, "", header, "sess", http.StatusNotFound, "not_found", "not found")
	}
	if items.msgCreates != 0 || items.msgLists != 0 {
		t.Fatalf("creates %d lists %d", items.msgCreates, items.msgLists)
	}
}

func TestMessageLogsOmitBody(t *testing.T) {
	const sentinel = "SENTINEL-message-body"
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	items := &fakeBoard{}
	srv := keyGateway(t, keyAccounts(), nil, items, log)
	body := `{"kind":"comment","body":"` + sentinel + `"}`
	ok := keyCall(t, srv, http.MethodPost, messagePath(artifactID), body, bearer(apiKeySecret), "", "")
	ok.Body.Close()
	if ok.StatusCode != http.StatusCreated || strings.Contains(logs.String(), sentinel) || strings.Contains(logs.String(), apiKeySecret) || !strings.Contains(logs.String(), apiKeyID) {
		t.Fatalf("status %d log %s", ok.StatusCode, logs.String())
	}
	logs.Reset()
	items.msgErr = errors.New("connection refused")
	bad := keyCall(t, srv, http.MethodPost, messagePath(artifactID), body, bearer(apiKeySecret), "", "")
	bad.Body.Close()
	if bad.StatusCode != http.StatusInternalServerError || strings.Contains(logs.String(), sentinel) || strings.Contains(logs.String(), apiKeySecret) || !strings.Contains(logs.String(), "connection refused") {
		t.Fatalf("status %d log %s", bad.StatusCode, logs.String())
	}
}

func (*lineBoard) ListMessages(context.Context, string, *string) ([]board.Message, error) {
	return []board.Message{}, nil
}

func (*lineBoard) CreateMessage(context.Context, string, board.NewMessage) (board.Message, error) {
	return board.Message{}, nil
}

func (*lineBoard) ReviewItem(context.Context, string, board.ReviewDecision) (board.Item, error) {
	return board.Item{}, nil
}

func (*lineBoard) RejectItem(context.Context, string, board.ItemReject) (board.Item, error) {
	return board.Item{}, nil
}

func (*lineBoard) ReopenItem(context.Context, string, string) (board.Item, error) {
	return board.Item{}, nil
}

func (*lineBoard) DeleteItem(context.Context, string, string) error { return nil }

func (*lineBoard) UpdateItem(context.Context, string, board.ItemEdit) (board.Item, error) {
	return board.Item{}, nil
}

func (*lineBoard) SetProperties(context.Context, string, board.ItemProperties) (board.Item, error) {
	return board.Item{}, nil
}

func (*lineBoard) ListItemRevisions(context.Context, string) ([]board.ItemRevision, error) {
	return nil, nil
}

func (*lineBoard) ListPage(context.Context, board.ItemQuery) (board.ItemPage, error) {
	return board.ItemPage{Items: []board.Item{}}, nil
}
