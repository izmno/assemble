package httpapi_test

import (
	"context"
	"fmt"
	"sync"

	"github.com/Izmno/assemble/services/board/internal/artifacts" // pragma: allowlist secret
)

type stubDocs struct {
	mu     sync.Mutex
	calls  int
	bodies map[string]string
	rawErr error
	raws   int
}

func (d *stubDocs) StoreMarkdown(_ context.Context, _, content string) (string, int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls++
	id := "99999999-9999-4999-8999-999999999999"
	if d.calls > 1 {
		id = fmt.Sprintf("99999999-9999-4999-8999-%012d", d.calls)
	}
	if d.bodies == nil {
		d.bodies = map[string]string{}
	}
	d.bodies[id+"/1"] = content
	return id, 1, nil
}

func (d *stubDocs) Raw(_ context.Context, artifactID string, artifactVersion int) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.raws++
	if d.rawErr != nil {
		return "", d.rawErr
	}
	if body, ok := d.bodies[fmt.Sprintf("%s/%d", artifactID, artifactVersion)]; ok {
		return body, nil
	}
	return "", fmt.Errorf("missing %s/%d", artifactID, artifactVersion)
}

func (d *stubDocs) put(id string, version int, content string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.bodies == nil {
		d.bodies = map[string]string{}
	}
	d.bodies[fmt.Sprintf("%s/%d", id, version)] = content
}

func seedRef(docs *stubDocs, rec artifacts.Record) artifacts.Record {
	if rec.ArtifactID == "" {
		rec.ArtifactID = fmt.Sprintf("aaaaaaaa-aaaa-4aaa-8aaa-%012d", rec.Version+len(rec.ItemID))
	}
	if rec.ArtifactVersion < 1 {
		rec.ArtifactVersion = 1
	}
	if rec.MediaType == "" {
		rec.MediaType = "text/markdown"
	}
	docs.put(rec.ArtifactID, rec.ArtifactVersion, rec.Content)
	return rec
}
