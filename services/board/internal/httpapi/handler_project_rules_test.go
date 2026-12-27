package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestBD_PRL_01_ReadDefaultRules(t *testing.T) {
	srv := projectSrv(t)
	id := seedRulesProject(t, srv, "RulesDefault")
	status, raw := callJSON(t, srv, http.MethodGet, "/v1/projects/"+id+"/rules", "")
	var got rulesBody
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &got) != nil || got.Rules != "" || got.Revision != 0 {
		t.Fatalf("get %d %s", status, raw)
	}
}

func TestBD_PRL_02_UnknownOrMalformedProjectID(t *testing.T) {
	srv := projectSrv(t)
	for _, id := range []string{"55555555-5555-4555-8555-555555555555", "not-a-uuid", "123"} {
		status, raw := callJSON(t, srv, http.MethodGet, "/v1/projects/"+id+"/rules", "")
		if status != http.StatusNotFound || !strings.Contains(raw, `"not_found"`) {
			t.Fatalf("get %s -> %d %s", id, status, raw)
		}
		status, raw = callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", `{"rules":"hello","revision":0}`)
		if status != http.StatusNotFound || !strings.Contains(raw, `"not_found"`) {
			t.Fatalf("put %s -> %d %s", id, status, raw)
		}
		status, raw = callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", `{"rules":null,"revision":0}`)
		if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) {
			t.Fatalf("put invalid %s -> %d %s", id, status, raw)
		}
	}
}

func TestBD_PRL_03_ReplaceRulesWithMatchingRevision(t *testing.T) {
	srv := projectSrv(t)
	id := seedRulesProject(t, srv, "RulesWrite")
	text := "  keep spaces\nand newlines  "
	status, raw := callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", `{"rules":`+jsonString(text)+`,"revision":0}`)
	var got rulesBody
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &got) != nil || got.Rules != text || got.Revision != 1 {
		t.Fatalf("put %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/projects/"+id+"/rules", "")
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &got) != nil || got.Rules != text || got.Revision != 1 {
		t.Fatalf("get %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", `{"rules":"changed","revision":1}`)
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &got) != nil || got.Rules != "changed" || got.Revision != 2 {
		t.Fatalf("second %d %s", status, raw)
	}
}

func TestBD_PRL_04_ClearRules(t *testing.T) {
	srv := projectSrv(t)
	id := seedRulesProject(t, srv, "RulesClear")
	status, raw := callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", `{"rules":"hello","revision":0}`)
	if status != http.StatusOK {
		t.Fatalf("seed %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", `{"rules":"","revision":1}`)
	var got rulesBody
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &got) != nil || got.Rules != "" || got.Revision != 2 {
		t.Fatalf("clear %d %s", status, raw)
	}
}

func TestBD_PRL_05_NoOpWhenTextAndRevisionMatch(t *testing.T) {
	srv := projectSrv(t)
	id := seedRulesProject(t, srv, "RulesNoop")
	status, raw := callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", `{"rules":"","revision":0}`)
	var got rulesBody
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &got) != nil || got.Rules != "" || got.Revision != 0 {
		t.Fatalf("initial noop %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", `{"rules":"hello","revision":0}`)
	if status != http.StatusOK {
		t.Fatalf("seed %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", `{"rules":"hello","revision":1}`)
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &got) != nil || got.Rules != "hello" || got.Revision != 1 {
		t.Fatalf("noop %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/projects/"+id+"/rules", "")
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &got) != nil || got.Rules != "hello" || got.Revision != 1 {
		t.Fatalf("kept %d %s", status, raw)
	}
}

func TestBD_PRL_06_StaleRevision(t *testing.T) {
	srv := projectSrv(t)
	id := seedRulesProject(t, srv, "RulesStale")
	status, raw := callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", `{"rules":"hello","revision":0}`)
	if status != http.StatusOK {
		t.Fatalf("seed %d %s", status, raw)
	}
	for _, body := range []string{
		`{"rules":"hello","revision":0}`,
		`{"rules":"other","revision":0}`,
		`{"rules":"hello","revision":2}`,
		`{"rules":"other","revision":2}`,
	} {
		status, raw = callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", body)
		if status != http.StatusConflict || !strings.Contains(raw, `"stale_revision"`) {
			t.Fatalf("%s -> %d %s", body, status, raw)
		}
	}
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/projects/"+id+"/rules", "")
	var got rulesBody
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &got) != nil || got.Rules != "hello" || got.Revision != 1 {
		t.Fatalf("unchanged %d %s", status, raw)
	}
}

func TestBD_PRL_07_RequestValidation(t *testing.T) {
	srv := projectSrv(t)
	id := seedRulesProject(t, srv, "RulesValid")
	ok := strings.Repeat("あ", 10000)
	bad := strings.Repeat("あ", 10001)
	if utf8.RuneCountInString(ok) != 10000 || utf8.RuneCountInString(bad) != 10001 {
		t.Fatal("rune setup")
	}
	for _, body := range []string{
		`not-json`,
		`{"rules":"x","revision":0,"extra":1}`,
		`{}`,
		`{"revision":0}`,
		`{"rules":null,"revision":0}`,
		`{"rules":1,"revision":0}`,
		`{"rules":"x"}`,
		`{"rules":"x","revision":null}`,
		`{"rules":"x","revision":-1}`,
		`{"rules":"x","revision":1.5}`,
		`{"rules":"x","revision":"0"}`,
		`{"rules":` + jsonString(bad) + `,"revision":0}`,
	} {
		status, raw := callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", body)
		if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) {
			t.Fatalf("%s -> %d %s", body, status, raw)
		}
	}
	status, raw := callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", `{"rules":`+jsonString(ok)+`,"revision":0}`)
	var got rulesBody
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &got) != nil || got.Rules != ok || got.Revision != 1 {
		t.Fatalf("10000 %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/projects/"+id+"/rules", "")
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &got) != nil || got.Revision != 1 {
		t.Fatalf("kept %d %s", status, raw)
	}
}

func TestBD_PRL_08_ExistingProjectEndpointsUnchanged(t *testing.T) {
	srv := projectSrv(t)
	status, raw := callJSON(t, srv, http.MethodPost, "/v1/projects", `{"name":"KeepShape","description":"d"}`)
	created := decodeObject(t, raw)
	if status != http.StatusCreated {
		t.Fatalf("create %d %s", status, raw)
	}
	assertKeys(t, created, []string{"id", "name", "description", "lineId", "createdAt"})
	id, _ := created["id"].(string)
	status, raw = callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", `{"rules":"secret rules","revision":0}`)
	if status != http.StatusOK {
		t.Fatalf("rules %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/projects", "")
	listed := decodeObject(t, raw)
	if status != http.StatusOK {
		t.Fatalf("list %d %s", status, raw)
	}
	projects, _ := listed["projects"].([]any)
	if len(projects) != 1 {
		t.Fatalf("list %s", raw)
	}
	first, _ := projects[0].(map[string]any)
	assertKeys(t, first, []string{"id", "name", "description", "lineId", "createdAt"})
	if strings.Contains(raw, `"rules"`) || strings.Contains(raw, `"revision"`) {
		t.Fatalf("list leaked rules %s", raw)
	}
	status, raw = callJSON(t, srv, http.MethodPatch, "/v1/projects/"+id, `{"name":"KeepShape2"}`)
	patched := decodeObject(t, raw)
	if status != http.StatusOK {
		t.Fatalf("patch %d %s", status, raw)
	}
	assertKeys(t, patched, []string{"id", "name", "description", "lineId", "createdAt"})
}

type rulesBody struct {
	Rules    string `json:"rules"`
	Revision int    `json:"revision"`
}

func seedRulesProject(t *testing.T, srv *httptest.Server, name string) string {
	t.Helper()
	status, raw := callJSON(t, srv, http.MethodPost, "/v1/projects", `{"name":"`+name+`"}`)
	var created projectBody
	if status != http.StatusCreated || json.Unmarshal([]byte(raw), &created) != nil || created.ID == "" {
		t.Fatalf("create %d %s", status, raw)
	}
	return created.ID
}

func jsonString(s string) string {
	raw, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}
	return string(raw)
}
