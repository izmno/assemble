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

func TestMessageClient(t *testing.T) {
	var method, path, rawQuery, contentType, raw string
	var status int
	var reply string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path, rawQuery = r.Method, r.URL.EscapedPath(), r.URL.RawQuery
		contentType, raw = r.Header.Get("Content-Type"), ""
		if r.Body != nil {
			buf, _ := io.ReadAll(r.Body)
			raw = string(buf)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	})
	c := board.NewWithClient(inproc.BaseURL, inproc.Client(h))
	when := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	status = http.StatusOK
	reply = `{"messages":[
		{"id":"m1","itemId":"item-1","stationId":null,"kind":"comment","role":"human","createdBy":"user-ada","author":"Ada","body":"first","replyTo":null,"resolved":false,"createdAt":"2026-12-13T08:00:00Z"},
		{"id":"m2","stationId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","kind":"answer","role":"inspector","author":"Grace","body":"second","replyTo":"q-1","resolved":false,"createdAt":"2026-12-13T08:01:00Z"}
	]}`
	got, err := c.ListMessages(context.Background(), "a/b", nil)
	if err != nil || method != http.MethodGet || path != "/v1/items/a%2Fb/messages" || rawQuery != "" || contentType != "" || raw != "" || len(got) != 2 {
		t.Fatalf("%s %s %q type %q body %q err %v len %d", method, path, rawQuery, contentType, raw, err, len(got))
	}
	if got[0].ID != "m1" || got[0].StationID != nil || got[0].ReplyTo != nil || got[0].Kind != "comment" || got[0].Role != "human" || got[0].Author != "Ada" || got[0].Body != "first" || got[0].Resolved || !got[0].CreatedAt.Equal(when) || got[1].ID != "m2" || got[1].StationID == nil || *got[1].StationID != "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" || got[1].ReplyTo == nil || *got[1].ReplyTo != "q-1" || got[1].Role != "inspector" || !got[1].CreatedAt.Equal(when.Add(time.Minute)) {
		t.Fatalf("%+v %+v", got[0], got[1])
	}
	station := "a b&c/d"
	if _, err = c.ListMessages(context.Background(), "item-1", &station); err != nil || path != "/v1/items/item-1/messages" || rawQuery != "stationId=a+b%26c%2Fd" {
		t.Fatalf("query %s %s err %v", path, rawQuery, err)
	}
	empty := ""
	if _, err = c.ListMessages(context.Background(), "item-1", &empty); err != nil || rawQuery != "stationId=" {
		t.Fatalf("empty query %q err %v", rawQuery, err)
	}
	for _, body := range []string{`{"messages":null}`, `{}`} {
		reply = body
		list, err := c.ListMessages(context.Background(), "item-1", nil)
		if err != nil || list == nil || len(list) != 0 || rawQuery != "" {
			t.Fatalf("body %s %#v %v %q", body, list, err, rawQuery)
		}
	}

	status, reply = http.StatusCreated, `{"id":"m3","itemId":"item-1","stationId":null,"kind":"answer","role":"builder","createdBy":"user-ada","author":"Ada","body":"Per account.","replyTo":"q-1","resolved":false,"createdAt":"2026-12-13T08:00:00Z"}`
	replyTo := "q-1"
	created, err := c.CreateMessage(context.Background(), "a/b", board.NewMessage{Kind: "answer", Role: "builder", CreatedBy: "user-ada", Body: "Per account.", ReplyTo: &replyTo})
	if err != nil || method != http.MethodPost || path != "/v1/items/a%2Fb/messages" || contentType != "application/json" {
		t.Fatalf("%s %s type %q err %v", method, path, contentType, err)
	}
	var sent map[string]any
	if err = json.Unmarshal([]byte(raw), &sent); err != nil || sent["kind"] != "answer" || sent["role"] != "builder" || sent["createdBy"] != "user-ada" || sent["body"] != "Per account." || sent["replyTo"] != "q-1" {
		t.Fatalf("body %s err %v", raw, err)
	}
	if created.ID != "m3" || created.StationID != nil || created.Author != "Ada" || created.ReplyTo == nil || *created.ReplyTo != "q-1" || !created.CreatedAt.Equal(when) {
		t.Fatalf("%+v", created)
	}
	if _, err = c.CreateMessage(context.Background(), "item-1", board.NewMessage{Kind: "comment", Role: "human", CreatedBy: "user-ada", Body: "hi"}); err != nil {
		t.Fatal(err)
	}
	sent = map[string]any{}
	if err = json.Unmarshal([]byte(raw), &sent); err != nil {
		t.Fatal(err)
	}
	if _, has := sent["replyTo"]; has || sent["role"] != "human" || path != "/v1/items/item-1/messages" {
		t.Fatalf("optional %s %s", raw, path)
	}
	blank := ""
	if _, err = c.CreateMessage(context.Background(), "item-1", board.NewMessage{ReplyTo: &blank, Body: "hi"}); err != nil {
		t.Fatal(err)
	}
	sent = map[string]any{}
	if err = json.Unmarshal([]byte(raw), &sent); err != nil || sent["replyTo"] != "" {
		t.Fatalf("blank %s %v", raw, err)
	}
}

func TestMessageClientErrors(t *testing.T) {
	var status int
	var reply string
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	})
	c := board.NewWithClient(inproc.BaseURL, inproc.Client(h))
	station := "Inbox"
	for _, tc := range []struct {
		list       bool
		status     int
		body, want string
	}{
		{true, http.StatusBadRequest, `{"error":{"code":"invalid_request","message":"stationId must be a station id or inbox"}}`, "stationId must be a station id or inbox"},
		{true, http.StatusNotFound, `{"error":{"code":"not_found","message":"item not found"}}`, "item not found"},
		{false, http.StatusBadRequest, `{"error":{"code":"invalid_request","message":"body is required"}}`, "body is required"},
		{false, http.StatusBadRequest, `{"error":{"code":"invalid_request","message":"replyTo must be a question on this item"}}`, "replyTo must be a question on this item"},
		{false, http.StatusBadRequest, `{"error":{"code":"invalid_request","message":"kind must be comment, question, or answer"}}`, "kind must be comment, question, or answer"},
		{false, http.StatusBadRequest, `{"error":{"code":"invalid_request","message":"unknown user"}}`, "unknown user"},
		{false, http.StatusNotFound, `{"error":{"code":"not_found","message":"item not found"}}`, "item not found"},
		{false, http.StatusInternalServerError, `{"error":{"code":"internal","message":"board request failed"}}`, "board request failed"},
		{true, http.StatusBadGateway, `nope`, "board request failed"},
	} {
		status, reply = tc.status, tc.body
		var err error
		if tc.list {
			_, err = c.ListMessages(context.Background(), "item-1", &station)
		} else {
			_, err = c.CreateMessage(context.Background(), "item-1", board.NewMessage{Kind: "comment", Role: "human", CreatedBy: "user-ada", Body: "x"})
		}
		if !board.IsStatus(err, tc.status) || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("list %v status %d err %v", tc.list, tc.status, err)
		}
	}
	for _, tc := range []struct {
		list   bool
		status int
	}{{true, http.StatusOK}, {false, http.StatusCreated}} {
		status, reply = tc.status, `not-json`
		var err error
		if tc.list {
			_, err = c.ListMessages(context.Background(), "item-1", nil)
		} else {
			_, err = c.CreateMessage(context.Background(), "item-1", board.NewMessage{Body: "x"})
		}
		if err == nil || board.IsStatus(err, tc.status) || !strings.Contains(err.Error(), "decode") {
			t.Fatal(err)
		}
	}
	down := board.NewWithClient(inproc.BaseURL, &http.Client{Transport: errTrip{errors.New("connection refused")}})
	if _, err := down.ListMessages(context.Background(), "item-1", nil); err == nil || !strings.Contains(err.Error(), "connection refused") {
		t.Fatal(err)
	}
	if _, err := down.CreateMessage(context.Background(), "item-1", board.NewMessage{Body: "x"}); err == nil || !strings.Contains(err.Error(), "connection refused") {
		t.Fatal(err)
	}
	slow := board.NewWithClient(inproc.BaseURL, &http.Client{Transport: errTrip{context.DeadlineExceeded}})
	if _, err := slow.ListMessages(context.Background(), "item-1", nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if _, err := slow.CreateMessage(context.Background(), "item-1", board.NewMessage{Body: "x"}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}
