package gateway_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestGWTYPE10_GatewayRequiresArtifactsAddress(t *testing.T) {
	bin := assembleBin(t)
	addr := freeAddr(t)
	out, code := runAssemble(t, bin, []string{"gateway"}, []string{
		"GATEWAY_HTTP_ADDR=" + addr,
		"GATEWAY_OIDC_ISSUER=https://auth.example.com",
		"GATEWAY_OIDC_CLIENT_ID=assemble",
		"GATEWAY_OIDC_CLIENT_SECRET=assemble-dev-secret",
		"GATEWAY_OIDC_REDIRECT_URL=https://assemble.example.com/auth/callback",
		"GATEWAY_SESSION_SECRET=" + sessionSecret,
		"GATEWAY_ACCOUNTS_BASE_URL=http://accounts:8080",
		"GATEWAY_STATIONS_BASE_URL=http://stations:8080",
		"GATEWAY_BOARD_BASE_URL=http://board:8080",
	})
	if code == 0 {
		t.Fatalf("exit %d output %s", code, out)
	}
	if !strings.Contains(out, "GATEWAY_ARTIFACTS_BASE_URL") {
		t.Fatalf("output %s", out)
	}
	assertClosed(t, addr)

	out, code = runAssemble(t, bin, []string{"gateway"}, []string{
		"GATEWAY_HTTP_ADDR=" + addr,
		"GATEWAY_OIDC_ISSUER=https://auth.example.com",
		"GATEWAY_OIDC_CLIENT_ID=assemble",
		"GATEWAY_OIDC_CLIENT_SECRET=assemble-dev-secret",
		"GATEWAY_OIDC_REDIRECT_URL=https://assemble.example.com/auth/callback",
		"GATEWAY_SESSION_SECRET=" + sessionSecret,
		"GATEWAY_ACCOUNTS_BASE_URL=http://accounts:8080",
		"GATEWAY_STATIONS_BASE_URL=http://stations:8080",
		"GATEWAY_BOARD_BASE_URL=http://board:8080",
		"GATEWAY_ARTIFACTS_BASE_URL=artifacts:8080",
	})
	if code == 0 {
		t.Fatalf("scheme exit %d output %s", code, out)
	}
	if !strings.Contains(out, "GATEWAY_ARTIFACTS_BASE_URL") {
		t.Fatalf("scheme output %s", out)
	}
	assertClosed(t, addr)
}

func TestGWTYPE11_AllServesTypesWithoutArtifactsAddress(t *testing.T) {
	bin := assembleBin(t)
	dsn := mysqlDSN(t)
	issuer := startOIDC(t)
	addr := freeAddr(t)
	env := allEnv(t, addr, issuer, dsn)
	startAssemble(t, bin, []string{"all"}, env)
	waitStatus(t, "http://"+addr+"/readyz", http.StatusOK)
	insertSession(t, dsn, "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb")

	listed := processJSON(t, addr, http.MethodGet, "/api/artifact-types", "", http.StatusOK)
	types, _ := listed["types"].([]any)
	if len(types) < 1 {
		t.Fatalf("list %#v", listed)
	}
	foundMarkdown := false
	for _, row := range types {
		item, _ := row.(map[string]any)
		if item["name"] == "markdown" {
			foundMarkdown = true
			break
		}
	}
	if !foundMarkdown {
		t.Fatalf("builtin markdown missing from %#v", listed)
	}

	created := processJSON(t, addr, http.MethodPost, "/api/artifact-types", `{"name":"notes","kind":"markdown"}`, http.StatusCreated)
	if created["name"] != "notes" || created["createdBy"] != "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb" {
		t.Fatalf("created %#v", created)
	}
	id, _ := created["id"].(string)
	got := processJSON(t, addr, http.MethodGet, "/api/artifact-types/"+id, "", http.StatusOK)
	if got["id"] != id || got["name"] != "notes" {
		t.Fatalf("get %#v", got)
	}

	blank := processStatus(t, addr, http.MethodPost, "/api/artifact-types", `{"name":"   ","kind":"markdown"}`)
	if blank != http.StatusBadRequest {
		t.Fatalf("blank %d", blank)
	}
	pdf := processStatus(t, addr, http.MethodPost, "/api/artifact-types", `{"name":"sheet","kind":"pdf"}`)
	if pdf != http.StatusBadRequest {
		t.Fatalf("pdf %d", pdf)
	}
	taken := processStatus(t, addr, http.MethodPost, "/api/artifact-types", `{"name":"Notes","kind":"markdown"}`)
	if taken != http.StatusConflict {
		t.Fatalf("taken %d", taken)
	}
	missing := processStatus(t, addr, http.MethodGet, "/api/artifact-types/cccccccc-cccc-4ccc-8ccc-cccccccccccc", "")
	if missing != http.StatusNotFound {
		t.Fatalf("missing %d", missing)
	}

	stations := processStatus(t, addr, http.MethodGet, "/api/stations", "")
	if stations != http.StatusOK {
		t.Fatalf("stations %d", stations)
	}
	waitStatus(t, "http://"+addr+"/readyz", http.StatusOK)
}

func TestGWTYPE09_SplitDownArtifactsKeepsReadyAndStations(t *testing.T) {
	bin := assembleBin(t)
	stack := startSplitFakes(t)
	addr := freeAddr(t)
	env := gatewayEnv(addr, stack)
	var filtered []string
	for _, kv := range env {
		if strings.HasPrefix(kv, "GATEWAY_ARTIFACTS_BASE_URL=") {
			continue
		}
		filtered = append(filtered, kv)
	}
	filtered = append(filtered, "GATEWAY_ARTIFACTS_BASE_URL=http://127.0.0.1:1")
	startAssemble(t, bin, []string{"gateway"}, filtered)
	waitStatus(t, "http://"+addr+"/readyz", http.StatusOK)

	req, err := http.NewRequest(http.MethodGet, "http://"+addr+"/api/artifact-types", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: "assemble_session", Value: "sess"})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("types %d %s", resp.StatusCode, raw)
	}
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &body); err != nil || body.Error.Code != "unavailable" {
		t.Fatalf("body %s", raw)
	}

	stations, err := http.NewRequest(http.MethodGet, "http://"+addr+"/api/stations", nil)
	if err != nil {
		t.Fatal(err)
	}
	stations.AddCookie(&http.Cookie{Name: "assemble_session", Value: "sess"})
	stResp, err := http.DefaultClient.Do(stations)
	if err != nil {
		t.Fatal(err)
	}
	stResp.Body.Close()
	if stResp.StatusCode != http.StatusOK {
		t.Fatalf("stations %d", stResp.StatusCode)
	}
	waitStatus(t, "http://"+addr+"/readyz", http.StatusOK)
}

func processJSON(t *testing.T, addr, method, path, body string, want int) map[string]any {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, "http://"+addr+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Requested-With", "assemble")
	}
	req.AddCookie(&http.Cookie{Name: "assemble_session", Value: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != want {
		t.Fatalf("%s %s %d %s", method, path, resp.StatusCode, raw)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func processStatus(t *testing.T, addr, method, path, body string) int {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, "http://"+addr+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Requested-With", "assemble")
	}
	req.AddCookie(&http.Cookie{Name: "assemble_session", Value: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	return resp.StatusCode
}
