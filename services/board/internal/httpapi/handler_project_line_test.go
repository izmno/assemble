package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/Izmno/assemble/services/board/internal/httpapi"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/projects" // pragma: allowlist secret
)

const (
	lineMain  = "6f1c2a90-4b8e-4d31-9c7a-1e5d8f0a2b46"
	lineOther = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
)

func TestBD_PLN_01_PatchStoresNamedLine(t *testing.T) {
	srv, lines := projectLineSrv(t)
	created := postProjectBody(t, srv, `{"name":"Roadmap"}`)
	status, raw := callJSON(t, srv, http.MethodPatch, "/v1/projects/"+created.ID, `{"lineId":"`+lineOther+`"}`)
	var got projectBody
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &got) != nil || got.LineID == nil || *got.LineID != lineOther {
		t.Fatalf("patch %d %s", status, raw)
	}
	if lines.calls != 1 {
		t.Fatalf("calls %d", lines.calls)
	}
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/projects", "")
	if status != http.StatusOK || !strings.Contains(raw, `"lineId":"`+lineOther+`"`) {
		t.Fatalf("list %d %s", status, raw)
	}
}

func TestBD_PLN_02_CreateStoresLineOrNull(t *testing.T) {
	srv, lines := projectLineSrv(t)
	status, raw := callJSON(t, srv, http.MethodPost, "/v1/projects", `{"name":"Named","lineId":"`+lineOther+`"}`)
	var named projectBody
	if status != http.StatusCreated || json.Unmarshal([]byte(raw), &named) != nil || named.LineID == nil || *named.LineID != lineOther {
		t.Fatalf("named %d %s", status, raw)
	}
	for _, body := range []string{`{"name":"Omitted"}`, `{"name":"NullLine","lineId":null}`} {
		status, raw = callJSON(t, srv, http.MethodPost, "/v1/projects", body)
		var got projectBody
		if status != http.StatusCreated || json.Unmarshal([]byte(raw), &got) != nil || got.LineID != nil || !strings.Contains(raw, `"lineId":null`) {
			t.Fatalf("%s -> %d %s", body, status, raw)
		}
	}
	if lines.calls != 1 {
		t.Fatalf("calls %d", lines.calls)
	}
}

func TestBD_PLN_03_EveryProjectAnswerIncludesLineID(t *testing.T) {
	srv, _ := projectLineSrv(t)
	created := postProjectBody(t, srv, `{"name":"Shown","lineId":"`+lineMain+`"}`)
	if created.LineID == nil || *created.LineID != lineMain {
		t.Fatalf("create %+v", created)
	}
	status, raw := callJSON(t, srv, http.MethodGet, "/v1/projects", "")
	listed := decodeObject(t, raw)
	if status != http.StatusOK {
		t.Fatalf("list %d %s", status, raw)
	}
	rows, _ := listed["projects"].([]any)
	if len(rows) != 1 {
		t.Fatalf("list %s", raw)
	}
	first, _ := rows[0].(map[string]any)
	assertKeys(t, first, []string{"id", "name", "description", "lineId", "createdAt"})
	if first["lineId"] != lineMain {
		t.Fatalf("list line %s", raw)
	}
	status, raw = callJSON(t, srv, http.MethodPatch, "/v1/projects/"+created.ID, `{"description":"kept"}`)
	patched := decodeObject(t, raw)
	if status != http.StatusOK {
		t.Fatalf("patch %d %s", status, raw)
	}
	assertKeys(t, patched, []string{"id", "name", "description", "lineId", "createdAt"})
	if patched["lineId"] != lineMain {
		t.Fatalf("patch line %s", raw)
	}
}

func TestBD_PLN_04_PatchNullStoresFirstLine(t *testing.T) {
	srv, lines := projectLineSrv(t)
	created := postProjectBody(t, srv, `{"name":"Clear","lineId":"`+lineOther+`"}`)
	before := lines.calls
	status, raw := callJSON(t, srv, http.MethodPatch, "/v1/projects/"+created.ID, `{"lineId":null}`)
	var got projectBody
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &got) != nil || got.LineID != nil || !strings.Contains(raw, `"lineId":null`) {
		t.Fatalf("null %d %s", status, raw)
	}
	if lines.calls != before {
		t.Fatalf("null called stations %d", lines.calls)
	}
}

func TestBD_PLN_06_SharedLineIndependent(t *testing.T) {
	srv, _ := projectLineSrv(t)
	a := postProjectBody(t, srv, `{"name":"Alpha","lineId":"`+lineOther+`"}`)
	b := postProjectBody(t, srv, `{"name":"Beta","lineId":"`+lineOther+`"}`)
	status, raw := callJSON(t, srv, http.MethodPatch, "/v1/projects/"+a.ID, `{"lineId":null}`)
	if status != http.StatusOK {
		t.Fatalf("patch %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/projects", "")
	var list struct {
		Projects []projectBody `json:"projects"`
	}
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &list) != nil || len(list.Projects) != 2 {
		t.Fatalf("list %d %s", status, raw)
	}
	got := map[string]*string{}
	for _, p := range list.Projects {
		got[p.ID] = p.LineID
	}
	if got[a.ID] != nil || got[b.ID] == nil || *got[b.ID] != lineOther {
		t.Fatalf("shared %+v %s", got, raw)
	}
}

func TestBD_PLN_07_UnknownOrInvalidLineRejected(t *testing.T) {
	srv, _ := projectLineSrv(t)
	created := postProjectBody(t, srv, `{"name":"Keep","description":"same","lineId":"`+lineOther+`"}`)
	bodies := []string{
		`{"name":"Unknown","lineId":"bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"}`,
		`{"name":"Empty","lineId":""}`,
		`{"name":"Number","lineId":1}`,
		`{"name":"Bool","lineId":true}`,
		`{"name":"Object","lineId":{}}`,
		`{"name":"Array","lineId":[]}`,
	}
	for _, body := range bodies {
		status, raw := callJSON(t, srv, http.MethodPost, "/v1/projects", body)
		if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) {
			t.Fatalf("post %s -> %d %s", body, status, raw)
		}
	}
	for _, body := range []string{
		`{"lineId":"bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"}`,
		`{"lineId":""}`,
		`{"lineId":1}`,
		`{"lineId":true}`,
		`{"lineId":{}}`,
		`{"lineId":[]}`,
	} {
		status, raw := callJSON(t, srv, http.MethodPatch, "/v1/projects/"+created.ID, body)
		if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) {
			t.Fatalf("patch %s -> %d %s", body, status, raw)
		}
	}
	status, raw := callJSON(t, srv, http.MethodGet, "/v1/projects", "")
	var list struct {
		Projects []projectBody `json:"projects"`
	}
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &list) != nil || len(list.Projects) != 1 {
		t.Fatalf("list %d %s", status, raw)
	}
	got := list.Projects[0]
	if got.Name != "Keep" || got.Description == nil || *got.Description != "same" || got.LineID == nil || *got.LineID != lineOther {
		t.Fatalf("changed %+v %s", got, raw)
	}
}

func TestBD_PLN_08_StationsDownOnlyWhenLineNamed(t *testing.T) {
	srv, lines := projectLineSrv(t)
	created := postProjectBody(t, srv, `{"name":"Held","lineId":"`+lineOther+`"}`)
	lines.err = errors.New("stations down")
	status, raw := callJSON(t, srv, http.MethodPost, "/v1/projects", `{"name":"NeedLine","lineId":"`+lineMain+`"}`)
	if status != http.StatusInternalServerError || !strings.Contains(raw, `"internal"`) {
		t.Fatalf("post down %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPatch, "/v1/projects/"+created.ID, `{"lineId":"`+lineMain+`"}`)
	if status != http.StatusInternalServerError || !strings.Contains(raw, `"internal"`) {
		t.Fatalf("patch down %d %s", status, raw)
	}
	before := lines.calls
	for _, body := range []string{`{"name":"NoLine"}`, `{"name":"NullLine","lineId":null}`} {
		status, raw = callJSON(t, srv, http.MethodPost, "/v1/projects", body)
		var got projectBody
		if status != http.StatusCreated || json.Unmarshal([]byte(raw), &got) != nil || got.LineID != nil {
			t.Fatalf("%s -> %d %s", body, status, raw)
		}
	}
	status, raw = callJSON(t, srv, http.MethodPatch, "/v1/projects/"+created.ID, `{"name":"HeldStill"}`)
	if status != http.StatusOK {
		t.Fatalf("omit patch %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPatch, "/v1/projects/"+created.ID, `{"lineId":null}`)
	var cleared projectBody
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &cleared) != nil || cleared.LineID != nil {
		t.Fatalf("null patch %d %s", status, raw)
	}
	if lines.calls != before {
		t.Fatalf("omitted or null called stations %d -> %d", before, lines.calls)
	}
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/projects", "")
	if status != http.StatusOK || strings.Contains(raw, `"NeedLine"`) || !strings.Contains(raw, `"HeldStill"`) || !strings.Contains(raw, `"lineId":null`) {
		t.Fatalf("after down %d %s", status, raw)
	}

	down := projectSrv(t)
	status, raw = callJSON(t, down, http.MethodPost, "/v1/projects", `{"name":"NoClient"}`)
	if status != http.StatusCreated || !strings.Contains(raw, `"lineId":null`) {
		t.Fatalf("no client omit %d %s", status, raw)
	}
	status, raw = callJSON(t, down, http.MethodPost, "/v1/projects", `{"name":"NeedsClient","lineId":"`+lineMain+`"}`)
	if status != http.StatusInternalServerError || !strings.Contains(raw, `"internal"`) {
		t.Fatalf("no client line %d %s", status, raw)
	}
}

func TestBD_PLN_09_LineOnlyPatchLeavesOtherFields(t *testing.T) {
	srv, _ := projectLineSrv(t)
	created := postProjectBody(t, srv, `{"name":"KeepAll","description":"notes"}`)
	status, raw := callJSON(t, srv, http.MethodPut, "/v1/projects/"+created.ID+"/rules", `{"rules":"stay","revision":0}`)
	if status != http.StatusOK {
		t.Fatalf("rules %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPatch, "/v1/projects/"+created.ID, `{"lineId":"`+lineOther+`"}`)
	var got projectBody
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &got) != nil || got.Name != "KeepAll" || got.Description == nil || *got.Description != "notes" || got.LineID == nil || *got.LineID != lineOther {
		t.Fatalf("patch %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/projects/"+created.ID+"/rules", "")
	var rules rulesBody
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &rules) != nil || rules.Rules != "stay" || rules.Revision != 1 {
		t.Fatalf("rules after %d %s", status, raw)
	}
}

func TestBD_PLN_10_ItemStartUnchanged(t *testing.T) {
	store := newAPIStore()
	store.users["user-ada"] = "Ada Lovelace"
	svc := projects.New(newProjectMem())
	svc.SetLines(&stubLines{ids: []string{lineMain, lineOther}})
	srv := httptest.NewServer(httpapi.Router(httpapi.New(items.New(store, store), nil, nil, nil, nil, nil, nil).WithProjects(svc)))
	t.Cleanup(srv.Close)
	project := postProjectBody(t, srv, `{"name":"Lined","lineId":"`+lineOther+`"}`)
	store.mu.Lock()
	store.projects[project.ID] = project.Name
	store.mu.Unlock()
	status, raw := callJSON(t, srv, http.MethodPost, "/v1/items", `{"userId":"user-ada","title":"Inbox item","projectId":"`+project.ID+`"}`)
	created := decodeObject(t, raw)
	if status != http.StatusCreated || created["stationId"] != nil || created["status"] != "in_progress" {
		t.Fatalf("item %d %s", status, raw)
	}
	assertKeys(t, created, itemKeys)
}

func TestBD_PLN_11_ProjectWithoutLineKeepsBaseline(t *testing.T) {
	srv, lines := projectLineSrv(t)
	created := postProjectBody(t, srv, `{"name":"Baseline","description":"d"}`)
	if created.LineID != nil {
		t.Fatalf("line %+v", created)
	}
	status, raw := callJSON(t, srv, http.MethodPatch, "/v1/projects/"+created.ID, `{"name":"Baseline2"}`)
	var patched projectBody
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &patched) != nil || patched.Name != "Baseline2" || patched.Description == nil || *patched.Description != "d" || patched.LineID != nil {
		t.Fatalf("patch %d %s", status, raw)
	}
	if lines.calls != 0 {
		t.Fatalf("baseline called stations %d", lines.calls)
	}
}

func postProjectBody(t *testing.T, srv *httptest.Server, body string) projectBody {
	t.Helper()
	status, raw := callJSON(t, srv, http.MethodPost, "/v1/projects", body)
	var created projectBody
	if status != http.StatusCreated || json.Unmarshal([]byte(raw), &created) != nil || created.ID == "" {
		t.Fatalf("create %d %s", status, raw)
	}
	return created
}

func projectLineSrv(t *testing.T) (*httptest.Server, *stubLines) {
	t.Helper()
	store := newAPIStore()
	lines := &stubLines{ids: []string{lineMain, lineOther}}
	svc := projects.New(newProjectMem())
	svc.SetLines(lines)
	srv := httptest.NewServer(httpapi.Router(httpapi.New(items.New(store, store), nil, nil, nil, nil, nil, nil).WithProjects(svc)))
	t.Cleanup(srv.Close)
	return srv, lines
}

type stubLines struct {
	mu    sync.Mutex
	ids   []string
	err   error
	calls int
}

func (s *stubLines) Lines(_ context.Context) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	if s.err != nil {
		return nil, s.err
	}
	return append([]string(nil), s.ids...), nil
}
