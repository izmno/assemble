package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/accounts/internal/apikeys"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/accounts/internal/httpapi"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/accounts/internal/identity" // pragma: allowlist secret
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

func TestVerifyApiKeyHTTP(t *testing.T) {
	mem := apikeys.NewMemory()
	mem.AddUser("user-ada")
	mem.AddUser("user-gone")
	svc := apikeys.New(mem)
	now := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	current := now
	svc.SetClock(func() time.Time { return current })
	active := createKey(t, svc, "user-ada", "active")
	deleted := createKey(t, svc, "user-ada", "deleted")
	if err := svc.Delete(context.Background(), "user-ada", deleted.ID); err != nil {
		t.Fatal(err)
	}
	current = now.Add(-apikeys.Lifetime)
	expired := createKey(t, svc, "user-ada", "expired")
	current = now
	gone := createKey(t, svc, "user-gone", "gone")
	unknown := active.Secret[:len(active.Secret)-1] + otherChar(active.Secret[len(active.Secret)-1])

	var logs bytes.Buffer
	users := &fakeUsers{known: map[string]identity.User{
		"user-ada": {ID: "user-ada", Email: "ada@example.com", DisplayName: "Ada", CreatedAt: now},
	}}
	srv := httptest.NewServer(httpapi.Router(httpapi.New(users, svc, nil, nil, slog.New(slog.NewTextHandler(&logs, nil)))))
	t.Cleanup(srv.Close)

	for _, body := range []string{
		`not json`, `null`, ``, `{"key":null}`, `{"key":""}`, `{"key":"   "}`,
		`{"key":1}`, `{"key":true}`, `{}`,
		`{"key":"` + active.Secret + `","extra":true}`,
		strings.Repeat("x", 1<<20+1),
	} {
		if status, raw := postVerify(t, srv, body); status != http.StatusBadRequest || !bytes.Equal(raw, invalidRequestBody) {
			t.Fatalf("status %d body %s", status, raw)
		}
	}
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/v1/api-keys/verify?key="+url.QueryEscape(active.Secret), strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || !bytes.Equal(raw, invalidRequestBody) {
		t.Fatalf("query status %d body %s", resp.StatusCode, raw)
	}
	for _, item := range itemsOf(t, getJSON(t, srv, "/v1/users/user-ada/api-keys", http.StatusOK)) {
		if item.(map[string]any)["lastUsedAt"] != nil {
			t.Fatal("rejected request recorded use")
		}
	}

	var want []byte
	for _, secret := range []string{unknown, "nope", deleted.Secret, expired.Secret, gone.Secret} {
		status, body := postVerify(t, srv, `{"key":"`+secret+`"}`)
		if status != http.StatusUnauthorized || !bytes.Equal(body, unauthenticatedBody) {
			t.Fatalf("status %d body %s", status, body)
		}
		if want == nil {
			want = body
		}
		if !bytes.Equal(body, want) {
			t.Fatal("401 bodies differ")
		}
	}

	status, body := postVerify(t, srv, `{"key":"`+active.Secret+`"}`)
	if status != http.StatusOK || strings.Contains(string(body), active.Secret) {
		t.Fatalf("status %d", status)
	}
	var verified struct {
		APIKey struct {
			ID string `json:"id"`
		} `json:"apiKey"`
		User struct {
			ID          string    `json:"id"`
			Email       string    `json:"email"`
			DisplayName string    `json:"displayName"`
			AvatarURL   *string   `json:"avatarUrl"`
			CreatedAt   time.Time `json:"createdAt"`
		} `json:"user"`
	}
	if err := json.Unmarshal(body, &verified); err != nil {
		t.Fatal(err)
	}
	if verified.APIKey.ID != active.ID || verified.User.ID != "user-ada" || verified.User.Email != "ada@example.com" || verified.User.DisplayName != "Ada" || verified.User.AvatarURL != nil || !verified.User.CreatedAt.Equal(now) {
		t.Fatalf("verified %+v", verified)
	}
	var sawUsed bool
	for _, item := range itemsOf(t, getJSON(t, srv, "/v1/users/user-ada/api-keys", http.StatusOK)) {
		row := item.(map[string]any)
		if row["id"] == active.ID {
			used, _ := row["lastUsedAt"].(string)
			parsed, err := time.Parse(time.RFC3339Nano, used)
			if err != nil || !parsed.Equal(now) {
				t.Fatalf("last used %q", used)
			}
			sawUsed = true
		}
	}
	if !sawUsed {
		t.Fatal("list omitted the key")
	}
	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		call, err := http.NewRequest(method, srv.URL+"/v1/api-keys/verify", nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := http.DefaultClient.Do(call)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusMethodNotAllowed {
			t.Fatalf("%s %d", method, res.StatusCode)
		}
	}
	logged := logs.String()
	for _, secret := range []string{active.Secret, deleted.Secret, expired.Secret, gone.Secret, unknown} {
		if strings.Contains(logged, secret) {
			t.Fatal("secret logged")
		}
	}
}

func TestVerifyApiKeyErrors(t *testing.T) {
	mem := apikeys.NewMemory()
	mem.AddUser("user-ada")
	svc := apikeys.New(failFind{Memory: mem})
	created := createKey(t, svc, "user-ada", "active")
	var logs bytes.Buffer
	srv := httptest.NewServer(httpapi.Router(httpapi.New(&fakeUsers{}, svc, nil, nil, slog.New(slog.NewTextHandler(&logs, nil)))))
	t.Cleanup(srv.Close)
	status, raw := postVerify(t, srv, `{"key":"`+created.Secret+`"}`)
	if status != http.StatusInternalServerError || !bytes.Contains(raw, []byte(`"internal"`)) || strings.Contains(logs.String(), created.Secret) {
		t.Fatalf("store status %d body %s", status, raw)
	}

	okMem := apikeys.NewMemory()
	okMem.AddUser("user-ada")
	ok := apikeys.New(okMem)
	key := createKey(t, ok, "user-ada", "active")
	userSrv := httptest.NewServer(httpapi.Router(httpapi.New(errUsers{fakeUsers: &fakeUsers{}}, ok, nil, nil, nil)))
	t.Cleanup(userSrv.Close)
	status, raw = postVerify(t, userSrv, `{"key":"`+key.Secret+`"}`)
	if status != http.StatusInternalServerError || !bytes.Contains(raw, []byte(`"internal"`)) || strings.Contains(string(raw), key.Secret) {
		t.Fatalf("user status %d body %s", status, raw)
	}
}

func createKey(t *testing.T, svc *apikeys.Service, userID, name string) apikeys.Created {
	t.Helper()
	created, err := svc.Create(context.Background(), userID, name)
	if err != nil {
		t.Fatal(err)
	}
	return created
}

func postVerify(t *testing.T, srv *httptest.Server, body string) (int, []byte) {
	t.Helper()
	resp, err := http.Post(srv.URL+"/v1/api-keys/verify", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, raw
}

func otherChar(b byte) string {
	if b == 'a' {
		return "b"
	}
	return "a"
}

type failFind struct{ *apikeys.Memory }

func (failFind) FindActive(context.Context, string, time.Time) (apikeys.Key, string, error) {
	return apikeys.Key{}, "", errors.New("database unavailable")
}

type errUsers struct{ *fakeUsers }

func (errUsers) Users(context.Context, []string) ([]identity.User, error) {
	return nil, errors.New("lookup failed")
}

var (
	invalidRequestBody  = []byte("{\"error\":{\"code\":\"invalid_request\",\"message\":\"invalid request\"}}\n")
	unauthenticatedBody = []byte("{\"error\":{\"code\":\"unauthenticated\",\"message\":\"authentication required\"}}\n")
)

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
