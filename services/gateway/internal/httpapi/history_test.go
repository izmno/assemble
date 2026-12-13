package httpapi_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/gateway/internal/accounts"            // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/auth"                // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/httpapi"             // pragma: allowlist secret
	gwstations "github.com/Izmno/assemble/services/gateway/internal/stations" // pragma: allowlist secret
)

func TestStationConfigHistory(t *testing.T) {
	const (
		ada     = "11111111-1111-4111-8111-111111111111"
		grace   = "22222222-2222-4222-8222-222222222222"
		unknown = "33333333-3333-4333-8333-333333333333"
	)
	graceName := "Grace Hopper"
	users := &fakeAccounts{
		user: accounts.User{ID: ada, Email: "ada@example.com", DisplayName: "Ada Lovelace", CreatedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)},
		byID: map[string]accounts.User{
			grace: {ID: grace, Email: "grace@example.com", DisplayName: graceName, CreatedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)},
		},
	}
	list := `{"revisions":[` +
		`{"revision":4,"savedBy":"` + unknown + `","savedAt":"2026-12-12T12:00:04Z","changed":["inspector"]},` +
		`{"revision":3,"savedBy":"` + grace + `","savedAt":"2026-12-12T12:00:03Z","changed":null},` +
		`{"revision":2,"savedBy":"` + grace + `","savedAt":"2026-12-12T12:00:02Z","changed":["guidelines"]},` +
		`{"revision":1,"savedBy":null,"savedAt":"2026-12-12T12:00:01Z","changed":[]}` +
		`]}`
	saved := `{"guidelines":"Keep it short","builder":{"instructions":""},"inspector":{"enabled":false,"instructions":"","blocksApproval":false},"sendBack":"any_earlier","revision":2,"updatedAt":"2026-12-12T12:00:02Z"}`
	line := &fakeStations{}
	line.historyFn = func(id string) (json.RawMessage, error) {
		switch id {
		case "missing":
			return json.RawMessage(`{}`), stationErr(http.StatusNotFound, "not_found", "station not found")
		case "down":
			return nil, stationErr(http.StatusServiceUnavailable, "unavailable", "unavailable")
		case "empty":
			return json.RawMessage(`{"revisions":[]}`), nil
		case "many":
			return json.RawMessage(manyRevisions(unknown)), nil
		default:
			return json.RawMessage(list), nil
		}
	}
	line.configFn = func(id string, revision int) (json.RawMessage, error) {
		switch {
		case id == "missing":
			return nil, stationErr(http.StatusNotFound, "not_found", "station not found")
		case id == "bad":
			return nil, stationErr(http.StatusBadRequest, "invalid_request", "invalid request")
		case id == "saved" && revision == 2:
			return json.RawMessage(saved), nil
		default:
			return nil, stationErr(http.StatusNotFound, "not_found", "revision not found")
		}
	}
	srv := historyServer(t, users, line)

	status, raw := apiCall(t, srv, http.MethodGet, "/api/stations/saved/config/history", false, nil)
	requireAPI(t, status, raw, http.StatusUnauthorized, "unauthenticated", "authentication required")
	status, raw = apiCall(t, srv, http.MethodGet, "/api/stations/saved/config/history/2", false, nil)
	requireAPI(t, status, raw, http.StatusUnauthorized, "unauthenticated", "authentication required")
	if line.historyN != 0 || line.configN != 0 || users.sessions != 0 || users.lookups != nil {
		t.Fatalf("unauthenticated called stations or accounts: history %d config %d sessions %d lookups %v", line.historyN, line.configN, users.sessions, users.lookups)
	}

	status, raw = apiCall(t, srv, http.MethodGet, "/api/stations/empty/config/history", true, nil)
	if status != http.StatusOK || string(raw) != "{\"revisions\":[]}\n" || len(users.lookups) != 0 {
		t.Fatalf("empty %d %s lookups %v", status, raw, users.lookups)
	}

	status, raw = apiCall(t, srv, http.MethodGet, "/api/stations/known/config/history", true, nil)
	if status != http.StatusOK {
		t.Fatalf("list %d %s", status, raw)
	}
	var got struct {
		Revisions []struct {
			Revision int      `json:"revision"`
			SavedBy  *string  `json:"savedBy"`
			SavedAt  string   `json:"savedAt"`
			Changed  []string `json:"changed"`
		} `json:"revisions"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	wantBy := []*string{nil, &graceName, &graceName, nil}
	wantChanged := [][]string{{"inspector"}, {}, {"guidelines"}, {}}
	wantAt := []string{"2026-12-12T12:00:04Z", "2026-12-12T12:00:03Z", "2026-12-12T12:00:02Z", "2026-12-12T12:00:01Z"}
	if len(got.Revisions) != 4 {
		t.Fatalf("len %d %s", len(got.Revisions), raw)
	}
	for i, rev := range got.Revisions {
		if rev.Revision != 4-i || rev.SavedAt != wantAt[i] || rev.Changed == nil || strings.Join(rev.Changed, ",") != strings.Join(wantChanged[i], ",") {
			t.Fatalf("rev %d %#v", i, rev)
		}
		if (rev.SavedBy == nil) != (wantBy[i] == nil) || (rev.SavedBy != nil && *rev.SavedBy != *wantBy[i]) {
			t.Fatalf("savedBy %d %#v", i, rev.SavedBy)
		}
	}
	if len(users.lookups) != 1 || len(users.lookups[0]) != 2 || users.lookups[0][0] != unknown || users.lookups[0][1] != grace {
		t.Fatalf("lookups %#v", users.lookups)
	}
	for _, secret := range []string{ada, grace, unknown, "ada@example.com", "grace@example.com"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("leaked %s in %s", secret, raw)
		}
	}

	status, raw = apiCall(t, srv, http.MethodGet, "/api/stations/missing/config/history", true, nil)
	requireAPI(t, status, raw, http.StatusNotFound, "not_found", "station not found")
	before := len(users.lookups)
	status, raw = apiCall(t, srv, http.MethodGet, "/api/stations/down/config/history", true, nil)
	requireAPI(t, status, raw, http.StatusInternalServerError, "internal", "internal error")
	if len(users.lookups) != before {
		t.Fatalf("503 called accounts %#v", users.lookups)
	}
	status, raw = apiCall(t, srv, http.MethodGet, "/api/stations/many/config/history", true, nil)
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if status != http.StatusOK || len(got.Revisions) != 100 || got.Revisions[0].Revision != 101 || got.Revisions[99].Revision != 2 || len(users.lookups) != before {
		t.Fatalf("many %d len %d lookups %d", status, len(got.Revisions), len(users.lookups))
	}

	beforeConfig := line.configN
	status, raw = apiCall(t, srv, http.MethodGet, "/api/stations/saved/config/history/abc", true, nil)
	requireAPI(t, status, raw, http.StatusBadRequest, "invalid_request", "invalid request")
	status, raw = apiCall(t, srv, http.MethodGet, "/api/stations/saved/config/history/1.5", true, nil)
	requireAPI(t, status, raw, http.StatusBadRequest, "invalid_request", "invalid request")
	if line.configN != beforeConfig {
		t.Fatalf("non-integer called stations %d", line.configN)
	}
	status, raw = apiCall(t, srv, http.MethodGet, "/api/stations/saved/config/history/2", true, nil)
	if status != http.StatusOK || string(raw) != saved+"\n" {
		t.Fatalf("detail %d %s", status, raw)
	}
	for _, rev := range []string{"0", "-1", "99"} {
		status, raw = apiCall(t, srv, http.MethodGet, "/api/stations/saved/config/history/"+rev, true, nil)
		requireAPI(t, status, raw, http.StatusNotFound, "not_found", "revision not found")
	}
	status, raw = apiCall(t, srv, http.MethodGet, "/api/stations/missing/config/history/1", true, nil)
	requireAPI(t, status, raw, http.StatusNotFound, "not_found", "station not found")
	status, raw = apiCall(t, srv, http.MethodGet, "/api/stations/bad/config/history/1", true, nil)
	requireAPI(t, status, raw, http.StatusBadRequest, "invalid_request", "invalid request")

	brokenUsers := &fakeAccounts{user: users.user, usersErr: errors.New("lookup failed")}
	brokenLine := &fakeStations{historyFn: func(string) (json.RawMessage, error) { return json.RawMessage(list), nil }}
	broken := historyServer(t, brokenUsers, brokenLine)
	status, raw = apiCall(t, broken, http.MethodGet, "/api/stations/known/config/history", true, nil)
	requireAPI(t, status, raw, http.StatusInternalServerError, "internal", "internal error")
	if strings.Contains(string(raw), "revisions") || strings.Contains(string(raw), graceName) || len(brokenUsers.lookups) != 1 {
		t.Fatalf("partial %s lookups %v", raw, brokenUsers.lookups)
	}

	body := `{"guidelines":"A","revision":0}`
	status, raw = apiCall(t, srv, http.MethodPut, "/api/stations/saved/config", true, map[string]string{
		"Content-Type":     "application/json",
		"X-Requested-With": "assemble",
		"X-User-Id":        unknown,
	}, body)
	if status != http.StatusOK || line.putN != 1 || line.putUser != ada || string(line.putBody) != body || strings.Contains(string(raw), unknown) {
		t.Fatalf("put %d user %q body %s resp %s", status, line.putUser, line.putBody, raw)
	}
}

func historyServer(t *testing.T, users *fakeAccounts, line *fakeStations) *httptest.Server {
	t.Helper()
	h := httpapi.New(&fakeOIDC{}, users, line, &fakeBoard{}, auth.Cookies{
		SessionName: "assemble_session",
		TxnName:     "assemble_oidc",
		Secret:      []byte("0123456789abcdef0123456789abcdef"),
		Secure:      false,
	}, nil, nil)
	srv := httptest.NewServer(httpapi.Router(h))
	t.Cleanup(srv.Close)
	return srv
}

func apiCall(t *testing.T, srv *httptest.Server, method, path string, session bool, hdr map[string]string, body ...string) (int, []byte) {
	t.Helper()
	var rdr io.Reader
	if len(body) > 0 {
		rdr = strings.NewReader(body[0])
	}
	req, err := http.NewRequest(method, srv.URL+path, rdr)
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range hdr {
		req.Header.Set(key, value)
	}
	if session {
		req.AddCookie(&http.Cookie{Name: "assemble_session", Value: "sess"})
	}
	resp, err := http.DefaultClient.Do(req)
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

func requireAPI(t *testing.T, status int, raw []byte, want int, code, message string) {
	t.Helper()
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("status %d body %s", status, raw)
	}
	if status != want || body.Error.Code != code || body.Error.Message != message {
		t.Fatalf("status %d want %d body %s", status, want, raw)
	}
}

func stationErr(status int, code, message string) error {
	return &gwstations.APIError{Status: status, Code: code, Message: message}
}

func manyRevisions(droppedSaver string) string {
	var b strings.Builder
	b.WriteString(`{"revisions":[`)
	for i := 101; i >= 1; i-- {
		if i != 101 {
			b.WriteByte(',')
		}
		savedBy := "null"
		if i == 1 {
			savedBy = `"` + droppedSaver + `"`
		}
		fmt.Fprintf(&b, `{"revision":%d,"savedBy":%s,"savedAt":"2026-12-12T12:00:00Z","changed":[]}`, i, savedBy)
	}
	b.WriteString(`]}`)
	return b.String()
}
