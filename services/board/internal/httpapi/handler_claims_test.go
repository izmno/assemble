package httpapi_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/board/internal/claims"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/httpapi"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/messages" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/work"     // pragma: allowlist secret
)

func TestClaimHTTP(t *testing.T) {
	box := &claimBox{claim: claims.Claim{By: "Ada", Role: claims.RoleBuilder, ExpiresAt: time.Date(2026, 12, 13, 12, 30, 0, 0, time.UTC)}}
	h := httpapi.Router(httpapi.New(nil, nil, nil, nil, nil, nil, nil).WithClaims(box))
	call := func(method, url, body string) (int, string) {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, url, strings.NewReader(body)))
		return rec.Code, rec.Body.String()
	}
	for _, body := range []string{"not-json", `{"role":"builder","userId":"user-ada","extra":1}`} {
		status, raw := call(http.MethodPost, "/v1/work/item-1/claim", body)
		if status != http.StatusBadRequest || !strings.Contains(raw, "invalid JSON body") {
			t.Fatalf("%s %d %s", body, status, raw)
		}
	}
	status, raw := call(http.MethodPost, "/v1/work/item-1/claim", `{"role":"builder","userId":"user-ada"}`)
	if status != http.StatusOK || !strings.Contains(raw, `"by":"Ada"`) || !strings.Contains(raw, `"role":"builder"`) || !strings.Contains(raw, `"expiresAt":"2026-12-13T12:30:00Z"`) || !strings.Contains(raw, `"agent":null`) {
		t.Fatalf("%d %s", status, raw)
	}
	box.claim.Agent = &claims.Agent{ID: "7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", Name: "Proposal writer"}
	status, raw = call(http.MethodPost, "/v1/work/item-1/claim", `{"role":"builder","userId":"user-ada","agent":"  proposal WRITER "}`)
	if status != http.StatusOK || !strings.Contains(raw, `"agent":{"id":"7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Proposal writer"}`) {
		t.Fatalf("named %d %s", status, raw)
	}
	if box.agent == nil || *box.agent != "  proposal WRITER " {
		t.Fatalf("passed agent %v", box.agent)
	}
	status, raw = call(http.MethodPost, "/v1/work/item-1/claim", `{"role":"builder","userId":"user-ada","agent":null}`)
	if status != http.StatusOK || box.agent != nil {
		t.Fatalf("null agent %d %s %v", status, raw, box.agent)
	}
	box.claim.Agent = nil
	for _, tc := range []struct {
		err        error
		status     int
		code, want string
	}{
		{&claims.Invalid{Message: "role must be builder or inspector"}, 400, "invalid_request", "role must be builder or inspector"},
		{&claims.Invalid{Message: "user is required"}, 400, "invalid_request", "user is required"},
		{claims.ErrNotFound, 404, "not_found", "item not found"},
		{claims.ErrUnknownUser, 400, "invalid_request", "unknown user"},
		{claims.ErrAlreadyClaimed, 409, "already_claimed", "item is claimed by someone else"},
		{claims.ErrNotClaimable, 409, "not_claimable", "item has no work for that role"},
		{claims.ErrNoStations, 409, "no_stations", "the line has no stations"},
		{&claims.Invalid{Message: "unknown agent"}, 400, "invalid_request", "unknown agent"},
		{&claims.Invalid{Message: "agent name is empty"}, 400, "invalid_request", "agent name is empty"},
		{claims.ErrUnavailable, 503, "unavailable", "stations service is unavailable"},
		{errors.New("db down"), 500, "internal", "internal error"},
	} {
		box.err = tc.err
		status, raw = call(http.MethodPost, "/v1/work/item-1/claim", `{"role":"builder","userId":"user-ada"}`)
		if status != tc.status || !strings.Contains(raw, `"`+tc.code+`"`) || !strings.Contains(raw, tc.want) || strings.Contains(raw, "db down") {
			t.Fatalf("%v %d %s", tc.err, status, raw)
		}
	}
	box.err = nil
	status, raw = call(http.MethodDelete, "/v1/work/item-1/claim?userId=user-ada", "")
	if status != http.StatusNoContent || raw != "" {
		t.Fatalf("release %d %q", status, raw)
	}
	for _, tc := range []struct{ url, want string }{
		{"/v1/work/item-1/claim", "user is required"},
		{"/v1/work/item-1/claim?userId=", "user is required"},
		{"/v1/work/item-1/claim?userId=a&userId=b", "invalid request"},
	} {
		status, raw = call(http.MethodDelete, tc.url, "")
		if status != http.StatusBadRequest || !strings.Contains(raw, tc.want) {
			t.Fatalf("%s %d %s", tc.url, status, raw)
		}
	}
	box.err = claims.ErrAlreadyClaimed
	status, raw = call(http.MethodDelete, "/v1/work/item-1/claim?userId=user-grace", "")
	if status != http.StatusConflict || !strings.Contains(raw, `"already_claimed"`) {
		t.Fatalf("%d %s", status, raw)
	}
}

func TestClaimOnReads(t *testing.T) {
	when := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	station := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	store := newAPIStore()
	store.users["user-ada"] = "Ada"
	store.rows = []items.Record{
		{ID: "i1", Title: "one", UserID: "user-ada", CreatedAt: when, StationID: &station, Status: "in_progress", StatusChangedAt: when},
		{ID: "i2", Title: "two", UserID: "user-ada", CreatedAt: when, Status: "in_progress", StatusChangedAt: when},
		{ID: "i3", Title: "three", UserID: "user-ada", CreatedAt: when, StationID: &station, Status: "done", StatusChangedAt: when},
	}
	box := &claimBox{active: map[string]claims.Claim{"i1": {By: "Ada", Role: claims.RoleBuilder, Agent: &claims.Agent{ID: "7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", Name: "Proposal writer"}, ExpiresAt: when.Add(30 * time.Minute)}}}
	mem := newMsgMem()
	mem.names[msgAda] = "Ada"
	mem.add("i1", &station)
	stub := &revStub{item: items.Item{ID: "i1", Title: "one", CreatedBy: "Ada", Status: "changes_requested", StationID: &station, CreatedAt: when, StatusChangedAt: when}}
	entry := work.Entry{Item: items.Item{ID: "i1", Title: "one", CreatedBy: "Ada", Status: "in_progress", StationID: &station, CreatedAt: when, StatusChangedAt: when}}
	h := httpapi.Router(httpapi.New(items.New(store, store), messages.New(mem, mem), nil, stub, nil, nil, nil).WithClaims(box).WithWork(workBox{[]work.Entry{entry}}))
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	status, raw := getRaw(t, srv.URL+"/v1/items")
	if status != http.StatusOK || strings.Count(raw, `"claim":null`) != 2 || !strings.Contains(raw, `"by":"Ada"`) || !strings.Contains(raw, `"agent":{"id":"7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Proposal writer"}`) {
		t.Fatalf("list %d %s", status, raw)
	}
	status, raw = getRaw(t, srv.URL+"/v1/items/i1")
	if status != http.StatusOK || !strings.Contains(raw, `"expiresAt":"2026-12-13T12:30:00Z"`) || !strings.Contains(raw, `"name":"Proposal writer"`) {
		t.Fatalf("get %d %s", status, raw)
	}
	box.active["i1"] = claims.Claim{By: "Ada", Role: claims.RoleBuilder, ExpiresAt: when.Add(30 * time.Minute)}
	status, raw = getRaw(t, srv.URL+"/v1/items/i1")
	if status != http.StatusOK || !strings.Contains(raw, `"agent":null`) {
		t.Fatalf("unnamed %d %s", status, raw)
	}
	box.active["i1"] = claims.Claim{By: "Ada", Role: claims.RoleBuilder, Agent: &claims.Agent{ID: "7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", Name: "Proposal writer"}, ExpiresAt: when.Add(30 * time.Minute)}
	status, raw = postRaw(t, srv.URL+"/v1/items", `{"userId":"user-ada","title":"Fresh"}`)
	if status != http.StatusCreated || !strings.Contains(raw, `"claim":null`) {
		t.Fatalf("create %d %s", status, raw)
	}
	status, raw = postRaw(t, srv.URL+"/v1/items/i1/review", `{"userId":"user-ada","decision":"request_changes"}`)
	if status != http.StatusOK || !strings.Contains(raw, `"by":"Ada"`) {
		t.Fatalf("review %d %s", status, raw)
	}
	status, raw = postRaw(t, srv.URL+"/v1/items/i1/messages", `{"kind":"comment","role":"human","createdBy":"`+msgAda+`","body":"note"}`)
	if status != http.StatusCreated {
		t.Fatalf("message %d %s", status, raw)
	}
	status, raw = getRaw(t, srv.URL+"/v1/work?role=builder")
	if status != http.StatusOK || strings.Count(raw, `"by":"Ada"`) != 2 || strings.Count(raw, `"name":"Proposal writer"`) != 2 {
		t.Fatalf("work %d %s", status, raw)
	}
	box.activeErr = errors.New("db down")
	for _, url := range []string{"/v1/items", "/v1/items/i1", "/v1/work?role=builder"} {
		status, raw = getRaw(t, srv.URL+url)
		if status != http.StatusInternalServerError || strings.Contains(raw, "db down") || !strings.Contains(raw, "internal error") {
			t.Fatalf("%s %d %s", url, status, raw)
		}
	}
}

type claimBox struct {
	err       error
	claim     claims.Claim
	active    map[string]claims.Claim
	activeErr error
	agent     *string
}

func (b *claimBox) Claim(_ context.Context, _, _, _ string, agent *string) (claims.Claim, error) {
	b.agent = agent
	if b.err != nil {
		return claims.Claim{}, b.err
	}
	return b.claim, nil
}

func (b *claimBox) Release(context.Context, string, string) error { return b.err }

func (b *claimBox) Active(context.Context, []claims.State) (map[string]claims.Claim, error) {
	if b.activeErr != nil {
		return nil, b.activeErr
	}
	return b.active, nil
}

type workBox struct{ entries []work.Entry }

func (w workBox) List(context.Context, string, string, string, *string, *string) (work.Listed, error) {
	return work.Listed{Work: w.entries, Projects: []work.Project{}}, nil
}
