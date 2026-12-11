package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/inproc"                                    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/accounts"            // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/auth"                // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/httpapi"             // pragma: allowlist secret
	gwstations "github.com/Izmno/assemble/services/gateway/internal/stations" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/stations"                             // pragma: allowlist secret
)

func TestListStationsOrdersTheLine(t *testing.T) {
	srv := newLineGateway(t)
	if rows := getStations(t, srv); len(rows) != 0 {
		t.Fatalf("empty %#v", rows)
	}
	postStation(t, srv, `{"name":"Input","artifact":"Input entry"}`, http.StatusCreated)
	postStation(t, srv, `{"name":"Spec","artifact":"Spec page"}`, http.StatusCreated)
	postStation(t, srv, `{"name":"Proposed change","artifact":"change"}`, http.StatusCreated)
	rows := getStations(t, srv)
	want := []string{"Input", "Spec", "Proposed change"}
	if len(rows) != len(want) {
		t.Fatalf("len %d", len(rows))
	}
	for i, row := range rows {
		if row["name"] != want[i] || row["position"] != float64(i+1) {
			t.Fatalf("row %d %#v", i, row)
		}
		for _, key := range []string{"id", "name", "artifact", "position", "createdAt"} {
			if row[key] == nil || row[key] == "" {
				t.Fatalf("missing %s in %#v", key, row)
			}
		}
	}
}

func TestCreateStationShiftsAndAppends(t *testing.T) {
	srv := newLineGateway(t)
	postStation(t, srv, `{"name":"Input","artifact":"Input entry"}`, http.StatusCreated)
	postStation(t, srv, `{"name":"Proposed change","artifact":"change"}`, http.StatusCreated)
	postStation(t, srv, `{"name":"Spec","artifact":"Spec page"}`, http.StatusCreated)
	created := postStation(t, srv, `{"name":"Implementation","artifact":"Pull request","position":2}`, http.StatusCreated)
	if created["name"] != "Implementation" || created["position"] != 2.0 {
		t.Fatalf("created %#v", created)
	}
	names := stationNames(t, srv)
	if strings.Join(names, ",") != "Input,Implementation,Proposed change,Spec" {
		t.Fatalf("names %v", names)
	}
	for i, row := range getStations(t, srv) {
		if row["position"] != float64(i+1) {
			t.Fatalf("position %#v", row)
		}
	}
	end := postStation(t, srv, `{"name":"Review","artifact":"Review notes"}`, http.StatusCreated)
	if end["position"] != 5.0 {
		t.Fatalf("end %#v", end)
	}
	first := postStation(t, newLineGateway(t), `{"name":"Only","artifact":"one"}`, http.StatusCreated)
	if first["position"] != 1.0 {
		t.Fatalf("first %#v", first)
	}
	explicit := postStation(t, newLineGateway(t), `{"name":"Only","artifact":"one","position":1}`, http.StatusCreated)
	if explicit["position"] != 1.0 {
		t.Fatalf("explicit %#v", explicit)
	}
}

func TestCreateStationRejectsInvalidInput(t *testing.T) {
	srv := newLineGateway(t)
	postStation(t, srv, `{"name":"Input","artifact":"entry"}`, http.StatusCreated)
	bodies := []string{
		`not json`,
		`null`,
		`[]`,
		`{}`,
		`{"artifact":"a"}`,
		`{"name":"a"}`,
		`{"name":1,"artifact":"a"}`,
		`{"name":"a","artifact":true}`,
		`{"name":null,"artifact":"a"}`,
		`{"name":"","artifact":"a"}`,
		`{"name":"   ","artifact":"a"}`,
		`{"name":"a","artifact":" "}`,
		`{"name":"` + strings.Repeat("a", 65) + `","artifact":"a"}`,
		`{"name":"a","artifact":"` + strings.Repeat("b", 65) + `"}`,
		`{"name":"` + strings.Repeat("ü", 65) + `","artifact":"a"}`,
		`{"name":"a","artifact":"b","position":0}`,
		`{"name":"a","artifact":"b","position":-1}`,
		`{"name":"a","artifact":"b","position":3}`,
		`{"name":"a","artifact":"b","position":1.5}`,
		`{"name":"a","artifact":"b","position":2.0}`,
		`{"name":"a","artifact":"b","position":"2"}`,
		`{"name":"a","artifact":"b","position":null}`,
		`{"name":"a","artifact":"b","nope":true}`,
		`{"name":"a","artifact":"b"}{"name":"c","artifact":"d"}`,
	}
	for _, body := range bodies {
		resp := postRaw(t, srv, body, true, true)
		if resp.StatusCode != http.StatusBadRequest {
			resp.Body.Close()
			t.Fatalf("body %s status %d", body, resp.StatusCode)
		}
		assertErrorCode(t, resp, "invalid_request")
		resp.Body.Close()
		if names := stationNames(t, srv); len(names) != 1 || names[0] != "Input" {
			t.Fatalf("after %s names %v", body, names)
		}
	}
	long := strings.Repeat("ü", 64)
	created := postStation(t, srv, `{"name":"`+long+`","artifact":"`+strings.Repeat("a", 64)+`"}`, http.StatusCreated)
	if created["name"] != long {
		t.Fatalf("trimmed name %#v", created["name"])
	}
}

func TestCreateStationRejectsDuplicateName(t *testing.T) {
	srv := newLineGateway(t)
	postStation(t, srv, `{"name":"Spec","artifact":"Spec page"}`, http.StatusCreated)
	resp := postRaw(t, srv, `{"name":"  spec ","artifact":"Spec page"}`, true, true)
	if resp.StatusCode != http.StatusConflict {
		resp.Body.Close()
		t.Fatalf("status %d", resp.StatusCode)
	}
	assertErrorCode(t, resp, "name_taken")
	rows := getStations(t, srv)
	if len(rows) != 1 || rows[0]["name"] != "Spec" {
		t.Fatalf("rows %#v", rows)
	}
}

func TestStationsRequireSessionAndCSRF(t *testing.T) {
	srv := newLineGateway(t)
	noSession := postRaw(t, srv, `{"name":"Input","artifact":"Input entry"}`, false, true)
	if noSession.StatusCode != http.StatusUnauthorized {
		noSession.Body.Close()
		t.Fatalf("no session %d", noSession.StatusCode)
	}
	assertErrorCode(t, noSession, "unauthenticated")

	noHeader := postRaw(t, srv, `{"name":"Input","artifact":"Input entry"}`, true, false)
	if noHeader.StatusCode != http.StatusForbidden {
		noHeader.Body.Close()
		t.Fatalf("no header %d", noHeader.StatusCode)
	}
	assertErrorCode(t, noHeader, "forbidden")

	req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/stations", strings.NewReader(`{"name":"Input","artifact":"Input entry"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "nope")
	req.AddCookie(&http.Cookie{Name: "assemble_session", Value: "sess"})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusForbidden {
		resp.Body.Close()
		t.Fatalf("wrong header %d", resp.StatusCode)
	}
	assertErrorCode(t, resp, "forbidden")

	getReq, err := http.NewRequest(http.MethodGet, srv.URL+"/api/stations", nil)
	if err != nil {
		t.Fatal(err)
	}
	getResp, err := http.DefaultClient.Do(getReq)
	if err != nil {
		t.Fatal(err)
	}
	if getResp.StatusCode != http.StatusUnauthorized {
		getResp.Body.Close()
		t.Fatalf("get %d", getResp.StatusCode)
	}
	assertErrorCode(t, getResp, "unauthenticated")

	if rows := getStations(t, srv); len(rows) != 0 {
		t.Fatalf("created %#v", rows)
	}
}

func TestCreateStationFullLine(t *testing.T) {
	srv := newLineGateway(t)
	for i := 0; i < 20; i++ {
		postStation(t, srv, `{"name":"S`+strings.Repeat("n", i)+`","artifact":"artifact"}`, http.StatusCreated)
	}
	resp := postRaw(t, srv, `{"name":"Deploy","artifact":"Release"}`, true, true)
	if resp.StatusCode != http.StatusBadRequest {
		resp.Body.Close()
		t.Fatalf("status %d", resp.StatusCode)
	}
	assertErrorCode(t, resp, "invalid_request")
	rows := getStations(t, srv)
	if len(rows) != 20 {
		t.Fatalf("len %d", len(rows))
	}
	for i, row := range rows {
		if row["position"] != float64(i+1) {
			t.Fatalf("position %#v", row["position"])
		}
	}
}

func TestConcurrentCreateKeepsAContiguousLine(t *testing.T) {
	srv := newLineGateway(t)
	for i := 0; i < 19; i++ {
		postStation(t, srv, `{"name":"Base `+strings.Repeat("q", i)+`","artifact":"artifact"}`, http.StatusCreated)
	}
	var wg sync.WaitGroup
	codes := make([]int, 2)
	start := make(chan struct{})
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			resp := postRaw(t, srv, `{"name":"Race `+string(rune('A'+i))+`","artifact":"artifact"}`, true, true)
			codes[i] = resp.StatusCode
			resp.Body.Close()
		}(i)
	}
	close(start)
	wg.Wait()
	var created, rejected int
	for _, code := range codes {
		switch code {
		case http.StatusCreated:
			created++
		case http.StatusBadRequest:
			rejected++
		default:
			t.Fatalf("code %d", code)
		}
	}
	if created != 1 || rejected != 1 {
		t.Fatalf("codes %v", codes)
	}
	rows := getStations(t, srv)
	if len(rows) != 20 {
		t.Fatalf("len %d", len(rows))
	}
	for i, row := range rows {
		if row["position"] != float64(i+1) {
			t.Fatalf("position %d %#v", i, row["position"])
		}
	}
}

func TestMeIsUnchanged(t *testing.T) {
	srv := newLineGateway(t)
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/me", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: "assemble_session", Value: "sess"})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("me %d", resp.StatusCode)
	}
	var user struct {
		ID          string `json:"id"`
		Email       string `json:"email"`
		DisplayName string `json:"displayName"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&user); err != nil {
		t.Fatal(err)
	}
	if user.ID != "user-1" || user.Email != "ada@example.com" || user.DisplayName != "Ada" {
		t.Fatalf("user %+v", user)
	}
}

func newLineGateway(t *testing.T) *httptest.Server {
	t.Helper()
	client := gwstations.NewWithClient(inproc.BaseURL, inproc.Client(stations.MemoryHandler()))
	h := httpapi.New(&fakeOIDC{}, &fakeAccounts{
		user: accounts.User{ID: "user-1", Email: "ada@example.com", DisplayName: "Ada", CreatedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)},
	}, client, &fakeBoard{}, auth.Cookies{
		SessionName: "assemble_session",
		TxnName:     "assemble_oidc",
		Secret:      []byte("0123456789abcdef0123456789abcdef"),
		Secure:      false,
	}, nil, nil)
	srv := httptest.NewServer(httpapi.Router(h))
	t.Cleanup(srv.Close)
	return srv
}

func postStation(t *testing.T, srv *httptest.Server, body string, want int) map[string]any {
	t.Helper()
	resp := postRaw(t, srv, body, true, true)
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

func postRaw(t *testing.T, srv *httptest.Server, body string, session, csrf bool) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/stations", bytes.NewReader([]byte(body)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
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

func getStations(t *testing.T, srv *httptest.Server) []map[string]any {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/stations", nil)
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
		Stations []map[string]any `json:"stations"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out.Stations == nil {
		t.Fatal("null stations")
	}
	return out.Stations
}

func stationNames(t *testing.T, srv *httptest.Server) []string {
	t.Helper()
	rows := getStations(t, srv)
	names := make([]string, len(rows))
	for i, row := range rows {
		names[i] = row["name"].(string)
	}
	return names
}
