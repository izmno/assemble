package httpapi_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/item"                        // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/httpapi" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"   // pragma: allowlist secret
)

func TestCreateAndListItem(t *testing.T) {
	store := newAPIStore()
	store.users["user-ada"] = "Ada Lovelace"
	h := httpapi.Router(httpapi.New(items.New(store, store), nil, nil, nil, nil, nil, nil))
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)

	resp, err := http.Post(srv.URL+"/v1/items", "application/json", strings.NewReader(`{
		"userId":"user-ada",
		"title":"  Rate-limit login  ",
		"description":"Too many tries on the login form.",
		"source":"https://example.com/x"
	}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status %d %s", resp.StatusCode, raw)
	}
	var created struct {
		ID              string    `json:"id"`
		Title           string    `json:"title"`
		Description     *string   `json:"description"`
		Source          *string   `json:"source"`
		CreatedBy       string    `json:"createdBy"`
		CreatedAt       time.Time `json:"createdAt"`
		StationID       *string   `json:"stationId"`
		Status          string    `json:"status"`
		StatusChangedAt time.Time `json:"statusChangedAt"`
	}
	if err := json.Unmarshal(raw, &created); err != nil {
		t.Fatal(err)
	}
	if created.Title != "Rate-limit login" || created.CreatedBy != "Ada Lovelace" {
		t.Fatalf("%+v", created)
	}
	if created.Description == nil || created.Source == nil || *created.Source != "https://example.com/x" {
		t.Fatalf("%+v", created)
	}
	if created.StationID != nil || !strings.Contains(string(raw), `"stationId":null`) {
		t.Fatalf("station %s", raw)
	}
	if created.Status != "in_progress" || !created.StatusChangedAt.Equal(created.CreatedAt) || !strings.Contains(string(raw), `"revision":1`) {
		t.Fatalf("status %+v %s", created, raw)
	}

	store.users["user-ada"] = "Ada King"
	listed, err := http.Get(srv.URL + "/v1/items")
	if err != nil {
		t.Fatal(err)
	}
	defer listed.Body.Close()
	var body struct {
		Items []struct {
			Title     string `json:"title"`
			CreatedBy string `json:"createdBy"`
		} `json:"items"`
	}
	if err := json.NewDecoder(listed.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if listed.StatusCode != http.StatusOK || len(body.Items) != 1 || body.Items[0].CreatedBy != "Ada King" {
		t.Fatalf("%d %+v", listed.StatusCode, body.Items)
	}
}

func TestCreateItemRejectsBadJSONAndTitle(t *testing.T) {
	store := newAPIStore()
	store.users["user-ada"] = "Ada"
	srv := httptest.NewServer(httpapi.Router(httpapi.New(items.New(store, store), nil, nil, nil, nil, nil, nil)))
	t.Cleanup(srv.Close)
	for _, body := range []string{`not-json`, `{"title":"X","extra":1}`, `{"userId":"user-ada","title":"   "}`} {
		resp, err := http.Post(srv.URL+"/v1/items", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(raw), `"invalid_request"`) {
			t.Fatalf("%s -> %d %s", body, resp.StatusCode, raw)
		}
	}
	listed, err := http.Get(srv.URL + "/v1/items")
	if err != nil {
		t.Fatal(err)
	}
	defer listed.Body.Close()
	raw, _ := io.ReadAll(listed.Body)
	if !strings.Contains(string(raw), `"items":[]`) {
		t.Fatalf("list %s", raw)
	}
}

func TestCreateItemUnknownUser(t *testing.T) {
	srv := httptest.NewServer(httpapi.Router(httpapi.New(items.New(newAPIStore(), newAPIStore()), nil, nil, nil, nil, nil, nil)))
	t.Cleanup(srv.Close)
	resp, err := http.Post(srv.URL+"/v1/items", "application/json", strings.NewReader(`{"userId":"missing","title":"Hello"}`))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(raw), "unknown user") {
		t.Fatalf("%d %s", resp.StatusCode, raw)
	}
}

func TestEmptyListAndMethodNotAllowed(t *testing.T) {
	srv := httptest.NewServer(httpapi.Router(httpapi.New(items.New(newAPIStore(), newAPIStore()), nil, nil, nil, nil, nil, nil)))
	t.Cleanup(srv.Close)
	resp, err := http.Get(srv.URL + "/v1/items")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"items":[]`) {
		t.Fatalf("%d %s", resp.StatusCode, raw)
	}
	req, err := http.NewRequest(http.MethodDelete, srv.URL+"/v1/items", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed || !strings.Contains(string(raw), `"method_not_allowed"`) {
		t.Fatalf("%d %s", resp.StatusCode, raw)
	}
}

// apiStore is both the item store and the accounts directory.
type apiStore struct {
	mu       sync.Mutex
	users    map[string]string
	rows     []items.Record
	seq      int64
	revs     []apiRevision
	prior    map[string]string
	history  map[string]bool
	userErr  error
	getErr   error
	projects map[string]string
}

type apiRevision struct {
	itemID string
	row    items.StoredRevision
}

func newAPIStore() *apiStore {
	return &apiStore{users: map[string]string{}, projects: map[string]string{}}
}

func (s *apiStore) fillProject(rec items.Record) items.Record {
	rec.Project = nil
	if rec.ProjectID == nil {
		return rec
	}
	if name, ok := s.projects[*rec.ProjectID]; ok {
		rec.Project = &items.ProjectRef{ID: *rec.ProjectID, Name: name}
	}
	return rec
}

func (s *apiStore) LookupProject(_ context.Context, id string) (items.ProjectRef, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	name, ok := s.projects[id]
	if !ok {
		return items.ProjectRef{}, false, nil
	}
	return items.ProjectRef{ID: id, Name: name}, true, nil
}

func (s *apiStore) Insert(_ context.Context, rec items.Record) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if rec.ProjectID != nil {
		if _, ok := s.projects[*rec.ProjectID]; !ok {
			return 0, &item.Invalid{Message: "projectId must name a stored project"}
		}
	}
	s.seq++
	rec.Number = s.seq
	s.rows = append(s.rows, rec)
	return s.seq, nil
}

func (s *apiStore) Get(_ context.Context, id string) (items.Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.getErr != nil {
		return items.Record{}, s.getErr
	}
	for i := len(s.rows) - 1; i >= 0; i-- {
		if s.rows[i].ID == id {
			return s.fillProject(s.rows[i]), nil
		}
	}
	return items.Record{}, items.ErrItemNotFound
}

func (s *apiStore) GetByNumber(_ context.Context, number int64) (items.Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.rows {
		if s.rows[i].Number == number {
			return s.fillProject(s.rows[i]), nil
		}
	}
	return items.Record{}, items.ErrItemNotFound
}

func (s *apiStore) UpdateText(_ context.Context, id string, expect int, editor string, at time.Time, apply func(items.Record) (items.EditResult, error)) (items.Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i := range s.rows {
		if s.rows[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return items.Record{}, items.ErrItemNotFound
	}
	cur := s.fillProject(s.rows[idx])
	if cur.Revision != expect {
		return items.Record{}, items.ErrStaleRevision
	}
	next, err := apply(cur)
	if err != nil {
		return items.Record{}, err
	}
	projectID := cur.ProjectID
	projectChanged := false
	if next.HasProject {
		if next.ProjectID != nil {
			if _, ok := s.projects[*next.ProjectID]; !ok {
				return items.Record{}, &item.Invalid{Message: "projectId must name a stored project"}
			}
		}
		projectChanged = !sameAPIProject(cur.ProjectID, next.ProjectID)
		projectID = next.ProjectID
	}
	if !next.TextChanged && !projectChanged {
		return cur, nil
	}
	if next.TextChanged {
		s.revs = append(s.revs, apiRevision{itemID: id, row: items.StoredRevision{
			Revision: cur.Revision, Title: cur.Title, Description: cur.Description, Source: cur.Source,
			UserID: editor, EditedAt: at.UTC(),
		}})
		cur.Title = next.Text.Title
		cur.Description = next.Text.Description
		cur.Source = next.Text.Source
		cur.Revision++
	}
	if projectChanged {
		cur.ProjectID = projectID
	}
	cur.Project = nil
	s.rows[idx] = cur
	return s.fillProject(cur), nil
}

func sameAPIProject(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func (s *apiStore) ListRevisions(_ context.Context, id string) ([]items.StoredRevision, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	found := false
	for i := range s.rows {
		if s.rows[i].ID == id {
			found = true
			break
		}
	}
	if !found {
		return nil, items.ErrItemNotFound
	}
	out := make([]items.StoredRevision, 0)
	for i := len(s.revs) - 1; i >= 0; i-- {
		if s.revs[i].itemID == id {
			out = append(out, s.revs[i].row)
		}
	}
	return out, nil
}

func (s *apiStore) List(_ context.Context, sel items.Selection) ([]items.Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]items.Record, 0, len(s.rows))
	for i := len(s.rows) - 1; i >= 0; i-- {
		if matchAPI(s.rows[i], sel) {
			out = append(out, s.fillProject(s.rows[i]))
			if sel.Limit > 0 && len(out) == sel.Limit {
				break
			}
		}
	}
	return out, nil
}

func matchAPI(rec items.Record, sel items.Selection) bool {
	if sel.Inbox {
		if rec.StationID != nil {
			return false
		}
	} else if sel.StationID != "" && (rec.StationID == nil || *rec.StationID != sel.StationID) {
		return false
	}
	if !listedStatus(rec.Status, sel.Statuses) || !listedText(rec.Title, rec.Description, rec.Number, sel) {
		return false
	}
	if !listedProject(rec, sel) {
		return false
	}
	if sel.BeforeAt.IsZero() {
		return true
	}
	at := rec.CreatedAt.UTC().Truncate(time.Microsecond)
	bound := sel.BeforeAt.UTC().Truncate(time.Microsecond)
	return at.Before(bound) || (at.Equal(bound) && uint64(rec.Number) < sel.BeforeSeq)
}

func listedProject(rec items.Record, sel items.Selection) bool {
	if sel.ProjectNone {
		return rec.ProjectID == nil
	}
	if sel.ProjectID == "" {
		return true
	}
	return rec.ProjectID != nil && strings.EqualFold(*rec.ProjectID, sel.ProjectID)
}

func listedStatus(status string, want []string) bool {
	if len(want) == 0 {
		return true
	}
	for _, s := range want {
		if s == status {
			return true
		}
	}
	return false
}

func listedText(title string, description *string, number int64, sel items.Selection) bool {
	if sel.Text == "" {
		return true
	}
	needle := strings.ToLower(sel.Text)
	if strings.Contains(strings.ToLower(title), needle) {
		return true
	}
	if description != nil && strings.Contains(strings.ToLower(*description), needle) {
		return true
	}
	return sel.MatchNumber && number == sel.Number
}

func (s *apiStore) DisplayNames(_ context.Context, ids []string) (map[string]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.userErr != nil {
		return nil, s.userErr
	}
	out := map[string]string{}
	for _, id := range ids {
		if name, ok := s.users[id]; ok {
			out[id] = name
		}
	}
	return out, nil
}

var (
	_ items.Store = (*apiStore)(nil)
	_ items.Users = (*apiStore)(nil)
)

func TestReadyWithoutDB(t *testing.T) {
	srv := httptest.NewServer(httpapi.Router(httpapi.New(items.New(newAPIStore(), newAPIStore()), nil, nil, nil, nil, func() bool { return true }, nil)))
	t.Cleanup(srv.Close)
	resp, err := http.Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health %d", resp.StatusCode)
	}
	resp, err = http.Get(srv.URL + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("ready %d", resp.StatusCode)
	}
}

func TestDescriptionIsNotTrimmed(t *testing.T) {
	store := newAPIStore()
	store.users["user-ada"] = "Ada"
	svc := items.New(store, store)
	desc := "  keep  "
	got, err := svc.Create(context.Background(), "user-ada", item.Input{Title: "T", Description: &desc})
	if err != nil {
		t.Fatal(err)
	}
	if got.Description == nil || *got.Description != desc {
		t.Fatalf("%#v", got.Description)
	}
	if got.CreatedAt.Location() != time.UTC {
		t.Fatal(got.CreatedAt.Location())
	}
}

func TestListStationFilter(t *testing.T) {
	store := newAPIStore()
	store.users["user-ada"] = "Ada"
	srv := httptest.NewServer(httpapi.Router(httpapi.New(items.New(store, store), nil, nil, nil, nil, nil, nil)))
	t.Cleanup(srv.Close)
	for _, title := range []string{"inbox", "placed"} {
		resp, err := http.Post(srv.URL+"/v1/items", "application/json", strings.NewReader(`{"userId":"user-ada","title":"`+title+`"}`))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("create %s %d", title, resp.StatusCode)
		}
	}
	station := "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"
	store.mu.Lock()
	store.rows[1].StationID = &station
	store.mu.Unlock()

	inbox := getItems(t, srv.URL+"/v1/items?stationId=inbox")
	if inbox.Status != http.StatusOK || len(inbox.Items) != 1 || inbox.Items[0].Title != "inbox" || inbox.Items[0].StationID != nil {
		t.Fatalf("inbox %d %+v", inbox.Status, inbox.Items)
	}
	if !strings.Contains(inbox.Raw, `"stationId":null`) {
		t.Fatalf("inbox json %s", inbox.Raw)
	}
	// The store compares station ids as given, so the query is normalized first.
	placed := getItems(t, srv.URL+"/v1/items?stationId="+strings.ToUpper(station))
	if placed.Status != http.StatusOK || len(placed.Items) != 1 || placed.Items[0].Title != "placed" || placed.Items[0].StationID == nil || *placed.Items[0].StationID != station {
		t.Fatalf("placed %d %+v", placed.Status, placed.Items)
	}
	unknown := getItems(t, srv.URL+"/v1/items?stationId=bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb")
	if unknown.Status != http.StatusOK || unknown.Raw == "" || !strings.Contains(unknown.Raw, `"items":[]`) {
		t.Fatalf("unknown %d %s", unknown.Status, unknown.Raw)
	}
}

func TestListStationIDRejected(t *testing.T) {
	srv := httptest.NewServer(httpapi.Router(httpapi.New(items.New(newAPIStore(), newAPIStore()), nil, nil, nil, nil, nil, nil)))
	t.Cleanup(srv.Close)
	for _, query := range []string{
		"stationId=",
		"stationId=first",
		"stationId=Inbox",
		"stationId=0123456789abcdef0123456789abcdef",
		"stationId=urn:uuid:aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee",
		"stationId=inbox&stationId=inbox",
	} {
		resp, err := http.Get(srv.URL + "/v1/items?" + query)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(raw), `"invalid_request"`) {
			t.Fatalf("%s -> %d %s", query, resp.StatusCode, raw)
		}
		if query != "stationId=inbox&stationId=inbox" && !strings.Contains(string(raw), "stationId must be a station id or inbox") {
			t.Fatalf("%s message %s", query, raw)
		}
	}
	// The generated binder also rejects a repeated parameter. Call the handler
	// directly so this check is the one that returns 400.
	req := httptest.NewRequest(http.MethodGet, "/v1/items?stationId=inbox&stationId=inbox", nil)
	rec := httptest.NewRecorder()
	inbox := "inbox"
	httpapi.New(items.New(newAPIStore(), newAPIStore()), nil, nil, nil, nil, nil, nil).ListItems(rec, req, httpapi.ListItemsParams{StationId: &inbox})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"invalid_request"`) {
		t.Fatalf("repeated %d %s", rec.Code, rec.Body.String())
	}
}

type listedItems struct {
	Status int
	Raw    string
	Items  []struct {
		Title     string  `json:"title"`
		StationID *string `json:"stationId"`
		Status    string  `json:"status"`
	}
}

func getItems(t *testing.T, url string) listedItems {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		Items []struct {
			Title     string  `json:"title"`
			StationID *string `json:"stationId"`
			Status    string  `json:"status"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("%s: %v", raw, err)
	}
	return listedItems{Status: resp.StatusCode, Raw: string(raw), Items: body.Items}
}
