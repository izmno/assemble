package httpapi_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/Izmno/assemble/services/artifacts/internal/docs"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/artifacts/internal/httpapi" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/artifacts/internal/types"   // pragma: allowlist secret
)

func TestARTVERS01_AddVersion(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	created := postArtifact(t, h, "5b1e", `{"content":"# Spec\n"}`, http.StatusCreated)
	id := created["id"].(string)
	next := postArtifactVersion(t, h, id, "77aa", `{"content":"# Spec v2\n"}`, http.StatusCreated)
	if next["id"] != id || next["version"] != 2.0 || next["mediaType"] != "text/markdown" || next["createdBy"] != "77aa" {
		t.Fatalf("next %#v", next)
	}
	if next["typeId"] != created["typeId"] || next["typeVersion"] != created["typeVersion"] {
		t.Fatalf("pinned %#v from %#v", next, created)
	}
	sum := sha256.Sum256([]byte("# Spec v2\n"))
	if next["sha256"] != hex.EncodeToString(sum[:]) || next["sizeBytes"] != 10.0 {
		t.Fatalf("facts %#v", next)
	}
	assertNineFields(t, next)
	raw := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/2/raw", "", "")
	if raw.Code != http.StatusOK || raw.Body.String() != "# Spec v2\n" {
		t.Fatalf("raw %d %q", raw.Code, raw.Body.String())
	}
}

func TestARTVERS02_KeepsPinnedTypeVersion(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	typ := postType(t, h, "5b1e", `{"name":"notes","kind":"markdown","maxBytes":50}`, http.StatusCreated)
	typeID := typ["id"].(string)
	created := postArtifact(t, h, "5b1e", `{"content":"one","typeId":"`+typeID+`"}`, http.StatusCreated)
	id := created["id"].(string)
	postTypeVersion(t, h, typeID, "5b1e", `{"maxBytes":10}`, http.StatusCreated)
	next := postArtifactVersion(t, h, id, "5b1e", `{"content":"`+strings.Repeat("a", 20)+`"}`, http.StatusCreated)
	if next["typeId"] != typeID || next["typeVersion"] != 1.0 || next["sizeBytes"] != 20.0 {
		t.Fatalf("pinned %#v", next)
	}
	over := do(t, h, http.MethodPost, "/v1/artifacts/"+id+"/versions", `{"content":"`+strings.Repeat("a", 51)+`"}`, "5b1e")
	assertError(t, over, http.StatusRequestEntityTooLarge, "too_large")
	if !strings.Contains(over.Body.String(), "50") {
		t.Fatalf("pinned limit %s", over.Body.String())
	}
}

func TestARTVERS03_CallerRequired(t *testing.T) {
	h, db, blob := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	created := postArtifact(t, h, "5b1e", `{"content":"keep"}`, http.StatusCreated)
	id := created["id"].(string)
	path := "/v1/artifacts/" + id + "/versions"
	assertError(t, do(t, h, http.MethodPost, path, `{"content":"next"}`, ""), http.StatusBadRequest, "invalid_request")
	assertError(t, do(t, h, http.MethodPost, path, `{"content":"next"}`, "   "), http.StatusBadRequest, "invalid_request")
	assertError(t, do(t, h, http.MethodPost, path, `{"content":"next"}`, strings.Repeat("a", 65)), http.StatusBadRequest, "invalid_request")
	if n := countVersions(t, db); n != 1 || blob.Len() != 1 {
		t.Fatalf("stored versions %d objects %d", n, blob.Len())
	}
	ok := postArtifactVersion(t, h, id, "  "+strings.Repeat("b", 64)+"  ", `{"content":"next"}`, http.StatusCreated)
	if ok["createdBy"] != strings.Repeat("b", 64) {
		t.Fatalf("trimmed %#v", ok)
	}
}

func TestARTVERS04_BodyAndContent(t *testing.T) {
	h, db, blob := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	created := postArtifact(t, h, "5b1e", `{"content":"keep"}`, http.StatusCreated)
	id := created["id"].(string)
	path := "/v1/artifacts/" + id + "/versions"
	for _, body := range []string{
		``,
		`[]`,
		`not json`,
		`{"content":"a","typeId":"` + types.BuiltinID + `"}`,
		`{"content":"a","typeVersion":1}`,
		`{"content":"a","extra":1}`,
		`{}`,
		`{"content":null}`,
		`{"content":""}`,
		`{"content":1}`,
		"{\"content\":\"\\ud800\"}",
	} {
		assertError(t, do(t, h, http.MethodPost, path, body, "5b1e"), http.StatusBadRequest, "invalid_request")
	}
	assertError(t, doBytes(t, h, http.MethodPost, path, []byte("{\"content\":\"\xff\"}"), "5b1e"), http.StatusBadRequest, "invalid_request")
	if n := countVersions(t, db); n != 1 || blob.Len() != 1 {
		t.Fatalf("stored versions %d objects %d", n, blob.Len())
	}
	one := postArtifactVersion(t, h, id, "5b1e", `{"content":"x"}`, http.StatusCreated)
	if one["sizeBytes"] != 1.0 {
		t.Fatalf("one byte %#v", one)
	}
	spaces := postArtifactVersion(t, h, id, "5b1e", `{"content":"   "}`, http.StatusCreated)
	if spaces["sizeBytes"] != 3.0 || spaces["version"] != 3.0 {
		t.Fatalf("spaces %#v", spaces)
	}
}

func TestARTVERS05_BodyLimit(t *testing.T) {
	h, db, blob := newDocsHandler(t, httpapi.Limits{MaxArtifactBytes: 100, MaxTypeBytes: 1048576}, nil, nil)
	created := postArtifact(t, h, "5b1e", `{"content":"keep"}`, http.StatusCreated)
	id := created["id"].(string)
	bodyLimit := 2*100 + 4096
	tooBig := `{"content":"a"}` + strings.Repeat(" ", bodyLimit)
	rec := do(t, h, http.MethodPost, "/v1/artifacts/"+id+"/versions", tooBig, "5b1e")
	assertError(t, rec, http.StatusRequestEntityTooLarge, "too_large")
	if !strings.Contains(rec.Body.String(), "100") {
		t.Fatalf("global limit %s", rec.Body.String())
	}
	if n := countVersions(t, db); n != 1 || blob.Len() != 1 {
		t.Fatalf("stored after body limit")
	}
}

func TestARTVERS06_UnknownArtifact(t *testing.T) {
	h, db, blob := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	assertError(t, do(t, h, http.MethodPost, "/v1/artifacts/not-a-uuid/versions", `{"content":"a"}`, "5b1e"), http.StatusNotFound, "not_found")
	assertError(t, do(t, h, http.MethodPost, "/v1/artifacts/00000000-0000-4000-8000-000000000099/versions", `{"content":"a"}`, "5b1e"), http.StatusNotFound, "not_found")
	if n := countVersions(t, db); n != 0 || blob.Len() != 0 {
		t.Fatalf("stored versions %d objects %d", n, blob.Len())
	}
}

func TestARTVERS07_UnknownWhenStorageDown(t *testing.T) {
	h, _, blob := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	blob.Fail(errors.New("connection refused"))
	assertError(t, do(t, h, http.MethodPost, "/v1/artifacts/00000000-0000-4000-8000-000000000099/versions", `{"content":"a"}`, "5b1e"), http.StatusNotFound, "not_found")
	assertError(t, do(t, h, http.MethodPost, "/v1/artifacts/not-a-uuid/versions", `{"content":"a"}`, "5b1e"), http.StatusNotFound, "not_found")
}

func TestARTVERS08_StorageUnreachable(t *testing.T) {
	h, db, blob := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	created := postArtifact(t, h, "5b1e", `{"content":"kept"}`, http.StatusCreated)
	id := created["id"].(string)
	blob.Fail(errors.New("connection refused"))
	assertError(t, do(t, h, http.MethodPost, "/v1/artifacts/"+id+"/versions", `{"content":"new"}`, "5b1e"), http.StatusServiceUnavailable, "storage_unavailable")
	if n := countVersions(t, db); n != 1 {
		t.Fatalf("versions %d", n)
	}
	latest := do(t, h, http.MethodGet, "/v1/artifacts/"+id, "", "")
	if latest.Code != http.StatusOK {
		t.Fatalf("latest %d %s", latest.Code, latest.Body.String())
	}
	list := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions", "", "")
	if list.Code != http.StatusOK {
		t.Fatalf("list %d %s", list.Code, list.Body.String())
	}
	facts := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1", "", "")
	if facts.Code != http.StatusOK {
		t.Fatalf("facts %d %s", facts.Code, facts.Body.String())
	}
}

func TestARTVERS09_ConcurrentAdds(t *testing.T) {
	h, db, blob := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	created := postArtifact(t, h, "5b1e", `{"content":"v1"}`, http.StatusCreated)
	id := created["id"].(string)

	const total = 10
	type result struct {
		code    int
		version float64
		content string
	}
	out := make([]result, total)
	var wg sync.WaitGroup
	for i := 0; i < total; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			content := fmt.Sprintf("artifact-%d", i)
			rec := do(t, h, http.MethodPost, "/v1/artifacts/"+id+"/versions", `{"content":"`+content+`"}`, "5b1e")
			out[i].code = rec.Code
			out[i].content = content
			if rec.Code == http.StatusCreated {
				var body map[string]any
				_ = json.Unmarshal(rec.Body.Bytes(), &body)
				out[i].version, _ = body["version"].(float64)
			}
		}(i)
	}
	wg.Wait()
	seen := map[float64]string{}
	for i, row := range out {
		if row.code != http.StatusCreated {
			t.Fatalf("status %#v", out)
		}
		if row.version < 2 || row.version > 11 || seen[row.version] != "" {
			t.Fatalf("versions %#v", out)
		}
		seen[row.version] = row.content
		raw := do(t, h, http.MethodGet, fmt.Sprintf("/v1/artifacts/%s/versions/%d/raw", id, int(row.version)), "", "")
		if raw.Code != http.StatusOK || raw.Body.String() != row.content {
			t.Fatalf("artifact %d raw %d %q", i, raw.Code, raw.Body.String())
		}
	}
	if len(seen) != 10 {
		t.Fatalf("seen %#v", seen)
	}
	if countVersions(t, db) != 11 || blob.Len() != 11 {
		t.Fatalf("stored versions %d objects %d", countVersions(t, db), blob.Len())
	}
	first := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/raw", "", "")
	if first.Body.String() != "v1" {
		t.Fatalf("first %q", first.Body.String())
	}
}

func TestARTVERS10_ReadLatest(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	created := postArtifact(t, h, "5b1e", `{"content":"one"}`, http.StatusCreated)
	id := created["id"].(string)
	first := do(t, h, http.MethodGet, "/v1/artifacts/"+id, "", "")
	if first.Code != http.StatusOK {
		t.Fatalf("latest %d %s", first.Code, first.Body.String())
	}
	var got map[string]any
	if err := json.Unmarshal(first.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	assertSameVersion(t, got, created)
	next := postArtifactVersion(t, h, id, "77aa", `{"content":"two"}`, http.StatusCreated)
	latest := do(t, h, http.MethodGet, "/v1/artifacts/"+id, "", "")
	if latest.Code != http.StatusOK {
		t.Fatalf("latest %d %s", latest.Code, latest.Body.String())
	}
	if err := json.Unmarshal(latest.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	assertSameVersion(t, got, next)
}

func TestARTVERS11_ListVersions(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	created := postArtifact(t, h, "5b1e", `{"content":"one"}`, http.StatusCreated)
	id := created["id"].(string)
	single := listArtifactVersions(t, h, id)
	if len(single) != 1 {
		t.Fatalf("single %#v", single)
	}
	assertSameVersion(t, single[0], created)
	second := postArtifactVersion(t, h, id, "5b1e", `{"content":"two"}`, http.StatusCreated)
	third := postArtifactVersion(t, h, id, "77aa", `{"content":"three"}`, http.StatusCreated)
	got := listArtifactVersions(t, h, id)
	if len(got) != 3 {
		t.Fatalf("list %#v", got)
	}
	assertSameVersion(t, got[0], third)
	assertSameVersion(t, got[1], second)
	assertSameVersion(t, got[2], created)
}

func TestARTVERS12_UnknownReads(t *testing.T) {
	h, _, blob := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	created := postArtifact(t, h, "5b1e", `{"content":"kept"}`, http.StatusCreated)
	id := created["id"].(string)
	for _, path := range []string{
		"/v1/artifacts/00000000-0000-4000-8000-000000000099",
		"/v1/artifacts/not-a-uuid",
		"/v1/artifacts/00000000-0000-4000-8000-000000000099/versions",
		"/v1/artifacts/not-a-uuid/versions",
	} {
		assertError(t, do(t, h, http.MethodGet, path, "", ""), http.StatusNotFound, "not_found")
	}
	blob.Fail(errors.New("connection refused"))
	if rec := do(t, h, http.MethodGet, "/v1/artifacts/"+id, "", ""); rec.Code != http.StatusOK {
		t.Fatalf("latest %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions", "", ""); rec.Code != http.StatusOK {
		t.Fatalf("list %d %s", rec.Code, rec.Body.String())
	}
}

func TestARTVERS13_VersionsStayImmutable(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	created := postArtifact(t, h, "5b1e", `{"content":"keep"}`, http.StatusCreated)
	id := created["id"].(string)
	next := postArtifactVersion(t, h, id, "5b1e", `{"content":"next"}`, http.StatusCreated)
	beforeFacts := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1", "", "")
	beforeRaw := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/raw", "", "")
	for _, path := range []string{"/v1/artifacts/" + id, "/v1/artifacts/" + id + "/versions"} {
		for _, method := range []string{http.MethodPut, http.MethodPatch, http.MethodDelete} {
			rec := do(t, h, method, path, `{"content":"other"}`, "5b1e")
			if rec.Code != http.StatusMethodNotAllowed {
				t.Fatalf("%s %s status %d %s", method, path, rec.Code, rec.Body.String())
			}
		}
	}
	afterFacts := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1", "", "")
	afterRaw := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/raw", "", "")
	if beforeFacts.Body.String() != afterFacts.Body.String() || beforeRaw.Body.String() != "keep" || afterRaw.Body.String() != "keep" {
		t.Fatalf("changed facts or bytes")
	}
	if rec := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/2", "", ""); rec.Code != http.StatusOK {
		t.Fatalf("second %d", rec.Code)
	}
	var got map[string]any
	if err := json.Unmarshal(do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/2", "", "").Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	assertSameVersion(t, got, next)
}

func TestARTVERS14_ExistingReadsUnchanged(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	created := postArtifact(t, h, "5b1e", `{"content":"# Title\n"}`, http.StatusCreated)
	id := created["id"].(string)
	postArtifactVersion(t, h, id, "5b1e", `{"content":"later"}`, http.StatusCreated)
	facts := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1", "", "")
	if facts.Code != http.StatusOK {
		t.Fatalf("facts %d %s", facts.Code, facts.Body.String())
	}
	var got map[string]any
	if err := json.Unmarshal(facts.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	assertSameVersion(t, got, created)
	raw := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/raw", "", "")
	if raw.Code != http.StatusOK || raw.Body.String() != "# Title\n" {
		t.Fatalf("raw %d %q", raw.Code, raw.Body.String())
	}
	rendered := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/rendered", "", "")
	if rendered.Code != http.StatusOK || !strings.Contains(rendered.Body.String(), "<h1>") {
		t.Fatalf("rendered %d %s", rendered.Code, rendered.Body.String())
	}
	text := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/text", "", "")
	if text.Code != http.StatusOK || text.Body.String() != "Title\n" {
		t.Fatalf("text %d %q", text.Code, text.Body.String())
	}
}

func TestARTVERS_CheckOrder(t *testing.T) {
	h, _, blob := newDocsHandler(t, httpapi.Limits{MaxArtifactBytes: 8, MaxTypeBytes: 1048576}, nil, nil)
	unknown := "/v1/artifacts/00000000-0000-4000-8000-000000000099/versions"
	assertError(t, do(t, h, http.MethodPost, unknown, `{"content":"a"}`, ""), http.StatusBadRequest, "invalid_request")
	bodyLimit := 2*8 + 4096
	tooBig := `{"content":"a"}` + strings.Repeat(" ", bodyLimit)
	assertError(t, do(t, h, http.MethodPost, unknown, tooBig, ""), http.StatusBadRequest, "invalid_request")
	rec := do(t, h, http.MethodPost, unknown, tooBig, "5b1e")
	assertError(t, rec, http.StatusRequestEntityTooLarge, "too_large")
	assertError(t, do(t, h, http.MethodPost, unknown, `[]`, "5b1e"), http.StatusBadRequest, "invalid_request")
	assertError(t, do(t, h, http.MethodPost, unknown, `{"content":""}`, "5b1e"), http.StatusBadRequest, "invalid_request")
	assertError(t, do(t, h, http.MethodPost, unknown, `{"content":"123456789"}`, "5b1e"), http.StatusNotFound, "not_found")
	created := postArtifact(t, h, "5b1e", `{"content":"12345678"}`, http.StatusCreated)
	id := created["id"].(string)
	over := do(t, h, http.MethodPost, "/v1/artifacts/"+id+"/versions", `{"content":"123456789"}`, "5b1e")
	assertError(t, over, http.StatusRequestEntityTooLarge, "too_large")
	if !strings.Contains(over.Body.String(), "8") {
		t.Fatalf("effective %s", over.Body.String())
	}
	blob.Fail(errors.New("connection refused"))
	assertError(t, do(t, h, http.MethodPost, "/v1/artifacts/"+id+"/versions", `{"content":"123456789"}`, "5b1e"), http.StatusRequestEntityTooLarge, "too_large")
}

func TestARTVERS_InsertFailureCleansObject(t *testing.T) {
	h, db, blob := newDocsHandler(t, httpapi.Limits{}, func(inner docs.Store) docs.Store {
		return failAppend{inner: inner}
	}, nil)
	created := postArtifact(t, h, "5b1e", `{"content":"keep"}`, http.StatusCreated)
	id := created["id"].(string)
	assertError(t, do(t, h, http.MethodPost, "/v1/artifacts/"+id+"/versions", `{"content":"lost"}`, "5b1e"), http.StatusInternalServerError, "internal")
	if countVersions(t, db) != 1 || blob.Len() != 1 {
		t.Fatalf("stored versions %d objects %d", countVersions(t, db), blob.Len())
	}
	raw := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/raw", "", "")
	if raw.Body.String() != "keep" {
		t.Fatalf("first %q", raw.Body.String())
	}
	assertError(t, do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/2", "", ""), http.StatusNotFound, "not_found")
}

func TestARTVERS_ReadsNeedNoCaller(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	created := postArtifact(t, h, "5b1e", `{"content":"hello"}`, http.StatusCreated)
	id := created["id"].(string)
	if rec := do(t, h, http.MethodGet, "/v1/artifacts/"+id, "", ""); rec.Code != http.StatusOK {
		t.Fatalf("latest %d", rec.Code)
	}
	if rec := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions", "", ""); rec.Code != http.StatusOK {
		t.Fatalf("list %d", rec.Code)
	}
}

func postArtifactVersion(t *testing.T, h http.Handler, id, user, body string, want int) map[string]any {
	t.Helper()
	rec := do(t, h, http.MethodPost, "/v1/artifacts/"+id+"/versions", body, user)
	if rec.Code != want {
		t.Fatalf("status %d want %d body %s", rec.Code, want, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func listArtifactVersions(t *testing.T, h http.Handler, id string) []map[string]any {
	t.Helper()
	rec := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Versions []map[string]any `json:"versions"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out.Versions
}

type failAppend struct {
	inner docs.Store
}

func (f failAppend) Insert(ctx context.Context, v docs.VersionFacts) error {
	return f.inner.Insert(ctx, v)
}

func (f failAppend) Get(ctx context.Context, artifactID string, version int) (docs.VersionFacts, error) {
	return f.inner.Get(ctx, artifactID, version)
}

func (f failAppend) Latest(ctx context.Context, artifactID string) (docs.VersionFacts, error) {
	return f.inner.Latest(ctx, artifactID)
}

func (f failAppend) List(ctx context.Context, artifactID string) ([]docs.VersionFacts, error) {
	return f.inner.List(ctx, artifactID)
}

func (f failAppend) Append(context.Context, docs.VersionFacts) (docs.VersionFacts, error) {
	return docs.VersionFacts{}, errors.New("insert failed")
}
