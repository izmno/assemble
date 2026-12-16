package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/gateway/internal/board" // pragma: allowlist secret
)

const (
	linkA = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	linkB = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
)

type linkCall struct{ Op, ItemID, Type, TargetID, UserID string }

func (f *fakeBoard) CreateLink(_ context.Context, itemID string, in board.NewLink) (board.Link, error) {
	err := f.recordLink(linkCall{"create", itemID, in.Type, in.TargetID, in.UserID})
	return board.Link{Type: in.Type, TargetID: in.TargetID, CreatedAt: time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)}, err
}

func (f *fakeBoard) DeleteLink(_ context.Context, itemID, linkType, targetID, userID string) error {
	return f.recordLink(linkCall{"delete", itemID, linkType, targetID, userID})
}

func (f *fakeBoard) ClearFlag(_ context.Context, itemID, flagID, userID string) error {
	return f.recordLink(linkCall{"flag", itemID, "", flagID, userID})
}

func (f *fakeBoard) recordLink(c linkCall) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.linkCalls = append(f.linkCalls, c)
	return f.linkErr
}

func (*lineBoard) CreateLink(context.Context, string, board.NewLink) (board.Link, error) {
	return board.Link{}, nil
}
func (*lineBoard) DeleteLink(context.Context, string, string, string, string) error { return nil }
func (*lineBoard) ClearFlag(context.Context, string, string, string) error          { return nil }

var linkRoutes = []struct{ method, path, body string }{
	{http.MethodPost, "/api/items/" + linkA + "/links", `{"type":"depends_on","targetId":"` + linkB + `"}`},
	{http.MethodDelete, "/api/items/" + linkA + "/links/depends_on/" + linkB, ""},
	{http.MethodDelete, "/api/items/" + linkB + "/flags/flag-1", ""},
}

func TestItemLinkRoutes(t *testing.T) {
	items := &fakeBoard{}
	key := keyGateway(t, keyAccounts(), nil, items, nil)
	cookie := artifactServer(t, adaUser(), items, nil)
	want := []string{
		`{"createdAt":"2026-12-15T12:00:00Z","targetId":"` + linkB + `","type":"depends_on"}`, "", "",
	}
	for i, r := range linkRoutes {
		resp := keyCall(t, key, r.method, r.path, r.body, bearer(apiKeySecret), "", "")
		raw := strings.TrimSpace(readBody(t, resp))
		if (i == 0 && resp.StatusCode != http.StatusCreated) || (i > 0 && resp.StatusCode != http.StatusNoContent) || raw != want[i] {
			t.Fatalf("%s %s: %d %s", r.method, r.path, resp.StatusCode, raw)
		}
		resp = keyCall(t, cookie, r.method, r.path, r.body, "", "assemble", "sess")
		resp.Body.Close()
		if resp.StatusCode >= 300 {
			t.Fatalf("cookie %s %s: %d", r.method, r.path, resp.StatusCode)
		}
	}
	got := items.linkCalls
	if len(got) != 6 || got[0] != (linkCall{"create", linkA, "depends_on", linkB, apiOwner}) ||
		got[2] != (linkCall{"delete", linkA, "depends_on", linkB, apiOwner}) ||
		got[5] != (linkCall{"flag", linkB, "", "flag-1", "user-ada"}) || got[1].UserID != "user-ada" {
		t.Fatalf("calls %+v", got)
	}
}

func TestItemLinkBoardErrors(t *testing.T) {
	cases := []struct {
		err           error
		status        int
		code, message string
	}{
		{&board.APIError{Status: 400, Code: "invalid_request", Message: "unknown link type"}, 400, "invalid_request", "unknown link type"},
		{&board.APIError{Status: 404, Code: "not_found", Message: "flag not found"}, 404, "not_found", "flag not found"},
		{&board.APIError{Status: 409, Code: "link_cycle", Message: "link would make a cycle"}, 409, "link_cycle", "link would make a cycle"},
		{&board.APIError{Status: 409, Code: "link_exists", Message: "link already exists"}, 409, "link_exists", "link already exists"},
		{&board.APIError{Status: 409, Code: "has_history", Message: "other"}, 500, "internal", "internal error"},
		{errors.New("connection refused"), 500, "internal", "internal error"},
	}
	for _, tc := range cases {
		var logs bytes.Buffer
		srv := keyGateway(t, keyAccounts(), nil, &fakeBoard{linkErr: tc.err}, slog.New(slog.NewJSONHandler(&logs, nil)))
		for _, r := range linkRoutes {
			resp := keyCall(t, srv, r.method, r.path, r.body, bearer(apiKeySecret), "", "")
			if resp.StatusCode != tc.status {
				t.Fatalf("%v %s %s: %d", tc.err, r.method, r.path, resp.StatusCode)
			}
			assertExactError(t, resp, tc.code, tc.message)
		}
		if text := logs.String(); tc.status == 500 && (!strings.Contains(text, "clear flag") || !strings.Contains(text, "create link") || strings.Contains(text, apiKeySecret)) {
			t.Fatalf("log %s", text)
		}
	}
}

func TestItemLinkRoutesAuthAndBody(t *testing.T) {
	items := &fakeBoard{}
	srv := artifactServer(t, adaUser(), items, nil)
	for _, r := range linkRoutes {
		none := keyCall(t, srv, r.method, r.path, r.body, "", "assemble", "")
		if none.StatusCode != http.StatusUnauthorized {
			t.Fatalf("none %s %s %d", r.method, r.path, none.StatusCode)
		}
		assertExactError(t, none, "unauthenticated", "authentication required")
		csrf := keyCall(t, srv, r.method, r.path, r.body, "", "", "sess")
		if csrf.StatusCode != http.StatusForbidden {
			t.Fatalf("csrf %s %s %d", r.method, r.path, csrf.StatusCode)
		}
		assertExactError(t, csrf, "forbidden", "missing X-Requested-With header")
	}
	for _, body := range []string{`{"type":"depends_on","targetId":"` + linkB + `","userId":"user-other"}`, `{"type":`} {
		bad := keyCall(t, srv, http.MethodPost, linkRoutes[0].path, body, "", "assemble", "sess")
		if bad.StatusCode != http.StatusBadRequest {
			t.Fatalf("%q %d", body, bad.StatusCode)
		}
		assertExactError(t, bad, "invalid_request", "invalid JSON body")
	}
	if len(items.linkCalls) != 0 {
		t.Fatalf("board called %+v", items.linkCalls)
	}
}

func TestItemLinksAndFlagsOnItems(t *testing.T) {
	when := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	item := func(id string, links *board.ItemLinks, kind string) board.Item {
		flags := []board.ItemFlag{{ID: "flag-1", Kind: kind, Message: "m", SourceItemID: linkA, Reason: "new_version", At: when}}
		if kind == "" {
			flags = nil
		}
		return board.Item{ID: id, Title: "T", CreatedBy: "Ada", CreatedAt: when, Status: "in_progress", StatusChangedAt: when, Links: links, Flags: flags}
	}
	a := item(linkA, &board.ItemLinks{DependedOnBy: []string{}, DependsOn: []string{linkB}, DerivedFrom: []string{}, DerivedInto: []string{}}, "")
	items := &fakeBoard{getByID: map[string]board.Item{linkA: a}}
	items.add(a)
	items.add(item(linkB, nil, "upstream_changed"))
	srv := keyGateway(t, keyAccounts(), nil, items, nil)

	read := func(path string, dst any) {
		resp := keyCall(t, srv, http.MethodGet, path, "", bearer(apiKeySecret), "", "")
		raw := readBody(t, resp)
		if resp.StatusCode != http.StatusOK || json.Unmarshal([]byte(raw), dst) != nil {
			t.Fatalf("%s %d %s", path, resp.StatusCode, raw)
		}
	}
	type out struct {
		ID    string          `json:"id"`
		Links json.RawMessage `json:"links"`
		Flags json.RawMessage `json:"flags"`
	}
	var one out
	read("/api/items/"+linkA, &one)
	if string(one.Links) != `{"dependedOnBy":[],"dependsOn":["`+linkB+`"],"derivedFrom":[],"derivedInto":[]}` || string(one.Flags) != "[]" {
		t.Fatalf("links %s flags %s", one.Links, one.Flags)
	}
	var list struct{ Items []out }
	read("/api/items", &list)
	flagB := `[{"at":"2026-12-15T12:00:00Z","id":"flag-1","kind":"upstream_changed","message":"m","reason":"new_version","sourceItemId":"` + linkA + `"}]`
	if len(list.Items) != 2 {
		t.Fatalf("items %+v", list.Items)
	}
	for _, it := range list.Items {
		if string(it.Links) != "null" || (it.ID == linkA && string(it.Flags) != "[]") || (it.ID == linkB && string(it.Flags) != flagB) {
			t.Fatalf("%s links %s flags %s", it.ID, it.Links, it.Flags)
		}
	}
}
