package board_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/inproc"                      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/board" // pragma: allowlist secret
)

func TestReadClient(t *testing.T) {
	var method, path, rawQuery, contentType string
	var status int
	var reply string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method = r.Method
		path = r.URL.EscapedPath()
		rawQuery = r.URL.RawQuery
		contentType = r.Header.Get("Content-Type")
		if r.Body != nil {
			buf, _ := io.ReadAll(r.Body)
			if len(buf) != 0 {
				t.Errorf("body %q", buf)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	})
	when := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	status = http.StatusOK
	reply = `{"id":"item-1","title":"Rate limit","description":null,"source":null,"createdBy":"Ada","createdAt":"2026-12-12T08:00:00Z","stationId":null,"status":"in_progress","statusChangedAt":"2026-12-12T08:00:00Z"}`
	for _, base := range []string{inproc.BaseURL, inproc.BaseURL + "/"} {
		c := board.NewWithClient(base, inproc.Client(h))
		got, err := c.GetItem(context.Background(), "a/b")
		if err != nil {
			t.Fatal(err)
		}
		if method != http.MethodGet || path != "/v1/items/a%2Fb" || rawQuery != "" || contentType != "" {
			t.Fatalf("base %s %s %s %q type %q", base, method, path, rawQuery, contentType)
		}
		if got.ID != "item-1" || got.Title != "Rate limit" || got.Description != nil || got.Source != nil || got.StationID != nil || got.CreatedBy != "Ada" || got.Status != "in_progress" || !got.CreatedAt.Equal(when) || !got.StatusChangedAt.Equal(when) {
			t.Fatalf("item %+v", got)
		}
	}

	c := board.NewWithClient(inproc.BaseURL, inproc.Client(h))
	reply = `{"artifacts":[
		{"version":2,"stationId":"s2","type":"text","status":"current","note":null,"createdBy":"Ada","createdAt":"2026-12-12T08:00:00Z"},
		{"version":1,"stationId":"s1","type":"text","status":"superseded","note":"keep","createdBy":"Grace","createdAt":"2026-12-12T08:00:00Z"}
	]}`
	list, err := c.ListArtifacts(context.Background(), "a/b")
	if err != nil {
		t.Fatal(err)
	}
	if method != http.MethodGet || path != "/v1/items/a%2Fb/artifacts" || contentType != "" || len(list) != 2 || list[0].Version != 2 || list[0].Note != nil || list[0].Status != "current" || list[1].Version != 1 || list[1].Note == nil || *list[1].Note != "keep" || list[1].Status != "superseded" || list[1].StationID != "s1" {
		t.Fatalf("path %s list %+v", path, list)
	}
	for _, body := range []string{`{"artifacts":null}`, `{}`} {
		reply = body
		list, err = c.ListArtifacts(context.Background(), "item-1")
		if err != nil || list == nil || len(list) != 0 || path != "/v1/items/item-1/artifacts" {
			t.Fatalf("body %s list %#v err %v path %s", body, list, err, path)
		}
	}

	reply = `{
		"version":1,"stationId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","type":"text","status":"outdated",
		"content":"# hello","note":null,"createdBy":"Ada","createdAt":"2026-12-12T08:00:00Z",
		"inspections":[{"by":"Grace","userId":"user-grace","kind":"human","verdict":"findings","findings":null,"summary":null,"at":"2026-12-12T08:00:00Z"}]
	}`
	gotArt, err := c.GetArtifact(context.Background(), "a/b", 1, "a b&c/d")
	if err != nil {
		t.Fatal(err)
	}
	if method != http.MethodGet || path != "/v1/items/a%2Fb/artifacts/1" || rawQuery != "stationId=a+b%26c%2Fd" || contentType != "" {
		t.Fatalf("%s %s %s type %q", method, path, rawQuery, contentType)
	}
	if gotArt.Version != 1 || gotArt.StationID != "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" || gotArt.Status != "outdated" || gotArt.Content != "# hello" || gotArt.Note != nil || !gotArt.CreatedAt.Equal(when) {
		t.Fatalf("%+v", gotArt)
	}
	if gotArt.Inspections == nil || len(gotArt.Inspections) != 1 || gotArt.Inspections[0].Findings == nil || len(gotArt.Inspections[0].Findings) != 0 || gotArt.Inspections[0].By != "Grace" || gotArt.Inspections[0].Summary != nil {
		t.Fatalf("inspection %+v", gotArt.Inspections)
	}
	reply = `{"version":3,"stationId":"s","type":"text","status":"current","content":"x","note":"n","createdBy":"Ada","createdAt":"2026-12-12T08:00:00Z"}`
	gotArt, err = c.GetArtifact(context.Background(), "item-1", 3, "station-1")
	if err != nil || gotArt.Note == nil || *gotArt.Note != "n" || gotArt.Inspections == nil || len(gotArt.Inspections) != 0 || gotArt.Version != 3 || rawQuery != "stationId=station-1" {
		t.Fatalf("%+v %v %s", gotArt, err, rawQuery)
	}
}

func TestReadClientErrors(t *testing.T) {
	var status int
	var reply string
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	})
	c := board.NewWithClient(inproc.BaseURL, inproc.Client(h))
	cases := []struct {
		status int
		body   string
		want   int
		msg    string
	}{
		{http.StatusBadRequest, `{"error":{"code":"invalid_request","message":"stationId must be a station id"}}`, http.StatusBadRequest, "stationId must be a station id"},
		{http.StatusBadRequest, `{"error":{"code":"invalid_request","message":"version must be a positive integer"}}`, http.StatusBadRequest, "positive integer"},
		{http.StatusNotFound, `{"error":{"code":"not_found","message":"item not found"}}`, http.StatusNotFound, "item not found"},
		{http.StatusNotFound, `{"error":{"code":"not_found","message":"artifact not found"}}`, http.StatusNotFound, "artifact not found"},
		{http.StatusInternalServerError, `{"error":{"code":"internal","message":"board request failed"}}`, http.StatusInternalServerError, "board request failed"},
		{http.StatusBadGateway, `nope`, http.StatusBadGateway, "board request failed"},
	}
	for _, tc := range cases {
		status, reply = tc.status, tc.body
		errs := []error{
			readItem(c),
			readList(c),
			readOne(c),
		}
		for _, err := range errs {
			if !board.IsStatus(err, tc.want) || !strings.Contains(err.Error(), tc.msg) {
				t.Fatalf("status %d err %v", tc.status, err)
			}
		}
	}
	status, reply = http.StatusOK, `not-json`
	for _, err := range []error{readItem(c), readList(c), readOne(c)} {
		if err == nil || board.IsStatus(err, http.StatusOK) || !strings.Contains(err.Error(), "decode") {
			t.Fatal(err)
		}
	}

	down := board.NewWithClient(inproc.BaseURL, &http.Client{Transport: errTrip{errors.New("connection refused")}})
	for _, err := range []error{readItem(down), readList(down), readOne(down)} {
		if err == nil || !strings.Contains(err.Error(), "connection refused") {
			t.Fatal(err)
		}
	}
	slow := board.NewWithClient(inproc.BaseURL, &http.Client{Transport: errTrip{context.DeadlineExceeded}})
	for _, err := range []error{readItem(slow), readList(slow), readOne(slow)} {
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
	}
}

func readItem(c *board.Client) error {
	_, err := c.GetItem(context.Background(), "item-1")
	return err
}

func readList(c *board.Client) error {
	_, err := c.ListArtifacts(context.Background(), "item-1")
	return err
}

func readOne(c *board.Client) error {
	_, err := c.GetArtifact(context.Background(), "item-1", 1, "s")
	return err
}
