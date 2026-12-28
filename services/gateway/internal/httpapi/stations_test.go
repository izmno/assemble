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
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Izmno/assemble/pkg/inproc"                                    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/accounts"            // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/auth"                // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/board"               // pragma: allowlist secret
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
		for _, key := range []string{"id", "lineId", "name", "artifact", "position", "createdAt"} {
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

func TestUpdateAndDeleteStation(t *testing.T) {
	env := newLine(t, &lineBoard{})
	srv := env.srv
	a := postStation(t, srv, `{"name":"Input","artifact":"Input entry"}`, http.StatusCreated)
	b := postStation(t, srv, `{"name":"Spec","artifact":"Spec page"}`, http.StatusCreated)
	c := postStation(t, srv, `{"name":"Review","artifact":"Review notes"}`, http.StatusCreated)
	idA, idB, idC := a["id"].(string), b["id"].(string), c["id"].(string)

	renamed := patchStationAPI(t, srv, idB, `{"name":"  Specification ","artifact":"Spec document"}`)
	if renamed["name"] != "Specification" || renamed["artifact"] != "Spec document" || renamed["position"] != 2.0 || renamed["id"] != idB || renamed["createdAt"] != b["createdAt"] {
		t.Fatalf("rename %#v", renamed)
	}
	moved := patchStationAPI(t, srv, idC, `{"position":1}`)
	if moved["name"] != "Review" || moved["position"] != 1.0 {
		t.Fatalf("move %#v", moved)
	}
	if strings.Join(stationNames(t, srv), ",") != "Review,Input,Specification" {
		t.Fatalf("names %v", stationNames(t, srv))
	}
	for i, row := range getStations(t, srv) {
		if row["position"] != float64(i+1) {
			t.Fatalf("position %#v", row)
		}
	}
	same := patchStationAPI(t, srv, idA, `{}`)
	if same["name"] != "Input" || same["artifact"] != "Input entry" || same["position"] != 2.0 {
		t.Fatalf("empty %#v", same)
	}

	writes, calls := env.stations.mutations(), env.board.called()
	over := strings.Repeat("x", 1<<20+1)
	for _, body := range []string{`{"nope":true}`, `[]`, `not json`, `null`, over} {
		resp := callStationID(t, srv, http.MethodPatch, idA, body, true, "assemble")
		if resp.StatusCode != http.StatusBadRequest {
			resp.Body.Close()
			t.Fatalf("invalid %d", resp.StatusCode)
		}
		assertExactError(t, resp, "invalid_request", "invalid request")
	}
	if env.stations.mutations() != writes || env.board.called() != calls {
		t.Fatal("invalid patch called downstream")
	}

	writes = env.stations.mutations()
	resp := callStationID(t, srv, http.MethodPatch, idA, `{"position":0}`, true, "assemble")
	assertExactError(t, resp, "invalid_request", "position is out of range")
	if env.stations.mutations() == writes {
		t.Fatal("validation was not forwarded")
	}
	unknown := "00000000-0000-4000-8000-000000000000"
	resp = callStationID(t, srv, http.MethodPatch, unknown, `{"name":"Other"}`, true, "assemble")
	assertExactError(t, resp, "not_found", "station not found")
	resp = callStationID(t, srv, http.MethodPatch, idB, `{"name":" input "}`, true, "assemble")
	assertExactError(t, resp, "name_taken", "a station with this name already exists")

	env.board.set(idC, []board.Item{{ID: "item-done", Title: "done"}})
	writes = env.stations.mutations()
	resp = callStationID(t, srv, http.MethodDelete, idC, "", true, "assemble")
	assertExactError(t, resp, "station_not_empty", "the station still has items")
	if env.stations.mutations() != writes || strings.Join(stationNames(t, srv), ",") != "Review,Input,Specification" {
		t.Fatal("occupied station was removed")
	}

	resp = callStationID(t, srv, http.MethodDelete, idA, "", true, "assemble")
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent || len(raw) != 0 {
		t.Fatalf("delete %d %q", resp.StatusCode, raw)
	}
	rows := getStations(t, srv)
	if len(rows) != 2 || rows[0]["name"] != "Review" || rows[0]["position"] != 1.0 || rows[1]["name"] != "Specification" || rows[1]["position"] != 2.0 {
		t.Fatalf("shifted %#v", rows)
	}

	resp = callStationID(t, srv, http.MethodDelete, unknown, "", true, "assemble")
	assertExactError(t, resp, "not_found", "station not found")
	writes = env.stations.mutations()
	resp = callStationID(t, srv, http.MethodDelete, "not-a-uuid", "", true, "assemble")
	assertExactError(t, resp, "not_found", "station not found")
	if env.stations.mutations() != writes {
		t.Fatal("non-uuid called stations")
	}

	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodPost} {
		resp = callStationID(t, srv, method, idC, `{}`, true, "assemble")
		if resp.StatusCode != http.StatusMethodNotAllowed {
			resp.Body.Close()
			t.Fatalf("%s %d", method, resp.StatusCode)
		}
		assertExactError(t, resp, "method_not_allowed", "method not allowed")
	}

	fresh := newLine(t, &lineBoard{})
	for _, method := range []string{http.MethodPatch, http.MethodDelete} {
		resp = callStationID(t, fresh.srv, method, idA, `{}`, false, "")
		if resp.StatusCode != http.StatusUnauthorized {
			resp.Body.Close()
			t.Fatalf("no session %s %d", method, resp.StatusCode)
		}
		assertExactError(t, resp, "unauthenticated", "authentication required")
		for _, header := range []string{"", "nope"} {
			resp = callStationID(t, fresh.srv, method, idA, `{}`, true, header)
			if resp.StatusCode != http.StatusForbidden {
				resp.Body.Close()
				t.Fatalf("csrf %s %q %d", method, header, resp.StatusCode)
			}
			assertExactError(t, resp, "forbidden", "missing X-Requested-With header")
		}
	}
	if fresh.board.called() != 0 || fresh.stations.mutations() != 0 {
		t.Fatal("auth failure called downstream")
	}

	down := newLine(t, &lineBoard{err: errors.New("unavailable")})
	resp = callStationID(t, down.srv, http.MethodDelete, idA, "", true, "assemble")
	assertExactError(t, resp, "internal", "internal error")
	if down.stations.mutations() != 0 {
		t.Fatal("board failure called stations")
	}

	boom := newLine(t, nil)
	kept := postStation(t, boom.srv, `{"name":"Input","artifact":"Input entry"}`, http.StatusCreated)
	boom.stations.setFail(http.StatusInternalServerError)
	resp = callStationID(t, boom.srv, http.MethodPatch, kept["id"].(string), `{"name":"Changed"}`, true, "assemble")
	assertExactError(t, resp, "internal", "internal error")
	if names := stationNames(t, boom.srv); len(names) != 1 || names[0] != "Input" {
		t.Fatalf("500 applied %#v", names)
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
	return newLine(t, nil).srv
}

type lineFix struct {
	srv      *httptest.Server
	board    *lineBoard
	stations *stationTap
}

func newLine(t *testing.T, items *lineBoard) *lineFix {
	t.Helper()
	if items == nil {
		items = &lineBoard{}
	}
	tap := &stationTap{next: stations.MemoryHandler()}
	client := gwstations.NewWithClient(inproc.BaseURL, inproc.Client(tap))
	h := httpapi.New(&fakeOIDC{}, &fakeAccounts{
		user: accounts.User{ID: "user-1", Email: "ada@example.com", DisplayName: "Ada", CreatedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)},
	}, client, items, auth.Cookies{
		SessionName: "assemble_session",
		TxnName:     "assemble_oidc",
		Secret:      []byte("0123456789abcdef0123456789abcdef"),
		Secure:      false,
	}, nil, nil)
	srv := httptest.NewServer(httpapi.Router(h))
	t.Cleanup(srv.Close)
	return &lineFix{srv: srv, board: items, stations: tap}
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

func patchStationAPI(t *testing.T, srv *httptest.Server, id, body string) map[string]any {
	t.Helper()
	resp := callStationID(t, srv, http.MethodPatch, id, body, true, "assemble")
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch %d %s", resp.StatusCode, raw)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"id", "lineId", "name", "artifact", "position", "createdAt"} {
		if out[key] == nil || out[key] == "" {
			t.Fatalf("missing %s in %#v", key, out)
		}
	}
	if _, ok := out["wipLimit"]; !ok {
		t.Fatalf("shape %#v", out)
	}
	if _, ok := out["worker"]; !ok || len(out) != 8 {
		t.Fatalf("shape %#v", out)
	}
	return out
}

func callStationID(t *testing.T, srv *httptest.Server, method, id, body string, session bool, csrf string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, srv.URL+"/api/stations/"+url.PathEscape(id), strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if csrf != "" {
		req.Header.Set("X-Requested-With", csrf)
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

func assertExactError(t *testing.T, resp *http.Response, code, message string) {
	t.Helper()
	defer resp.Body.Close()
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != code || body.Error.Message != message {
		t.Fatalf("error %+v want %s %q", body.Error, code, message)
	}
}

type lineBoard struct {
	mu    sync.Mutex
	items map[string][]board.Item
	err   error
	calls int
}

func (b *lineBoard) set(id string, items []board.Item) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.items == nil {
		b.items = map[string][]board.Item{}
	}
	b.items[id] = items
}

func (b *lineBoard) called() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.calls
}

func (b *lineBoard) ListAtStation(_ context.Context, stationID string) ([]board.Item, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls++
	if b.err != nil {
		return nil, b.err
	}
	if _, err := uuid.Parse(stationID); err != nil || len(stationID) != 36 {
		return nil, &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "stationId must be a station id or inbox"}
	}
	if b.items[stationID] == nil {
		return []board.Item{}, nil
	}
	return b.items[stationID], nil
}

func (b *lineBoard) Create(context.Context, board.NewItem) (board.Item, error) {
	return board.Item{}, nil
}

func (b *lineBoard) List(context.Context) ([]board.Item, error) { return []board.Item{}, nil }

func (b *lineBoard) Ready(context.Context) error { return nil }

func (b *lineBoard) SubmitArtifact(context.Context, string, board.NewArtifact) (board.Artifact, error) {
	return board.Artifact{}, nil
}

func (b *lineBoard) GetItem(context.Context, string) (board.Item, error) {
	return board.Item{}, nil
}

func (b *lineBoard) ListArtifacts(context.Context, string) ([]board.ArtifactSummary, error) {
	return []board.ArtifactSummary{}, nil
}

func (b *lineBoard) GetArtifact(context.Context, string, int, string) (board.Artifact, error) {
	return board.Artifact{}, nil
}

func (*lineBoard) ListWork(context.Context, string, string, string, string, *string) (board.WorkList, error) {
	return board.WorkList{Work: []board.WorkEntry{}, Projects: []board.WorkProject{}}, nil
}

func (*lineBoard) ClaimWork(context.Context, string, string, string, *string) (board.Claim, error) {
	return board.Claim{}, nil
}

func (*lineBoard) ReleaseWork(context.Context, string, string) error { return nil }

type stationTap struct {
	next   http.Handler
	mu     sync.Mutex
	writes int
	fail   int
}

func (s *stationTap) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	write := r.Method == http.MethodPatch || r.Method == http.MethodDelete
	s.mu.Lock()
	if write {
		s.writes++
	}
	fail := s.fail
	s.mu.Unlock()
	if write && fail != 0 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(fail)
		_, _ = io.WriteString(w, `{"error":{"code":"internal","message":"stations unavailable"}}`)
		return
	}
	s.next.ServeHTTP(w, r)
}

func (s *stationTap) mutations() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writes
}

func (s *stationTap) setFail(status int) {
	s.mu.Lock()
	s.fail = status
	s.mu.Unlock()
}

func TestStationWorkerNullOnCreateAndList(t *testing.T) {
	srv := newLineGateway(t)
	created := postStation(t, srv, `{"name":"Input","artifact":"entry"}`, http.StatusCreated)
	assertWorkerNull(t, created)
	rows := getStations(t, srv)
	if len(rows) != 1 {
		t.Fatalf("list %#v", rows)
	}
	assertWorkerNull(t, rows[0])
}

func TestStationWorkerPatchAssignClearAndPreserve(t *testing.T) {
	tap := &stationUserTap{next: stations.MemoryHandler()}
	client := gwstations.NewWithClient(inproc.BaseURL, inproc.Client(tap))
	srv := stationWorkerGateway(t, client)
	created := postStation(t, srv, `{"name":"Spec","artifact":"page"}`, http.StatusCreated)
	assertWorkerNull(t, created)
	id := created["id"].(string)
	writer := postAgent(t, srv, `{"name":"Writer"}`, http.StatusCreated)
	reader := postAgent(t, srv, `{"name":"Reader"}`, http.StatusCreated)
	writerID, readerID := writer["id"].(string), reader["id"].(string)

	assigned := patchStationAPI(t, srv, id, `{"workerId":"`+writerID+`"}`)
	assertWorker(t, assigned, writerID, "Writer")
	if tap.user != "user-1" {
		t.Fatalf("assign user %q", tap.user)
	}

	kept := patchStationAPI(t, srv, id, `{"name":"Specification"}`)
	if kept["name"] != "Specification" {
		t.Fatalf("kept %#v", kept)
	}
	assertWorker(t, kept, writerID, "Writer")

	replaced := patchStationAPI(t, srv, id, `{"workerId":"`+readerID+`"}`)
	assertWorker(t, replaced, readerID, "Reader")

	cleared := patchStationAPI(t, srv, id, `{"workerId":null}`)
	assertWorkerNull(t, cleared)
	if tap.user != "user-1" {
		t.Fatalf("clear user %q", tap.user)
	}
	rows := getStations(t, srv)
	if len(rows) != 1 {
		t.Fatalf("list %#v", rows)
	}
	assertWorkerNull(t, rows[0])
}

func TestStationWorkerPatchRejectsUnknownAndUnknownKey(t *testing.T) {
	env := newLine(t, &lineBoard{})
	srv := env.srv
	created := postStation(t, srv, `{"name":"Spec","artifact":"page"}`, http.StatusCreated)
	id := created["id"].(string)
	writer := postAgent(t, srv, `{"name":"Writer"}`, http.StatusCreated)
	assigned := patchStationAPI(t, srv, id, `{"workerId":"`+writer["id"].(string)+`"}`)
	assertWorker(t, assigned, writer["id"].(string), "Writer")

	unknown := callStationID(t, srv, http.MethodPatch, id, `{"workerId":"00000000-0000-4000-8000-000000000000"}`, true, "assemble")
	if unknown.StatusCode != http.StatusBadRequest {
		unknown.Body.Close()
		t.Fatalf("unknown worker %d", unknown.StatusCode)
	}
	assertErrorCode(t, unknown, "invalid_request")
	unknown.Body.Close()

	invalid := callStationID(t, srv, http.MethodPatch, id, `{"workerId":"not-a-uuid"}`, true, "assemble")
	if invalid.StatusCode != http.StatusBadRequest {
		invalid.Body.Close()
		t.Fatalf("invalid worker %d", invalid.StatusCode)
	}
	assertErrorCode(t, invalid, "invalid_request")
	invalid.Body.Close()

	extra := callStationID(t, srv, http.MethodPatch, id, `{"workerId":null,"extra":true}`, true, "assemble")
	if extra.StatusCode != http.StatusBadRequest {
		extra.Body.Close()
		t.Fatalf("unknown key %d", extra.StatusCode)
	}
	assertExactError(t, extra, "invalid_request", "invalid request")

	rows := getStations(t, srv)
	if len(rows) != 1 {
		t.Fatalf("list %#v", rows)
	}
	assertWorker(t, rows[0], writer["id"].(string), "Writer")
}

func TestStationWorkerPatchPublishesAndSkipsOnError(t *testing.T) {
	tap := &stationUserTap{next: stations.MemoryHandler()}
	client := gwstations.NewWithClient(inproc.BaseURL, inproc.Client(tap))
	feed := &fnFeed{fn: func(after string, _ int) (board.ChangePage, error) {
		if after == "latest" {
			return board.ChangePage{Next: 0}, nil
		}
		return board.ChangePage{}, nil
	}}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	hub := httpapi.NewEventHub(feed, log)
	when := time.Date(2026, 12, 13, 16, 0, 0, 0, time.UTC)
	h := httpapi.New(&fakeOIDC{}, &fakeAccounts{
		user: accounts.User{ID: "user-1", Email: "ada@example.com", DisplayName: "Ada", CreatedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)},
	}, client, &lineBoard{}, auth.Cookies{
		SessionName: "assemble_session",
		TxnName:     "assemble_oidc",
		Secret:      []byte("0123456789abcdef0123456789abcdef"),
		Secure:      false,
	}, nil, log).WithEvents(hub).WithClock(func() time.Time { return when })
	srv := httptest.NewServer(httpapi.Router(h))
	t.Cleanup(func() {
		hub.Close()
		srv.Close()
	})
	hub.SetIntervals(time.Hour, time.Hour)
	hub.SetWait(blockWait)
	body := openStream(t, srv, "sess", "", nil)
	frames := readFrames(body)
	if mustFrame(t, frames, time.Second) != "retry: 3000\n" {
		t.Fatal("retry")
	}

	created := postStation(t, srv, `{"name":"Spec","artifact":"page"}`, http.StatusCreated)
	id := created["id"].(string)
	wantCreate := "event: station.changed\ndata: {\"stationId\":\"" + id + "\",\"at\":\"" + stationWhen + "\"}\n"
	if got := mustFrame(t, frames, time.Second); got != wantCreate {
		t.Fatalf("create event %q", got)
	}
	writer := postAgent(t, srv, `{"name":"Writer"}`, http.StatusCreated)

	assigned := patchStationAPI(t, srv, id, `{"workerId":"`+writer["id"].(string)+`"}`)
	assertWorker(t, assigned, writer["id"].(string), "Writer")
	if tap.user != "user-1" {
		t.Fatalf("user %q", tap.user)
	}
	wantPatch := "event: station.changed\ndata: {\"stationId\":\"" + id + "\",\"at\":\"" + stationWhen + "\"}\n"
	if got := mustFrame(t, frames, time.Second); got != wantPatch {
		t.Fatalf("patch event %q", got)
	}

	unknown := callStationID(t, srv, http.MethodPatch, id, `{"workerId":"00000000-0000-4000-8000-000000000000"}`, true, "assemble")
	if unknown.StatusCode != http.StatusBadRequest {
		unknown.Body.Close()
		t.Fatalf("unknown %d", unknown.StatusCode)
	}
	assertErrorCode(t, unknown, "invalid_request")
	unknown.Body.Close()
	select {
	case got := <-frames:
		t.Fatalf("unexpected event %q", got)
	case <-time.After(150 * time.Millisecond):
	}
}

func TestStationWorkerDoesNotForwardPublicUserHeader(t *testing.T) {
	tap := &stationUserTap{next: stations.MemoryHandler()}
	client := gwstations.NewWithClient(inproc.BaseURL, inproc.Client(tap))
	srv := stationWorkerGateway(t, client)
	created := postStation(t, srv, `{"name":"Spec","artifact":"page"}`, http.StatusCreated)
	id := created["id"].(string)
	req, err := http.NewRequest(http.MethodPatch, srv.URL+"/api/stations/"+id, strings.NewReader(`{"name":"Specification"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "assemble")
	req.Header.Set("X-User-Id", "spoofed")
	req.AddCookie(&http.Cookie{Name: "assemble_session", Value: "sess"})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("status %d %s", resp.StatusCode, raw)
	}
	if tap.user != "user-1" {
		t.Fatalf("user %q", tap.user)
	}
}

func stationWorkerGateway(t *testing.T, client *gwstations.Client) *httptest.Server {
	t.Helper()
	h := httpapi.New(&fakeOIDC{}, &fakeAccounts{
		user: accounts.User{ID: "user-1", Email: "ada@example.com", DisplayName: "Ada", CreatedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)},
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

type stationUserTap struct {
	next http.Handler
	user string
}

func (s *stationUserTap) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path, "/v1/stations/") {
		s.user = r.Header.Get("X-User-Id")
	}
	s.next.ServeHTTP(w, r)
}

func assertWorker(t *testing.T, row map[string]any, id, name string) {
	t.Helper()
	got, ok := row["worker"].(map[string]any)
	if !ok || got["id"] != id || got["name"] != name {
		t.Fatalf("worker %#v", row["worker"])
	}
}

func assertWorkerNull(t *testing.T, row map[string]any) {
	t.Helper()
	if _, ok := row["worker"]; !ok || row["worker"] != nil {
		t.Fatalf("worker %#v", row)
	}
}
