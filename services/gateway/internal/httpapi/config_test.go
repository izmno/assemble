package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGatewayStationConfig(t *testing.T) {
	srv := newLineGateway(t)
	created := postStation(t, srv, `{"name":"Proposal","artifact":"proposal"}`, http.StatusCreated)
	id := created["id"].(string)

	def := gatewayConfig(t, srv, http.MethodGet, id, "", true, false, http.StatusOK)
	if def["guidelines"] != "" || def["revision"] != 0.0 || def["updatedAt"] != nil || def["sendBack"] != "any_earlier" {
		t.Fatalf("default %#v", def)
	}

	saved := gatewayConfig(t, srv, http.MethodPut, id, gatewayBody(t, "A proposal has a goal", 0), true, true, http.StatusOK)
	if saved["guidelines"] != "A proposal has a goal" || saved["revision"] != 1.0 || saved["updatedAt"] == nil {
		t.Fatalf("saved %#v", saved)
	}
	again := gatewayConfig(t, srv, http.MethodGet, id, "", true, false, http.StatusOK)
	if again["guidelines"] != "A proposal has a goal" || again["revision"] != 1.0 || again["updatedAt"] != saved["updatedAt"] {
		t.Fatalf("get %#v", again)
	}

	conflict := gatewayConfigRaw(t, srv, http.MethodPut, id, gatewayBody(t, "B", 0), true, true)
	if conflict.StatusCode != http.StatusConflict {
		conflict.Body.Close()
		t.Fatalf("conflict %d", conflict.StatusCode)
	}
	assertErrorCode(t, conflict, "revision_conflict")
	kept := gatewayConfig(t, srv, http.MethodGet, id, "", true, false, http.StatusOK)
	if kept["guidelines"] != "A proposal has a goal" || kept["revision"] != 1.0 {
		t.Fatalf("changed %#v", kept)
	}

	rows := getStations(t, srv)
	if len(rows) != 1 || rows[0]["name"] != "Proposal" {
		t.Fatalf("list %#v", rows)
	}
	for _, key := range []string{"builder", "inspector", "guidelines", "sendBack", "revision"} {
		if _, ok := rows[0][key]; ok {
			t.Fatalf("list gained %s", key)
		}
	}
}

func TestGatewayStationConfigAuthOrder(t *testing.T) {
	srv := newLineGateway(t)
	id := postStation(t, srv, `{"name":"Proposal","artifact":"proposal"}`, http.StatusCreated)["id"].(string)
	body := gatewayBody(t, "A", 0)

	noCSRFNoSession := gatewayConfigRaw(t, srv, http.MethodPut, id, body, false, false)
	if noCSRFNoSession.StatusCode != http.StatusForbidden {
		noCSRFNoSession.Body.Close()
		t.Fatalf("no csrf no session %d", noCSRFNoSession.StatusCode)
	}
	assertErrorCode(t, noCSRFNoSession, "forbidden")

	noCSRF := gatewayConfigRaw(t, srv, http.MethodPut, id, body, true, false)
	if noCSRF.StatusCode != http.StatusForbidden {
		noCSRF.Body.Close()
		t.Fatalf("no csrf %d", noCSRF.StatusCode)
	}
	assertErrorCode(t, noCSRF, "forbidden")

	wrong := gatewayConfigRawHeader(t, srv, id, body, "nope")
	if wrong.StatusCode != http.StatusForbidden {
		wrong.Body.Close()
		t.Fatalf("wrong csrf %d", wrong.StatusCode)
	}
	assertErrorCode(t, wrong, "forbidden")

	noSessionGet := gatewayConfigRaw(t, srv, http.MethodGet, id, "", false, false)
	if noSessionGet.StatusCode != http.StatusUnauthorized {
		noSessionGet.Body.Close()
		t.Fatalf("get %d", noSessionGet.StatusCode)
	}
	assertErrorCode(t, noSessionGet, "unauthenticated")

	noSessionPut := gatewayConfigRaw(t, srv, http.MethodPut, id, body, false, true)
	if noSessionPut.StatusCode != http.StatusUnauthorized {
		noSessionPut.Body.Close()
		t.Fatalf("put %d", noSessionPut.StatusCode)
	}
	assertErrorCode(t, noSessionPut, "unauthenticated")

	if got := gatewayConfig(t, srv, http.MethodGet, id, "", true, false, http.StatusOK); got["revision"] != 0.0 {
		t.Fatalf("auth failures wrote %#v", got)
	}
}

func TestGatewayStationConfigValidationBeforeLookup(t *testing.T) {
	srv := newLineGateway(t)
	id := postStation(t, srv, `{"name":"Proposal","artifact":"proposal"}`, http.StatusCreated)["id"].(string)
	missing := "00000000-0000-4000-8000-000000000000"

	bad := gatewayConfigRaw(t, srv, http.MethodPut, id, `{"guidelines":"`+strings.Repeat("a", 20001)+`"}`, true, true)
	if bad.StatusCode != http.StatusBadRequest {
		bad.Body.Close()
		t.Fatalf("long %d", bad.StatusCode)
	}
	assertErrorCode(t, bad, "invalid_request")

	exact := gatewayConfig(t, srv, http.MethodPut, id, gatewayBody(t, strings.Repeat("ü", 20000), 0), true, true, http.StatusOK)
	if exact["revision"] != 1.0 {
		t.Fatalf("exact %#v", exact["revision"])
	}

	unknownBad := gatewayConfigRaw(t, srv, http.MethodPut, missing, `{`, true, true)
	if unknownBad.StatusCode != http.StatusBadRequest {
		unknownBad.Body.Close()
		t.Fatalf("unknown bad %d", unknownBad.StatusCode)
	}
	assertErrorCode(t, unknownBad, "invalid_request")

	unknown := gatewayConfigRaw(t, srv, http.MethodGet, missing, "", true, false)
	if unknown.StatusCode != http.StatusNotFound {
		unknown.Body.Close()
		t.Fatalf("unknown get %d", unknown.StatusCode)
	}
	assertErrorCode(t, unknown, "not_found")

	unknownPut := gatewayConfigRaw(t, srv, http.MethodPut, missing, gatewayBody(t, "A", 0), true, true)
	if unknownPut.StatusCode != http.StatusNotFound {
		unknownPut.Body.Close()
		t.Fatalf("unknown put %d", unknownPut.StatusCode)
	}
	assertErrorCode(t, unknownPut, "not_found")
}

func gatewayConfig(t *testing.T, srv *httptest.Server, method, id, body string, session, csrf bool, want int) map[string]any {
	t.Helper()
	resp := gatewayConfigRaw(t, srv, method, id, body, session, csrf)
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		t.Fatalf("%s %d %s", method, resp.StatusCode, raw)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func gatewayConfigRaw(t *testing.T, srv *httptest.Server, method, id, body string, session, csrf bool) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, srv.URL+"/api/stations/"+id+"/config", bytes.NewReader([]byte(body)))
	if err != nil {
		t.Fatal(err)
	}
	if method == http.MethodPut {
		req.Header.Set("Content-Type", "application/json")
	}
	if csrf {
		req.Header.Set("X-Requested-With", "assemble")
	}
	if session {
		req.AddCookie(&http.Cookie{Name: "assemble_session", Value: "sess"})
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func gatewayConfigRawHeader(t *testing.T, srv *httptest.Server, id, body, header string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPut, srv.URL+"/api/stations/"+id+"/config", bytes.NewReader([]byte(body)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", header)
	req.AddCookie(&http.Cookie{Name: "assemble_session", Value: "sess"})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func gatewayBody(t *testing.T, guidelines string, revision int) string {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"guidelines": guidelines,
		"builder":    map[string]any{"instructions": ""},
		"inspector": map[string]any{
			"enabled":        false,
			"instructions":   "",
			"blocksApproval": false,
		},
		"sendBack": "any_earlier",
		"revision": revision,
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
