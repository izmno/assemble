package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestBRD_RHIST_01_ReadKeptTextExactly(t *testing.T) {
	srv := projectSrv(t)
	id := seedRulesProject(t, srv, "RulesReadExact")
	text := "Components: maps, printer."
	status, raw := callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", `{"rules":`+jsonString(text)+`,"revision":0}`)
	if status != http.StatusOK {
		t.Fatalf("seed %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/projects/"+id+"/rules/history/1", "")
	var got rulesBody
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &got) != nil || got.Rules != text || got.Revision != 1 {
		t.Fatalf("read %d %s", status, raw)
	}

	spaced := "  keep spaces\nand newlines  "
	status, raw = callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", `{"rules":`+jsonString(spaced)+`,"revision":1}`)
	if status != http.StatusOK {
		t.Fatalf("spaced save %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/projects/"+id+"/rules/history/2", "")
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &got) != nil || got.Rules != spaced || got.Revision != 2 {
		t.Fatalf("spaced read %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/projects/"+id+"/rules/history/1", "")
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &got) != nil || got.Rules != text || got.Revision != 1 {
		t.Fatalf("earlier kept %d %s", status, raw)
	}
}

func TestBRD_RHIST_02_ReadEmptyKeptText(t *testing.T) {
	srv := projectSrv(t)
	id := seedRulesProject(t, srv, "RulesReadEmpty")
	status, raw := callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", `{"rules":"hello","revision":0}`)
	if status != http.StatusOK {
		t.Fatalf("seed %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", `{"rules":"","revision":1}`)
	if status != http.StatusOK {
		t.Fatalf("clear %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/projects/"+id+"/rules/history/2", "")
	var got rulesBody
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &got) != nil || got.Rules != "" || got.Revision != 2 {
		t.Fatalf("empty %d %s", status, raw)
	}
}

func TestBRD_RHIST_03_ReadRevisionOlderThanHistoryList(t *testing.T) {
	srv := projectSrv(t)
	id := seedRulesProject(t, srv, "RulesReadOld")
	for i := 1; i <= 130; i++ {
		status, raw := callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", fmt.Sprintf(`{"rules":"rev-%d","revision":%d}`, i, i-1))
		if status != http.StatusOK {
			t.Fatalf("save %d %d %s", i, status, raw)
		}
	}
	hist := getRulesHistory(t, srv, id)
	if len(hist) != 100 || hist[0].Revision != 130 || hist[99].Revision != 31 {
		t.Fatalf("list %+v", hist)
	}
	status, raw := callJSON(t, srv, http.MethodGet, "/v1/projects/"+id+"/rules/history/1", "")
	var got rulesBody
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &got) != nil || got.Rules != "rev-1" || got.Revision != 1 {
		t.Fatalf("old %d %s", status, raw)
	}
}

func TestBRD_RHIST_04_ReadCurrentRevision(t *testing.T) {
	srv := projectSrv(t)
	id := seedRulesProject(t, srv, "RulesReadCurrent")
	for i := 1; i <= 3; i++ {
		status, raw := callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", fmt.Sprintf(`{"rules":"rev-%d","revision":%d}`, i, i-1))
		if status != http.StatusOK {
			t.Fatalf("save %d %d %s", i, status, raw)
		}
	}
	status, raw := callJSON(t, srv, http.MethodGet, "/v1/projects/"+id+"/rules", "")
	var current rulesBody
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &current) != nil || current.Revision != 3 {
		t.Fatalf("current %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/projects/"+id+"/rules/history/3", "")
	var got rulesBody
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &got) != nil || got.Rules != current.Rules || got.Revision != current.Revision {
		t.Fatalf("history current %d %s", status, raw)
	}
}

func TestBRD_RHIST_05_UnknownProjectOrRevisionIsNotFound(t *testing.T) {
	srv := projectSrv(t)
	id := seedRulesProject(t, srv, "RulesReadMissing")
	for i := 1; i <= 2; i++ {
		status, raw := callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", fmt.Sprintf(`{"rules":"rev-%d","revision":%d}`, i, i-1))
		if status != http.StatusOK {
			t.Fatalf("save %d %d %s", i, status, raw)
		}
	}
	for _, path := range []string{
		"/v1/projects/" + id + "/rules/history/0",
		"/v1/projects/" + id + "/rules/history/9",
		"/v1/projects/" + id + "/rules/history/-1",
		"/v1/projects/" + id + "/rules/history/3",
		"/v1/projects/55555555-5555-4555-8555-555555555555/rules/history/1",
		"/v1/projects/not-a-uuid/rules/history/1",
		"/v1/projects/123/rules/history/1",
		"/v1/projects/not-a-uuid/rules/history/0",
	} {
		status, raw := callJSON(t, srv, http.MethodGet, path, "")
		if status != http.StatusNotFound || !strings.Contains(raw, `"not_found"`) {
			t.Fatalf("%s -> %d %s", path, status, raw)
		}
	}

	never := seedRulesProject(t, srv, "RulesReadNever")
	status, raw := callJSON(t, srv, http.MethodGet, "/v1/projects/"+never+"/rules/history/1", "")
	if status != http.StatusNotFound || !strings.Contains(raw, `"not_found"`) {
		t.Fatalf("never saved %d %s", status, raw)
	}
}

func TestBRD_RHIST_06_RevisionNotWholeNumber(t *testing.T) {
	srv := projectSrv(t)
	id := seedRulesProject(t, srv, "RulesReadWhole")
	status, raw := callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", `{"rules":"hello","revision":0}`)
	if status != http.StatusOK {
		t.Fatalf("seed %d %s", status, raw)
	}
	for _, path := range []string{
		"/v1/projects/" + id + "/rules/history/one",
		"/v1/projects/" + id + "/rules/history/1.5",
		"/v1/projects/not-a-uuid/rules/history/one",
		"/v1/projects/55555555-5555-4555-8555-555555555555/rules/history/1.5",
	} {
		status, raw := callJSON(t, srv, http.MethodGet, path, "")
		if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) {
			t.Fatalf("%s -> %d %s", path, status, raw)
		}
	}
}

func TestBRD_RHIST_07_RestoreThroughNormalSave(t *testing.T) {
	srv := projectSrv(t)
	id := seedRulesProject(t, srv, "RulesReadRestore")
	texts := []string{"first text", "second text", "third text"}
	for i, text := range texts {
		status, raw := callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", `{"rules":`+jsonString(text)+`,"revision":`+fmt.Sprintf("%d", i)+`}`)
		if status != http.StatusOK {
			t.Fatalf("save %d %d %s", i+1, status, raw)
		}
	}
	status, raw := callJSON(t, srv, http.MethodGet, "/v1/projects/"+id+"/rules/history/1", "")
	var earlier rulesBody
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &earlier) != nil || earlier.Rules != "first text" || earlier.Revision != 1 {
		t.Fatalf("read earlier %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", `{"rules":`+jsonString(earlier.Rules)+`,"revision":3}`)
	var saved rulesBody
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &saved) != nil || saved.Rules != "first text" || saved.Revision != 4 {
		t.Fatalf("restore %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", `{"rules":`+jsonString(earlier.Rules)+`,"revision":2}`)
	if status != http.StatusConflict || !strings.Contains(raw, `"stale_revision"`) {
		t.Fatalf("stale %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/projects/"+id+"/rules", "")
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &saved) != nil || saved.Rules != "first text" || saved.Revision != 4 {
		t.Fatalf("kept restore %d %s", status, raw)
	}
}

func TestBRD_RHIST_08_ExistingRulesRoutesUnchanged(t *testing.T) {
	srv := projectSrv(t)
	id := seedRulesProject(t, srv, "RulesReadKeep")
	status, raw := callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", `{"rules":"Rule A","revision":0}`)
	if status != http.StatusOK {
		t.Fatalf("first %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", `{"rules":"Rule B","revision":1}`)
	if status != http.StatusOK {
		t.Fatalf("second %d %s", status, raw)
	}

	status, raw = callJSON(t, srv, http.MethodGet, "/v1/projects/"+id+"/rules/history", "")
	if status != http.StatusOK {
		t.Fatalf("history %d %s", status, raw)
	}
	assertHistoryOmitsRules(t, srv, id)
	hist := getRulesHistory(t, srv, id)
	if len(hist) != 2 || hist[0].Revision != 2 || hist[1].Revision != 1 {
		t.Fatalf("history list %+v", hist)
	}

	status, raw = callJSON(t, srv, http.MethodGet, "/v1/projects/"+id+"/rules", "")
	var current rulesBody
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &current) != nil || current.Rules != "Rule B" || current.Revision != 2 {
		t.Fatalf("get %d %s", status, raw)
	}

	status, raw = callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", `{"rules":"Rule C","revision":2}`)
	var saved rulesBody
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &saved) != nil || saved.Rules != "Rule C" || saved.Revision != 3 {
		t.Fatalf("put %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", `{"rules":"other","revision":2}`)
	if status != http.StatusConflict || !strings.Contains(raw, `"stale_revision"`) {
		t.Fatalf("stale %d %s", status, raw)
	}
	long := strings.Repeat("あ", 10001)
	status, raw = callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", `{"rules":`+jsonString(long)+`,"revision":3}`)
	if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) {
		t.Fatalf("long %d %s", status, raw)
	}
}
