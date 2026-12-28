package httpapi_test

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/Izmno/assemble/services/board/internal/artifacts" // pragma: allowlist secret
)

type stubDocs struct {
	mu     sync.Mutex
	calls  int
	bodies map[string]string
	rawErr error
	raws   int
	media  map[string]string
	plain  map[string]string
	down   bool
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

func (d *stubDocs) Version(_ context.Context, artifactID string, artifactVersion int) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.down || d.rawErr != nil {
		return "", artifacts.ErrStorageUnavailable
	}
	key := fmt.Sprintf("%s/%d", artifactID, artifactVersion)
	if media, ok := d.media[key]; ok {
		return media, nil
	}
	if _, ok := d.bodies[key]; ok {
		return "text/markdown", nil
	}
	if _, ok := d.plain[key]; ok {
		return "text/html", nil
	}
	return "", artifacts.ErrDocumentMissing
}

func (d *stubDocs) OpenPlain(_ context.Context, artifactID string, artifactVersion int, mediaType string) (io.ReadCloser, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.raws++
	if d.down || d.rawErr != nil {
		return nil, artifacts.ErrStorageUnavailable
	}
	key := fmt.Sprintf("%s/%d", artifactID, artifactVersion)
	if mediaType == "text/html" {
		if body, ok := d.plain[key]; ok {
			return io.NopCloser(strings.NewReader(body)), nil
		}
	}
	if body, ok := d.bodies[key]; ok {
		return io.NopCloser(strings.NewReader(body)), nil
	}
	return nil, artifacts.ErrDocumentMissing
}

func (d *stubDocs) putDoc(id string, version int, media, stored, plain string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	key := fmt.Sprintf("%s/%d", id, version)
	if d.bodies == nil {
		d.bodies = map[string]string{}
	}
	if d.media == nil {
		d.media = map[string]string{}
	}
	if d.plain == nil {
		d.plain = map[string]string{}
	}
	d.media[key] = media
	d.bodies[key] = stored
	if plain != "" {
		d.plain[key] = plain
	}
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
