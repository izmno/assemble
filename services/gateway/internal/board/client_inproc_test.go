package board_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/inproc"                      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/board" // pragma: allowlist secret
)

func TestClientOverInProc(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/readyz":
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, "ok\n")
		case "/v1/items":
			if r.Method == http.MethodPost {
				w.WriteHeader(http.StatusCreated)
				_, _ = io.WriteString(w, `{"id":"item-1","title":"Rate-limit login","description":null,"source":null,"createdBy":"Ada","createdAt":"2026-12-11T12:00:00Z"}`)
				return
			}
			_, _ = io.WriteString(w, `{"items":[{"id":"item-1","title":"Rate-limit login","description":null,"source":null,"createdBy":"Ada","createdAt":"2026-12-11T12:00:00Z"}]}`)
		default:
			http.NotFound(w, r)
		}
	})
	c := board.NewWithClient(inproc.BaseURL, inproc.Client(h))
	if err := c.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	created, err := c.Create(context.Background(), board.NewItem{UserID: "user-1", Title: "Rate-limit login"})
	if err != nil {
		t.Fatal(err)
	}
	if created.ID != "item-1" || created.CreatedBy != "Ada" || created.Description != nil {
		t.Fatalf("created %+v", created)
	}
	list, err := c.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Title != "Rate-limit login" {
		t.Fatalf("list %+v", list)
	}
}

func TestListAtStationEncodesQuery(t *testing.T) {
	var got string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Query().Get("stationId") {
		case "bad":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"code":"invalid_request","message":"stationId must be a station id or inbox"}}`)
		case "none":
			_, _ = io.WriteString(w, `{"items":null}`)
		default:
			if r.URL.Path != "/v1/items" {
				t.Errorf("path %s", r.URL.Path)
			}
			_, _ = io.WriteString(w, `{"items":[{"id":"i1","title":"Done work","description":null,"source":null,"createdBy":"Ada","createdAt":"2026-12-11T12:00:00Z","status":"done"}]}`)
		}
	})
	c := board.NewWithClient(inproc.BaseURL, inproc.Client(h))
	items, err := c.ListAtStation(context.Background(), "a b&c/d")
	if err != nil {
		t.Fatal(err)
	}
	if got != "stationId=a+b%26c%2Fd" || len(items) != 1 || items[0].Title != "Done work" {
		t.Fatalf("query %q items %+v", got, items)
	}
	if _, err := c.ListAtStation(context.Background(), "bad"); !board.IsStatus(err, http.StatusBadRequest) || !strings.Contains(err.Error(), "station id") {
		t.Fatal(err)
	}
	empty, err := c.ListAtStation(context.Background(), "none")
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("empty %#v %v", empty, err)
	}
}

func TestListAtStationInboxDecodesItem(t *testing.T) {
	var got string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.RawQuery
		if r.URL.Path != "/v1/items" {
			t.Errorf("path %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"items":[{"id":"item-1","title":"Inbox work","description":null,"source":null,"createdBy":"Ada","createdAt":"2026-12-11T12:00:00Z","stationId":null,"status":"in_progress","statusChangedAt":"2026-12-11T12:00:00Z"}]}`)
	})
	c := board.NewWithClient(inproc.BaseURL, inproc.Client(h))
	items, err := c.ListAtStation(context.Background(), "inbox")
	if err != nil {
		t.Fatal(err)
	}
	if got != "stationId=inbox" || len(items) != 1 {
		t.Fatalf("query %q items %+v", got, items)
	}
	it := items[0]
	want := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	if it.ID != "item-1" || it.Title != "Inbox work" || it.CreatedBy != "Ada" || it.Description != nil || it.Source != nil {
		t.Fatalf("item %+v", it)
	}
	if it.StationID != nil || it.Status != "in_progress" || !it.CreatedAt.Equal(want) || !it.StatusChangedAt.Equal(want) {
		t.Fatalf("placement %+v", it)
	}
}

func TestClientOverInProcStatus(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":{"code":"invalid_request","message":"title is required"}}`)
	})
	c := board.NewWithClient(inproc.BaseURL, inproc.Client(h))
	_, err := c.Create(context.Background(), board.NewItem{UserID: "user-1", Title: " "})
	if !board.IsStatus(err, http.StatusBadRequest) {
		t.Fatalf("err %v", err)
	}
	if err == nil || !strings.Contains(err.Error(), "title is required") {
		t.Fatal(err)
	}
}

func TestCreateForwardsStationID(t *testing.T) {
	var raw []byte
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		raw = body
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"id":"item-1","title":"T","description":null,"source":null,"createdBy":"Ada","createdAt":"2026-12-11T12:00:00Z","stationId":"bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb","status":"in_progress","statusChangedAt":"2026-12-11T12:00:00Z"}`)
	})
	c := board.NewWithClient(inproc.BaseURL, inproc.Client(h))
	station := "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	got, err := c.Create(context.Background(), board.NewItem{UserID: "user-ada", Title: "T", StationID: &station})
	if err != nil || got.StationID == nil || *got.StationID != station || !strings.Contains(string(raw), `"stationId":"`+station+`"`) {
		t.Fatalf("err %v station %#v body %s", err, got.StationID, raw)
	}
	got, err = c.Create(context.Background(), board.NewItem{UserID: "user-ada", Title: "T"})
	if err != nil || got.ID != "item-1" || strings.Contains(string(raw), "stationId") {
		t.Fatalf("omit err %v body %s", err, raw)
	}
}
