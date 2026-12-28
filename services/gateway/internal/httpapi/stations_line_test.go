package httpapi_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/inproc"                                    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/accounts"            // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/auth"                // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/board"               // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/httpapi"             // pragma: allowlist secret
	gwstations "github.com/Izmno/assemble/services/gateway/internal/stations" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/stations"                             // pragma: allowlist secret
)

const unknownLineID = "9f9f9f9f-9f9f-4f9f-8f9f-9f9f9f9f9f9f"

func TestListStationsOfOneLine(t *testing.T) {
	srv := newLineGateway(t)
	second := postLine(t, srv, `{"name":"Discovery"}`, http.StatusCreated)
	lineID := second["id"].(string)
	build := postStation(t, srv, `{"lineId":"`+lineID+`","name":"Build","artifact":"Build"}`, http.StatusCreated)
	if build["lineId"] != lineID {
		t.Fatalf("created %#v", build)
	}
	rows := getStationsQuery(t, srv, "lineId="+lineID)
	if len(rows) != 1 || rows[0]["name"] != "Build" || rows[0]["lineId"] != lineID || rows[0]["position"] != 1.0 {
		t.Fatalf("rows %#v", rows)
	}
}

func TestListStationsOfEveryLine(t *testing.T) {
	srv := newLineGateway(t)
	postStation(t, srv, `{"name":"Input","artifact":"Input entry"}`, http.StatusCreated)
	postStation(t, srv, `{"name":"Spec","artifact":"Spec page"}`, http.StatusCreated)
	postStation(t, srv, `{"name":"Review","artifact":"Review notes"}`, http.StatusCreated)
	second := postLine(t, srv, `{"name":"Discovery"}`, http.StatusCreated)
	lineID := second["id"].(string)
	postStation(t, srv, `{"lineId":"`+lineID+`","name":"Build","artifact":"Build"}`, http.StatusCreated)
	postStation(t, srv, `{"lineId":"`+lineID+`","name":"Release","artifact":"Release"}`, http.StatusCreated)

	rows := getStationsQuery(t, srv, "lineId=all")
	if len(rows) != 5 {
		t.Fatalf("len %d %#v", len(rows), rows)
	}
	want := []string{"Input", "Spec", "Review", "Build", "Release"}
	firstID := getLines(t, srv)[0]["id"].(string)
	for i, row := range rows {
		if row["name"] != want[i] {
			t.Fatalf("row %d %#v", i, row)
		}
		if i < 3 && row["lineId"] != firstID {
			t.Fatalf("first line %#v", row)
		}
		if i >= 3 && row["lineId"] != lineID {
			t.Fatalf("later line %#v", row)
		}
		if i < 3 && row["position"] != float64(i+1) {
			t.Fatalf("position %#v", row)
		}
		if i >= 3 && row["position"] != float64(i-2) {
			t.Fatalf("position %#v", row)
		}
	}
}

func TestListAndAddWithoutLineUseTheFirstLine(t *testing.T) {
	srv := newLineGateway(t)
	firstID := getLines(t, srv)[0]["id"].(string)
	second := postLine(t, srv, `{"name":"Discovery"}`, http.StatusCreated)
	postStation(t, srv, `{"lineId":"`+second["id"].(string)+`","name":"Build","artifact":"Build"}`, http.StatusCreated)
	created := postStation(t, srv, `{"name":"Spec","artifact":"Spec page"}`, http.StatusCreated)
	if created["lineId"] != firstID || created["position"] != 1.0 {
		t.Fatalf("created %#v", created)
	}
	nullLine := postStation(t, srv, `{"name":"Review","artifact":"Review notes","lineId":null}`, http.StatusCreated)
	if nullLine["lineId"] != firstID || nullLine["position"] != 2.0 {
		t.Fatalf("null %#v", nullLine)
	}
	rows := getStations(t, srv)
	if len(rows) != 2 || rows[0]["name"] != "Spec" || rows[1]["name"] != "Review" {
		t.Fatalf("first line %#v", rows)
	}
	for _, row := range rows {
		if row["lineId"] != firstID {
			t.Fatalf("line %#v", row)
		}
	}
}

func TestAddStationToAChosenLine(t *testing.T) {
	srv := newLineGateway(t)
	second := postLine(t, srv, `{"name":"Discovery"}`, http.StatusCreated)
	lineID := second["id"].(string)
	postStation(t, srv, `{"lineId":"`+lineID+`","name":"Build","artifact":"Build"}`, http.StatusCreated)
	created := postStation(t, srv, `{"lineId":"`+lineID+`","name":"Release","artifact":"Release"}`, http.StatusCreated)
	if created["lineId"] != lineID || created["position"] != 2.0 || created["name"] != "Release" {
		t.Fatalf("created %#v", created)
	}
}

func TestStationAnswersIncludeLineID(t *testing.T) {
	srv := newLineGateway(t)
	second := postLine(t, srv, `{"name":"Discovery"}`, http.StatusCreated)
	lineID := second["id"].(string)
	build := postStation(t, srv, `{"lineId":"`+lineID+`","name":"Build","artifact":"Build"}`, http.StatusCreated)
	if build["lineId"] != lineID {
		t.Fatalf("add %#v", build)
	}
	listed := getStationsQuery(t, srv, "lineId="+lineID)
	if len(listed) != 1 || listed[0]["lineId"] != lineID {
		t.Fatalf("list %#v", listed)
	}
	updated := patchStationAPI(t, srv, build["id"].(string), `{"name":"Build step"}`)
	if updated["name"] != "Build step" || updated["lineId"] != lineID {
		t.Fatalf("patch %#v", updated)
	}
}

func TestWaitingWorkStationHasNoLineID(t *testing.T) {
	when := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	station := workStationID
	items := &fakeBoard{workEntries: []board.WorkEntry{{
		Item: board.Item{
			ID: workItemID, Title: "Rate limit", CreatedBy: "Ada", CreatedAt: when,
			StationID: &station, Status: "in_progress", StatusChangedAt: when,
		},
		Station:      board.WorkStation{ID: station, Name: "Spec", Artifact: "Spec page"},
		Instructions: board.WorkInstructions{Guidelines: "Write the spec.", Role: "builder"},
	}}}
	srv := keyGateway(t, adaUser(), nil, items, nil)
	resp := keyCall(t, srv, http.MethodGet, "/api/work?role=builder", "", "", "", "sess")
	raw := readBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d %s", resp.StatusCode, raw)
	}
	var list struct {
		Work []struct {
			Station map[string]any `json:"station"`
		} `json:"work"`
	}
	if err := json.Unmarshal([]byte(raw), &list); err != nil || len(list.Work) != 1 {
		t.Fatalf("decode %v %s", err, raw)
	}
	if _, ok := list.Work[0].Station["lineId"]; ok {
		t.Fatalf("work station %#v", list.Work[0].Station)
	}
	if strings.Contains(raw, `"lineId"`) {
		t.Fatalf("lineId in work %s", raw)
	}
}

func TestUnknownLineWhenListingAndAdding(t *testing.T) {
	srv := newLineGateway(t)
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/stations?lineId="+unknownLineID, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: "assemble_session", Value: "sess"})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusNotFound {
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("list %d %s", resp.StatusCode, raw)
	}
	assertErrorCode(t, resp, "not_found")
	resp.Body.Close()

	added := postRaw(t, srv, `{"lineId":"`+unknownLineID+`","name":"Spec","artifact":"Spec"}`, true, true)
	if added.StatusCode != http.StatusBadRequest {
		raw, _ := io.ReadAll(added.Body)
		added.Body.Close()
		t.Fatalf("add %d %s", added.StatusCode, raw)
	}
	assertErrorCode(t, added, "invalid_request")
	added.Body.Close()
	if rows := getStations(t, srv); len(rows) != 0 {
		t.Fatalf("created %#v", rows)
	}
}

func TestAgentChangePublishesStationsOnEveryLine(t *testing.T) {
	feed := holdFeed(t)
	client := gwstations.NewWithClient(inproc.BaseURL, inproc.Client(stations.MemoryHandler()))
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

	builder := postAgent(t, srv, `{"name":"Builder"}`, http.StatusCreated)
	spec := postStation(t, srv, `{"name":"Spec","artifact":"Spec page"}`, http.StatusCreated)
	second := postLine(t, srv, `{"name":"Discovery"}`, http.StatusCreated)
	build := postStation(t, srv, `{"lineId":"`+second["id"].(string)+`","name":"Build","artifact":"Build"}`, http.StatusCreated)
	patchStationAPI(t, srv, spec["id"].(string), `{"workerId":"`+builder["id"].(string)+`"}`)
	patchStationAPI(t, srv, build["id"].(string), `{"workerId":"`+builder["id"].(string)+`"}`)

	body := openStream(t, srv, "sess", "", nil)
	frames := readFrames(body)
	if mustFrame(t, frames, time.Second) != "retry: 3000\n" {
		t.Fatal("retry")
	}

	agents := getAgents(t, srv)
	var revision float64
	for _, row := range agents {
		if row["id"] == builder["id"] {
			revision = row["revision"].(float64)
		}
	}
	if revision == 0 {
		t.Fatal("missing agent revision")
	}
	patchAgent(t, srv, builder["id"].(string), `{"revision":`+jsonNumber(revision)+`,"instructions":"assemble the change"}`, http.StatusOK)
	assertStationEvents(t, frames, spec["id"].(string), build["id"].(string))
}

func TestChangeRemoveAndConfigureStationOnAnotherLine(t *testing.T) {
	env := newLine(t, &lineBoard{})
	srv := env.srv
	second := postLine(t, srv, `{"name":"Discovery"}`, http.StatusCreated)
	lineID := second["id"].(string)
	build := postStation(t, srv, `{"lineId":"`+lineID+`","name":"Build","artifact":"Build"}`, http.StatusCreated)
	id := build["id"].(string)

	updated := patchStationAPI(t, srv, id, `{"name":"Build step"}`)
	if updated["name"] != "Build step" || updated["lineId"] != lineID {
		t.Fatalf("patch %#v", updated)
	}

	cfg := gatewayConfig(t, srv, http.MethodGet, id, "", true, false, http.StatusOK)
	if cfg["revision"] != 0.0 {
		t.Fatalf("config %#v", cfg)
	}
	saved := gatewayConfig(t, srv, http.MethodPut, id, gatewayBody(t, "Build the change", 0), true, true, http.StatusOK)
	if saved["guidelines"] != "Build the change" || saved["revision"] != 1.0 {
		t.Fatalf("saved %#v", saved)
	}

	resp := callStationID(t, srv, http.MethodDelete, id, "", true, "assemble")
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent || len(raw) != 0 {
		t.Fatalf("delete %d %q", resp.StatusCode, raw)
	}
	if rows := getStationsQuery(t, srv, "lineId="+lineID); len(rows) != 0 {
		t.Fatalf("after delete %#v", rows)
	}

	fresh := newLine(t, &lineBoard{})
	other := postLine(t, fresh.srv, `{"name":"Discovery"}`, http.StatusCreated)
	kept := postStation(t, fresh.srv, `{"lineId":"`+other["id"].(string)+`","name":"Build","artifact":"Build"}`, http.StatusCreated)
	keptID := kept["id"].(string)
	noSession := callStationID(t, fresh.srv, http.MethodDelete, keptID, "", false, "")
	if noSession.StatusCode != http.StatusUnauthorized {
		noSession.Body.Close()
		t.Fatalf("no session %d", noSession.StatusCode)
	}
	assertExactError(t, noSession, "unauthenticated", "authentication required")
	noHeader := callStationID(t, fresh.srv, http.MethodDelete, keptID, "", true, "")
	if noHeader.StatusCode != http.StatusForbidden {
		noHeader.Body.Close()
		t.Fatalf("csrf %d", noHeader.StatusCode)
	}
	assertExactError(t, noHeader, "forbidden", "missing X-Requested-With header")
}

func getStationsQuery(t *testing.T, srv *httptest.Server, query string) []map[string]any {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/stations?"+query, nil)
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

func jsonNumber(n float64) string {
	raw, _ := json.Marshal(n)
	return string(raw)
}
