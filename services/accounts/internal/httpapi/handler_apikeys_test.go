package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/accounts/internal/apikeys" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/accounts/internal/httpapi" // pragma: allowlist secret
)

func TestApiKeysHTTP(t *testing.T) {
	mem := apikeys.NewMemory()
	mem.AddUser("user-ada")
	mem.AddUser("user-grace")
	svc := apikeys.New(mem)
	now := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	var step int
	svc.SetClock(func() time.Time {
		step++
		return now.Add(time.Duration(step) * time.Second)
	})
	srv := httptest.NewServer(httpapi.Router(httpapi.New(&fakeUsers{}, svc, nil, nil, nil)))
	t.Cleanup(srv.Close)

	empty := getJSON(t, srv, "/v1/users/user-ada/api-keys", http.StatusOK)
	items, _ := empty["items"].([]any)
	if len(items) != 0 {
		t.Fatalf("empty %#v", empty)
	}

	first := postKey(t, srv, "user-ada", `{"name":"  build  "}`, http.StatusCreated)
	if first["name"] != "build" || first["lastUsedAt"] != nil {
		t.Fatalf("created %#v", first)
	}
	secret, _ := first["secret"].(string)
	prefix, _ := first["prefix"].(string)
	if !regexp.MustCompile(`^asm_[A-Za-z0-9_-]{43}$`).MatchString(secret) || len(secret) != 47 || prefix != secret[:8] {
		t.Fatal("secret format")
	}
	createdAt, err := time.Parse(time.RFC3339Nano, first["createdAt"].(string))
	if err != nil {
		t.Fatal(err)
	}
	expiresAt, err := time.Parse(time.RFC3339Nano, first["expiresAt"].(string))
	if err != nil {
		t.Fatal(err)
	}
	if !expiresAt.Equal(createdAt.Add(apikeys.Lifetime)) {
		t.Fatalf("expiry %s %s", createdAt, expiresAt)
	}

	second := postKey(t, srv, "user-ada", `{"name":"`+strings.Repeat("ü", 64)+`"}`, http.StatusCreated)
	listed := getJSON(t, srv, "/v1/users/user-ada/api-keys", http.StatusOK)
	raw, _ := json.Marshal(listed)
	if strings.Contains(string(raw), secret) || strings.Contains(string(raw), second["secret"].(string)) {
		t.Fatal("secret listed")
	}
	rows, _ := listed["items"].([]any)
	if len(rows) != 2 {
		t.Fatalf("list %#v", listed)
	}
	if rows[0].(map[string]any)["id"] != second["id"] || rows[1].(map[string]any)["id"] != first["id"] {
		t.Fatalf("order %#v", rows)
	}
	if _, ok := rows[0].(map[string]any)["secret"]; ok {
		t.Fatal("list item has a secret")
	}

	deleteKey(t, srv, "user-grace", first["id"].(string), http.StatusNotFound)
	if len(itemsOf(t, getJSON(t, srv, "/v1/users/user-ada/api-keys", http.StatusOK))) != 2 {
		t.Fatal("other user deleted the key")
	}
	deleteKey(t, srv, "user-ada", "missing", http.StatusNotFound)
	deleteKey(t, srv, "user-ada", first["id"].(string), http.StatusNoContent)
	deleteKey(t, srv, "user-ada", first["id"].(string), http.StatusNotFound)
	left := itemsOf(t, getJSON(t, srv, "/v1/users/user-ada/api-keys", http.StatusOK))
	if len(left) != 1 || left[0].(map[string]any)["id"] != second["id"] {
		t.Fatalf("after delete %#v", left)
	}

	getJSON(t, srv, "/v1/users/missing/api-keys", http.StatusNotFound)
	postKey(t, srv, "missing", `{"name":"cli"}`, http.StatusNotFound)
	deleteKey(t, srv, "missing", second["id"].(string), http.StatusNotFound)
}

func TestApiKeysHTTPRejectsInvalid(t *testing.T) {
	srv := newKeyServer(t)
	postKey(t, srv, "user-ada", `{"name":"keep"}`, http.StatusCreated)
	bodies := []string{
		`not json`,
		`null`,
		`[]`,
		``,
		`{}`,
		`{"name":null}`,
		`{"name":""}`,
		`{"name":"   "}`,
		`{"name":1}`,
		`{"name":true}`,
		`{"name":"ok","extra":true}`,
		`{"name":"ok"}{"name":"x"}`,
		`{"name":"` + strings.Repeat("a", 65) + `"}`,
		`{"name":"` + strings.Repeat("ü", 65) + `"}`,
	}
	for _, body := range bodies {
		resp := postKeyRaw(t, srv, "user-ada", body)
		if resp.StatusCode != http.StatusBadRequest {
			resp.Body.Close()
			t.Fatalf("body %s status %d", body, resp.StatusCode)
		}
		assertCode(t, resp, "invalid_request")
	}
	if len(itemsOf(t, getJSON(t, srv, "/v1/users/user-ada/api-keys", http.StatusOK))) != 1 {
		t.Fatal("invalid request created a key")
	}
}

func TestApiKeysHTTPLimit(t *testing.T) {
	srv := newKeyServer(t)
	var last string
	for i := 0; i < apikeys.MaxActive; i++ {
		created := postKey(t, srv, "user-ada", `{"name":"k`+strings.Repeat("x", i)+`"}`, http.StatusCreated)
		last = created["id"].(string)
	}
	resp := postKeyRaw(t, srv, "user-ada", `{"name":"over"}`)
	if resp.StatusCode != http.StatusConflict {
		resp.Body.Close()
		t.Fatalf("status %d", resp.StatusCode)
	}
	assertCode(t, resp, "limit_reached")
	if len(itemsOf(t, getJSON(t, srv, "/v1/users/user-ada/api-keys", http.StatusOK))) != apikeys.MaxActive {
		t.Fatal("limit created a key")
	}
	deleteKey(t, srv, "user-ada", last, http.StatusNoContent)
	postKey(t, srv, "user-ada", `{"name":"again"}`, http.StatusCreated)
	if len(itemsOf(t, getJSON(t, srv, "/v1/users/user-ada/api-keys", http.StatusOK))) != apikeys.MaxActive {
		t.Fatal("refill")
	}
	postKey(t, srv, "user-grace", `{"name":"separate"}`, http.StatusCreated)
}

func newKeyServer(t *testing.T) *httptest.Server {
	t.Helper()
	mem := apikeys.NewMemory()
	mem.AddUser("user-ada")
	mem.AddUser("user-grace")
	srv := httptest.NewServer(httpapi.Router(httpapi.New(&fakeUsers{}, apikeys.New(mem), nil, nil, nil)))
	t.Cleanup(srv.Close)
	return srv
}

func postKey(t *testing.T, srv *httptest.Server, userID, body string, want int) map[string]any {
	t.Helper()
	resp := postKeyRaw(t, srv, userID, body)
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		t.Fatalf("status %d body %s", resp.StatusCode, raw)
	}
	if want == http.StatusNoContent {
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func postKeyRaw(t *testing.T, srv *httptest.Server, userID, body string) *http.Response {
	t.Helper()
	resp, err := http.Post(srv.URL+"/v1/users/"+userID+"/api-keys", "application/json", bytes.NewReader([]byte(body)))
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func getJSON(t *testing.T, srv *httptest.Server, path string, want int) map[string]any {
	t.Helper()
	resp, err := http.Get(srv.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		t.Fatalf("%s status %d body %s", path, resp.StatusCode, raw)
	}
	if want == http.StatusNoContent || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if want >= 400 {
		code, _ := out["error"].(map[string]any)
		if code["code"] == "" {
			t.Fatalf("error %#v", out)
		}
	}
	return out
}

func deleteKey(t *testing.T, srv *httptest.Server, userID, keyID string, want int) {
	t.Helper()
	req, err := http.NewRequest(http.MethodDelete, srv.URL+"/v1/users/"+userID+"/api-keys/"+keyID, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		t.Fatalf("delete status %d body %s", resp.StatusCode, raw)
	}
	if want == http.StatusNotFound && !strings.Contains(string(raw), `"not_found"`) {
		t.Fatalf("delete body %s", raw)
	}
}

func itemsOf(t *testing.T, body map[string]any) []any {
	t.Helper()
	items, ok := body["items"].([]any)
	if !ok {
		t.Fatalf("items %#v", body)
	}
	return items
}

func assertCode(t *testing.T, resp *http.Response, code string) {
	t.Helper()
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != code {
		t.Fatalf("code %q body %s", body.Error.Code, raw)
	}
}
