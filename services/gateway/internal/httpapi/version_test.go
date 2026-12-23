package httpapi_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime/debug"
	"strings"
	"testing"
)

func TestGetVersionFromEnvWithAPIKey(t *testing.T) {
	t.Setenv("ASSEMBLE_VERSION", "v0.1.5")
	srv := versionServer(t)
	resp := keyCall(t, srv, http.MethodGet, "/api/version", "", bearer(apiKeySecret), "", "")
	assertVersion(t, resp, "v0.1.5")
}

func TestGetVersionFromMainStyleEnv(t *testing.T) {
	t.Setenv("ASSEMBLE_VERSION", "main-dff6f48adcb3")
	srv := versionServer(t)
	resp := keyCall(t, srv, http.MethodGet, "/api/version", "", bearer(apiKeySecret), "", "")
	assertVersion(t, resp, "main-dff6f48adcb3")
}

func TestGetVersionWithSessionCookie(t *testing.T) {
	t.Setenv("ASSEMBLE_VERSION", "dev")
	srv := versionServer(t)
	resp := keyCall(t, srv, http.MethodGet, "/api/version", "", "", "", "sess")
	assertVersion(t, resp, "dev")
}

func TestGetVersionTrimsWhitespace(t *testing.T) {
	t.Setenv("ASSEMBLE_VERSION", " v0.1.5 ")
	srv := versionServer(t)
	resp := keyCall(t, srv, http.MethodGet, "/api/version", "", bearer(apiKeySecret), "", "")
	assertVersion(t, resp, "v0.1.5")
}

func TestGetVersionFallsBackWhenUnset(t *testing.T) {
	t.Setenv("ASSEMBLE_VERSION", "placeholder")
	if err := os.Unsetenv("ASSEMBLE_VERSION"); err != nil {
		t.Fatal(err)
	}
	srv := versionServer(t)
	resp := keyCall(t, srv, http.MethodGet, "/api/version", "", bearer(apiKeySecret), "", "")
	assertVersion(t, resp, develBuildVersion(t))
}

func TestGetVersionFallsBackWhenBlank(t *testing.T) {
	for _, value := range []string{"", "   "} {
		t.Setenv("ASSEMBLE_VERSION", value)
		srv := versionServer(t)
		resp := keyCall(t, srv, http.MethodGet, "/api/version", "", bearer(apiKeySecret), "", "")
		assertVersion(t, resp, develBuildVersion(t))
	}
}

func TestGetVersionRequiresAuth(t *testing.T) {
	srv := versionServer(t)
	resp := keyCall(t, srv, http.MethodGet, "/api/version", "", "", "", "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status %d", resp.StatusCode)
	}
	assertExactError(t, resp, "unauthenticated", "authentication required")
}

func TestGetVersionRejectsInvalidAPIKey(t *testing.T) {
	srv := versionServer(t)
	resp := keyCall(t, srv, http.MethodGet, "/api/version", "", bearer("asm_"+strings.Repeat("b", 43)), "", "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status %d", resp.StatusCode)
	}
	assertExactError(t, resp, "unauthenticated", "invalid API key")
}

func TestGetVersionRejectsOtherMethods(t *testing.T) {
	srv := versionServer(t)
	resp := keyCall(t, srv, http.MethodPost, "/api/version", "", "", "", "sess")
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("status %d", resp.StatusCode)
	}
	assertExactError(t, resp, "method_not_allowed", "method not allowed")
}

func TestHealthRoutesUnchanged(t *testing.T) {
	srv := versionServer(t)
	for _, path := range []string{"/healthz", "/readyz"} {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusOK || string(body) != "ok\n" {
			t.Fatalf("%s %d %q", path, resp.StatusCode, body)
		}
	}
}

func TestGetMeUnchanged(t *testing.T) {
	srv := versionServer(t)
	resp := keyCall(t, srv, http.MethodGet, "/api/me", "", "", "", "sess")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	var body struct {
		ID          string  `json:"id"`
		Email       string  `json:"email"`
		DisplayName string  `json:"displayName"`
		AvatarURL   *string `json:"avatarUrl"`
		CreatedAt   string  `json:"createdAt"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	user := keyOwner()
	if body.ID != user.ID || body.Email != user.Email || body.DisplayName != user.DisplayName || body.AvatarURL != nil {
		t.Fatalf("body %+v", body)
	}
}

func versionServer(t *testing.T) *httptest.Server {
	t.Helper()
	return keyGateway(t, keyAccounts(), nil, nil, nil)
}

func assertVersion(t *testing.T, resp *http.Response, want string) {
	t.Helper()
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d body %s", resp.StatusCode, raw)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
		t.Fatalf("content-type %q", ct)
	}
	var body struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	if body.Version != want {
		t.Fatalf("version %q want %q", body.Version, want)
	}
}

func develBuildVersion(t *testing.T) string {
	t.Helper()
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		t.Fatalf("build version %q", info.Main.Version)
	}
	return "(devel)"
}
