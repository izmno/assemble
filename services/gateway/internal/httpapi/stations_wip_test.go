package httpapi_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Izmno/assemble/pkg/inproc"                                    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/auth"                // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/httpapi"             // pragma: allowlist secret
	gwstations "github.com/Izmno/assemble/services/gateway/internal/stations" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/stations"                             // pragma: allowlist secret
)

func TestListAndCreateStationWipLimit(t *testing.T) {
	srv := newLineGateway(t)
	cases := []struct {
		body string
		want any
	}{
		{`{"name":"Input","artifact":"entry","wipLimit":1}`, 1.0},
		{`{"name":"Review","artifact":"notes","wipLimit":99}`, 99.0},
		{`{"name":"Spec","artifact":"page","wipLimit":null}`, nil},
		{`{"name":"Build","artifact":"change"}`, nil},
	}
	for _, tc := range cases {
		created := postStation(t, srv, tc.body, http.StatusCreated)
		if _, ok := created["wipLimit"]; !ok || created["wipLimit"] != tc.want {
			t.Fatalf("create %s %#v", tc.body, created)
		}
	}
	rows := getStations(t, srv)
	if len(rows) != len(cases) {
		t.Fatalf("len %d", len(rows))
	}
	for i, tc := range cases {
		if _, ok := rows[i]["wipLimit"]; !ok || rows[i]["wipLimit"] != tc.want {
			t.Fatalf("list %d %#v", i, rows[i])
		}
	}
}

func TestCreateStationRejectsWipLimit(t *testing.T) {
	srv := newLineGateway(t)
	postStation(t, srv, `{"name":"Input","artifact":"entry"}`, http.StatusCreated)
	ranged := []string{
		`{"name":"Other","artifact":"page","wipLimit":0}`,
		`{"name":"Other","artifact":"page","wipLimit":100}`,
		`{"name":"Other","artifact":"page","wipLimit":-1}`,
	}
	for _, body := range ranged {
		resp := postRaw(t, srv, body, true, true)
		if resp.StatusCode != http.StatusBadRequest {
			resp.Body.Close()
			t.Fatalf("%s status %d", body, resp.StatusCode)
		}
		assertExactError(t, resp, "invalid_request", "wipLimit must be 1 to 99")
		if names := stationNames(t, srv); len(names) != 1 || names[0] != "Input" {
			t.Fatalf("after %s names %v", body, names)
		}
	}
	for _, body := range []string{
		`{"name":"Other","artifact":"page","wipLimit":1.5}`,
		`{"name":"Other","artifact":"page","wipLimit":"3"}`,
		`{"name":"Other","artifact":"page","wipLimit":true}`,
		`{"name":"Other","artifact":"page","wipLimit":[]}`,
	} {
		resp := postRaw(t, srv, body, true, true)
		if resp.StatusCode != http.StatusBadRequest {
			resp.Body.Close()
			t.Fatalf("%s status %d", body, resp.StatusCode)
		}
		assertExactError(t, resp, "invalid_request", "invalid request")
		if names := stationNames(t, srv); len(names) != 1 || names[0] != "Input" {
			t.Fatalf("after %s names %v", body, names)
		}
	}
}

func TestUpdateStationWipLimit(t *testing.T) {
	srv := newLineGateway(t)
	created := postStation(t, srv, `{"name":"Spec","artifact":"page","wipLimit":1}`, http.StatusCreated)
	id := created["id"].(string)

	set := patchStationAPI(t, srv, id, `{"wipLimit":4}`)
	if set["wipLimit"] != 4.0 || set["name"] != "Spec" || set["artifact"] != "page" || set["position"] != 1.0 {
		t.Fatalf("set %#v", set)
	}
	changed := patchStationAPI(t, srv, id, `{"wipLimit":99}`)
	if changed["wipLimit"] != 99.0 || changed["name"] != "Spec" {
		t.Fatalf("change %#v", changed)
	}
	renamed := patchStationAPI(t, srv, id, `{"name":"Specification"}`)
	if renamed["name"] != "Specification" || renamed["wipLimit"] != 99.0 || renamed["artifact"] != "page" {
		t.Fatalf("rename %#v", renamed)
	}
	same := patchStationAPI(t, srv, id, `{}`)
	if same["name"] != "Specification" || same["wipLimit"] != 99.0 || same["position"] != 1.0 {
		t.Fatalf("empty %#v", same)
	}
	cleared := patchStationAPI(t, srv, id, `{"wipLimit":null}`)
	if _, ok := cleared["wipLimit"]; !ok || cleared["wipLimit"] != nil || cleared["name"] != "Specification" {
		t.Fatalf("clear %#v", cleared)
	}
	rows := getStations(t, srv)
	if len(rows) != 1 || rows[0]["wipLimit"] != nil || rows[0]["name"] != "Specification" {
		t.Fatalf("list %#v", rows)
	}
}

func TestUpdateStationRejectsWipLimit(t *testing.T) {
	env := newLine(t, &lineBoard{})
	srv := env.srv
	created := postStation(t, srv, `{"name":"Spec","artifact":"page","wipLimit":3}`, http.StatusCreated)
	id := created["id"].(string)
	if env.stations.mutations() != 0 {
		t.Fatal("create reached the patch counter")
	}

	unknown := callStationID(t, srv, http.MethodPatch, id, `{"wipLimit":2,"extra":true}`, true, "assemble")
	if unknown.StatusCode != http.StatusBadRequest {
		unknown.Body.Close()
		t.Fatalf("unknown %d", unknown.StatusCode)
	}
	assertExactError(t, unknown, "invalid_request", "invalid request")
	if env.stations.mutations() != 0 {
		t.Fatal("unknown key reached stations")
	}

	ranged := callStationID(t, srv, http.MethodPatch, id, `{"wipLimit":0}`, true, "assemble")
	assertExactError(t, ranged, "invalid_request", "wipLimit must be 1 to 99")
	token := callStationID(t, srv, http.MethodPatch, id, `{"name":"Other","wipLimit":"3"}`, true, "assemble")
	assertExactError(t, token, "invalid_request", "invalid request")

	rows := getStations(t, srv)
	if len(rows) != 1 || rows[0]["name"] != "Spec" || rows[0]["artifact"] != "page" || rows[0]["wipLimit"] != 3.0 || rows[0]["position"] != 1.0 {
		t.Fatalf("changed %#v", rows)
	}
}

func TestUpdateStationWipLimitRequiresSessionAndHeader(t *testing.T) {
	env := newLine(t, &lineBoard{})
	created := postStation(t, env.srv, `{"name":"Spec","artifact":"page","wipLimit":3}`, http.StatusCreated)
	id := created["id"].(string)

	noSession := callStationID(t, env.srv, http.MethodPatch, id, `{"wipLimit":4}`, false, "")
	if noSession.StatusCode != http.StatusUnauthorized {
		noSession.Body.Close()
		t.Fatalf("session %d", noSession.StatusCode)
	}
	assertExactError(t, noSession, "unauthenticated", "authentication required")

	noHeader := callStationID(t, env.srv, http.MethodPatch, id, `{"wipLimit":4}`, true, "")
	if noHeader.StatusCode != http.StatusForbidden {
		noHeader.Body.Close()
		t.Fatalf("header %d", noHeader.StatusCode)
	}
	assertExactError(t, noHeader, "forbidden", "missing X-Requested-With header")
	if env.stations.mutations() != 0 {
		t.Fatal("auth failure reached stations")
	}
	rows := getStations(t, env.srv)
	if len(rows) != 1 || rows[0]["wipLimit"] != 3.0 {
		t.Fatalf("changed %#v", rows)
	}
}

func TestAPIKeyPatchesWipLimitWithoutHeader(t *testing.T) {
	srv := newKeyLine(t)
	created := postStation(t, srv, `{"name":"Spec","artifact":"page"}`, http.StatusCreated)
	id := created["id"].(string)
	resp := keyCall(t, srv, http.MethodPatch, "/api/stations/"+id, `{"wipLimit":7}`, bearer(apiKeySecret), "", "")
	patched := readStation(t, resp, http.StatusOK)
	if patched["wipLimit"] != 7.0 || patched["name"] != "Spec" || patched["id"] != id {
		t.Fatalf("patch %#v", patched)
	}
	rows := getStations(t, srv)
	if len(rows) != 1 || rows[0]["wipLimit"] != 7.0 {
		t.Fatalf("list %#v", rows)
	}
}

func newKeyLine(t *testing.T) *httptest.Server {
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

func readStation(t *testing.T, resp *http.Response, want int) map[string]any {
	t.Helper()
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		t.Fatalf("status %d %s", resp.StatusCode, raw)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if _, ok := out["wipLimit"]; !ok {
		t.Fatalf("missing wipLimit in %s", raw)
	}
	return out
}
