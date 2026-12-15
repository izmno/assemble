package httpapi_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/gateway/internal/board" // pragma: allowlist secret
)

func propertiesPath(id string) string { return "/api/items/" + id + "/properties" }

func TestItemNumberAndPropertiesOnList(t *testing.T) {
	when := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	web := board.Item{
		ID: "11111111-1111-4111-8111-111111111111", Number: 22, Title: "Web panel",
		CreatedBy: "Ada Lovelace", CreatedAt: when, Status: "in_progress", StatusChangedAt: when,
		Properties: map[string]json.RawMessage{"component": json.RawMessage(`"web"`)},
	}
	plain := board.Item{
		ID: "66666666-6666-4666-8666-666666666666", Number: 23, Title: "Plain",
		CreatedBy: "Ada Lovelace", CreatedAt: when, Status: "in_progress", StatusChangedAt: when,
	}
	items := &fakeBoard{}
	items.add(plain)
	items.add(web)
	srv := artifactServer(t, adaUser(), items, nil)
	resp := keyCall(t, srv, http.MethodGet, "/api/items", "", "", "", "sess")
	raw := readBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%d %s", resp.StatusCode, raw)
	}
	var body struct {
		Items []struct {
			ID         string          `json:"id"`
			Number     int64           `json:"number"`
			Properties json.RawMessage `json:"properties"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(raw), &body); err != nil || len(body.Items) != 2 {
		t.Fatalf("%v %s", err, raw)
	}
	got := map[string]string{}
	numbers := map[string]int64{}
	for _, item := range body.Items {
		got[item.ID] = string(item.Properties)
		numbers[item.ID] = item.Number
	}
	if numbers[web.ID] != 22 || got[web.ID] != `{"component":"web"}` || numbers[plain.ID] != 23 || got[plain.ID] != "{}" || strings.Contains(raw, `"properties":null`) {
		t.Fatalf("numbers %v props %v %s", numbers, got, raw)
	}
}

func TestGetItemByNumber(t *testing.T) {
	when := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	const id = "11111111-1111-4111-8111-111111111111"
	items := &fakeBoard{getByID: map[string]board.Item{
		"22": {
			ID: id, Number: 22, Title: "Web panel", CreatedBy: "Ada Lovelace", CreatedAt: when,
			Status: "in_progress", StatusChangedAt: when,
			Properties: map[string]json.RawMessage{"component": json.RawMessage(`"web"`)},
		},
	}}
	srv := artifactServer(t, adaUser(), items, nil)
	resp := keyCall(t, srv, http.MethodGet, "/api/items/22", "", "", "", "sess")
	raw := readBody(t, resp)
	var got struct {
		ID         string          `json:"id"`
		Number     int64           `json:"number"`
		Properties json.RawMessage `json:"properties"`
	}
	if resp.StatusCode != http.StatusOK || json.Unmarshal([]byte(raw), &got) != nil || got.ID != id || got.Number != 22 || string(got.Properties) != `{"component":"web"}` || items.getItem != "22" {
		t.Fatalf("%d %s path %s", resp.StatusCode, raw, items.getItem)
	}
	keyed := keyCall(t, keyGateway(t, keyAccounts(), nil, items, nil), http.MethodGet, "/api/items/22", "", bearer(apiKeySecret), "nope", "")
	keyed.Body.Close()
	if keyed.StatusCode != http.StatusOK || items.getItem != "22" {
		t.Fatalf("key %d path %s", keyed.StatusCode, items.getItem)
	}

	items.getErr = &board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "item not found"}
	missing := keyCall(t, srv, http.MethodGet, "/api/items/999", "", "", "", "sess")
	if missing.StatusCode != http.StatusNotFound || items.getItem != "999" {
		t.Fatalf("missing %d path %s", missing.StatusCode, items.getItem)
	}
	assertExactError(t, missing, "not_found", "item not found")

	items.getErr = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "item number must be a positive integer without leading zeros"}
	for _, path := range []string{"007", "0"} {
		bad := keyCall(t, srv, http.MethodGet, "/api/items/"+path, "", "", "", "sess")
		if bad.StatusCode != http.StatusBadRequest || items.getItem != path {
			t.Fatalf("%s %d path %s", path, bad.StatusCode, items.getItem)
		}
		assertExactError(t, bad, "invalid_request", "item number must be a positive integer without leading zeros")
	}
}

func TestSetItemProperties(t *testing.T) {
	items := &fakeBoard{}
	srv := keyGateway(t, keyAccounts(), nil, items, nil)
	body := `{"properties":{"breaking":false,"ratio":1.0,"pr":{"url":"https://example.com/pull/1"},"gone":null}}`
	resp := keyCall(t, srv, http.MethodPut, propertiesPath(artifactID), body, bearer(apiKeySecret), "", "")
	raw := readBody(t, resp)
	var item struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if resp.StatusCode != http.StatusOK || json.Unmarshal([]byte(raw), &item) != nil || string(item.Properties["breaking"]) != "false" {
		t.Fatalf("%d %s", resp.StatusCode, raw)
	}
	in := items.propsIn
	if items.propsN != 1 || items.propsID != artifactID || in.UserID != apiOwner || string(in.Properties["breaking"]) != "false" || string(in.Properties["ratio"]) != "1.0" || string(in.Properties["gone"]) != "null" || string(in.Properties["pr"]) != `{"url":"https://example.com/pull/1"}` {
		t.Fatalf("%+v id %s n %d", in, items.propsID, items.propsN)
	}

	cookie := artifactServer(t, adaUser(), items, nil)
	again := keyCall(t, cookie, http.MethodPut, propertiesPath(artifactID), `{"properties":{"breaking":false}}`, "", "assemble", "sess")
	again.Body.Close()
	if again.StatusCode != http.StatusOK || items.propsIn.UserID != "user-ada" {
		t.Fatalf("cookie %d user %s", again.StatusCode, items.propsIn.UserID)
	}
	byID := keyCall(t, srv, http.MethodPut, propertiesPath("22"), `{"properties":{"breaking":false}}`, bearer(apiKeySecret), "", "")
	byID.Body.Close()
	if byID.StatusCode != http.StatusOK || items.propsID != "22" || items.propsIn.UserID != apiOwner {
		t.Fatalf("number path %d id %s", byID.StatusCode, items.propsID)
	}
}

func TestSetItemPropertiesBoardErrors(t *testing.T) {
	items := &fakeBoard{propsErr: &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "property Bad-Key: invalid key"}}
	srv := artifactServer(t, adaUser(), items, nil)
	bad := keyCall(t, srv, http.MethodPut, propertiesPath(artifactID), `{"properties":{"Bad-Key":1}}`, "", "assemble", "sess")
	if bad.StatusCode != http.StatusBadRequest || items.propsN != 1 || items.propsID != artifactID {
		t.Fatalf("%d calls %d id %s", bad.StatusCode, items.propsN, items.propsID)
	}
	assertExactError(t, bad, "invalid_request", "property Bad-Key: invalid key")

	items.propsErr = &board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "item not found"}
	missing := keyCall(t, srv, http.MethodPut, propertiesPath("no-such-item"), `{"properties":{}}`, "", "assemble", "sess")
	if missing.StatusCode != http.StatusNotFound || items.propsID != "no-such-item" {
		t.Fatalf("missing %d %s", missing.StatusCode, items.propsID)
	}
	assertExactError(t, missing, "not_found", "item not found")

	before := items.propsN
	extra := keyCall(t, srv, http.MethodPut, propertiesPath(artifactID), `{"properties":{"breaking":false},"userId":"user-other"}`, "", "assemble", "sess")
	if extra.StatusCode != http.StatusBadRequest {
		t.Fatalf("extra %d", extra.StatusCode)
	}
	assertExactError(t, extra, "invalid_request", "invalid JSON body")
	if items.propsN != before {
		t.Fatalf("board %d", items.propsN)
	}

	var logs bytes.Buffer
	down := &fakeBoard{propsErr: errors.New("connection refused")}
	logged := keyGateway(t, keyAccounts(), nil, down, slog.New(slog.NewJSONHandler(&logs, nil)))
	const sentinel = "SENTINEL-property-value"
	failed := keyCall(t, logged, http.MethodPut, propertiesPath(artifactID), `{"properties":{"note":"`+sentinel+`"}}`, bearer(apiKeySecret), "", "")
	if failed.StatusCode != http.StatusInternalServerError {
		t.Fatalf("status %d", failed.StatusCode)
	}
	assertExactError(t, failed, "internal", "internal error")
	if text := logs.String(); !strings.Contains(text, "set properties") || !strings.Contains(text, "connection refused") || strings.Contains(text, sentinel) || strings.Contains(text, apiKeySecret) {
		t.Fatalf("log %s", text)
	}
}

func TestSetItemPropertiesAuth(t *testing.T) {
	items := &fakeBoard{}
	srv := artifactServer(t, adaUser(), items, nil)
	none := keyCall(t, srv, http.MethodPut, propertiesPath(artifactID), `{"properties":{"breaking":false}}`, "", "assemble", "")
	if none.StatusCode != http.StatusUnauthorized {
		t.Fatalf("none %d", none.StatusCode)
	}
	assertExactError(t, none, "unauthenticated", "authentication required")
	csrf := keyCall(t, srv, http.MethodPut, propertiesPath(artifactID), `{"properties":{"breaking":false}}`, "", "", "sess")
	if csrf.StatusCode != http.StatusForbidden {
		t.Fatalf("csrf %d", csrf.StatusCode)
	}
	assertExactError(t, csrf, "forbidden", "missing X-Requested-With header")
	if items.propsN != 0 {
		t.Fatalf("board %d", items.propsN)
	}
}
