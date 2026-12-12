package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Izmno/assemble/services/gateway/internal/accounts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/auth"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/board"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/httpapi"  // pragma: allowlist secret
)

func TestCreateItemReturnsTheItem(t *testing.T) {
	users := adaUser()
	items := &fakeBoard{}
	srv := httptest.NewServer(httpapi.Router(newItemsHandler(t, users, items, nil)))
	t.Cleanup(srv.Close)

	resp := doItem(t, srv.URL, http.MethodPost, "sess", true, `{
		"title": "  Rate-limit login  ",
		"description": "Too many tries on the login form.",
		"source": "  https://example.com/x  "
	}`)
	if resp.status != http.StatusCreated {
		t.Fatalf("status %d body %s", resp.status, resp.body)
	}
	var item itemJSON
	if err := json.Unmarshal(resp.body, &item); err != nil {
		t.Fatal(err)
	}
	if _, err := uuid.Parse(item.ID); err != nil {
		t.Fatalf("id %q", item.ID)
	}
	if item.Title != "Rate-limit login" || item.CreatedBy != "Ada Lovelace" {
		t.Fatalf("item %+v", item)
	}
	if item.Description == nil || *item.Description != "Too many tries on the login form." {
		t.Fatalf("description %#v", item.Description)
	}
	if item.Source == nil || *item.Source != "https://example.com/x" {
		t.Fatalf("source %#v", item.Source)
	}
	if _, err := time.Parse(time.RFC3339Nano, item.CreatedAt); err != nil {
		t.Fatalf("createdAt %q: %v", item.CreatedAt, err)
	}
	if len(items.userIDs) != 1 || items.userIDs[0] != "user-ada" {
		t.Fatalf("user ids %+v", items.userIDs)
	}

	listed := doItem(t, srv.URL, http.MethodGet, "sess", false, "")
	if listed.status != http.StatusOK || !strings.Contains(string(listed.body), `"Rate-limit login"`) {
		t.Fatalf("list %d %s", listed.status, listed.body)
	}
}

func TestCreateItemOptionalFieldsAreNull(t *testing.T) {
	srv := httptest.NewServer(httpapi.Router(newItemsHandler(t, adaUser(), &fakeBoard{}, nil)))
	t.Cleanup(srv.Close)
	bodies := []string{
		`{"title":"Dark mode for the board"}`,
		`{"title":"Dark mode for the board","description":null,"source":null}`,
		`{"title":"Dark mode for the board","description":"","source":""}`,
		`{"title":"Dark mode for the board","source":"   "}`,
	}
	for _, body := range bodies {
		resp := doItem(t, srv.URL, http.MethodPost, "sess", true, body)
		if resp.status != http.StatusCreated {
			t.Fatalf("body %s status %d %s", body, resp.status, resp.body)
		}
		var item itemJSON
		if err := json.Unmarshal(resp.body, &item); err != nil {
			t.Fatal(err)
		}
		if item.Description != nil || item.Source != nil {
			t.Fatalf("body %s item %+v", body, item)
		}
	}
}

func TestCreateItemValidationDoesNotStore(t *testing.T) {
	items := &fakeBoard{}
	srv := httptest.NewServer(httpapi.Router(newItemsHandler(t, adaUser(), items, nil)))
	t.Cleanup(srv.Close)
	before := doItem(t, srv.URL, http.MethodGet, "sess", false, "")

	longTitle := strings.Repeat("a", 201)
	longDesc := strings.Repeat("d", 5001)
	cases := []string{
		`{"title":"   "}`,
		`{"title":""}`,
		`{}`,
		`{"title":"` + longTitle + `"}`,
		`{"title":"Long","description":"` + longDesc + `"}`,
		`{"title":"Bad link","source":"javascript:alert(1)"}`,
		`{"title":"Bad link","source":"ftp://example.com"}`,
		`{"title":"Bad link","source":"example.com"}`,
		`{"title":"Bad link","source":"/relative"}`,
		`{"title":"X","priority":1}`,
		`[1,2]`,
		`not-json`,
		`{"title":1}`,
	}
	for _, body := range cases {
		resp := doItem(t, srv.URL, http.MethodPost, "sess", true, body)
		if resp.status != http.StatusBadRequest || !strings.Contains(string(resp.body), `"invalid_request"`) {
			t.Fatalf("body %s -> %d %s", body, resp.status, resp.body)
		}
	}
	if items.creates != 0 {
		t.Fatalf("creates %d", items.creates)
	}
	after := doItem(t, srv.URL, http.MethodGet, "sess", false, "")
	if string(after.body) != string(before.body) {
		t.Fatalf("list changed %s -> %s", before.body, after.body)
	}
}

func TestCreateItemAcceptsBoundaryLengthsAndLinks(t *testing.T) {
	items := &fakeBoard{}
	srv := httptest.NewServer(httpapi.Router(newItemsHandler(t, adaUser(), items, nil)))
	t.Cleanup(srv.Close)
	title := strings.Repeat("a", 200)
	desc := strings.Repeat("d", 5000)
	spaced := "  keep  "
	cases := []struct {
		body  string
		title string
	}{
		{`{"title":"` + title + `"}`, title},
		{`{"title":"Long","description":"` + desc + `"}`, "Long"},
		{`{"title":"Ok","source":"https://example.com/x"}`, "Ok"},
		{`{"title":"Ok","source":"http://example.com"}`, "Ok"},
		{`{"title":"Ok","description":"` + spaced + `"}`, "Ok"},
	}
	for _, tc := range cases {
		resp := doItem(t, srv.URL, http.MethodPost, "sess", true, tc.body)
		if resp.status != http.StatusCreated {
			t.Fatalf("%s -> %d %s", tc.body[:40], resp.status, resp.body)
		}
	}
	if items.creates != len(cases) {
		t.Fatalf("creates %d", items.creates)
	}
	last := items.items[len(items.items)-1]
	if last.Description == nil || *last.Description != spaced {
		t.Fatalf("description %#v", last.Description)
	}
}

func TestItemsAuthAndCSRF(t *testing.T) {
	items := &fakeBoard{}
	srv := httptest.NewServer(httpapi.Router(newItemsHandler(t, adaUser(), items, nil)))
	t.Cleanup(srv.Close)

	noSession := doItem(t, srv.URL, http.MethodGet, "", false, "")
	if noSession.status != http.StatusUnauthorized || !strings.Contains(string(noSession.body), `"unauthenticated"`) {
		t.Fatalf("get %d %s", noSession.status, noSession.body)
	}
	noHeader := doItem(t, srv.URL, http.MethodPost, "", false, `{"title":"X"}`)
	if noHeader.status != http.StatusForbidden || !strings.Contains(string(noHeader.body), `"forbidden"`) {
		t.Fatalf("no header %d %s", noHeader.status, noHeader.body)
	}
	signedInNoHeader := doItem(t, srv.URL, http.MethodPost, "sess", false, `{"title":"X"}`)
	if signedInNoHeader.status != http.StatusForbidden || !strings.Contains(string(signedInNoHeader.body), `"forbidden"`) {
		t.Fatalf("signed in without header %d %s", signedInNoHeader.status, signedInNoHeader.body)
	}
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/items", strings.NewReader(`{"title":"X"}`))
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
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(string(raw), `"forbidden"`) {
		t.Fatalf("wrong header %d %s", resp.StatusCode, raw)
	}
	withHeader := doItem(t, srv.URL, http.MethodPost, "", true, `{"title":"X"}`)
	if withHeader.status != http.StatusUnauthorized {
		t.Fatalf("csrf without session %d %s", withHeader.status, withHeader.body)
	}
	if items.creates != 0 {
		t.Fatalf("creates %d", items.creates)
	}
}

func TestListIsSharedNewestFirstAndCapped(t *testing.T) {
	users := &fakeAccounts{bySession: map[string]accounts.User{
		"sess-a": {ID: "user-a", Email: "a@example.com", DisplayName: "Ada Lovelace", CreatedAt: time.Now().UTC()},
		"sess-b": {ID: "user-b", Email: "b@example.com", DisplayName: "Grace Hopper", CreatedAt: time.Now().UTC()},
	}}
	items := &fakeBoard{names: map[string]string{"user-a": "Ada Lovelace", "user-b": "Grace Hopper"}}
	srv := httptest.NewServer(httpapi.Router(newItemsHandler(t, users, items, nil)))
	t.Cleanup(srv.Close)

	empty := doItem(t, srv.URL, http.MethodGet, "sess-b", false, "")
	if empty.status != http.StatusOK || !bytes.Contains(empty.body, []byte(`"items":[]`)) {
		t.Fatalf("empty %d %s", empty.status, empty.body)
	}
	if doItem(t, srv.URL, http.MethodPost, "sess-a", true, `{"title":"Rate-limit login"}`).status != http.StatusCreated {
		t.Fatal("create a")
	}
	if doItem(t, srv.URL, http.MethodPost, "sess-b", true, `{"title":"Dark mode for the board"}`).status != http.StatusCreated {
		t.Fatal("create b")
	}
	for i := 0; i < 199; i++ {
		if doItem(t, srv.URL, http.MethodPost, "sess-a", true, `{"title":"more"}`).status != http.StatusCreated {
			t.Fatal("create more")
		}
	}
	resp := doItem(t, srv.URL, http.MethodGet, "sess-b", false, "")
	var list struct {
		Items []itemJSON `json:"items"`
	}
	if err := json.Unmarshal(resp.body, &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 200 {
		t.Fatalf("len %d", len(list.Items))
	}
	if list.Items[0].Title != "more" || list.Items[0].CreatedBy != "Ada Lovelace" {
		t.Fatalf("newest %+v", list.Items[0])
	}
	var sawA, sawB, sawOldest bool
	for _, it := range list.Items {
		switch it.Title {
		case "Rate-limit login":
			sawOldest = true
		case "Dark mode for the board":
			sawB = true
			if it.CreatedBy != "Grace Hopper" {
				t.Fatalf("b %+v", it)
			}
		}
		if it.CreatedBy == "Ada Lovelace" {
			sawA = true
		}
	}
	if !sawA || !sawB || sawOldest {
		t.Fatalf("a %v b %v oldest %v", sawA, sawB, sawOldest)
	}
	items.names["user-a"] = "Ada King"
	again := doItem(t, srv.URL, http.MethodGet, "sess-b", false, "")
	if err := json.Unmarshal(again.body, &list); err != nil {
		t.Fatal(err)
	}
	if list.Items[0].CreatedBy != "Ada King" {
		t.Fatalf("renamed %+v", list.Items[0])
	}
}

func TestItemMethodsAreRejectedAndLogsOmitContents(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&buf, nil))
	items := &fakeBoard{}
	srv := httptest.NewServer(httpapi.Router(newItemsHandler(t, adaUser(), items, log)))
	t.Cleanup(srv.Close)
	const sentinel = "SENTINEL-title-value"
	for _, method := range []string{http.MethodPut, http.MethodPatch, http.MethodDelete} {
		resp := doItem(t, srv.URL, method, "sess", true, `{"title":"`+sentinel+`"}`)
		if resp.status != http.StatusMethodNotAllowed || !strings.Contains(string(resp.body), `"method_not_allowed"`) {
			t.Fatalf("%s %d %s", method, resp.status, resp.body)
		}
	}
	resp := doItem(t, srv.URL, http.MethodPost, "sess", true, `{"title":"`+sentinel+`"}`)
	if resp.status != http.StatusCreated {
		t.Fatalf("create %d %s", resp.status, resp.body)
	}
	items.fail = io.ErrClosedPipe
	failed := doItem(t, srv.URL, http.MethodGet, "sess", false, "")
	if failed.status != http.StatusInternalServerError {
		t.Fatalf("list %d %s", failed.status, failed.body)
	}
	if strings.Contains(buf.String(), sentinel) {
		t.Fatalf("log contains item text: %s", buf.String())
	}
}

func TestMeAndUnknownAPIStayTheSame(t *testing.T) {
	users := adaUser()
	srv := httptest.NewServer(httpapi.Router(newItemsHandler(t, users, &fakeBoard{}, nil)))
	t.Cleanup(srv.Close)
	resp := doItem(t, srv.URL, http.MethodGet, "sess", false, "")
	meReq, err := http.NewRequest(http.MethodGet, srv.URL+"/api/me", nil)
	if err != nil {
		t.Fatal(err)
	}
	meReq.AddCookie(&http.Cookie{Name: "assemble_session", Value: "sess"})
	meResp, err := http.DefaultClient.Do(meReq)
	if err != nil {
		t.Fatal(err)
	}
	defer meResp.Body.Close()
	var me struct {
		ID          string  `json:"id"`
		Email       string  `json:"email"`
		DisplayName string  `json:"displayName"`
		AvatarURL   *string `json:"avatarUrl"`
		CreatedAt   string  `json:"createdAt"`
	}
	if err := json.NewDecoder(meResp.Body).Decode(&me); err != nil {
		t.Fatal(err)
	}
	if meResp.StatusCode != http.StatusOK || me.ID != "user-ada" || me.Email != "ada@example.com" || me.DisplayName != "Ada Lovelace" || me.AvatarURL != nil || me.CreatedAt == "" {
		t.Fatalf("me %+v", me)
	}
	missing, err := http.Get(srv.URL + "/api/missing")
	if err != nil {
		t.Fatal(err)
	}
	defer missing.Body.Close()
	if missing.StatusCode != http.StatusNotFound {
		t.Fatalf("missing %d", missing.StatusCode)
	}
	_ = resp
}

func adaUser() *fakeAccounts {
	return &fakeAccounts{user: accounts.User{
		ID:          "user-ada",
		Email:       "ada@example.com",
		DisplayName: "Ada Lovelace",
		CreatedAt:   time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC),
	}}
}

func newItemsHandler(t *testing.T, users *fakeAccounts, items *fakeBoard, log *slog.Logger) *httpapi.Server {
	t.Helper()
	if items == nil {
		items = &fakeBoard{}
	}
	return httpapi.New(&fakeOIDC{}, users, &fakeStations{}, items, auth.Cookies{
		SessionName: "assemble_session",
		TxnName:     "assemble_oidc",
		Secret:      []byte("0123456789abcdef0123456789abcdef"),
		Secure:      false,
	}, nil, log)
}

type itemJSON struct {
	ID          string  `json:"id"`
	Title       string  `json:"title"`
	Description *string `json:"description"`
	Source      *string `json:"source"`
	CreatedBy   string  `json:"createdBy"`
	CreatedAt   string  `json:"createdAt"`
}

type httpResult struct {
	status int
	body   []byte
}

func doItem(t *testing.T, base, method, session string, csrf bool, body string) httpResult {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, base+"/api/items", reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if csrf {
		req.Header.Set("X-Requested-With", "assemble")
	}
	if session != "" {
		req.AddCookie(&http.Cookie{Name: "assemble_session", Value: session})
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
	return httpResult{status: resp.StatusCode, body: raw}
}

type fakeBoard struct {
	mu      sync.Mutex
	names   map[string]string
	userIDs []string
	items   []board.Item
	creates int
	fail    error
}

func (f *fakeBoard) Create(_ context.Context, in board.NewItem) (board.Item, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return board.Item{}, f.fail
	}
	f.creates++
	item := board.Item{
		ID:          uuid.NewString(),
		Title:       in.Title,
		Description: in.Description,
		Source:      in.Source,
		CreatedBy:   f.lookup(in.UserID),
		CreatedAt:   time.Now().UTC().Truncate(time.Second),
	}
	f.userIDs = append(f.userIDs, in.UserID)
	f.items = append(f.items, item)
	return item, nil
}

func (f *fakeBoard) ListAtStation(context.Context, string) ([]board.Item, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return nil, f.fail
	}
	return []board.Item{}, nil
}

func (f *fakeBoard) List(context.Context) ([]board.Item, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return nil, f.fail
	}
	out := make([]board.Item, 0, len(f.items))
	for i := len(f.items) - 1; i >= 0; i-- {
		item := f.items[i]
		item.CreatedBy = f.lookup(f.userIDs[i])
		out = append(out, item)
	}
	return out, nil
}

func (f *fakeBoard) lookup(id string) string {
	if f.names != nil {
		if name, ok := f.names[id]; ok {
			return name
		}
	}
	return "Ada Lovelace"
}

func (f *fakeBoard) Ready(context.Context) error { return nil }
