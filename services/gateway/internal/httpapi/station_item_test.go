package httpapi_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/gateway/internal/accounts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/board"    // pragma: allowlist secret
)

const (
	stationOne = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	stationTwo = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
)

func stationCaller() *fakeAccounts {
	users := keyAccounts()
	users.user = accounts.User{
		ID: "user-ada", Email: "ada@example.com", DisplayName: "Ada Lovelace",
		CreatedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC),
	}
	return users
}

func TestCreateItemAtStation(t *testing.T) {
	line := []string{stationOne, stationTwo}
	items := &fakeBoard{line: &line}
	srv := keyGateway(t, stationCaller(), nil, items, nil)
	body := `{"title":"T","stationId":"` + stationTwo + `"}`
	for _, call := range []struct{ auth, csrf, cookie, user string }{
		{"", "assemble", "sess", "user-ada"},
		{bearer(apiKeySecret), "", "", apiOwner},
	} {
		resp := keyCall(t, srv, http.MethodPost, "/api/items", body, call.auth, call.csrf, call.cookie)
		raw := readBody(t, resp)
		var item itemJSON
		if resp.StatusCode != http.StatusCreated || json.Unmarshal([]byte(raw), &item) != nil || item.Title != "T" || item.StationID == nil || *item.StationID != stationTwo || items.lastIn.UserID != call.user || items.lastIn.StationID == nil || *items.lastIn.StationID != stationTwo {
			t.Fatalf("%s %d %s user %s", call.user, resp.StatusCode, raw, items.lastIn.UserID)
		}
	}
}

func TestCreateItemUnknownStation(t *testing.T) {
	line := []string{stationOne}
	items := &fakeBoard{line: &line}
	srv := keyGateway(t, adaUser(), nil, items, nil)
	resp := keyCall(t, srv, http.MethodPost, "/api/items", `{"title":"T","stationId":"`+stationTwo+`"}`, "", "assemble", "sess")
	if resp.StatusCode != http.StatusBadRequest || items.creates != 0 || len(items.items) != 0 || items.lastIn.StationID == nil || *items.lastIn.StationID != stationTwo {
		resp.Body.Close()
		t.Fatalf("removed %d creates %d stored %d", resp.StatusCode, items.creates, len(items.items))
	}
	assertExactError(t, resp, "invalid_request", "stationId must be a station on the line")

	items.fail = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "stationId must be a station id"}
	resp = keyCall(t, srv, http.MethodPost, "/api/items", `{"title":"T","stationId":"not-a-station"}`, "", "assemble", "sess")
	if resp.StatusCode != http.StatusBadRequest || items.creates != 0 {
		resp.Body.Close()
		t.Fatalf("message %d creates %d", resp.StatusCode, items.creates)
	}
	assertExactError(t, resp, "invalid_request", "stationId must be a station id")
}

func TestInboxItemClaimAndSubmit(t *testing.T) {
	line := []string{stationOne, stationTwo}
	items := &fakeBoard{line: &line}
	srv := keyGateway(t, stationCaller(), nil, items, nil)
	for _, call := range []struct{ auth, csrf, cookie, user string }{
		{"", "assemble", "sess", "user-ada"},
		{bearer(apiKeySecret), "", "", apiOwner},
	} {
		resp := keyCall(t, srv, http.MethodPost, "/api/items", `{"title":"T"}`, call.auth, call.csrf, call.cookie)
		raw := readBody(t, resp)
		var item itemJSON
		if resp.StatusCode != http.StatusCreated || json.Unmarshal([]byte(raw), &item) != nil || item.ID == "" || item.StationID != nil {
			t.Fatalf("create %s %d %s", call.user, resp.StatusCode, raw)
		}
		claim := keyCall(t, srv, http.MethodPost, "/api/work/"+item.ID+"/claim", `{"role":"builder"}`, call.auth, call.csrf, call.cookie)
		if claim.StatusCode != http.StatusOK || items.claimRole != "builder" || items.claimUser != call.user {
			claim.Body.Close()
			t.Fatalf("claim %s %d user %s", call.user, claim.StatusCode, items.claimUser)
		}
		claim.Body.Close()
		stayed := keyCall(t, srv, http.MethodGet, "/api/items/"+item.ID, "", call.auth, "", call.cookie)
		raw = readBody(t, stayed)
		var mid itemJSON
		if stayed.StatusCode != http.StatusOK || json.Unmarshal([]byte(raw), &mid) != nil || mid.StationID != nil {
			t.Fatalf("inbox %s %d %s", call.user, stayed.StatusCode, raw)
		}
		submitted := keyCall(t, srv, http.MethodPost, "/api/items/"+item.ID+"/artifacts", `{"content":"version one"}`, call.auth, call.csrf, call.cookie)
		raw = readBody(t, submitted)
		var art struct {
			Version   int    `json:"version"`
			StationID string `json:"stationId"`
		}
		if submitted.StatusCode != http.StatusCreated || json.Unmarshal([]byte(raw), &art) != nil || art.Version != 1 || art.StationID != stationOne || items.submitIn.UserID != call.user {
			t.Fatalf("submit %s %d %s user %s", call.user, submitted.StatusCode, raw, items.submitIn.UserID)
		}
		got := keyCall(t, srv, http.MethodGet, "/api/items/"+item.ID, "", call.auth, "", call.cookie)
		raw = readBody(t, got)
		var placed itemJSON
		if got.StatusCode != http.StatusOK || json.Unmarshal([]byte(raw), &placed) != nil || placed.StationID == nil || *placed.StationID != stationOne {
			t.Fatalf("placed %s %d %s", call.user, got.StatusCode, raw)
		}
	}
}

func TestInboxItemEmptyLine(t *testing.T) {
	line := []string{}
	items := &fakeBoard{line: &line}
	srv := keyGateway(t, adaUser(), nil, items, nil)
	resp := keyCall(t, srv, http.MethodPost, "/api/items", `{"title":"T"}`, "", "assemble", "sess")
	raw := readBody(t, resp)
	var item itemJSON
	if resp.StatusCode != http.StatusCreated || json.Unmarshal([]byte(raw), &item) != nil || item.StationID != nil || item.ID == "" {
		t.Fatalf("create %d %s", resp.StatusCode, raw)
	}
	submit := keyCall(t, srv, http.MethodPost, "/api/items/"+item.ID+"/artifacts", `{"content":"v1"}`, "", "assemble", "sess")
	if submit.StatusCode != http.StatusConflict || items.submits == 0 {
		submit.Body.Close()
		t.Fatalf("submit %d", submit.StatusCode)
	}
	assertExactError(t, submit, "no_stations", "the line has no stations")
	stayed := keyCall(t, srv, http.MethodGet, "/api/items/"+item.ID, "", "", "", "sess")
	raw = readBody(t, stayed)
	var mid itemJSON
	if stayed.StatusCode != http.StatusOK || json.Unmarshal([]byte(raw), &mid) != nil || mid.StationID != nil {
		t.Fatalf("stayed %d %s", stayed.StatusCode, raw)
	}
	claim := keyCall(t, srv, http.MethodPost, "/api/work/"+item.ID+"/claim", `{"role":"builder"}`, "", "assemble", "sess")
	if claim.StatusCode != http.StatusConflict || items.claimN == 0 {
		claim.Body.Close()
		t.Fatalf("claim %d", claim.StatusCode)
	}
	assertExactError(t, claim, "no_stations", "the line has no stations")

	items.line = nil
	items.submitErr = &board.APIError{Status: http.StatusConflict, Code: "no_stations"}
	blank := keyCall(t, srv, http.MethodPost, "/api/items/"+item.ID+"/artifacts", `{"content":"v1"}`, "", "assemble", "sess")
	if blank.StatusCode != http.StatusConflict {
		blank.Body.Close()
		t.Fatalf("blank submit %d", blank.StatusCode)
	}
	assertExactError(t, blank, "no_stations", "the line has no stations")
	items.claimErr = &board.APIError{Status: http.StatusConflict, Code: "no_stations"}
	blankClaim := keyCall(t, srv, http.MethodPost, "/api/work/"+item.ID+"/claim", `{"role":"builder"}`, "", "assemble", "sess")
	if blankClaim.StatusCode != http.StatusConflict {
		blankClaim.Body.Close()
		t.Fatalf("blank claim %d", blankClaim.StatusCode)
	}
	assertExactError(t, blankClaim, "no_stations", "the line has no stations")
	items.claimErr = &board.APIError{Status: http.StatusConflict, Code: "other", Message: "nope"}
	other := keyCall(t, srv, http.MethodPost, "/api/work/"+item.ID+"/claim", `{"role":"builder"}`, "", "assemble", "sess")
	if other.StatusCode != http.StatusInternalServerError {
		other.Body.Close()
		t.Fatalf("other %d", other.StatusCode)
	}
	assertExactError(t, other, "internal", "internal error")
}

func TestCreateItemAuth(t *testing.T) {
	items := &fakeBoard{}
	srv := keyGateway(t, stationCaller(), nil, items, nil)
	none := keyCall(t, srv, http.MethodPost, "/api/items", `{"title":"T"}`, "", "assemble", "")
	if none.StatusCode != http.StatusUnauthorized || items.creates != 0 || items.lastIn.UserID != "" {
		none.Body.Close()
		t.Fatalf("none %d creates %d", none.StatusCode, items.creates)
	}
	assertExactError(t, none, "unauthenticated", "authentication required")
	bad := keyCall(t, srv, http.MethodPost, "/api/items", `{"title":"T"}`, bearer("asm_"+strings.Repeat("b", 43)), "", "")
	if bad.StatusCode != http.StatusUnauthorized || items.creates != 0 {
		bad.Body.Close()
		t.Fatalf("bad %d creates %d", bad.StatusCode, items.creates)
	}
	assertExactError(t, bad, "unauthenticated", "invalid API key")
	noHeader := keyCall(t, srv, http.MethodPost, "/api/items", `{"title":"T"}`, "", "", "sess")
	if noHeader.StatusCode != http.StatusForbidden || items.creates != 0 {
		noHeader.Body.Close()
		t.Fatalf("csrf %d creates %d", noHeader.StatusCode, items.creates)
	}
	assertExactError(t, noHeader, "forbidden", "missing X-Requested-With header")

	cookie := keyCall(t, srv, http.MethodPost, "/api/items", `{"title":"Inbox"}`, "", "assemble", "sess")
	raw := readBody(t, cookie)
	var item itemJSON
	if cookie.StatusCode != http.StatusCreated || json.Unmarshal([]byte(raw), &item) != nil || item.StationID != nil || items.lastIn.UserID != "user-ada" || items.lastIn.StationID != nil {
		t.Fatalf("cookie %d %s user %s", cookie.StatusCode, raw, items.lastIn.UserID)
	}
	keyed := keyCall(t, srv, http.MethodPost, "/api/items", `{"title":"Keyed"}`, bearer(apiKeySecret), "", "")
	raw = readBody(t, keyed)
	if keyed.StatusCode != http.StatusCreated || json.Unmarshal([]byte(raw), &item) != nil || item.StationID != nil || items.lastIn.UserID != apiOwner || items.lastIn.StationID != nil || items.creates != 2 {
		t.Fatalf("key %d %s user %s creates %d", keyed.StatusCode, raw, items.lastIn.UserID, items.creates)
	}
}
