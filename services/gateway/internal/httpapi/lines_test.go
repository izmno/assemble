package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Izmno/assemble/pkg/inproc"                                    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/accounts"            // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/auth"                // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/httpapi"             // pragma: allowlist secret
	gwstations "github.com/Izmno/assemble/services/gateway/internal/stations" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/stations"                             // pragma: allowlist secret
)

func TestListLinesPutsTheFirstLineFirst(t *testing.T) {
	srv := newLineGateway(t)
	rows := getLines(t, srv)
	if len(rows) != 1 || rows[0]["name"] != "Main line" {
		t.Fatalf("first %#v", rows)
	}
	assertLine(t, rows[0])

	postLine(t, srv, `{"name":"Groundwork line"}`, http.StatusCreated)
	rows = getLines(t, srv)
	if len(rows) != 2 || rows[0]["name"] != "Main line" || rows[1]["name"] != "Groundwork line" {
		t.Fatalf("rows %#v", rows)
	}
	assertLine(t, rows[1])
}

func TestCreateLineReturnsTheStoredLine(t *testing.T) {
	srv := newLineKeyGateway(t)
	resp := keyCall(t, srv, http.MethodPost, "/api/lines", `{"name":"Goblinery line"}`, bearer(apiKeySecret), "", "")
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status %d %s", resp.StatusCode, raw)
	}
	var created map[string]any
	if err := json.Unmarshal(raw, &created); err != nil {
		t.Fatal(err)
	}
	if created["name"] != "Goblinery line" {
		t.Fatalf("created %#v", created)
	}
	assertLine(t, created)
}

func TestRenameLineReturnsTheUpdatedLine(t *testing.T) {
	srv := newLineGateway(t)
	created := postLine(t, srv, `{"name":"Goblinery line"}`, http.StatusCreated)
	id := created["id"].(string)
	updated := patchLine(t, srv, id, `{"name":"Map line"}`, http.StatusOK)
	if updated["name"] != "Map line" || updated["id"] != id {
		t.Fatalf("updated %#v", updated)
	}
	assertLine(t, updated)
}

func TestLineWritesFollowStationsRules(t *testing.T) {
	srv := newLineGateway(t)
	taken := postLineRaw(t, srv, `{"name":"main line"}`, true, true)
	if taken.StatusCode != http.StatusConflict {
		taken.Body.Close()
		t.Fatalf("taken %d", taken.StatusCode)
	}
	assertErrorCode(t, taken, "name_taken")
	taken.Body.Close()

	created := postLine(t, srv, `{"name":"Goblinery line"}`, http.StatusCreated)
	id := created["id"].(string)
	renameTaken := patchLineRaw(t, srv, id, `{"name":"Main line"}`, true, true)
	if renameTaken.StatusCode != http.StatusConflict {
		renameTaken.Body.Close()
		t.Fatalf("rename taken %d", renameTaken.StatusCode)
	}
	assertErrorCode(t, renameTaken, "name_taken")
	renameTaken.Body.Close()

	repeat := postLineRaw(t, srv, `{"name":"Goblinery line"}`, true, true)
	if repeat.StatusCode != http.StatusConflict {
		repeat.Body.Close()
		t.Fatalf("repeat %d", repeat.StatusCode)
	}
	assertErrorCode(t, repeat, "name_taken")
	repeat.Body.Close()

	invalid := []string{
		`null`,
		`{"name":null}`,
		`{"name":""}`,
		`{"name":"   "}`,
		`{"name":"` + strings.Repeat("a", 65) + `"}`,
		`{}`,
	}
	for _, body := range invalid {
		resp := postLineRaw(t, srv, body, true, true)
		if resp.StatusCode != http.StatusBadRequest {
			resp.Body.Close()
			t.Fatalf("post %s status %d", body, resp.StatusCode)
		}
		assertErrorCode(t, resp, "invalid_request")
		resp.Body.Close()

		patched := patchLineRaw(t, srv, id, body, true, true)
		if body == `{}` {
			if patched.StatusCode != http.StatusOK {
				raw, _ := io.ReadAll(patched.Body)
				patched.Body.Close()
				t.Fatalf("empty patch %d %s", patched.StatusCode, raw)
			}
			patched.Body.Close()
			continue
		}
		if patched.StatusCode != http.StatusBadRequest {
			patched.Body.Close()
			t.Fatalf("patch %s status %d", body, patched.StatusCode)
		}
		assertErrorCode(t, patched, "invalid_request")
		patched.Body.Close()
	}

	copyOnPatch := patchLineRaw(t, srv, id, `{"name":"Copy","copyFrom":"`+created["id"].(string)+`"}`, true, true)
	if copyOnPatch.StatusCode != http.StatusBadRequest {
		copyOnPatch.Body.Close()
		t.Fatalf("patch copyFrom %d", copyOnPatch.StatusCode)
	}
	assertErrorCode(t, copyOnPatch, "invalid_request")
	copyOnPatch.Body.Close()

	unchanged := patchLine(t, srv, id, `{}`, http.StatusOK)
	if unchanged["name"] != "Goblinery line" || unchanged["id"] != id {
		t.Fatalf("unchanged %#v", unchanged)
	}

	missing := patchLineRaw(t, srv, "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", `{"name":"Map line"}`, true, true)
	if missing.StatusCode != http.StatusNotFound {
		missing.Body.Close()
		t.Fatalf("missing %d", missing.StatusCode)
	}
	assertErrorCode(t, missing, "not_found")
	missing.Body.Close()

	if names := lineNames(t, srv); strings.Join(names, ",") != "Main line,Goblinery line" {
		t.Fatalf("names %v", names)
	}
}

func TestCreateLineRejectsTheTwentyFirst(t *testing.T) {
	srv := newLineGateway(t)
	for i := 2; i <= 20; i++ {
		postLine(t, srv, `{"name":"Line `+strings.Repeat("n", i)+`"}`, http.StatusCreated)
	}
	if rows := getLines(t, srv); len(rows) != 20 {
		t.Fatalf("len %d", len(rows))
	}
	resp := postLineRaw(t, srv, `{"name":"Overflow line"}`, true, true)
	if resp.StatusCode != http.StatusBadRequest {
		resp.Body.Close()
		t.Fatalf("status %d", resp.StatusCode)
	}
	assertErrorCode(t, resp, "invalid_request")
	resp.Body.Close()
	if rows := getLines(t, srv); len(rows) != 20 {
		t.Fatalf("after %d", len(rows))
	}
}

func TestLinesRequireASignedInCaller(t *testing.T) {
	srv := newLineGateway(t)
	postLine(t, srv, `{"name":"Groundwork line"}`, http.StatusCreated)
	before := lineNames(t, srv)

	cases := []struct {
		method, path, body string
		csrf               bool
	}{
		{http.MethodGet, "/api/lines", "", false},
		{http.MethodPost, "/api/lines", `{"name":"Goblinery line"}`, true},
		{http.MethodPost, "/api/lines", `{"name":"Goblinery line"}`, false},
		{http.MethodPatch, "/api/lines/" + getLines(t, srv)[1]["id"].(string), `{"name":"Map line"}`, true},
		{http.MethodPatch, "/api/lines/" + getLines(t, srv)[1]["id"].(string), `{"name":"Map line"}`, false},
	}
	for _, tc := range cases {
		resp := callLine(t, srv, tc.method, tc.path, tc.body, false, tc.csrf, "")
		if resp.StatusCode != http.StatusUnauthorized {
			resp.Body.Close()
			t.Fatalf("%s %s status %d", tc.method, tc.path, resp.StatusCode)
		}
		assertErrorCode(t, resp, "unauthenticated")
		resp.Body.Close()
	}
	if names := lineNames(t, srv); strings.Join(names, ",") != strings.Join(before, ",") {
		t.Fatalf("changed %v", names)
	}
}

func TestCookieLineWritesNeedTheCSRFHeader(t *testing.T) {
	srv := newLineGateway(t)
	created := postLine(t, srv, `{"name":"Groundwork line"}`, http.StatusCreated)
	id := created["id"].(string)

	post := postLineRaw(t, srv, `{"name":"Goblinery line"}`, true, false)
	if post.StatusCode != http.StatusForbidden {
		post.Body.Close()
		t.Fatalf("post %d", post.StatusCode)
	}
	assertErrorCode(t, post, "forbidden")
	post.Body.Close()

	patch := patchLineRaw(t, srv, id, `{"name":"Map line"}`, true, false)
	if patch.StatusCode != http.StatusForbidden {
		patch.Body.Close()
		t.Fatalf("patch %d", patch.StatusCode)
	}
	assertErrorCode(t, patch, "forbidden")
	patch.Body.Close()

	if names := lineNames(t, srv); strings.Join(names, ",") != "Main line,Groundwork line" {
		t.Fatalf("names %v", names)
	}
}

func TestAPIKeyLineWritesSkipTheCSRFHeader(t *testing.T) {
	srv := newLineKeyGateway(t)
	listed := keyCall(t, srv, http.MethodGet, "/api/lines", "", bearer(apiKeySecret), "", "")
	if listed.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(listed.Body)
		listed.Body.Close()
		t.Fatalf("list %d %s", listed.StatusCode, b)
	}
	listed.Body.Close()

	created := keyCall(t, srv, http.MethodPost, "/api/lines", `{"name":"Goblinery line"}`, bearer(apiKeySecret), "", "")
	raw, _ := io.ReadAll(created.Body)
	created.Body.Close()
	if created.StatusCode != http.StatusCreated {
		t.Fatalf("create %d %s", created.StatusCode, raw)
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	id := body["id"].(string)

	patched := keyCall(t, srv, http.MethodPatch, "/api/lines/"+id, `{"name":"Map line"}`, bearer(apiKeySecret), "nope", "")
	raw, _ = io.ReadAll(patched.Body)
	patched.Body.Close()
	if patched.StatusCode != http.StatusOK {
		t.Fatalf("patch %d %s", patched.StatusCode, raw)
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	if body["name"] != "Map line" {
		t.Fatalf("patched %#v", body)
	}
}

func TestAnySignedInPersonCanAddALine(t *testing.T) {
	srv := newLineUsersGateway(t)
	resp := callLine(t, srv, http.MethodPost, "/api/lines", `{"name":"Guest line"}`, true, true, "guest")
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status %d %s", resp.StatusCode, raw)
	}
	var created map[string]any
	if err := json.Unmarshal(raw, &created); err != nil {
		t.Fatal(err)
	}
	if created["name"] != "Guest line" {
		t.Fatalf("created %#v", created)
	}

	listed := callLine(t, srv, http.MethodGet, "/api/lines", "", true, false, "guest")
	if listed.StatusCode != http.StatusOK {
		listed.Body.Close()
		t.Fatalf("list %d", listed.StatusCode)
	}
	listed.Body.Close()

	renamed := callLine(t, srv, http.MethodPatch, "/api/lines/"+created["id"].(string), `{"name":"Guest map"}`, true, true, "guest")
	raw, _ = io.ReadAll(renamed.Body)
	renamed.Body.Close()
	if renamed.StatusCode != http.StatusOK {
		t.Fatalf("rename %d %s", renamed.StatusCode, raw)
	}
}

func TestStationsSummaryAndSignInStayOnTheFirstLine(t *testing.T) {
	fix := newLine(t, nil)
	srv := fix.srv
	postStation(t, srv, `{"name":"Input","artifact":"Input entry"}`, http.StatusCreated)
	postLine(t, srv, `{"name":"Groundwork line"}`, http.StatusCreated)

	stations := getStations(t, srv)
	if len(stations) != 1 || stations[0]["name"] != "Input" {
		t.Fatalf("stations %#v", stations)
	}

	req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/line/summary", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: "assemble_session", Value: "sess"})
	summary, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(summary.Body)
	summary.Body.Close()
	if summary.StatusCode != http.StatusOK {
		t.Fatalf("summary %d %s", summary.StatusCode, raw)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	rows, _ := got["stations"].([]any)
	if len(rows) != 1 {
		t.Fatalf("summary stations %#v", got["stations"])
	}

	client := &http.Client{CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	login, err := client.Get(srv.URL + "/auth/login")
	if err != nil {
		t.Fatal(err)
	}
	login.Body.Close()
	if login.StatusCode != http.StatusFound || login.Header.Get("Location") == "" {
		t.Fatalf("login %d %q", login.StatusCode, login.Header.Get("Location"))
	}
}

func newLineKeyGateway(t *testing.T) *httptest.Server {
	t.Helper()
	client := gwstations.NewWithClient(inproc.BaseURL, inproc.Client(stations.MemoryHandler()))
	h := httpapi.New(&fakeOIDC{}, keyAccounts(), client, &lineBoard{}, auth.Cookies{
		SessionName: "assemble_session",
		TxnName:     "assemble_oidc",
		Secret:      []byte("0123456789abcdef0123456789abcdef"),
		Secure:      false,
	}, nil, nil)
	srv := httptest.NewServer(httpapi.Router(h))
	t.Cleanup(srv.Close)
	return srv
}

func newLineUsersGateway(t *testing.T) *httptest.Server {
	t.Helper()
	owner := accounts.User{ID: "user-1", Email: "ada@example.com", DisplayName: "Ada", CreatedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)}
	guest := accounts.User{ID: "user-2", Email: "guest@example.com", DisplayName: "Guest", CreatedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)}
	client := gwstations.NewWithClient(inproc.BaseURL, inproc.Client(stations.MemoryHandler()))
	h := httpapi.New(&fakeOIDC{}, &fakeAccounts{
		user: owner,
		bySession: map[string]accounts.User{
			"sess":  owner,
			"guest": guest,
		},
	}, client, &lineBoard{}, auth.Cookies{
		SessionName: "assemble_session",
		TxnName:     "assemble_oidc",
		Secret:      []byte("0123456789abcdef0123456789abcdef"),
		Secure:      false,
	}, nil, nil)
	srv := httptest.NewServer(httpapi.Router(h))
	t.Cleanup(srv.Close)
	return srv
}

func postLine(t *testing.T, srv *httptest.Server, body string, want int) map[string]any {
	t.Helper()
	resp := postLineRaw(t, srv, body, true, true)
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		t.Fatalf("status %d body %s", resp.StatusCode, raw)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func postLineRaw(t *testing.T, srv *httptest.Server, body string, session, csrf bool) *http.Response {
	t.Helper()
	return callLine(t, srv, http.MethodPost, "/api/lines", body, session, csrf, "sess")
}

func patchLine(t *testing.T, srv *httptest.Server, id, body string, want int) map[string]any {
	t.Helper()
	resp := patchLineRaw(t, srv, id, body, true, true)
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		t.Fatalf("patch %d %s", resp.StatusCode, raw)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func patchLineRaw(t *testing.T, srv *httptest.Server, id, body string, session, csrf bool) *http.Response {
	t.Helper()
	return callLine(t, srv, http.MethodPatch, "/api/lines/"+id, body, session, csrf, "sess")
}

func callLine(t *testing.T, srv *httptest.Server, method, path, body string, session, csrf bool, cookie string) *http.Response {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = bytes.NewReader([]byte(body))
	}
	req, err := http.NewRequest(method, srv.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if csrf {
		req.Header.Set("X-Requested-With", "assemble")
	}
	if session {
		if cookie == "" {
			cookie = "sess"
		}
		req.AddCookie(&http.Cookie{Name: "assemble_session", Value: cookie})
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func getLines(t *testing.T, srv *httptest.Server) []map[string]any {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/lines", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: "assemble_session", Value: "sess"})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list %d %s", resp.StatusCode, raw)
	}
	var out struct {
		Lines []map[string]any `json:"lines"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out.Lines == nil {
		t.Fatal("null lines")
	}
	return out.Lines
}

func lineNames(t *testing.T, srv *httptest.Server) []string {
	t.Helper()
	rows := getLines(t, srv)
	names := make([]string, len(rows))
	for i, row := range rows {
		names[i] = row["name"].(string)
	}
	return names
}

func assertLine(t *testing.T, row map[string]any) {
	t.Helper()
	for _, key := range []string{"id", "name", "createdAt"} {
		if row[key] == nil || row[key] == "" {
			t.Fatalf("missing %s in %#v", key, row)
		}
	}
	if _, err := uuid.Parse(row["id"].(string)); err != nil {
		t.Fatalf("id %v", row["id"])
	}
	if _, err := time.Parse(time.RFC3339Nano, row["createdAt"].(string)); err != nil {
		if _, err2 := time.Parse(time.RFC3339, row["createdAt"].(string)); err2 != nil {
			t.Fatalf("createdAt %v", row["createdAt"])
		}
	}
}
