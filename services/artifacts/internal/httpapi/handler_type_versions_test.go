package httpapi_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/Izmno/assemble/services/artifacts/internal/httpapi" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/artifacts/internal/types"   // pragma: allowlist secret
)

func TestARTTVER01_AddVersion(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{})
	created := postType(t, h, "5b1e", `{"name":"spec-markdown","kind":"markdown","maxBytes":200000}`, http.StatusCreated)
	id := created["id"].(string)
	next := postTypeVersion(t, h, id, "77aa", `{"baseVersion":1,"maxBytes":1000}`, http.StatusCreated)
	if next["id"] != id || next["name"] != "spec-markdown" || next["kind"] != "markdown" || next["version"] != 2.0 {
		t.Fatalf("next %#v", next)
	}
	if next["mediaType"] != "text/markdown" || next["maxBytes"] != 1000.0 || next["createdBy"] != "77aa" {
		t.Fatalf("fields %#v", next)
	}
	assertEightFields(t, next)
	first := getTypeVersion(t, h, id, "1")
	assertSameType(t, first, created)
}

func TestARTTVER02_AnyCallerCanAddVersion(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{})
	created := postType(t, h, "5b1e", `{"name":"notes","kind":"markdown"}`, http.StatusCreated)
	id := created["id"].(string)
	a := postTypeVersion(t, h, id, "5b1e", `{}`, http.StatusCreated)
	b := postTypeVersion(t, h, id, "77aa", `{"baseVersion":null}`, http.StatusCreated)
	if a["createdBy"] != "5b1e" || a["version"] != 2.0 || b["createdBy"] != "77aa" || b["version"] != 3.0 {
		t.Fatalf("versions %#v %#v", a, b)
	}
}

func TestARTTVER03_CallerRequired(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{})
	created := postType(t, h, "5b1e", `{"name":"notes","kind":"markdown"}`, http.StatusCreated)
	id := created["id"].(string)
	assertError(t, do(t, h, http.MethodPost, "/v1/types/"+id+"/versions", `{}`, ""), http.StatusBadRequest, "invalid_request")
	assertError(t, do(t, h, http.MethodPost, "/v1/types/"+id+"/versions", `{}`, "   "), http.StatusBadRequest, "invalid_request")
	assertError(t, do(t, h, http.MethodPost, "/v1/types/"+id+"/versions", `{}`, strings.Repeat("a", 65)), http.StatusBadRequest, "invalid_request")
	if got := getType(t, h, id); got["version"] != 1.0 {
		t.Fatalf("changed %#v", got)
	}
	ok := postTypeVersion(t, h, id, "  "+strings.Repeat("b", 64)+"  ", `{}`, http.StatusCreated)
	if ok["createdBy"] != strings.Repeat("b", 64) {
		t.Fatalf("trimmed %#v", ok)
	}
}

func TestARTTVER04_BodyAndFields(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{MaxArtifactBytes: 10485760, MaxTypeBytes: 1048576})
	created := postType(t, h, "5b1e", `{"name":"notes","kind":"markdown"}`, http.StatusCreated)
	id := created["id"].(string)
	path := "/v1/types/" + id + "/versions"
	for _, body := range []string{
		``,
		`[]`,
		`not json`,
		`{"name":"other"}`,
		`{"kind":"markdown"}`,
		`{"extra":1}`,
		`{"baseVersion":0}`,
		`{"baseVersion":-1}`,
		`{"baseVersion":1.5}`,
		`{"baseVersion":"1"}`,
		`{"baseVersion":2147483648}`,
		`{"maxBytes":0}`,
		`{"maxBytes":-1}`,
		`{"maxBytes":1.5}`,
		`{"maxBytes":"10"}`,
		`{"maxBytes":2147483648}`,
	} {
		assertError(t, do(t, h, http.MethodPost, path, body, "5b1e"), http.StatusBadRequest, "invalid_request")
	}
	big := `{}` + strings.Repeat(" ", 1048577-2)
	assertError(t, do(t, h, http.MethodPost, path, big, "5b1e"), http.StatusBadRequest, "invalid_request")
	if got := getType(t, h, id); got["version"] != 1.0 {
		t.Fatalf("changed %#v", got)
	}
}

func TestARTTVER05_MaxBytesOnNewVersion(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{})
	created := postType(t, h, "5b1e", `{"name":"notes","kind":"markdown","maxBytes":50}`, http.StatusCreated)
	id := created["id"].(string)
	omitted := postTypeVersion(t, h, id, "5b1e", `{}`, http.StatusCreated)
	if omitted["maxBytes"] != nil || omitted["version"] != 2.0 {
		t.Fatalf("omitted %#v", omitted)
	}
	n := postTypeVersion(t, h, id, "5b1e", `{"maxBytes":null}`, http.StatusCreated)
	if n["maxBytes"] != nil || n["version"] != 3.0 {
		t.Fatalf("null %#v", n)
	}
	one := postTypeVersion(t, h, id, "5b1e", `{"maxBytes":1}`, http.StatusCreated)
	if one["maxBytes"] != 1.0 {
		t.Fatalf("one %#v", one)
	}
	first := getTypeVersion(t, h, id, "1")
	if first["maxBytes"] != 50.0 {
		t.Fatalf("first %#v", first)
	}
}

func TestARTTVER06_LimitAboveGlobal(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{MaxArtifactBytes: 10485760, MaxTypeBytes: 1048576})
	created := postType(t, h, "5b1e", `{"name":"notes","kind":"markdown"}`, http.StatusCreated)
	id := created["id"].(string)
	assertError(t, do(t, h, http.MethodPost, "/v1/types/"+id+"/versions", `{"maxBytes":10485761}`, "5b1e"), http.StatusBadRequest, "limit_above_global")
	ok := postTypeVersion(t, h, id, "5b1e", `{"maxBytes":10485760}`, http.StatusCreated)
	if ok["maxBytes"] != 10485760.0 {
		t.Fatalf("exact %#v", ok)
	}
}

func TestARTTVER07_UnknownType(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{})
	assertError(t, do(t, h, http.MethodPost, "/v1/types/7a31/versions", `{}`, "5b1e"), http.StatusNotFound, "not_found")
	assertError(t, do(t, h, http.MethodPost, "/v1/types/00000000-0000-4000-8000-000000000099/versions", `{}`, "5b1e"), http.StatusNotFound, "not_found")
}

func TestARTTVER08_BuiltinReadOnly(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{})
	assertError(t, do(t, h, http.MethodPost, "/v1/types/"+types.BuiltinID+"/versions", `{}`, "5b1e"), http.StatusConflict, "type_read_only")
	assertError(t, do(t, h, http.MethodPost, "/v1/types/"+types.BuiltinID+"/versions", `{"baseVersion":1}`, "5b1e"), http.StatusConflict, "type_read_only")
	got := getType(t, h, types.BuiltinID)
	if got["version"] != 1.0 {
		t.Fatalf("builtin %#v", got)
	}
}

func TestARTTVER09_VersionConflict(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{})
	created := postType(t, h, "5b1e", `{"name":"notes","kind":"markdown"}`, http.StatusCreated)
	id := created["id"].(string)
	postTypeVersion(t, h, id, "5b1e", `{"baseVersion":1}`, http.StatusCreated)
	assertError(t, do(t, h, http.MethodPost, "/v1/types/"+id+"/versions", `{"baseVersion":1}`, "5b1e"), http.StatusConflict, "version_conflict")
	if got := getType(t, h, id); got["version"] != 2.0 {
		t.Fatalf("latest %#v", got)
	}
}

func TestARTTVER10_ReadExactVersion(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{})
	created := postType(t, h, "5b1e", `{"name":"notes","kind":"markdown","maxBytes":9}`, http.StatusCreated)
	id := created["id"].(string)
	next := postTypeVersion(t, h, id, "77aa", `{"maxBytes":3}`, http.StatusCreated)
	got := getTypeVersion(t, h, id, "2")
	assertSameType(t, got, next)
}

func TestARTTVER11_UnknownVersion(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{})
	created := postType(t, h, "5b1e", `{"name":"notes","kind":"markdown"}`, http.StatusCreated)
	id := created["id"].(string)
	for _, path := range []string{
		"/v1/types/" + id + "/versions/2",
		"/v1/types/" + id + "/versions/0",
		"/v1/types/" + id + "/versions/4294967297",
		"/v1/types/00000000-0000-4000-8000-000000000099/versions/1",
		"/v1/types/not-a-uuid/versions/1",
		"/v1/types/not-a-uuid/versions/0",
	} {
		assertError(t, do(t, h, http.MethodGet, path, "", ""), http.StatusNotFound, "not_found")
	}
}

func TestARTTVER12_BuiltinVersionReadable(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{})
	got := getTypeVersion(t, h, types.BuiltinID, "1")
	if got["id"] != types.BuiltinID || got["name"] != "markdown" || got["version"] != 1.0 || got["createdBy"] != nil {
		t.Fatalf("builtin %#v", got)
	}
}

func TestARTTVER13_ConcurrentAdds(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{})
	created := postType(t, h, "5b1e", `{"name":"race","kind":"markdown"}`, http.StatusCreated)
	id := created["id"].(string)

	var wg sync.WaitGroup
	codes := make([]int, 10)
	versions := make([]float64, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			rec := do(t, h, http.MethodPost, "/v1/types/"+id+"/versions", `{}`, "5b1e")
			codes[i] = rec.Code
			if rec.Code == http.StatusCreated {
				var out map[string]any
				_ = json.Unmarshal(rec.Body.Bytes(), &out)
				versions[i], _ = out["version"].(float64)
			}
		}(i)
	}
	wg.Wait()
	seen := map[float64]bool{}
	for i, code := range codes {
		if code != http.StatusCreated {
			t.Fatalf("open race status %v", codes)
		}
		if versions[i] < 2 || versions[i] > 11 || seen[versions[i]] {
			t.Fatalf("open race versions %v", versions)
		}
		seen[versions[i]] = true
	}
	if got := getType(t, h, id); got["version"] != 11.0 {
		t.Fatalf("latest %#v", got)
	}

	created = postType(t, h, "5b1e", `{"name":"locked","kind":"markdown"}`, http.StatusCreated)
	id = created["id"].(string)
	codes = make([]int, 10)
	versions = make([]float64, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			rec := do(t, h, http.MethodPost, "/v1/types/"+id+"/versions", `{"baseVersion":1}`, "5b1e")
			codes[i] = rec.Code
			if rec.Code == http.StatusCreated {
				var out map[string]any
				_ = json.Unmarshal(rec.Body.Bytes(), &out)
				versions[i], _ = out["version"].(float64)
			}
		}(i)
	}
	wg.Wait()
	createdN, conflictN := 0, 0
	for i, code := range codes {
		switch code {
		case http.StatusCreated:
			createdN++
			if versions[i] != 2 {
				t.Fatalf("locked version %v", versions)
			}
		case http.StatusConflict:
			conflictN++
		default:
			t.Fatalf("locked race status %v", codes)
		}
	}
	if createdN != 1 || conflictN != 9 {
		t.Fatalf("locked race created %d conflict %d codes %v", createdN, conflictN, codes)
	}
	if got := getType(t, h, id); got["version"] != 2.0 {
		t.Fatalf("locked latest %#v", got)
	}
}

func TestARTTVER14_VersionPathDigits(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{})
	created := postType(t, h, "5b1e", `{"name":"notes","kind":"markdown"}`, http.StatusCreated)
	id := created["id"].(string)
	for _, path := range []string{
		"/v1/types/" + id + "/versions/one",
		"/v1/types/" + id + "/versions/1.0",
		"/v1/types/" + id + "/versions/-1",
		"/v1/types/" + id + "/versions/+1",
		"/v1/types/not-a-uuid/versions/one",
	} {
		assertError(t, do(t, h, http.MethodGet, path, "", ""), http.StatusBadRequest, "invalid_request")
	}
}

func TestARTTVER15_ReadNeedsNoCaller(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{})
	created := postType(t, h, "5b1e", `{"name":"notes","kind":"markdown"}`, http.StatusCreated)
	id := created["id"].(string)
	rec := do(t, h, http.MethodGet, "/v1/types/"+id+"/versions/1", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d %s", rec.Code, rec.Body.String())
	}
}

func TestARTTVER16_OmittedMaxBytesClearsLimit(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{})
	created := postType(t, h, "5b1e", `{"name":"notes","kind":"markdown","maxBytes":80}`, http.StatusCreated)
	id := created["id"].(string)
	next := postTypeVersion(t, h, id, "5b1e", `{"baseVersion":1}`, http.StatusCreated)
	if next["maxBytes"] != nil {
		t.Fatalf("cleared %#v", next)
	}
	first := getTypeVersion(t, h, id, "1")
	if first["maxBytes"] != 80.0 {
		t.Fatalf("kept %#v", first)
	}
}

func TestARTTVER17_VersionsStayImmutable(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{})
	created := postType(t, h, "5b1e", `{"name":"notes","kind":"markdown","maxBytes":12}`, http.StatusCreated)
	id := created["id"].(string)
	before := getTypeVersion(t, h, id, "1")
	for _, method := range []string{http.MethodPatch, http.MethodPut, http.MethodDelete} {
		rec := do(t, h, method, "/v1/types/"+id+"/versions/1", `{"maxBytes":1}`, "5b1e")
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s status %d %s", method, rec.Code, rec.Body.String())
		}
	}
	after := getTypeVersion(t, h, id, "1")
	assertSameType(t, before, after)
}

func TestARTTVER18_ListAndReadShowLatest(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{})
	created := postType(t, h, "5b1e", `{"name":"notes","kind":"markdown","maxBytes":12}`, http.StatusCreated)
	id := created["id"].(string)
	next := postTypeVersion(t, h, id, "77aa", `{"maxBytes":4}`, http.StatusCreated)
	got := getType(t, h, id)
	assertSameType(t, got, next)
	found := false
	for _, row := range listTypes(t, h) {
		if row["id"] == id {
			found = true
			assertSameType(t, row, next)
		}
		if row["id"] == types.BuiltinID && row["version"] != 1.0 {
			t.Fatalf("builtin %#v", row)
		}
	}
	if !found {
		t.Fatal("latest type missing from list")
	}
}

func TestARTTVER_BuiltinVersion2NotFound(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{})
	assertError(t, do(t, h, http.MethodGet, "/v1/types/"+types.BuiltinID+"/versions/2", "", ""), http.StatusNotFound, "not_found")
}

func TestARTTVER_InvalidBodyBeforeReadOnly(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{})
	assertError(t, do(t, h, http.MethodPost, "/v1/types/"+types.BuiltinID+"/versions", `{"name":"other"}`, "5b1e"), http.StatusBadRequest, "invalid_request")
	assertError(t, do(t, h, http.MethodPost, "/v1/types/"+types.BuiltinID+"/versions", `[]`, "5b1e"), http.StatusBadRequest, "invalid_request")
	got := getType(t, h, types.BuiltinID)
	if got["version"] != 1.0 {
		t.Fatalf("builtin %#v", got)
	}
}

func TestARTTVER_BaseVersionAboveLatest(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{})
	created := postType(t, h, "5b1e", `{"name":"notes","kind":"markdown"}`, http.StatusCreated)
	id := created["id"].(string)
	assertError(t, do(t, h, http.MethodPost, "/v1/types/"+id+"/versions", `{"baseVersion":2}`, "5b1e"), http.StatusConflict, "version_conflict")
	if got := getType(t, h, id); got["version"] != 1.0 {
		t.Fatalf("changed %#v", got)
	}
}

func TestARTTVER_CheckOrder(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{MaxArtifactBytes: 100, MaxTypeBytes: 1048576})
	assertError(t, do(t, h, http.MethodPost, "/v1/types/not-a-uuid/versions", `{"name":"x"}`, ""), http.StatusBadRequest, "invalid_request")
	assertError(t, do(t, h, http.MethodPost, "/v1/types/"+types.BuiltinID+"/versions", `{"maxBytes":101}`, "5b1e"), http.StatusBadRequest, "limit_above_global")
	assertError(t, do(t, h, http.MethodPost, "/v1/types/"+types.BuiltinID+"/versions", `{"baseVersion":9}`, "5b1e"), http.StatusConflict, "type_read_only")
	assertError(t, do(t, h, http.MethodPost, "/v1/types/00000000-0000-4000-8000-000000000099/versions", `{"maxBytes":101}`, "5b1e"), http.StatusBadRequest, "limit_above_global")
}

func postTypeVersion(t *testing.T, h http.Handler, id, user, body string, want int) map[string]any {
	t.Helper()
	rec := do(t, h, http.MethodPost, "/v1/types/"+id+"/versions", body, user)
	if rec.Code != want {
		t.Fatalf("status %d want %d body %s", rec.Code, want, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func getTypeVersion(t *testing.T, h http.Handler, id, version string) map[string]any {
	t.Helper()
	rec := do(t, h, http.MethodGet, "/v1/types/"+id+"/versions/"+version, "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get %d %s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}
