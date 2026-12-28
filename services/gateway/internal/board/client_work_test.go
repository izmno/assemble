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

func TestWorkClient(t *testing.T) {
	var method, path, rawQuery, raw string
	var status int
	var reply string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path, rawQuery = r.Method, r.URL.EscapedPath(), r.URL.RawQuery
		raw = ""
		if r.Body != nil {
			buf, _ := io.ReadAll(r.Body)
			raw = string(buf)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	})
	c := board.NewWithClient(inproc.BaseURL, inproc.Client(h))
	exp := time.Date(2026, 12, 13, 14, 30, 0, 0, time.UTC)
	status = http.StatusOK
	reply = `{
		"work":[{
			"item":{"id":"item-1","title":"Rate limit","description":null,"source":null,"createdBy":"Ada","createdAt":"2026-12-13T12:00:00Z","stationId":"s1","status":"in_progress","statusChangedAt":"2026-12-13T12:00:00Z","claim":{"by":"Ada","role":"builder","expiresAt":"2026-12-13T14:30:00Z"}},
			"station":{"id":"s1","name":"Spec","artifact":"Spec page"},
			"instructions":{"guidelines":"Write it.","role":"builder"},
			"currentArtifact":{"version":1,"stationId":"s1","type":"text","status":"current","content":"# spec","note":null,"createdBy":"Ada","createdAt":"2026-12-13T12:00:00Z","inspections":[{"by":"Ada","userId":"user-ada","kind":"human","verdict":"pass","findings":null,"summary":null,"at":"2026-12-13T12:00:00Z"}]},
			"feedback":null,
			"claim":{"by":"Ada","role":"builder","expiresAt":"2026-12-13T14:30:00Z"},
			"worker":{"id":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1","name":"Proposal writer"}
		}]
	}`
	got, err := c.ListWork(context.Background(), "builder", "s 1", "user/ada", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if method != http.MethodGet || path != "/v1/work" || rawQuery != "role=builder&stationId=s+1&userId=user%2Fada" {
		t.Fatalf("%s %s %s", method, path, rawQuery)
	}
	if len(got.Work) != 1 || got.Work[0].Feedback == nil || len(got.Work[0].Feedback) != 0 || got.Work[0].Claim == nil || got.Work[0].Claim.By != "Ada" || !got.Work[0].Claim.ExpiresAt.Equal(exp) || got.Work[0].Item.Claim == nil || got.Work[0].Item.Claim.Role != "builder" {
		t.Fatalf("entry %+v", got)
	}
	if got.Work[0].Station.Name != "Spec" || got.Work[0].Instructions.Role != "builder" || got.Work[0].CurrentArtifact == nil || got.Work[0].CurrentArtifact.Inspections == nil || len(got.Work[0].CurrentArtifact.Inspections) != 1 || got.Work[0].CurrentArtifact.Inspections[0].Findings == nil {
		t.Fatalf("shape %+v", got.Work[0])
	}
	if got.Work[0].Worker == nil || got.Work[0].Worker.ID != "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1" || got.Work[0].Worker.Name != "Proposal writer" {
		t.Fatalf("worker %+v", got.Work[0].Worker)
	}
	if got.Projects == nil || len(got.Projects) != 0 {
		t.Fatalf("projects %+v", got.Projects)
	}

	reply = `{"work":[{"item":{"id":"item-2","title":"Check","description":null,"source":null,"createdBy":"Ada","createdAt":"2026-12-13T12:00:00Z","stationId":"s1","status":"inspecting","statusChangedAt":"2026-12-13T12:00:00Z","claim":null},"station":{"id":"s1","name":"Spec","artifact":"Spec page"},"instructions":{"guidelines":"Check it.","role":"inspector"},"currentArtifact":null,"feedback":[],"claim":null,"worker":null}],"projects":[{"id":"p1","name":"Assemble","rules":"Keep it short."}]}`
	got, err = c.ListWork(context.Background(), "inspector", "", "user-ada", "p1", nil)
	if err != nil || method != http.MethodGet || rawQuery != "projectId=p1&role=inspector&userId=user-ada" || len(got.Work) != 1 || got.Work[0].CurrentArtifact != nil || got.Work[0].Claim != nil || got.Work[0].Item.Claim != nil || got.Work[0].Feedback == nil || got.Work[0].Worker != nil {
		t.Fatalf("%v %s %+v", err, rawQuery, got)
	}
	if len(got.Projects) != 1 || got.Projects[0].ID != "p1" || got.Projects[0].Name != "Assemble" || got.Projects[0].Rules != "Keep it short." {
		t.Fatalf("projects %+v", got.Projects)
	}
	for _, body := range []string{`{"work":null}`, `{}`, `{"work":[],"projects":null}`} {
		reply = body
		got, err = c.ListWork(context.Background(), "builder", "", "user-ada", "none", nil)
		if err != nil || got.Work == nil || len(got.Work) != 0 || got.Projects == nil || len(got.Projects) != 0 || rawQuery != "projectId=none&role=builder&userId=user-ada" {
			t.Fatalf("%s %#v %v %s", body, got, err, rawQuery)
		}
	}

	status = http.StatusOK
	reply = `{"claim":{"by":"Ada","role":"inspector","expiresAt":"2026-12-13T14:30:00Z"}}`
	claimed, err := c.ClaimWork(context.Background(), "a/b", "inspector", "user/ada", nil)
	if err != nil {
		t.Fatal(err)
	}
	var sent map[string]any
	if json.Unmarshal([]byte(raw), &sent) != nil || method != http.MethodPost || path != "/v1/work/a%2Fb/claim" || sent["role"] != "inspector" || sent["userId"] != "user/ada" || claimed.Role != "inspector" || claimed.By != "Ada" || !claimed.ExpiresAt.Equal(exp) {
		t.Fatalf("%s %s %s claim %+v", method, path, raw, claimed)
	}
	if _, ok := sent["agent"]; ok || claimed.Agent != nil {
		t.Fatalf("omitted agent %s %+v", raw, claimed.Agent)
	}
	agent := "Proposal writer"
	reply = `{"claim":{"by":"Ada","agent":{"id":"7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Proposal writer"},"role":"builder","expiresAt":"2026-12-13T14:30:00Z"}}`
	claimed, err = c.ClaimWork(context.Background(), "a/b", "builder", "user/ada", &agent)
	if err != nil {
		t.Fatal(err)
	}
	if json.Unmarshal([]byte(raw), &sent) != nil || sent["agent"] != agent || claimed.Agent == nil || claimed.Agent.ID != "7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" || claimed.Agent.Name != "Proposal writer" {
		t.Fatalf("named %s %+v", raw, claimed)
	}
	reply = `{"claim":{"by":"Ada","agent":null,"role":"builder","expiresAt":"2026-12-13T14:30:00Z"}}`
	claimed, err = c.ClaimWork(context.Background(), "a/b", "builder", "user/ada", nil)
	if err != nil || claimed.Agent != nil {
		t.Fatalf("null agent %v %+v", err, claimed.Agent)
	}
	status = http.StatusNoContent
	reply = ""
	if err = c.ReleaseWork(context.Background(), "a/b", "user/ada"); err != nil || method != http.MethodDelete || path != "/v1/work/a%2Fb/claim" || rawQuery != "userId=user%2Fada" || raw != "" {
		t.Fatalf("release %v %s %s %q body %q", err, method, path, rawQuery, raw)
	}

	cases := []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusBadRequest, `{"error":{"code":"invalid_request","message":"role must be builder or inspector"}}`, "invalid_request"},
		{http.StatusNotFound, `{"error":{"code":"not_found","message":"item not found"}}`, "not_found"},
		{http.StatusConflict, `{"error":{"code":"already_claimed","message":"item is claimed by someone else"}}`, "already_claimed"},
		{http.StatusBadRequest, `{"error":{"code":"invalid_request","message":"unknown agent"}}`, "invalid_request"},
		{http.StatusConflict, `{"error":{"code":"not_claimable","message":"item has no work for that role"}}`, "not_claimable"},
		{http.StatusInternalServerError, `nope`, "internal"},
	}
	for _, tc := range cases {
		status, reply = tc.status, tc.body
		_, err = c.ClaimWork(context.Background(), "item-1", "builder", "user-ada", nil)
		var api *board.APIError
		if !errors.As(err, &api) || api.Status != tc.status || api.Code != tc.code {
			t.Fatalf("claim %d %v", tc.status, err)
		}
		err = c.ReleaseWork(context.Background(), "item-1", "user-ada")
		if !errors.As(err, &api) || api.Status != tc.status || api.Code != tc.code {
			t.Fatalf("release %d %v", tc.status, err)
		}
	}

	status = http.StatusOK
	reply = `{"items":[
		{"id":"1","title":"A","description":null,"source":null,"createdBy":"Ada","createdAt":"2026-12-13T12:00:00Z","stationId":null,"status":"in_progress","statusChangedAt":"2026-12-13T12:00:00Z","claim":{"by":"Ada","role":"builder","expiresAt":"2026-12-13T14:30:00Z"}},
		{"id":"2","title":"B","description":null,"source":null,"createdBy":"Ada","createdAt":"2026-12-13T12:00:00Z","stationId":null,"status":"done","statusChangedAt":"2026-12-13T12:00:00Z","claim":null}
	]}`
	listed, err := c.List(context.Background())
	if err != nil || len(listed) != 2 || listed[0].Claim == nil || listed[0].Claim.By != "Ada" || listed[0].Claim.Agent != nil || !listed[0].Claim.ExpiresAt.Equal(exp) || listed[1].Claim != nil {
		t.Fatalf("list %v %+v", err, listed)
	}
	reply = `{"items":[{"id":"1","title":"A","description":null,"source":null,"createdBy":"Ada","createdAt":"2026-12-13T12:00:00Z","stationId":null,"status":"in_progress","statusChangedAt":"2026-12-13T12:00:00Z","claim":{"by":"Ada","agent":{"id":"7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Proposal writer"},"role":"builder","expiresAt":"2026-12-13T14:30:00Z"}}]}`
	listed, err = c.List(context.Background())
	if err != nil || len(listed) != 1 || listed[0].Claim == nil || listed[0].Claim.Agent == nil || listed[0].Claim.Agent.Name != "Proposal writer" {
		t.Fatalf("named list %v %+v", err, listed)
	}
	reply = `{"id":"1","title":"A","description":null,"source":null,"createdBy":"Ada","createdAt":"2026-12-13T12:00:00Z","stationId":"s1","status":"inspecting","statusChangedAt":"2026-12-13T12:00:00Z","claim":{"by":"","role":"inspector","expiresAt":"2026-12-13T14:30:00Z"}}`
	one, err := c.GetItem(context.Background(), "item-1")
	if err != nil || one.Claim == nil || one.Claim.By != "" || one.Claim.Role != "inspector" || !one.Claim.ExpiresAt.Equal(exp) || path != "/v1/items/item-1" {
		t.Fatalf("detail %v %+v %s", err, one.Claim, path)
	}
}

func TestWorkClientWorker(t *testing.T) {
	var reply string
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, reply)
	})
	c := board.NewWithClient(inproc.BaseURL, inproc.Client(h))
	entry := `"item":{"id":"item-1","title":"Rate limit","description":null,"source":null,"createdBy":"Ada","createdAt":"2026-12-13T12:00:00Z","stationId":"s1","status":"in_progress","statusChangedAt":"2026-12-13T12:00:00Z","claim":null},"station":{"id":"s1","name":"Spec","artifact":"Spec page"},"instructions":{"guidelines":"Write it.","role":"builder"},"currentArtifact":null,"feedback":[],"claim":null`

	reply = `{"work":[{` + entry + `,"worker":{"id":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1","name":"Proposal writer"}}]}`
	got, err := c.ListWork(context.Background(), "builder", "", "user-ada", "", nil)
	if err != nil || len(got.Work) != 1 || got.Work[0].Worker == nil || got.Work[0].Worker.ID != "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1" || got.Work[0].Worker.Name != "Proposal writer" {
		t.Fatalf("assigned %v %+v", err, got)
	}

	reply = `{"work":[{` + entry + `,"worker":null}]}`
	got, err = c.ListWork(context.Background(), "builder", "", "user-ada", "", nil)
	if err != nil || len(got.Work) != 1 || got.Work[0].Worker != nil {
		t.Fatalf("null %v %+v", err, got)
	}

	reply = `{"work":[{` + entry + `}]}`
	got, err = c.ListWork(context.Background(), "builder", "", "user-ada", "", nil)
	if err != nil || len(got.Work) != 1 || got.Work[0].Worker != nil {
		t.Fatalf("omitted %v %+v", err, got)
	}

	reply = `{"work":[{` + entry + `,"worker":null}]}`
	got, err = c.ListWork(context.Background(), "inspector", "", "user-ada", "", nil)
	if err != nil || len(got.Work) != 1 || got.Work[0].Worker != nil {
		t.Fatalf("inspector %v %+v", err, got)
	}
}
