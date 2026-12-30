package httpapi_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBD_RUL_01_RecordSavedTextWithCaller(t *testing.T) {
	srv := projectSrv(t)
	id := seedRulesProject(t, srv, "RulesHistoryCaller")
	status, raw := callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", `{"rules":"Rule A","revision":0}`)
	if status != http.StatusOK {
		t.Fatalf("seed %d %s", status, raw)
	}
	status, raw = callJSONHeader(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", `{"rules":"Components: maps.","revision":1}`, "X-User-Id", "435e0000-0000-4000-8000-000000000001")
	var saved rulesBody
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &saved) != nil || saved.Rules != "Components: maps." || saved.Revision != 2 {
		t.Fatalf("put %d %s", status, raw)
	}
	hist := getRulesHistory(t, srv, id)
	if len(hist) != 2 || hist[0].Revision != 2 || hist[0].SavedBy == nil || *hist[0].SavedBy != "435e0000-0000-4000-8000-000000000001" {
		t.Fatalf("history %+v", hist)
	}
	if _, err := time.Parse(time.RFC3339Nano, hist[0].SavedAt); err != nil {
		t.Fatalf("savedAt %s %v", hist[0].SavedAt, err)
	}
	assertHistoryOmitsRules(t, srv, id)
}

func TestBD_RUL_02_OptionalUserIDDefaultsSavedByNull(t *testing.T) {
	srv := projectSrv(t)
	id := seedRulesProject(t, srv, "RulesHistoryNull")
	status, raw := callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", `{"rules":"Rule A","revision":0}`)
	var saved rulesBody
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &saved) != nil || saved.Revision != 1 {
		t.Fatalf("put %d %s", status, raw)
	}
	hist := getRulesHistory(t, srv, id)
	if len(hist) != 1 || hist[0].Revision != 1 || hist[0].SavedBy != nil {
		t.Fatalf("omitted %+v", hist)
	}

	status, raw = callJSONHeader(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", `{"rules":"Rule B","revision":1}`, "X-User-Id", "   ")
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &saved) != nil || saved.Revision != 2 {
		t.Fatalf("blank %d %s", status, raw)
	}
	hist = getRulesHistory(t, srv, id)
	if len(hist) != 2 || hist[0].Revision != 2 || hist[0].SavedBy != nil {
		t.Fatalf("blank history %+v", hist)
	}

	status, raw = callJSONHeader(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", `{"rules":"Rule C","revision":2}`, "X-User-Id", "  435e0000-0000-4000-8000-000000000002  ")
	if status != http.StatusOK {
		t.Fatalf("trimmed %d %s", status, raw)
	}
	hist = getRulesHistory(t, srv, id)
	if len(hist) != 3 || hist[0].SavedBy == nil || *hist[0].SavedBy != "435e0000-0000-4000-8000-000000000002" {
		t.Fatalf("trimmed history %+v", hist)
	}
}

func TestBD_RUL_03_HistoryNewestFirstAtMost100(t *testing.T) {
	srv := projectSrv(t)
	id := seedRulesProject(t, srv, "RulesHistoryList")
	for i := 1; i <= 3; i++ {
		status, raw := callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", fmt.Sprintf(`{"rules":"rev-%d","revision":%d}`, i, i-1))
		if status != http.StatusOK {
			t.Fatalf("save %d %d %s", i, status, raw)
		}
	}
	hist := getRulesHistory(t, srv, id)
	if len(hist) != 3 || hist[0].Revision != 3 || hist[1].Revision != 2 || hist[2].Revision != 1 {
		t.Fatalf("short %+v", hist)
	}
	assertHistoryOmitsRules(t, srv, id)

	id = seedRulesProject(t, srv, "RulesHistoryCap")
	for i := 1; i <= 105; i++ {
		status, raw := callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", fmt.Sprintf(`{"rules":"rev-%d","revision":%d}`, i, i-1))
		if status != http.StatusOK {
			t.Fatalf("save %d %d %s", i, status, raw)
		}
	}
	hist = getRulesHistory(t, srv, id)
	if len(hist) != 100 || hist[0].Revision != 105 || hist[99].Revision != 6 {
		t.Fatalf("cap len %d first %+v last %+v", len(hist), hist[0], hist[len(hist)-1])
	}
	assertHistoryOmitsRules(t, srv, id)
}

func TestBD_RUL_06_ProjectWithoutSavedRulesHasEmptyHistory(t *testing.T) {
	srv := projectSrv(t)
	id := seedRulesProject(t, srv, "RulesHistoryEmpty")
	status, raw := callJSON(t, srv, http.MethodGet, "/v1/projects/"+id+"/rules/history", "")
	if status != http.StatusOK || strings.TrimSpace(raw) != `{"revisions":[]}` {
		t.Fatalf("empty %d %s", status, raw)
	}
	var body struct {
		Revisions []rulesHistoryBody `json:"revisions"`
	}
	if json.Unmarshal([]byte(raw), &body) != nil || body.Revisions == nil || len(body.Revisions) != 0 {
		t.Fatalf("empty body %s", raw)
	}
}

func TestBD_RUL_07_UnknownProjectHistoryIsNotFound(t *testing.T) {
	srv := projectSrv(t)
	for _, id := range []string{"00000000-0000-4000-8000-000000000099", "not-a-uuid"} {
		status, raw := callJSON(t, srv, http.MethodGet, "/v1/projects/"+id+"/rules/history", "")
		if status != http.StatusNotFound || !strings.Contains(raw, `"not_found"`) {
			t.Fatalf("%s -> %d %s", id, status, raw)
		}
	}
}

func TestBD_RUL_08_PreservedRulesBehaviourAddsNoHistory(t *testing.T) {
	srv := projectSrv(t)
	id := seedRulesProject(t, srv, "RulesHistoryNoop")
	status, raw := callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", `{"rules":"Rule A","revision":0}`)
	if status != http.StatusOK {
		t.Fatalf("first %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", `{"rules":"Components: maps.","revision":1}`)
	if status != http.StatusOK {
		t.Fatalf("second %d %s", status, raw)
	}
	status, raw = callJSONHeader(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", `{"rules":"Components: maps.","revision":2}`, "X-User-Id", "435e0000-0000-4000-8000-000000000001")
	var saved rulesBody
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &saved) != nil || saved.Rules != "Components: maps." || saved.Revision != 2 {
		t.Fatalf("noop %d %s", status, raw)
	}
	hist := getRulesHistory(t, srv, id)
	if len(hist) != 2 {
		t.Fatalf("noop history %+v", hist)
	}

	status, raw = callJSON(t, srv, http.MethodGet, "/v1/projects/"+id+"/rules", "")
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &saved) != nil || saved.Rules != "Components: maps." || saved.Revision != 2 {
		t.Fatalf("get %d %s", status, raw)
	}

	status, raw = callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", `{"rules":"other","revision":1}`)
	if status != http.StatusConflict || !strings.Contains(raw, `"stale_revision"`) {
		t.Fatalf("stale %d %s", status, raw)
	}
	if got := getRulesHistory(t, srv, id); len(got) != 2 {
		t.Fatalf("stale history %+v", got)
	}

	bad := strings.Repeat("あ", 10001)
	status, raw = callJSON(t, srv, http.MethodPut, "/v1/projects/"+id+"/rules", `{"rules":`+jsonString(bad)+`,"revision":2}`)
	if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) {
		t.Fatalf("long %d %s", status, raw)
	}
	if got := getRulesHistory(t, srv, id); len(got) != 2 {
		t.Fatalf("long history %+v", got)
	}
}

type rulesHistoryBody struct {
	Revision int     `json:"revision"`
	SavedBy  *string `json:"savedBy"`
	SavedAt  string  `json:"savedAt"`
}

func getRulesHistory(t *testing.T, srv *httptest.Server, id string) []rulesHistoryBody {
	t.Helper()
	status, raw := callJSON(t, srv, http.MethodGet, "/v1/projects/"+id+"/rules/history", "")
	var body struct {
		Revisions []rulesHistoryBody `json:"revisions"`
	}
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &body) != nil {
		t.Fatalf("history %d %s", status, raw)
	}
	return body.Revisions
}

func assertHistoryOmitsRules(t *testing.T, srv *httptest.Server, id string) {
	t.Helper()
	status, raw := callJSON(t, srv, http.MethodGet, "/v1/projects/"+id+"/rules/history", "")
	var body struct {
		Revisions []map[string]any `json:"revisions"`
	}
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &body) != nil {
		t.Fatalf("history %d %s", status, raw)
	}
	for _, entry := range body.Revisions {
		if _, ok := entry["rules"]; ok {
			t.Fatalf("rules leaked %s", raw)
		}
		if _, ok := entry["revision"]; !ok {
			t.Fatalf("missing revision %s", raw)
		}
		if _, ok := entry["savedBy"]; !ok {
			t.Fatalf("missing savedBy %s", raw)
		}
		if _, ok := entry["savedAt"]; !ok {
			t.Fatalf("missing savedAt %s", raw)
		}
	}
}

func callJSONHeader(t *testing.T, srv *httptest.Server, method, path, body, header, value string) (int, string) {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, srv.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set(header, value)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(raw)
}
