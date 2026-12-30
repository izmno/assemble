package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Izmno/assemble/services/board/internal/httpapi"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/projects" // pragma: allowlist secret
)

func TestBD_PRJ_01_CreateStoresProject(t *testing.T) {
	srv := projectSrv(t)
	status, raw := callJSON(t, srv, http.MethodPost, "/v1/projects", `{"name":"  Alpha  ","description":"First board"}`)
	var got projectBody
	if status != http.StatusCreated || json.Unmarshal([]byte(raw), &got) != nil {
		t.Fatalf("create %d %s", status, raw)
	}
	if got.ID == "" || got.Name != "Alpha" || got.Description == nil || *got.Description != "First board" || got.LineID != nil || !strings.Contains(raw, `"lineId":null`) {
		t.Fatalf("%+v %s", got, raw)
	}
	if got.CreatedAt.Location() != time.UTC || got.CreatedAt.Format(time.RFC3339) == "" || !strings.Contains(raw, `"createdAt":"`) {
		t.Fatalf("createdAt %s", raw)
	}
	if _, err := time.Parse(time.RFC3339Nano, got.CreatedAt.Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/projects", "")
	if status != http.StatusOK || !strings.Contains(raw, `"name":"Alpha"`) {
		t.Fatalf("list %d %s", status, raw)
	}
}

func TestBD_PRJ_02_RejectsBadName(t *testing.T) {
	srv := projectSrv(t)
	long := strings.Repeat("n", 65)
	ok64 := strings.Repeat("n", 64)
	uni64 := strings.Repeat("あ", 64)
	uni65 := strings.Repeat("あ", 65)
	for _, body := range []string{
		`{}`,
		`{"name":null}`,
		`{"name":1}`,
		`{"name":"   "}`,
		`{"name":"` + long + `"}`,
		`{"name":"` + uni65 + `"}`,
	} {
		status, raw := callJSON(t, srv, http.MethodPost, "/v1/projects", body)
		if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) {
			t.Fatalf("%s -> %d %s", body, status, raw)
		}
	}
	status, raw := callJSON(t, srv, http.MethodGet, "/v1/projects", "")
	if status != http.StatusOK || !strings.Contains(raw, `"projects":[]`) {
		t.Fatalf("stored %d %s", status, raw)
	}
	for _, name := range []string{"A", ok64, uni64} {
		status, raw = callJSON(t, srv, http.MethodPost, "/v1/projects", `{"name":"`+name+`"}`)
		if status != http.StatusCreated {
			t.Fatalf("accept %q %d %s", name, status, raw)
		}
		var got projectBody
		if json.Unmarshal([]byte(raw), &got) != nil || utf8.RuneCountInString(got.Name) != utf8.RuneCountInString(name) {
			t.Fatalf("%s", raw)
		}
	}
	status, raw = callJSON(t, srv, http.MethodPost, "/v1/projects", `{"name":"PatchMe"}`)
	var created projectBody
	if status != http.StatusCreated || json.Unmarshal([]byte(raw), &created) != nil {
		t.Fatalf("seed %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPatch, "/v1/projects/"+created.ID, `{"name":null}`)
	if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) {
		t.Fatalf("patch null %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/projects", "")
	if status != http.StatusOK || !strings.Contains(raw, `"name":"PatchMe"`) {
		t.Fatalf("kept %d %s", status, raw)
	}
}

func TestBD_PRJ_03_DescriptionRules(t *testing.T) {
	srv := projectSrv(t)
	ok := strings.Repeat("d", 500)
	bad := strings.Repeat("d", 501)
	status, raw := callJSON(t, srv, http.MethodPost, "/v1/projects", `{"name":"HasDesc","description":"`+ok+`"}`)
	var created projectBody
	if status != http.StatusCreated || json.Unmarshal([]byte(raw), &created) != nil || created.Description == nil || *created.Description != ok {
		t.Fatalf("500 %d %s", status, raw)
	}
	for _, body := range []string{
		`{"name":"TooLong","description":"` + bad + `"}`,
		`{"name":"Number","description":1}`,
	} {
		status, raw = callJSON(t, srv, http.MethodPost, "/v1/projects", body)
		if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) {
			t.Fatalf("%s -> %d %s", body, status, raw)
		}
	}
	for _, body := range []string{`{"name":"Omitted"}`, `{"name":"NullDesc","description":null}`, `{"name":"EmptyDesc","description":""}`} {
		status, raw = callJSON(t, srv, http.MethodPost, "/v1/projects", body)
		if status != http.StatusCreated || !strings.Contains(raw, `"description":null`) {
			t.Fatalf("%s -> %d %s", body, status, raw)
		}
	}
	status, raw = callJSON(t, srv, http.MethodPatch, "/v1/projects/"+created.ID, `{"description":"`+bad+`"}`)
	if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) {
		t.Fatalf("patch 501 %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/projects", "")
	if status != http.StatusOK || strings.Contains(raw, `"TooLong"`) || strings.Contains(raw, `"Number"`) {
		t.Fatalf("stored invalid %d %s", status, raw)
	}
}

func TestBD_PRJ_04_NameTaken(t *testing.T) {
	srv := projectSrv(t)
	status, raw := callJSON(t, srv, http.MethodPost, "/v1/projects", `{"name":"Roadmap"}`)
	var first projectBody
	if status != http.StatusCreated || json.Unmarshal([]byte(raw), &first) != nil {
		t.Fatalf("create %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPost, "/v1/projects", `{"name":"roadmap"}`)
	if status != http.StatusConflict || !strings.Contains(raw, `"name_taken"`) {
		t.Fatalf("dup post %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPost, "/v1/projects", `{"name":"Other"}`)
	var other projectBody
	if status != http.StatusCreated || json.Unmarshal([]byte(raw), &other) != nil {
		t.Fatalf("other %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPatch, "/v1/projects/"+other.ID, `{"name":"ROADMAP"}`)
	if status != http.StatusConflict || !strings.Contains(raw, `"name_taken"`) {
		t.Fatalf("dup patch %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/projects", "")
	if strings.Count(raw, `"id":`) != 2 || !strings.Contains(raw, `"name":"Other"`) {
		t.Fatalf("list %d %s", status, raw)
	}

	var wg sync.WaitGroup
	codes := make([]int, 2)
	bodies := make([]string, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			codes[i], bodies[i] = postProject(srv, `{"name":"Concurrent"}`)
		}(i)
	}
	wg.Wait()
	got := map[int]int{}
	for _, code := range codes {
		got[code]++
	}
	if got[http.StatusCreated] != 1 || got[http.StatusConflict] != 1 {
		t.Fatalf("concurrent %v %v", codes, bodies)
	}
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/projects", "")
	if status != http.StatusOK || strings.Count(raw, `"name":"Concurrent"`) != 1 {
		t.Fatalf("concurrent list %d %s", status, raw)
	}
}

func TestBD_PRJ_05_ProjectLimitBeforeNameTaken(t *testing.T) {
	srv := projectSrv(t)
	var first projectBody
	for i := 0; i < 100; i++ {
		status, raw := callJSON(t, srv, http.MethodPost, "/v1/projects", fmt.Sprintf(`{"name":"P%03d"}`, i))
		if status != http.StatusCreated {
			t.Fatalf("fill %d %d %s", i, status, raw)
		}
		if i == 0 {
			_ = json.Unmarshal([]byte(raw), &first)
		}
	}
	status, raw := callJSON(t, srv, http.MethodPost, "/v1/projects", `{"name":"overflow"}`)
	if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) {
		t.Fatalf("limit %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPost, "/v1/projects", `{"name":"`+first.Name+`"}`)
	if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) || strings.Contains(raw, `"name_taken"`) {
		t.Fatalf("limit before taken %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/projects", "")
	if status != http.StatusOK || strings.Count(raw, `"id":`) != 100 {
		t.Fatalf("count %d %s", status, raw)
	}
}

func TestBD_PRJ_06_ListSorted(t *testing.T) {
	srv := projectSrv(t)
	status, raw := callJSON(t, srv, http.MethodGet, "/v1/projects", "")
	if status != http.StatusOK || raw != "{\"projects\":[]}\n" && !strings.Contains(raw, `"projects":[]`) {
		t.Fatalf("empty %d %s", status, raw)
	}
	for _, name := range []string{"beta", "Alpha", "gamma"} {
		status, raw = callJSON(t, srv, http.MethodPost, "/v1/projects", `{"name":"`+name+`"}`)
		if status != http.StatusCreated {
			t.Fatalf("%s %d %s", name, status, raw)
		}
	}
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/projects", "")
	var list struct {
		Projects []projectBody `json:"projects"`
	}
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &list) != nil || len(list.Projects) != 3 {
		t.Fatalf("list %d %s", status, raw)
	}
	got := []string{list.Projects[0].Name, list.Projects[1].Name, list.Projects[2].Name}
	if strings.Join(got, ",") != "Alpha,beta,gamma" {
		t.Fatalf("order %v", got)
	}
}

func TestBD_PRJ_07_PatchReplacesSentFields(t *testing.T) {
	srv := projectSrv(t)
	status, raw := callJSON(t, srv, http.MethodPost, "/v1/projects", `{"name":"Keep","description":"old"}`)
	var created projectBody
	if status != http.StatusCreated || json.Unmarshal([]byte(raw), &created) != nil {
		t.Fatalf("create %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPatch, "/v1/projects/"+created.ID, `{"name":"Renamed"}`)
	var patched projectBody
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &patched) != nil || patched.Name != "Renamed" || patched.Description == nil || *patched.Description != "old" {
		t.Fatalf("name %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPatch, "/v1/projects/"+created.ID, `{"description":"new"}`)
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &patched) != nil || patched.Name != "Renamed" || patched.Description == nil || *patched.Description != "new" {
		t.Fatalf("desc %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPatch, "/v1/projects/"+created.ID, `{}`)
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &patched) != nil || patched.Name != "Renamed" || patched.Description == nil || *patched.Description != "new" || patched.ID != created.ID {
		t.Fatalf("noop %d %s", status, raw)
	}
}

func TestBD_PRJ_07_ConcurrentPatchKeepsBothFields(t *testing.T) {
	srv := projectSrv(t)
	status, raw := callJSON(t, srv, http.MethodPost, "/v1/projects", `{"name":"Keep","description":"old"}`)
	var created projectBody
	if status != http.StatusCreated || json.Unmarshal([]byte(raw), &created) != nil {
		t.Fatalf("create %d %s", status, raw)
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	codes := make([]int, 2)
	bodies := []string{`{"name":"Renamed"}`, `{"description":"new"}`}
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			codes[i], _ = patchProject(srv, created.ID, bodies[i])
		}(i)
	}
	close(start)
	wg.Wait()
	if codes[0] != http.StatusOK || codes[1] != http.StatusOK {
		t.Fatalf("patch status %v", codes)
	}
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/projects", "")
	var list struct {
		Projects []projectBody `json:"projects"`
	}
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &list) != nil || len(list.Projects) != 1 {
		t.Fatalf("list %d %s", status, raw)
	}
	got := list.Projects[0]
	if got.Name != "Renamed" || got.Description == nil || *got.Description != "new" {
		t.Fatalf("lost update %+v %s", got, raw)
	}
}

func TestBD_PRJ_08_PatchClearsDescription(t *testing.T) {
	srv := projectSrv(t)
	status, raw := callJSON(t, srv, http.MethodPost, "/v1/projects", `{"name":"Clear","description":"keep"}`)
	var created projectBody
	if status != http.StatusCreated || json.Unmarshal([]byte(raw), &created) != nil {
		t.Fatalf("create %d %s", status, raw)
	}
	for _, body := range []string{`{"description":null}`, `{"description":""}`} {
		status, raw = callJSON(t, srv, http.MethodPatch, "/v1/projects/"+created.ID, `{"description":"keep"}`)
		if status != http.StatusOK {
			t.Fatalf("reset %d %s", status, raw)
		}
		status, raw = callJSON(t, srv, http.MethodPatch, "/v1/projects/"+created.ID, body)
		if status != http.StatusOK || !strings.Contains(raw, `"description":null`) {
			t.Fatalf("%s -> %d %s", body, status, raw)
		}
	}
}

func TestBD_PRJ_09_RenameOwnNameNewSpelling(t *testing.T) {
	srv := projectSrv(t)
	status, raw := callJSON(t, srv, http.MethodPost, "/v1/projects", `{"name":"Board"}`)
	var created projectBody
	if status != http.StatusCreated || json.Unmarshal([]byte(raw), &created) != nil {
		t.Fatalf("create %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPatch, "/v1/projects/"+created.ID, `{"name":"  BOARD  "}`)
	var patched projectBody
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &patched) != nil || patched.Name != "BOARD" {
		t.Fatalf("rename %d %s", status, raw)
	}
}

func TestBD_PRJ_10_PatchUnknownOrMalformedID(t *testing.T) {
	srv := projectSrv(t)
	for _, id := range []string{"55555555-5555-4555-8555-555555555555", "not-a-uuid", "123"} {
		status, raw := callJSON(t, srv, http.MethodPatch, "/v1/projects/"+id, `{"name":"X"}`)
		if status != http.StatusNotFound || !strings.Contains(raw, `"not_found"`) {
			t.Fatalf("%s -> %d %s", id, status, raw)
		}
	}
}

func TestBD_PRJ_11_InvalidJSONAndUnknownField(t *testing.T) {
	srv := projectSrv(t)
	status, raw := callJSON(t, srv, http.MethodPost, "/v1/projects", `{"name":"Valid"}`)
	var created projectBody
	if status != http.StatusCreated || json.Unmarshal([]byte(raw), &created) != nil {
		t.Fatalf("create %d %s", status, raw)
	}
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodPost, "/v1/projects", `not-json`},
		{http.MethodPost, "/v1/projects", `{"name":"X","extra":1}`},
		{http.MethodPatch, "/v1/projects/" + created.ID, `not-json`},
		{http.MethodPatch, "/v1/projects/" + created.ID, `{"name":"Y","extra":1}`},
	} {
		status, raw = callJSON(t, srv, tc.method, tc.path, tc.body)
		if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) {
			t.Fatalf("%s %s %s -> %d %s", tc.method, tc.path, tc.body, status, raw)
		}
	}
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/projects", "")
	if status != http.StatusOK || strings.Count(raw, `"id":`) != 1 || !strings.Contains(raw, `"name":"Valid"`) {
		t.Fatalf("unchanged %d %s", status, raw)
	}
}

func TestBD_PRJ_12_ExistingItemRoutesUnchanged(t *testing.T) {
	store := newAPIStore()
	store.users["user-ada"] = "Ada Lovelace"
	srv := httptest.NewServer(httpapi.Router(httpapi.New(items.New(store, store), nil, nil, nil, nil, nil, nil).WithProjects(projects.New(newProjectMem()))))
	t.Cleanup(srv.Close)
	status, raw := callJSON(t, srv, http.MethodPost, "/v1/projects", `{"name":"KeepItems"}`)
	if status != http.StatusCreated {
		t.Fatalf("project %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPost, "/v1/items", `{"userId":"user-ada","title":"Rate-limit login","description":"Too many tries."}`)
	created := decodeObject(t, raw)
	if status != http.StatusCreated || created["title"] != "Rate-limit login" {
		t.Fatalf("item %d %s", status, raw)
	}
	assertKeys(t, created, itemKeys)
	if props, _ := created["properties"].(map[string]any); len(props) != 0 {
		t.Fatalf("properties %s", raw)
	}
	id, _ := created["id"].(string)
	if id == "" {
		t.Fatalf("id %s", raw)
	}
	status, raw = callJSON(t, srv, http.MethodPut, "/v1/items/"+id+"/properties", `{"userId":"user-ada","properties":{"project":"Goblinery"}}`)
	updated := decodeObject(t, raw)
	if status != http.StatusOK {
		t.Fatalf("properties %d %s", status, raw)
	}
	assertKeys(t, updated, itemKeys)
	props, _ := updated["properties"].(map[string]any)
	if props["project"] != "Goblinery" {
		t.Fatalf("project property %s", raw)
	}
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/items/"+id, "")
	one := decodeObject(t, raw)
	if status != http.StatusOK || one["title"] != "Rate-limit login" {
		t.Fatalf("get %d %s", status, raw)
	}
	assertKeys(t, one, itemKeys)
	gotProps, _ := one["properties"].(map[string]any)
	if gotProps["project"] != "Goblinery" {
		t.Fatalf("get properties %s", raw)
	}
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/items", "")
	listed := decodeObject(t, raw)
	if status != http.StatusOK {
		t.Fatalf("list %d %s", status, raw)
	}
	assertKeys(t, listed, []string{"items", "nextCursor"})
	items, _ := listed["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("list %s", raw)
	}
	first, _ := items[0].(map[string]any)
	assertKeys(t, first, itemKeys)
	if first["title"] != "Rate-limit login" {
		t.Fatalf("list title %s", raw)
	}
}

var itemKeys = []string{
	"id", "number", "title", "description", "source", "createdBy", "createdAt",
	"stationId", "status", "statusChangedAt", "rejectedAt", "claim", "revision",
	"properties", "flags", "project",
}

func decodeObject(t *testing.T, raw string) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		t.Fatalf("json %v %s", err, raw)
	}
	return body
}

func assertKeys(t *testing.T, body map[string]any, want []string) {
	t.Helper()
	if len(body) != len(want) {
		t.Fatalf("keys %v want %v", keysOf(body), want)
	}
	for _, key := range want {
		if _, ok := body[key]; !ok {
			t.Fatalf("missing %s in %v", key, keysOf(body))
		}
	}
}

func keysOf(body map[string]any) []string {
	out := make([]string, 0, len(body))
	for key := range body {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

type projectBody struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description *string   `json:"description"`
	LineID      *string   `json:"lineId"`
	CreatedAt   time.Time `json:"createdAt"`
}

func patchProject(srv *httptest.Server, id, body string) (int, string) {
	req, err := http.NewRequest(http.MethodPatch, srv.URL+"/v1/projects/"+id, strings.NewReader(body))
	if err != nil {
		return 0, err.Error()
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err.Error()
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, err.Error()
	}
	return resp.StatusCode, string(raw)
}

func postProject(srv *httptest.Server, body string) (int, string) {
	resp, err := http.Post(srv.URL+"/v1/projects", "application/json", strings.NewReader(body))
	if err != nil {
		return 0, err.Error()
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, err.Error()
	}
	return resp.StatusCode, string(raw)
}

func projectSrv(t *testing.T) *httptest.Server {
	t.Helper()
	store := newAPIStore()
	srv := httptest.NewServer(httpapi.Router(httpapi.New(items.New(store, store), nil, nil, nil, nil, nil, nil).WithProjects(projects.New(newProjectMem()))))
	t.Cleanup(srv.Close)
	return srv
}

type projectMem struct {
	mu      sync.Mutex
	rows    []projects.Project
	rules   map[string]projects.ProjectRules
	history map[string][]projects.ProjectRulesRevision
}

func newProjectMem() *projectMem {
	return &projectMem{rules: map[string]projects.ProjectRules{}, history: map[string][]projects.ProjectRulesRevision{}}
}

func (m *projectMem) Create(_ context.Context, p projects.Project) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.rows) >= projects.MaxProjects {
		return &projects.Invalid{Message: "invalid request"}
	}
	for _, row := range m.rows {
		if strings.EqualFold(row.Name, p.Name) {
			return projects.ErrNameTaken
		}
	}
	m.rows = append(m.rows, p)
	return nil
}

func (m *projectMem) List(_ context.Context) ([]projects.Project, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := append([]projects.Project(nil), m.rows...)
	sort.Slice(out, func(i, j int) bool {
		a, b := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
		if a == b {
			return out[i].ID < out[j].ID
		}
		return a < b
	})
	return out, nil
}

func (m *projectMem) Get(_ context.Context, id string) (projects.Project, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, row := range m.rows {
		if row.ID == id {
			return row, nil
		}
	}
	return projects.Project{}, projects.ErrNotFound
}

func (m *projectMem) Update(_ context.Context, id string, in projects.Patch) (projects.Project, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	idx := -1
	for i, row := range m.rows {
		if row.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return projects.Project{}, projects.ErrNotFound
	}
	name := m.rows[idx].Name
	if in.HasName && in.Name != nil {
		name = *in.Name
	}
	desc := m.rows[idx].Description
	if in.HasDescription {
		desc = in.Description
	}
	for i, row := range m.rows {
		if i != idx && strings.EqualFold(row.Name, name) {
			return projects.Project{}, projects.ErrNameTaken
		}
	}
	lineID := m.rows[idx].LineID
	if in.HasLineID {
		lineID = in.LineID
	}
	m.rows[idx].Name = name
	m.rows[idx].Description = desc
	m.rows[idx].LineID = lineID
	return m.rows[idx], nil
}

func (m *projectMem) GetRules(_ context.Context, id string) (projects.ProjectRules, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.hasProject(id) {
		return projects.ProjectRules{}, projects.ErrNotFound
	}
	return m.rules[id], nil
}

func (m *projectMem) PutRules(_ context.Context, id, rules string, revision int, savedBy *string) (projects.ProjectRules, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.hasProject(id) {
		return projects.ProjectRules{}, projects.ErrNotFound
	}
	cur := m.rules[id]
	if revision != cur.Revision {
		return projects.ProjectRules{}, projects.ErrStaleRevision
	}
	if rules == cur.Rules {
		return cur, nil
	}
	next := projects.ProjectRules{Rules: rules, Revision: cur.Revision + 1}
	m.rules[id] = next
	entry := projects.ProjectRulesRevision{
		Revision: next.Revision,
		SavedBy:  savedBy,
		SavedAt:  time.Now().UTC().Truncate(time.Microsecond),
		Rules:    rules,
	}
	m.history[id] = append([]projects.ProjectRulesRevision{entry}, m.history[id]...)
	return next, nil
}

func (m *projectMem) ListRulesHistory(_ context.Context, id string) ([]projects.ProjectRulesRevision, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.hasProject(id) {
		return nil, projects.ErrNotFound
	}
	src := m.history[id]
	if len(src) > projects.MaxRulesHistory {
		src = src[:projects.MaxRulesHistory]
	}
	out := make([]projects.ProjectRulesRevision, len(src))
	copy(out, src)
	return out, nil
}

func (m *projectMem) GetRulesHistoryRevision(_ context.Context, id string, revision int) (projects.ProjectRules, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.hasProject(id) {
		return projects.ProjectRules{}, projects.ErrNotFound
	}
	if revision < 1 {
		return projects.ProjectRules{}, projects.ErrNotFound
	}
	for _, entry := range m.history[id] {
		if entry.Revision == revision {
			return projects.ProjectRules{Rules: entry.Rules, Revision: entry.Revision}, nil
		}
	}
	return projects.ProjectRules{}, projects.ErrNotFound
}

func (m *projectMem) hasProject(id string) bool {
	for _, row := range m.rows {
		if row.ID == id {
			return true
		}
	}
	return false
}
