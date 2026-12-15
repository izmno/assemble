package httpapi_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/gateway/internal/board" // pragma: allowlist secret
)

func revisionsPath(id string) string { return "/api/items/" + id + "/revisions" }

func TestUpdateItem(t *testing.T) {
	items := &fakeBoard{}
	srv := keyGateway(t, keyAccounts(), nil, items, nil)
	resp := keyCall(t, srv, http.MethodPatch, itemPath(artifactID), `{"revision":1,"title":"B"}`, bearer(apiKeySecret), "", "")
	raw := readBody(t, resp)
	var got struct {
		Title    string `json:"title"`
		Revision int    `json:"revision"`
	}
	if resp.StatusCode != http.StatusOK || json.Unmarshal([]byte(raw), &got) != nil || got.Title != "B" || got.Revision != 2 || items.edits != 1 || items.editID != artifactID || items.editIn.UserID != apiOwner || items.editIn.Revision != 1 || !items.editIn.HasTitle || items.editIn.Title == nil || *items.editIn.Title != "B" {
		t.Fatalf("%d %+v %s", resp.StatusCode, items.editIn, raw)
	}

	cookie := artifactServer(t, adaUser(), items, nil)
	again := keyCall(t, cookie, http.MethodPatch, itemPath(artifactID), `{"revision":1,"title":"Kept"}`, "", "assemble", "sess")
	again.Body.Close()
	if again.StatusCode != http.StatusOK || items.editIn.UserID != "user-ada" {
		t.Fatalf("cookie %d user %s", again.StatusCode, items.editIn.UserID)
	}

	cleared := keyCall(t, srv, http.MethodPatch, itemPath(artifactID), `{"revision":2,"description":null,"source":"https://example.com/spec"}`, bearer(apiKeySecret), "", "")
	cleared.Body.Close()
	in := items.editIn
	if cleared.StatusCode != http.StatusOK || in.HasTitle || !in.HasDescription || in.Description != nil || !in.HasSource || in.Source == nil || *in.Source != "https://example.com/spec" {
		t.Fatalf("clear %+v", in)
	}
}

func TestUpdateItemStaleRevision(t *testing.T) {
	items := &fakeBoard{editErr: &board.APIError{Status: http.StatusConflict, Code: "stale_revision", Message: "item was changed by someone else"}}
	srv := artifactServer(t, adaUser(), items, nil)
	resp := keyCall(t, srv, http.MethodPatch, itemPath(artifactID), `{"revision":1}`, "", "assemble", "sess")
	if resp.StatusCode != http.StatusConflict || items.edits != 1 || items.editIn.UserID != "user-ada" {
		t.Fatalf("%d edits %d", resp.StatusCode, items.edits)
	}
	assertExactError(t, resp, "stale_revision", "item was changed by someone else")
}

func TestListItemRevisions(t *testing.T) {
	when := time.Date(2026, 12, 15, 12, 4, 0, 0, time.UTC)
	desc := "Earlier text"
	items := &fakeBoard{revList: []board.ItemRevision{{
		Revision: 1, Title: "A", Description: &desc, EditedBy: "Ada Lovelace", EditedAt: when,
	}}}
	srv := artifactServer(t, adaUser(), items, nil)
	resp := keyCall(t, srv, http.MethodGet, revisionsPath(artifactID), "", "", "", "sess")
	raw := readBody(t, resp)
	var body struct {
		Revisions []struct {
			Revision int     `json:"revision"`
			Title    string  `json:"title"`
			EditedBy string  `json:"editedBy"`
			Desc     *string `json:"description"`
		} `json:"revisions"`
	}
	if resp.StatusCode != http.StatusOK || json.Unmarshal([]byte(raw), &body) != nil || items.revGets != 1 || items.revID != artifactID || len(body.Revisions) != 1 {
		t.Fatalf("%d %s", resp.StatusCode, raw)
	}
	got := body.Revisions[0]
	if got.Revision != 1 || got.Title != "A" || got.EditedBy != "Ada Lovelace" || got.Desc == nil || *got.Desc != desc {
		t.Fatalf("%+v", got)
	}
	items.revErr = &board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "item not found"}
	missing := keyCall(t, srv, http.MethodGet, revisionsPath(artifactID), "", "", "", "sess")
	if missing.StatusCode != http.StatusNotFound {
		t.Fatalf("missing %d", missing.StatusCode)
	}
	assertExactError(t, missing, "not_found", "item not found")
}

func TestUpdateItemErrors(t *testing.T) {
	items := &fakeBoard{editErr: &board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "item not found"}}
	srv := artifactServer(t, adaUser(), items, nil)
	missing := keyCall(t, srv, http.MethodPatch, itemPath("no-such-item"), `{"revision":1,"title":"B"}`, "", "assemble", "sess")
	if missing.StatusCode != http.StatusNotFound || items.editID != "no-such-item" {
		t.Fatalf("missing %d %s", missing.StatusCode, items.editID)
	}
	assertExactError(t, missing, "not_found", "item not found")

	items.editErr = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "unknown user"}
	bad := keyCall(t, srv, http.MethodPatch, itemPath(artifactID), `{"revision":1}`, "", "assemble", "sess")
	if bad.StatusCode != http.StatusBadRequest {
		t.Fatalf("board %d", bad.StatusCode)
	}
	assertExactError(t, bad, "invalid_request", "unknown user")

	before := items.edits
	for _, body := range []string{"not-json", `{"revision":1,"userId":"user-other"}`, `{"title":"B"}`} {
		resp := keyCall(t, srv, http.MethodPatch, itemPath(artifactID), body, "", "assemble", "sess")
		want := "invalid JSON body"
		if body == `{"title":"B"}` {
			want = "revision is required"
		}
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s %d", body, resp.StatusCode)
		}
		assertExactError(t, resp, "invalid_request", want)
	}
	if items.edits != before {
		t.Fatalf("edits %d", items.edits)
	}

	var logs bytes.Buffer
	down := &fakeBoard{editErr: errors.New("connection refused")}
	logged := keyGateway(t, keyAccounts(), nil, down, slog.New(slog.NewJSONHandler(&logs, nil)))
	const sentinel = "SENTINEL-item-title"
	failed := keyCall(t, logged, http.MethodPatch, itemPath(artifactID), `{"revision":1,"title":"`+sentinel+`"}`, bearer(apiKeySecret), "", "")
	if failed.StatusCode != http.StatusInternalServerError {
		t.Fatalf("status %d", failed.StatusCode)
	}
	assertExactError(t, failed, "internal", "internal error")
	if text := logs.String(); !strings.Contains(text, "edit item") || !strings.Contains(text, "connection refused") || strings.Contains(text, sentinel) || strings.Contains(text, apiKeySecret) {
		t.Fatalf("log %s", text)
	}
	down.editErr = &board.APIError{Status: http.StatusConflict, Code: "other", Message: "nope"}
	other := keyCall(t, logged, http.MethodPatch, itemPath(artifactID), `{"revision":1}`, bearer(apiKeySecret), "", "")
	if other.StatusCode != http.StatusInternalServerError {
		t.Fatalf("other %d", other.StatusCode)
	}
	assertExactError(t, other, "internal", "internal error")
}

func TestUpdateItemAuth(t *testing.T) {
	items := &fakeBoard{}
	srv := artifactServer(t, adaUser(), items, nil)
	none := keyCall(t, srv, http.MethodPatch, itemPath(artifactID), `{"revision":1,"title":"B"}`, "", "assemble", "")
	if none.StatusCode != http.StatusUnauthorized {
		t.Fatalf("patch %d", none.StatusCode)
	}
	assertExactError(t, none, "unauthenticated", "authentication required")
	revs := keyCall(t, srv, http.MethodGet, revisionsPath(artifactID), "", "", "", "")
	if revs.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revisions %d", revs.StatusCode)
	}
	assertExactError(t, revs, "unauthenticated", "authentication required")
	csrf := keyCall(t, srv, http.MethodPatch, itemPath(artifactID), `{"revision":1,"title":"B"}`, "", "", "sess")
	if csrf.StatusCode != http.StatusForbidden {
		t.Fatalf("csrf %d", csrf.StatusCode)
	}
	assertExactError(t, csrf, "forbidden", "missing X-Requested-With header")
	if items.edits != 0 || items.revGets != 0 {
		t.Fatalf("board edits %d revisions %d", items.edits, items.revGets)
	}
}

func TestItemDescriptionLimit(t *testing.T) {
	raw, err := os.ReadFile("../../../../api/gateway.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if regexp.MustCompile(`maxLength:\s*5000(?:\D|$)`).Match(raw) || strings.Count(string(raw), "maxLength: 50000") != 2 {
		t.Fatalf("published description limit is wrong (%d)", strings.Count(string(raw), "maxLength: 50000"))
	}
	items := &fakeBoard{}
	srv := artifactServer(t, adaUser(), items, nil)
	okDesc := strings.Repeat("é", 50000)
	tooLong := strings.Repeat("é", 50001)
	okTitle := strings.Repeat("é", 200)
	longTitle := strings.Repeat("é", 201)
	created := keyCall(t, srv, http.MethodPost, "/api/items", `{"title":"Long","description":"`+okDesc+`"}`, "", "assemble", "sess")
	created.Body.Close()
	edited := keyCall(t, srv, http.MethodPatch, itemPath(artifactID), `{"revision":1,"description":"`+okDesc+`"}`, "", "assemble", "sess")
	edited.Body.Close()
	if created.StatusCode != http.StatusCreated || edited.StatusCode != http.StatusOK || items.creates != 1 || items.edits != 1 || items.lastIn.Description == nil || *items.lastIn.Description != okDesc || items.editIn.Description == nil || *items.editIn.Description != okDesc {
		t.Fatalf("create %d edit %d", created.StatusCode, edited.StatusCode)
	}
	for _, call := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/items", `{"title":"Long","description":"` + tooLong + `"}`},
		{http.MethodPatch, itemPath(artifactID), `{"revision":1,"description":"` + tooLong + `"}`},
	} {
		resp := keyCall(t, srv, call.method, call.path, call.body, "", "assemble", "sess")
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s %d", call.method, resp.StatusCode)
		}
		assertExactError(t, resp, "invalid_request", "description must be at most 50000 characters")
	}
	titled := keyCall(t, srv, http.MethodPatch, itemPath(artifactID), `{"revision":1,"title":"`+okTitle+`"}`, "", "assemble", "sess")
	titled.Body.Close()
	if titled.StatusCode != http.StatusOK || items.edits != 2 || items.editIn.Title == nil || *items.editIn.Title != okTitle {
		t.Fatalf("title %d edits %d", titled.StatusCode, items.edits)
	}
	over := keyCall(t, srv, http.MethodPatch, itemPath(artifactID), `{"revision":1,"title":"`+longTitle+`"}`, "", "assemble", "sess")
	if over.StatusCode != http.StatusBadRequest {
		t.Fatalf("long title %d", over.StatusCode)
	}
	assertExactError(t, over, "invalid_request", "title must be at most 200 characters")
	if items.creates != 1 || items.edits != 2 {
		t.Fatalf("stored create %d edit %d", items.creates, items.edits)
	}
}
