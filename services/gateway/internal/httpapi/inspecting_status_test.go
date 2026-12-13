package httpapi_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/gateway/internal/board"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/httpapi" // pragma: allowlist secret
)

func TestInspectingStatusPassesThrough(t *testing.T) {
	if !httpapi.ItemStatus("inspecting").Valid() {
		t.Fatal("inspecting is not a valid item status")
	}
	when := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	station := stationA
	item := board.Item{
		ID: artifactID, Title: "Rate limit", CreatedBy: "Ada Lovelace", CreatedAt: when,
		StationID: &station, Status: "inspecting", StatusChangedAt: when,
	}
	items := &fakeBoard{getReply: &item, reviewReply: &item}
	items.add(item)
	srv := artifactServer(t, adaUser(), items, nil)

	for _, path := range []string{"/api/items", "/api/items/" + artifactID} {
		resp := keyCall(t, srv, http.MethodGet, path, "", "", "", "sess")
		raw := readBody(t, resp)
		if resp.StatusCode != http.StatusOK || !strings.Contains(raw, `"status":"inspecting"`) {
			t.Fatalf("%s %d %s", path, resp.StatusCode, raw)
		}
	}
	reviewed := keyCall(t, srv, http.MethodPost, reviewPath(artifactID), `{"decision":"approve"}`, "", "assemble", "sess")
	body := readBody(t, reviewed)
	if reviewed.StatusCode != http.StatusOK || !strings.Contains(body, `"status":"inspecting"`) {
		t.Fatalf("review %d %s", reviewed.StatusCode, body)
	}
}
