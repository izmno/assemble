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

const storedDocID = "9c2e0000-0000-4000-8000-0000000000aa"

func TestSubmitStoredDocumentByReference(t *testing.T) {
	when := time.Date(2026, 12, 28, 8, 0, 0, 0, time.UTC)
	note := "Layout as printed."
	items := &fakeBoard{submitReply: &board.Artifact{
		Version: 3, StationID: stationA, Type: "text", Status: "current",
		Content: "Pan the map\n\nDrag with one finger.", Note: &note,
		CreatedBy: "Ada Lovelace", CreatedAt: when, Inspections: []board.Inspection{},
	}}
	srv := artifactServer(t, adaUser(), items, nil)
	body := `{"artifactId":"` + storedDocID + `","artifactVersion":1,"note":"Layout as printed."}`
	resp := keyCall(t, srv, http.MethodPost, artifactPath(artifactID), body, "", "assemble", "sess")
	raw := readBody(t, resp)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("%d %s", resp.StatusCode, raw)
	}
	if items.submits != 1 || items.submitItem != artifactID || items.submitIn.UserID != "user-ada" {
		t.Fatalf("call %+v item %s", items.submitIn, items.submitItem)
	}
	if items.submitIn.ContentSet || items.submitIn.Content != "" {
		t.Fatalf("content forwarded %+v", items.submitIn)
	}
	if items.submitIn.ArtifactID == nil || *items.submitIn.ArtifactID != storedDocID || items.submitIn.ArtifactVersion == nil || *items.submitIn.ArtifactVersion != 1 {
		t.Fatalf("reference %+v", items.submitIn)
	}
	if items.submitIn.Note == nil || *items.submitIn.Note != note {
		t.Fatalf("note %+v", items.submitIn)
	}
	if !strings.Contains(raw, `"version":3`) || !strings.Contains(raw, `"content":"Pan the map\n\nDrag with one finger."`) {
		t.Fatalf("body %s", raw)
	}

	items.submitIn = board.NewArtifact{}
	keySrv := keyGateway(t, keyAccounts(), nil, items, nil)
	resp = keyCall(t, keySrv, http.MethodPost, artifactPath(artifactID), body, bearer(apiKeySecret), "", "")
	raw = readBody(t, resp)
	if resp.StatusCode != http.StatusCreated || items.submitIn.UserID != apiOwner || items.submitIn.ArtifactID == nil || *items.submitIn.ArtifactID != storedDocID {
		t.Fatalf("key %d user %s ref %+v %s", resp.StatusCode, items.submitIn.UserID, items.submitIn, raw)
	}

	other := &fakeAccounts{user: accounts.User{
		ID: "user-grace", Email: "grace@example.com", DisplayName: "Grace Hopper",
		CreatedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC),
	}}
	otherSrv := artifactServer(t, other, items, nil)
	resp = keyCall(t, otherSrv, http.MethodPost, artifactPath(artifactID), `{"artifactId":"`+storedDocID+`","artifactVersion":1}`, "", "assemble", "sess")
	raw = readBody(t, resp)
	if resp.StatusCode != http.StatusCreated || items.submitIn.UserID != "user-grace" || items.submitIn.ArtifactID == nil || *items.submitIn.ArtifactID != storedDocID {
		t.Fatalf("other user %d user %s %s", resp.StatusCode, items.submitIn.UserID, raw)
	}
}

func TestSubmitStoredDocumentRejectsInvalidReference(t *testing.T) {
	items := &fakeBoard{}
	srv := artifactServer(t, adaUser(), items, nil)
	cases := []struct {
		body, message string
	}{
		{`{"content":"hi","artifactId":"` + storedDocID + `","artifactVersion":1}`, "submit either content or artifactId with artifactVersion"},
		{`{}`, "content is required"},
		{`{"artifactId":"` + storedDocID + `"}`, "artifactId and artifactVersion are required"},
		{`{"artifactVersion":1}`, "artifactId and artifactVersion are required"},
		{`{"artifactId":"` + storedDocID + `","artifactVersion":0}`, "artifactVersion must be a positive integer"},
		{`{"artifactId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","artifactVersion":1}`, "stored document not found"},
		{`{"artifactId":"` + storedDocID + `","artifactVersion":9}`, "stored document version not found"},
		{`{"artifactId":"b81f0000-0000-4000-8000-0000000000cc","artifactVersion":1}`, "stored document kind is not supported"},
	}
	for _, tc := range cases {
		items.submitErr = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: tc.message}
		before := items.submits
		resp := keyCall(t, srv, http.MethodPost, artifactPath(artifactID), tc.body, "", "assemble", "sess")
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s status %d", tc.body, resp.StatusCode)
		}
		assertExactError(t, resp, "invalid_request", tc.message)
		if items.submits != before+1 {
			t.Fatalf("%s submits %d", tc.body, items.submits)
		}
	}
	if items.submitIn.ContentSet || items.submitIn.ArtifactID == nil {
		t.Fatalf("last forward %+v", items.submitIn)
	}

	items.submitErr = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "submit either content or artifactId with artifactVersion"}
	both := keyCall(t, srv, http.MethodPost, artifactPath(artifactID), `{"content":"hi","artifactId":"`+storedDocID+`"}`, "", "assemble", "sess")
	if both.StatusCode != http.StatusBadRequest || !items.submitIn.ContentSet || items.submitIn.Content != "hi" || items.submitIn.ArtifactID == nil || items.submitIn.ArtifactVersion != nil {
		raw := readBody(t, both)
		t.Fatalf("incomplete both %d %+v %s", both.StatusCode, items.submitIn, raw)
	}
	assertExactError(t, both, "invalid_request", "submit either content or artifactId with artifactVersion")
}

func TestListArtifactsIncludesStoredDocument(t *testing.T) {
	when := time.Date(2026, 12, 28, 8, 0, 0, 0, time.UTC)
	id := storedDocID
	version := 1
	media := "text/html"
	items := &fakeBoard{artList: []board.ArtifactSummary{
		{Version: 3, StationID: stationA, Type: "text", Status: "current", CreatedBy: "Ada", CreatedAt: when, ArtifactID: &id, ArtifactVersion: &version, MediaType: &media},
		{Version: 2, StationID: stationA, Type: "text", Status: "superseded", CreatedBy: "Ada", CreatedAt: when},
	}}
	srv := artifactServer(t, adaUser(), items, nil)
	resp := keyCall(t, srv, http.MethodGet, artifactPath(artifactID), "", "", "", "sess")
	raw := readBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%d %s", resp.StatusCode, raw)
	}
	var listed struct {
		Artifacts []struct {
			Version         int     `json:"version"`
			ArtifactID      *string `json:"artifactId"`
			ArtifactVersion *int    `json:"artifactVersion"`
			MediaType       *string `json:"mediaType"`
		} `json:"artifacts"`
	}
	if err := json.Unmarshal([]byte(raw), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Artifacts) != 2 {
		t.Fatalf("list %s", raw)
	}
	stored, legacy := listed.Artifacts[0], listed.Artifacts[1]
	if stored.Version != 3 || stored.ArtifactID == nil || *stored.ArtifactID != storedDocID || stored.ArtifactVersion == nil || *stored.ArtifactVersion != 1 || stored.MediaType == nil || *stored.MediaType != "text/html" {
		t.Fatalf("stored %+v %s", stored, raw)
	}
	if legacy.Version != 2 || legacy.ArtifactID != nil || legacy.ArtifactVersion != nil || legacy.MediaType != nil {
		t.Fatalf("legacy %+v %s", legacy, raw)
	}
	for _, want := range []string{`"artifactId":null`, `"artifactVersion":null`, `"mediaType":null`, `"artifactId":"` + storedDocID + `"`, `"artifactVersion":1`, `"mediaType":"text/html"`} {
		if !strings.Contains(raw, want) {
			t.Fatalf("missing %s in %s", want, raw)
		}
	}
}

func TestSubmitArtifactMapsStorageAndClaimErrors(t *testing.T) {
	items := &fakeBoard{}
	srv := artifactServer(t, adaUser(), items, nil)
	body := `{"artifactId":"` + storedDocID + `","artifactVersion":1}`

	items.submitErr = &board.APIError{Status: http.StatusServiceUnavailable, Code: "storage_unavailable", Message: "artifact storage is unavailable"}
	resp := keyCall(t, srv, http.MethodPost, artifactPath(artifactID), body, "", "assemble", "sess")
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("storage %d", resp.StatusCode)
	}
	assertExactError(t, resp, "storage_unavailable", "artifact storage is unavailable")

	items.submitErr = &board.APIError{Status: http.StatusServiceUnavailable, Code: "storage_unavailable"}
	fallback := keyCall(t, srv, http.MethodPost, artifactPath(artifactID), body, "", "assemble", "sess")
	if fallback.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("fallback %d", fallback.StatusCode)
	}
	assertExactError(t, fallback, "storage_unavailable", "artifact storage is unavailable")

	items.submitErr = &board.APIError{Status: http.StatusConflict, Code: "already_claimed", Message: "item is claimed by someone else"}
	claimed := keyCall(t, srv, http.MethodPost, artifactPath(artifactID), body, "", "assemble", "sess")
	if claimed.StatusCode != http.StatusConflict {
		t.Fatalf("claimed %d", claimed.StatusCode)
	}
	assertExactError(t, claimed, "already_claimed", "item is claimed by someone else")

	items.submitErr = &board.APIError{Status: http.StatusServiceUnavailable, Code: "unavailable", Message: "stations service is unavailable"}
	other := keyCall(t, srv, http.MethodPost, artifactPath(artifactID), body, "", "assemble", "sess")
	if other.StatusCode != http.StatusInternalServerError {
		t.Fatalf("other 503 %d", other.StatusCode)
	}
	assertExactError(t, other, "internal", "internal error")
}

func TestSubmitStoredDocumentKeepsAuthAndInline(t *testing.T) {
	items := &fakeBoard{}
	srv := artifactServer(t, adaUser(), items, nil)
	ref := `{"artifactId":"` + storedDocID + `","artifactVersion":1}`

	missing := keyCall(t, srv, http.MethodPost, artifactPath(artifactID), ref, "", "", "sess")
	if missing.StatusCode != http.StatusForbidden {
		t.Fatalf("csrf %d", missing.StatusCode)
	}
	assertExactError(t, missing, "forbidden", "missing X-Requested-With header")
	if items.submits != 0 {
		t.Fatalf("submits %d", items.submits)
	}

	anon := keyCall(t, srv, http.MethodPost, artifactPath(artifactID), ref, "", "assemble", "")
	if anon.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anon %d", anon.StatusCode)
	}
	assertExactError(t, anon, "unauthenticated", "authentication required")

	inline := keyCall(t, srv, http.MethodPost, artifactPath(artifactID), `{"content":"# Hello"}`, "", "assemble", "sess")
	raw := readBody(t, inline)
	if inline.StatusCode != http.StatusCreated || items.submitIn.Content != "# Hello" || !items.submitIn.ContentSet || items.submitIn.ArtifactID != nil {
		t.Fatalf("inline %d %+v %s", inline.StatusCode, items.submitIn, raw)
	}
	if !strings.Contains(raw, `"content":"# Hello"`) {
		t.Fatalf("inline body %s", raw)
	}

	bad := keyCall(t, srv, http.MethodPost, artifactPath(artifactID), `{"artifactId":1,"artifactVersion":1}`, "", "assemble", "sess")
	if bad.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad json %d", bad.StatusCode)
	}
	assertExactError(t, bad, "invalid_request", "invalid JSON body")
}
