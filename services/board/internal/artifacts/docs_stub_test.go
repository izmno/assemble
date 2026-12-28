package artifacts

import (
	"context"
	"fmt"
	"sync"

	"github.com/Izmno/assemble/services/board/internal/items" // pragma: allowlist secret
)

type stubDocs struct {
	mu      sync.Mutex
	calls   int
	userID  string
	content string
	err     error
	rawErr  error
	id      string
	bodies  map[string]string
	raws    int
}

func (d *stubDocs) StoreMarkdown(_ context.Context, userID, content string) (string, int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls++
	d.userID = userID
	d.content = content
	if d.err != nil {
		return "", 0, d.err
	}
	id := d.id
	if id == "" {
		if d.calls == 1 {
			id = "99999999-9999-4999-8999-999999999999"
		} else {
			id = fmt.Sprintf("99999999-9999-4999-8999-%012d", d.calls)
		}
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
	if d.err != nil {
		return "", d.err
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

func ready(store Store, users items.Users) *Service {
	s := New(store, users)
	s.SetDocs(&stubDocs{})
	return s
}

func referencedRow(rec Record, docs *stubDocs) Record {
	if rec.ArtifactID == "" {
		rec.ArtifactID = fmt.Sprintf("aaaaaaaa-aaaa-4aaa-8aaa-%012d", rec.Version)
	}
	if rec.ArtifactVersion < 1 {
		rec.ArtifactVersion = 1
	}
	if rec.MediaType == "" {
		rec.MediaType = MediaTypeMarkdown
	}
	if docs != nil {
		docs.put(rec.ArtifactID, rec.ArtifactVersion, rec.Content)
	}
	return rec
}
