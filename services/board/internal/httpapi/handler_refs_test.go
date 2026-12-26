package httpapi_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Izmno/assemble/services/board/internal/artifacts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/httpapi"   // pragma: allowlist secret
)

type failDocs struct{}

func (failDocs) StoreMarkdown(context.Context, string, string) (string, int, error) {
	return "", 0, errors.New("down")
}

func (failDocs) Raw(context.Context, string, int) (string, error) {
	return "", errors.New("down")
}

func TestCreateArtifactStorageUnavailable(t *testing.T) {
	mem := newArtMem()
	mem.names[artUser] = "Ada"
	mem.add(artItem, &artStation, "in_progress")
	svc := artifacts.New(mem, mem)
	svc.SetDocs(failDocs{})
	h := httpapi.Router(httpapi.New(nil, nil, svc, nil, nil, nil, nil))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/items/"+artItem+"/artifacts", strings.NewReader(`{"userId":"user-ada","content":"Hello"}`)))
	raw := rec.Body.String()
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(raw, `"storage_unavailable"`) || strings.Contains(raw, "Hello") || len(mem.rows) != 0 {
		t.Fatalf("%d %s rows %d", rec.Code, raw, len(mem.rows))
	}
}

func TestCreateArtifactUnlockedErrorDoesNotStore(t *testing.T) {
	mem := newArtMem()
	mem.names[artUser] = "Ada"
	mem.add(artItem, &artStation, "in_progress")
	docs := &countingDocs{}
	svc := artifacts.New(mem, mem)
	svc.SetDocs(docs)
	h := httpapi.Router(httpapi.New(nil, nil, svc, nil, nil, nil, nil))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/items/"+artItem+"/artifacts", strings.NewReader(`{"userId":"user-ada","content":"  "}`)))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "content is required") || docs.calls != 0 {
		t.Fatalf("%d %s calls %d", rec.Code, rec.Body.String(), docs.calls)
	}
}

type countingDocs struct{ calls int }

func (d *countingDocs) StoreMarkdown(context.Context, string, string) (string, int, error) {
	d.calls++
	return "99999999-9999-4999-8999-999999999999", 1, nil
}

func (d *countingDocs) Raw(context.Context, string, int) (string, error) {
	d.calls++
	return "", nil
}
