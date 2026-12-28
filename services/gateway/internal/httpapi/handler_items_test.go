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
	"strconv"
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
	if item.StationID != nil || !strings.Contains(string(resp.body), `"stationId":null`) || items.lastIn.StationID != nil || items.lastIn.UserID != "user-ada" {
		t.Fatalf("station %s forwarded %#v", resp.body, items.lastIn.StationID)
	}
	if item.Status != "in_progress" || item.StatusChangedAt != item.CreatedAt {
		t.Fatalf("placement %+v", item)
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
	longDesc := strings.Repeat("d", 50001)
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
		if strings.Contains(body, longDesc) && !strings.Contains(string(resp.body), "description must be at most 50000 characters") {
			t.Fatalf("description %d %s", resp.status, resp.body)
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
	desc := strings.Repeat("d", 50000)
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

func TestListItemsFiltersByStation(t *testing.T) {
	items := &fakeBoard{}
	srv := httptest.NewServer(httpapi.Router(newItemsHandler(t, adaUser(), items, nil)))
	t.Cleanup(srv.Close)

	station := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	other := "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	unknown := "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	inboxAt := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	stationAt := time.Date(2026, 12, 12, 1, 0, 0, 0, time.UTC)
	otherAt := time.Date(2026, 12, 12, 3, 0, 0, 0, time.UTC)
	items.add(board.Item{
		ID: "inbox-item", Title: "Inbox item", CreatedAt: inboxAt,
		Status: "in_progress", StatusChangedAt: inboxAt,
	})
	items.add(board.Item{
		ID: "at-station", Title: "At station", CreatedAt: stationAt,
		StationID: &station, Status: "awaiting_review",
		StatusChangedAt: time.Date(2026, 12, 12, 2, 0, 0, 0, time.UTC),
	})
	items.add(board.Item{
		ID: "at-other", Title: "At other", CreatedAt: otherAt,
		StationID: &other, Status: "done", StatusChangedAt: otherAt,
	})

	var list struct {
		Items []itemJSON `json:"items"`
	}
	all := doItem(t, srv.URL, http.MethodGet, "sess", false, "")
	if all.status != http.StatusOK {
		t.Fatalf("all %d %s", all.status, all.body)
	}
	if err := json.Unmarshal(all.body, &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 3 || list.Items[0].Title != "At other" || list.Items[1].Title != "At station" || list.Items[2].Title != "Inbox item" {
		t.Fatalf("order %+v", list.Items)
	}
	if list.Items[2].StationID != nil || list.Items[2].Status != "in_progress" || list.Items[2].StatusChangedAt != list.Items[2].CreatedAt {
		t.Fatalf("inbox item %+v", list.Items[2])
	}
	if len(items.filters) != 0 || items.lists != 1 {
		t.Fatalf("unfiltered filters %+v lists %d", items.filters, items.lists)
	}

	byStation := doItemQuery(t, srv.URL, http.MethodGet, "sess", "stationId="+station, false, "")
	if byStation.status != http.StatusOK {
		t.Fatalf("station %d %s", byStation.status, byStation.body)
	}
	if err := json.Unmarshal(byStation.body, &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 || list.Items[0].ID != "at-station" || list.Items[0].Status != "awaiting_review" || list.Items[0].StationID == nil || *list.Items[0].StationID != station {
		t.Fatalf("station %+v", list.Items)
	}

	inbox := doItemQuery(t, srv.URL, http.MethodGet, "sess", "stationId=inbox", false, "")
	if inbox.status != http.StatusOK || !strings.Contains(string(inbox.body), `"stationId":null`) {
		t.Fatalf("inbox %d %s", inbox.status, inbox.body)
	}
	if err := json.Unmarshal(inbox.body, &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 || list.Items[0].Title != "Inbox item" || list.Items[0].StationID != nil {
		t.Fatalf("inbox items %+v", list.Items)
	}

	missing := doItemQuery(t, srv.URL, http.MethodGet, "sess", "stationId="+unknown, false, "")
	if missing.status != http.StatusOK || strings.TrimSpace(string(missing.body)) != `{"items":[],"nextCursor":null}` {
		t.Fatalf("unknown %d %s", missing.status, missing.body)
	}

	for _, query := range []string{"stationId=nope", "stationId="} {
		resp := doItemQuery(t, srv.URL, http.MethodGet, "sess", query, false, "")
		if resp.status != http.StatusBadRequest || !strings.Contains(string(resp.body), `"invalid_request"`) || !strings.Contains(string(resp.body), "stationId must be a station id or inbox") {
			t.Fatalf("%s -> %d %s", query, resp.status, resp.body)
		}
	}
	want := []string{station, "inbox", unknown, "nope", ""}
	if strings.Join(items.filters, "\n") != strings.Join(want, "\n") {
		t.Fatalf("filters %#v", items.filters)
	}

	lists, filters := items.lists, len(items.filters)
	unauth := doItemQuery(t, srv.URL, http.MethodGet, "", "stationId=nope", false, "")
	if unauth.status != http.StatusUnauthorized || !strings.Contains(string(unauth.body), `"unauthenticated"`) {
		t.Fatalf("unauth %d %s", unauth.status, unauth.body)
	}
	if items.lists != lists || len(items.filters) != filters {
		t.Fatalf("board called lists %d filters %#v", items.lists, items.filters)
	}

	items.fail = io.ErrClosedPipe
	down := doItemQuery(t, srv.URL, http.MethodGet, "sess", "stationId=inbox", false, "")
	if down.status != http.StatusInternalServerError || !strings.Contains(string(down.body), `"internal"`) {
		t.Fatalf("down %d %s", down.status, down.body)
	}
	plain := doItem(t, srv.URL, http.MethodGet, "sess", false, "")
	if plain.status != http.StatusInternalServerError || !strings.Contains(string(plain.body), `"internal"`) {
		t.Fatalf("plain %d %s", plain.status, plain.body)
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
	ID              string  `json:"id"`
	Title           string  `json:"title"`
	Description     *string `json:"description"`
	Source          *string `json:"source"`
	CreatedBy       string  `json:"createdBy"`
	CreatedAt       string  `json:"createdAt"`
	StationID       *string `json:"stationId"`
	Status          string  `json:"status"`
	StatusChangedAt string  `json:"statusChangedAt"`
}

type httpResult struct {
	status int
	body   []byte
}

func doItem(t *testing.T, base, method, session string, csrf bool, body string) httpResult {
	t.Helper()
	return doItemQuery(t, base, method, session, "", csrf, body)
}

func doItemQuery(t *testing.T, base, method, session, rawQuery string, csrf bool, body string) httpResult {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	target := base + "/api/items"
	if rawQuery != "" {
		target += "?" + rawQuery
	}
	req, err := http.NewRequest(method, target, reader)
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
	mu           sync.Mutex
	names        map[string]string
	userIDs      []string
	items        []board.Item
	creates      int
	lists        int
	filters      []string
	fail         error
	submits      int
	submitItem   string
	submitIn     board.NewArtifact
	submitErr    error
	submitReply  *board.Artifact
	gets         int
	getItem      string
	getIDs       []string
	getByID      map[string]board.Item
	getErrBy     map[string]error
	getErr       error
	getReply     *board.Item
	artLists     int
	artListID    string
	artListErr   error
	artList      []board.ArtifactSummary
	artGets      int
	artGetID     string
	artVersion   int
	artStation   string
	artGetErr    error
	artReply     *board.Artifact
	msgLists     int
	msgListID    string
	msgStation   *string
	msgListErr   error
	msgList      []board.Message
	msgCreates   int
	msgItem      string
	msgIn        board.NewMessage
	msgErr       error
	msgReply     *board.Message
	reviews      int
	reviewID     string
	reviewIn     board.ReviewDecision
	reviewErr    error
	reviewReply  *board.Item
	inspects     int
	inspectItem  string
	inspectVer   int
	inspectIn    board.NewInspection
	inspectErr   error
	inspectReply *board.Artifact
	decPages     []board.DecisionPage
	decErr       error
	decFail      int
	decAt        int
	decIn        []decisionCall
	workN        int
	workRole     string
	workStation  string
	workUser     string
	workProject  string
	workAgent    *string
	workEntries  []board.WorkEntry
	workProjects []board.WorkProject
	workErr      error
	claimN       int
	claimItem    string
	claimRole    string
	claimUser    string
	claimAgent   *string
	claimReply   board.Claim
	claimErr     error
	releaseN     int
	releaseItem  string
	releaseUser  string
	releaseErr   error
	rejects      int
	rejectID     string
	rejectIn     board.ItemReject
	rejectErr    error
	rejectReply  *board.Item
	reopens      int
	reopenID     string
	reopenUser   string
	reopenErr    error
	reopenReply  *board.Item
	deletes      int
	deleteID     string
	deleteUser   string
	deleteErr    error
	edits        int
	editID       string
	editIn       board.ItemEdit
	editErr      error
	editReply    *board.Item
	propsN       int
	propsID      string
	propsIn      board.ItemProperties
	propsErr     error
	propsReply   *board.Item
	revGets      int
	revID        string
	revList      []board.ItemRevision
	revErr       error
	line         *[]string
	lastIn       board.NewItem
	pageQueries  []board.ItemQuery
	pageNext     *string
	pageErr      error
	pageFail     int
	pageAt       int
	linkCalls    []linkCall
	linkErr      error
	projects     map[string]string
}

type decisionCall struct {
	ItemID   string
	Decision string
	Since    time.Time
	Cursor   *string
}

func (f *fakeBoard) Create(_ context.Context, in board.NewItem) (board.Item, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastIn = rememberNew(in)
	if f.fail != nil {
		return board.Item{}, f.fail
	}
	station := in.StationID
	if f.line != nil && in.StationID != nil {
		id, ok := f.lineStation(*in.StationID)
		if !ok {
			return board.Item{}, &board.APIError{
				Status:  http.StatusBadRequest,
				Code:    "invalid_request",
				Message: "stationId must be a station on the line",
			}
		}
		station = &id
	}
	f.creates++
	now := time.Now().UTC().Truncate(time.Second)
	item := board.Item{
		ID:              uuid.NewString(),
		Title:           in.Title,
		Description:     in.Description,
		Source:          in.Source,
		CreatedBy:       f.lookup(in.UserID),
		CreatedAt:       now,
		Status:          "in_progress",
		StatusChangedAt: now,
	}
	if station != nil {
		id := *station
		item.StationID = &id
	}
	project, err := f.projectFor(in.ProjectID)
	if err != nil {
		return board.Item{}, err
	}
	item.Project = project
	f.userIDs = append(f.userIDs, in.UserID)
	f.items = append(f.items, item)
	return item, nil
}

func rememberNew(in board.NewItem) board.NewItem {
	out := in
	if in.StationID != nil {
		id := *in.StationID
		out.StationID = &id
	}
	if in.ProjectID != nil {
		id := *in.ProjectID
		out.ProjectID = &id
	}
	return out
}

func (f *fakeBoard) lineStation(raw string) (string, bool) {
	if f.line == nil {
		return "", false
	}
	for _, id := range *f.line {
		if strings.EqualFold(id, raw) {
			return id, true
		}
	}
	return "", false
}

func (f *fakeBoard) itemIndex(id string) (int, bool) {
	for i := range f.items {
		if f.items[i].ID == id {
			return i, true
		}
	}
	return 0, false
}

func (f *fakeBoard) add(item board.Item) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items = append(f.items, item)
	f.userIDs = append(f.userIDs, "user-ada")
}

func (f *fakeBoard) ListAtStation(_ context.Context, stationID string) ([]board.Item, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.filters = append(f.filters, stationID)
	if f.fail != nil {
		return nil, f.fail
	}
	if stationID != "inbox" && !canonicalStationID(stationID) {
		return nil, &board.APIError{
			Status:  http.StatusBadRequest,
			Code:    "invalid_request",
			Message: "stationId must be a station id or inbox",
		}
	}
	out := make([]board.Item, 0)
	for i := len(f.items) - 1; i >= 0; i-- {
		item := f.items[i]
		item.CreatedBy = f.lookup(f.userIDs[i])
		if stationID == "inbox" {
			if item.StationID != nil {
				continue
			}
		} else if item.StationID == nil || *item.StationID != stationID {
			continue
		}
		out = append(out, item)
	}
	return out, nil
}

func canonicalStationID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if s[i] != '-' {
				return false
			}
			continue
		}
		if (s[i] < '0' || s[i] > '9') && (s[i] < 'a' || s[i] > 'f') && (s[i] < 'A' || s[i] > 'F') {
			return false
		}
	}
	return true
}

func (f *fakeBoard) newestLocked() []board.Item {
	out := make([]board.Item, 0, len(f.items))
	for i := len(f.items) - 1; i >= 0; i-- {
		item := f.items[i]
		if i < len(f.userIDs) {
			item.CreatedBy = f.lookup(f.userIDs[i])
		}
		out = append(out, item)
	}
	return out
}

func (f *fakeBoard) List(context.Context) ([]board.Item, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lists++
	if f.fail != nil {
		return nil, f.fail
	}
	out := f.newestLocked()
	if len(out) > 200 {
		out = out[:200]
	}
	return out, nil
}

// ListPage records the query. Without a station it lists every item,
// otherwise it filters as ListAtStation does. A numeric limit pages the
// matching items unless pageNext is set.
func (f *fakeBoard) ListPage(ctx context.Context, in board.ItemQuery) (board.ItemPage, error) {
	f.mu.Lock()
	f.pageQueries = append(f.pageQueries, in)
	f.pageAt++
	n := f.pageAt
	next, failure, failAt := f.pageNext, f.pageErr, f.pageFail
	f.mu.Unlock()
	if failure != nil && (failAt == 0 || failAt == n) {
		return board.ItemPage{}, failure
	}
	var (
		list []board.Item
		err  error
	)
	if in.StationID != nil {
		list, err = f.ListAtStation(ctx, *in.StationID)
	} else if in.Limit == nil {
		list, err = f.List(ctx)
	} else {
		f.mu.Lock()
		if f.fail != nil {
			err = f.fail
		} else {
			list = f.newestLocked()
		}
		f.mu.Unlock()
	}
	if err != nil {
		return board.ItemPage{}, err
	}
	list, err = f.filterProject(list, in.ProjectID)
	if err != nil {
		return board.ItemPage{}, err
	}
	if next != nil || in.Limit == nil {
		return board.ItemPage{Items: list, NextCursor: next}, nil
	}
	limit, limitOK := pageLimit(*in.Limit)
	if !limitOK {
		return board.ItemPage{Items: list, NextCursor: next}, nil
	}
	offset := 0
	if in.Cursor != nil {
		parsed, cursorOK := pageOffset(*in.Cursor, len(list))
		if !cursorOK {
			return board.ItemPage{}, errors.New("invalid cursor")
		}
		offset = parsed
	}
	end := offset + limit
	if end > len(list) {
		end = len(list)
	}
	page := board.ItemPage{Items: list[offset:end]}
	if end < len(list) {
		cursor := strconv.Itoa(end)
		page.NextCursor = &cursor
	}
	return page, nil
}

func pageLimit(raw string) (int, bool) {
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return 0, false
	}
	return n, true
}

func pageOffset(raw string, n int) (int, bool) {
	offset, err := strconv.Atoi(raw)
	if err != nil || offset < 0 || offset > n {
		return 0, false
	}
	return offset, true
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

func (f *fakeBoard) SubmitArtifact(_ context.Context, itemID string, in board.NewArtifact) (board.Artifact, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.submits++
	f.submitItem = itemID
	f.submitIn = in
	if f.submitErr != nil {
		return board.Artifact{}, f.submitErr
	}
	if f.line != nil {
		if i, ok := f.itemIndex(itemID); ok && f.items[i].StationID == nil {
			if len(*f.line) == 0 {
				return board.Artifact{}, &board.APIError{Status: http.StatusConflict, Code: "no_stations", Message: "the line has no stations"}
			}
			first := (*f.line)[0]
			f.items[i].StationID = &first
			f.items[i].Status = "awaiting_review"
			return board.Artifact{
				Version: 1, StationID: first, Type: "text", Status: "current",
				Content: in.Content, Note: in.Note, CreatedBy: f.lookup(in.UserID),
				CreatedAt:   time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC),
				Inspections: []board.Inspection{},
			}, nil
		}
	}
	if f.submitReply != nil {
		return *f.submitReply, nil
	}
	typ := "text"
	if in.Type != nil {
		typ = *in.Type
	}
	return board.Artifact{
		Version:     1,
		StationID:   "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
		Type:        typ,
		Status:      "current",
		Content:     in.Content,
		Note:        in.Note,
		CreatedBy:   f.lookup(in.UserID),
		CreatedAt:   time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC),
		Inspections: []board.Inspection{},
	}, nil
}

func (f *fakeBoard) GetItem(_ context.Context, itemID string) (board.Item, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gets++
	f.getItem = itemID
	f.getIDs = append(f.getIDs, itemID)
	if f.getErr != nil {
		return board.Item{}, f.getErr
	}
	if err, ok := f.getErrBy[itemID]; ok {
		return board.Item{}, err
	}
	if item, ok := f.getByID[itemID]; ok {
		return item, nil
	}
	if f.getReply != nil {
		return *f.getReply, nil
	}
	if i, ok := f.itemIndex(itemID); ok {
		return f.items[i], nil
	}
	return board.Item{ID: itemID, Title: "Item", CreatedBy: "Ada Lovelace", Status: "in_progress"}, nil
}

func (f *fakeBoard) ListArtifacts(_ context.Context, itemID string) ([]board.ArtifactSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.artLists++
	f.artListID = itemID
	if f.artListErr != nil {
		return nil, f.artListErr
	}
	if f.artList == nil {
		return []board.ArtifactSummary{}, nil
	}
	out := make([]board.ArtifactSummary, len(f.artList))
	copy(out, f.artList)
	return out, nil
}

func (f *fakeBoard) GetArtifact(_ context.Context, itemID string, version int, stationID string) (board.Artifact, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.artGets++
	f.artGetID = itemID
	f.artVersion = version
	f.artStation = stationID
	if f.artGetErr != nil {
		return board.Artifact{}, f.artGetErr
	}
	if f.artReply != nil {
		return *f.artReply, nil
	}
	return board.Artifact{
		Version: version, StationID: stationID, Type: "text", Status: "current",
		Content: "body", CreatedBy: "Ada Lovelace",
		CreatedAt:   time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC),
		Inspections: []board.Inspection{},
	}, nil
}

func (f *fakeBoard) ListMessages(_ context.Context, itemID string, stationID *string) ([]board.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.msgLists++
	f.msgListID = itemID
	f.msgStation = nil
	if stationID != nil {
		copied := *stationID
		f.msgStation = &copied
	}
	if f.msgListErr != nil {
		return nil, f.msgListErr
	}
	if f.msgList == nil {
		return []board.Message{}, nil
	}
	out := make([]board.Message, len(f.msgList))
	copy(out, f.msgList)
	return out, nil
}

func (f *fakeBoard) CreateMessage(_ context.Context, itemID string, in board.NewMessage) (board.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.msgCreates++
	f.msgItem = itemID
	f.msgIn = in
	if f.msgErr != nil {
		return board.Message{}, f.msgErr
	}
	if f.msgReply != nil {
		return *f.msgReply, nil
	}
	station := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	return board.Message{
		ID: "44444444-4444-4444-8444-444444444444", StationID: &station,
		Kind: in.Kind, Role: in.Role, Author: f.lookup(in.CreatedBy), Body: in.Body,
		ReplyTo: in.ReplyTo, CreatedAt: time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC),
	}, nil
}

func (f *fakeBoard) ReviewItem(_ context.Context, itemID string, in board.ReviewDecision) (board.Item, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reviews++
	f.reviewID = itemID
	f.reviewIn = in
	if in.Comment != nil {
		copied := *in.Comment
		f.reviewIn.Comment = &copied
	}
	if f.reviewErr != nil {
		return board.Item{}, f.reviewErr
	}
	if f.reviewReply != nil {
		return *f.reviewReply, nil
	}
	status := "in_progress"
	if in.Decision == "request_changes" {
		status = "changes_requested"
	}
	station := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	when := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
	return board.Item{
		ID: itemID, Title: "Rate limit", CreatedBy: f.lookup(in.UserID),
		CreatedAt: when, StationID: &station, Status: status, StatusChangedAt: when,
	}, nil
}

func (f *fakeBoard) RecordInspection(_ context.Context, itemID string, version int, in board.NewInspection) (board.Artifact, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inspects++
	f.inspectItem = itemID
	f.inspectVer = version
	f.inspectIn = in
	if f.inspectErr != nil {
		return board.Artifact{}, f.inspectErr
	}
	if f.inspectReply != nil {
		return *f.inspectReply, nil
	}
	return board.Artifact{
		Version: version, StationID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
		Type: "text", Status: "current", Content: "body", CreatedBy: "Ada Lovelace",
		CreatedAt:   time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC),
		Inspections: []board.Inspection{},
	}, nil
}

func (f *fakeBoard) ListDecisions(_ context.Context, decision string, since time.Time, cursor *string) (board.DecisionPage, error) {
	return f.decisionPage(decisionCall{Decision: decision, Since: since}, cursor)
}

func (f *fakeBoard) ListItemDecisions(_ context.Context, itemID string, cursor *string) (board.DecisionPage, error) {
	return f.decisionPage(decisionCall{ItemID: itemID}, cursor)
}

func (f *fakeBoard) decisionPage(call decisionCall, cursor *string) (board.DecisionPage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if cursor != nil {
		copied := *cursor
		call.Cursor = &copied
	}
	f.decIn = append(f.decIn, call)
	n := len(f.decIn)
	if n > 8 {
		return board.DecisionPage{}, errors.New("too many decision pages")
	}
	if f.decErr != nil && (f.decFail == 0 || f.decFail == n) {
		return board.DecisionPage{}, f.decErr
	}
	if f.decAt >= len(f.decPages) {
		return board.DecisionPage{Decisions: []board.Decision{}}, nil
	}
	page := f.decPages[f.decAt]
	f.decAt++
	if page.Decisions == nil {
		page.Decisions = []board.Decision{}
	}
	return page, nil
}

func (f *fakeBoard) ListWork(_ context.Context, role, stationID, userID, projectID string, agent *string) (board.WorkList, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.workN++
	f.workRole, f.workStation, f.workUser, f.workProject = role, stationID, userID, projectID
	f.workAgent = nil
	if agent != nil {
		copied := *agent
		f.workAgent = &copied
	}
	if f.workErr != nil {
		return board.WorkList{}, f.workErr
	}
	work := []board.WorkEntry{}
	if f.workEntries != nil {
		work = make([]board.WorkEntry, len(f.workEntries))
		copy(work, f.workEntries)
	}
	projects := []board.WorkProject{}
	if f.workProjects != nil {
		projects = make([]board.WorkProject, len(f.workProjects))
		copy(projects, f.workProjects)
	}
	return board.WorkList{Work: work, Projects: projects}, nil
}

func (f *fakeBoard) ClaimWork(_ context.Context, itemID, role, userID string, agent *string) (board.Claim, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.claimN++
	f.claimItem, f.claimRole, f.claimUser, f.claimAgent = itemID, role, userID, agent
	if f.line != nil && role == "builder" {
		if i, ok := f.itemIndex(itemID); ok && f.items[i].StationID == nil {
			if len(*f.line) == 0 {
				return board.Claim{}, &board.APIError{Status: http.StatusConflict, Code: "no_stations", Message: "the line has no stations"}
			}
			return board.Claim{By: f.lookup(userID), Role: "builder", ExpiresAt: time.Date(2026, 12, 15, 12, 30, 0, 0, time.UTC)}, nil
		}
	}
	if f.claimErr != nil {
		return board.Claim{}, f.claimErr
	}
	return f.claimReply, nil
}

func (f *fakeBoard) ReleaseWork(_ context.Context, itemID, userID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.releaseN++
	f.releaseItem, f.releaseUser = itemID, userID
	return f.releaseErr
}

func (f *fakeBoard) RejectItem(_ context.Context, itemID string, in board.ItemReject) (board.Item, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rejects++
	f.rejectID = itemID
	f.rejectIn = in
	if f.rejectErr != nil {
		return board.Item{}, f.rejectErr
	}
	if f.rejectReply != nil {
		return *f.rejectReply, nil
	}
	when := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	return board.Item{
		ID: itemID, Title: "Rate limit", CreatedBy: f.lookup(in.UserID),
		CreatedAt: when, Status: "rejected", StatusChangedAt: when, RejectedAt: &when,
	}, nil
}

func (f *fakeBoard) ReopenItem(_ context.Context, itemID, userID string) (board.Item, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reopens++
	f.reopenID = itemID
	f.reopenUser = userID
	if f.reopenErr != nil {
		return board.Item{}, f.reopenErr
	}
	if f.reopenReply != nil {
		return *f.reopenReply, nil
	}
	when := time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC)
	return board.Item{
		ID: itemID, Title: "Rate limit", CreatedBy: f.lookup(userID),
		CreatedAt: when, Status: "changes_requested", StatusChangedAt: when,
	}, nil
}

func (f *fakeBoard) DeleteItem(_ context.Context, itemID, userID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deletes++
	f.deleteID = itemID
	f.deleteUser = userID
	return f.deleteErr
}

func (f *fakeBoard) UpdateItem(_ context.Context, itemID string, in board.ItemEdit) (board.Item, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.edits++
	f.editID = itemID
	f.editIn = in
	if f.editErr != nil {
		return board.Item{}, f.editErr
	}
	if f.editReply != nil {
		return *f.editReply, nil
	}
	title := "Rate limit"
	if in.HasTitle && in.Title != nil {
		title = *in.Title
	}
	var description, source *string
	if in.HasDescription {
		description = in.Description
	}
	if in.HasSource {
		source = in.Source
	}
	when := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	item := board.Item{
		ID: itemID, Title: title, Description: description, Source: source,
		CreatedBy: f.lookup(in.UserID), CreatedAt: when,
		Status: "in_progress", StatusChangedAt: when, Revision: in.Revision + 1,
	}
	if i, ok := f.itemIndex(itemID); ok {
		item.Project = f.items[i].Project
		if in.HasTitle && in.Title != nil {
			item.Title = *in.Title
		} else {
			item.Title = f.items[i].Title
		}
	}
	if in.HasProjectID {
		project, err := f.projectFor(in.ProjectID)
		if err != nil {
			return board.Item{}, err
		}
		item.Project = project
		if i, ok := f.itemIndex(itemID); ok {
			f.items[i].Project = project
		}
	}
	return item, nil
}

func (f *fakeBoard) projectFor(projectID *string) (*board.ItemProject, error) {
	if projectID == nil {
		return nil, nil
	}
	if !canonicalStationID(*projectID) {
		return nil, &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "projectId must name a stored project"}
	}
	id := strings.ToLower(*projectID)
	name, ok := f.projects[id]
	if !ok {
		name, ok = f.projects[*projectID]
	}
	if !ok {
		return nil, &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "projectId must name a stored project"}
	}
	return &board.ItemProject{ID: id, Name: name}, nil
}

func (f *fakeBoard) filterProject(list []board.Item, projectID *string) ([]board.Item, error) {
	if projectID == nil {
		return list, nil
	}
	if *projectID != "none" && !canonicalStationID(*projectID) {
		return nil, &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "projectId must be a project id or none"}
	}
	out := make([]board.Item, 0, len(list))
	want := strings.ToLower(*projectID)
	for _, item := range list {
		if *projectID == "none" {
			if item.Project == nil {
				out = append(out, item)
			}
			continue
		}
		if item.Project != nil && strings.EqualFold(item.Project.ID, want) {
			out = append(out, item)
		}
	}
	return out, nil
}

func (f *fakeBoard) SetProperties(_ context.Context, itemID string, in board.ItemProperties) (board.Item, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.propsN++
	f.propsID = itemID
	f.propsIn = in
	if f.propsErr != nil {
		return board.Item{}, f.propsErr
	}
	if f.propsReply != nil {
		return *f.propsReply, nil
	}
	when := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	return board.Item{
		ID: itemID, Number: 22, Title: "Web", CreatedBy: f.lookup(in.UserID), CreatedAt: when,
		Status: "in_progress", StatusChangedAt: when, Revision: 1, Properties: in.Properties,
	}, nil
}

func (f *fakeBoard) ListItemRevisions(_ context.Context, itemID string) ([]board.ItemRevision, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.revGets++
	f.revID = itemID
	if f.revErr != nil {
		return nil, f.revErr
	}
	out := make([]board.ItemRevision, len(f.revList))
	copy(out, f.revList)
	return out, nil
}
