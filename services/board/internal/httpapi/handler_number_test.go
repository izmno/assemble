package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/Izmno/assemble/services/board/internal/httpapi" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"   // pragma: allowlist secret
)

func numberSrv(t *testing.T, store *apiStore) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(httpapi.Router(httpapi.New(items.New(store, store), nil, nil, nil, nil, nil, nil)))
	t.Cleanup(srv.Close)
	return srv
}

func TestItemNumberOnCreateAndList(t *testing.T) {
	store := newAPIStore()
	store.users["user-ada"] = "Ada Lovelace"
	srv := numberSrv(t, store)
	post := func(title string) itemBody {
		t.Helper()
		status, raw := callJSON(t, srv, http.MethodPost, "/v1/items", `{"userId":"user-ada","title":"`+title+`"}`)
		var body itemBody
		if status != http.StatusCreated || json.Unmarshal([]byte(raw), &body) != nil || body.ID == "" || body.Number < 1 {
			t.Fatalf("create %s %d %s", title, status, raw)
		}
		return body
	}
	first, second := post("First"), post("Second")
	if first.Number == second.Number {
		t.Fatalf("numbers %d %d", first.Number, second.Number)
	}
	status, raw := callJSON(t, srv, http.MethodGet, "/v1/items", "")
	if status != http.StatusOK || !strings.Contains(raw, `"number":`+strconv.FormatInt(first.Number, 10)) || !strings.Contains(raw, `"number":`+strconv.FormatInt(second.Number, 10)) {
		t.Fatalf("list %d %s", status, raw)
	}
	for _, body := range []itemBody{first, second} {
		for range 2 {
			status, raw = callJSON(t, srv, http.MethodGet, "/v1/items/"+body.ID, "")
			if status != http.StatusOK || !strings.Contains(raw, `"id":"`+body.ID+`"`) || !strings.Contains(raw, `"number":`+strconv.FormatInt(body.Number, 10)) {
				t.Fatalf("read %d %s", status, raw)
			}
		}
	}
}

func TestCreateItemNumberIncreases(t *testing.T) {
	store := newAPIStore()
	store.users["user-ada"] = "Ada Lovelace"
	store.seq = 41
	store.rows = append(store.rows, items.Record{ID: "old", Number: 41, Title: "old", UserID: "user-ada"})
	status, raw := callJSON(t, numberSrv(t, store), http.MethodPost, "/v1/items", `{"userId":"user-ada","title":"Next"}`)
	var body itemBody
	if status != http.StatusCreated || json.Unmarshal([]byte(raw), &body) != nil || body.Number <= 41 {
		t.Fatalf("%d %s", status, raw)
	}
}

func TestGetItemByNumber(t *testing.T) {
	store := newAPIStore()
	store.users["user-ada"] = "Ada Lovelace"
	store.seq = 21
	srv := numberSrv(t, store)
	status, raw := callJSON(t, srv, http.MethodPost, "/v1/items", `{"userId":"user-ada","title":"Twenty two"}`)
	var created itemBody
	if status != http.StatusCreated || json.Unmarshal([]byte(raw), &created) != nil || created.Number != 22 || created.ID == "" {
		t.Fatalf("create %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/items/22", "")
	if status != http.StatusOK || !strings.Contains(raw, `"id":"`+created.ID+`"`) || !strings.Contains(raw, `"number":22`) {
		t.Fatalf("get %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPatch, "/v1/items/22", `{"userId":"user-ada","revision":1,"title":"Nope"}`)
	if status != http.StatusNotFound || !strings.Contains(raw, `"not_found"`) || !strings.Contains(raw, `"item not found"`) {
		t.Fatalf("patch %d %s", status, raw)
	}
}

func TestGetUnknownItemNumber(t *testing.T) {
	status, raw := callJSON(t, numberSrv(t, newAPIStore()), http.MethodGet, "/v1/items/999", "")
	if status != http.StatusNotFound || !strings.Contains(raw, `"not_found"`) || !strings.Contains(raw, `"item not found"`) {
		t.Fatalf("%d %s", status, raw)
	}
}

func TestGetBadItemNumber(t *testing.T) {
	srv := numberSrv(t, newAPIStore())
	for _, path := range []string{"/v1/items/0", "/v1/items/007"} {
		status, raw := callJSON(t, srv, http.MethodGet, path, "")
		if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) || !strings.Contains(raw, `"item number must be a positive integer without leading zeros"`) {
			t.Fatalf("%s %d %s", path, status, raw)
		}
	}
}

func TestGetItemByIDKeepsNumber(t *testing.T) {
	store := newAPIStore()
	store.users["user-ada"] = "Ada Lovelace"
	srv := numberSrv(t, store)
	status, raw := callJSON(t, srv, http.MethodPost, "/v1/items", `{"userId":"user-ada","title":"By id"}`)
	var created itemBody
	if status != http.StatusCreated || json.Unmarshal([]byte(raw), &created) != nil || created.ID == "" || created.Number < 1 {
		t.Fatalf("create %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/items/"+created.ID, "")
	if status != http.StatusOK || !strings.Contains(raw, `"id":"`+created.ID+`"`) || !strings.Contains(raw, `"number":`+strconv.FormatInt(created.Number, 10)) || !strings.Contains(raw, `"title":"By id"`) {
		t.Fatalf("get %d %s", status, raw)
	}
}

type itemBody struct {
	ID     string `json:"id"`
	Number int64  `json:"number"`
}
