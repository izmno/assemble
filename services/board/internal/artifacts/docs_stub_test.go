package artifacts

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/Izmno/assemble/services/board/internal/items" // pragma: allowlist secret
)

type stubDocs struct {
	mu         sync.Mutex
	calls      int
	userID     string
	content    string
	err        error
	rawErr     error
	id         string
	bodies     map[string]string
	media      map[string]string
	plain      map[string]string
	raws       int
	missing    bool
	down       bool
	unreadable map[string]bool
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

func (d *stubDocs) Version(_ context.Context, artifactID string, artifactVersion int) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.down || d.err != nil {
		return "", ErrStorageUnavailable
	}
	key := fmt.Sprintf("%s/%d", artifactID, artifactVersion)
	if d.missing {
		return "", ErrDocumentMissing
	}
	if media, ok := d.media[key]; ok {
		return media, nil
	}
	if _, ok := d.bodies[key]; ok {
		return MediaTypeMarkdown, nil
	}
	if _, ok := d.plain[key]; ok {
		return MediaTypeHTML, nil
	}
	return "", ErrDocumentMissing
}

func (d *stubDocs) OpenPlain(_ context.Context, artifactID string, artifactVersion int, mediaType string) (io.ReadCloser, error) {
	d.mu.Lock()
	d.raws++
	if d.down || d.err != nil || d.rawErr != nil {
		d.mu.Unlock()
		return nil, ErrStorageUnavailable
	}
	key := fmt.Sprintf("%s/%d", artifactID, artifactVersion)
	if d.missing {
		d.mu.Unlock()
		return nil, ErrDocumentMissing
	}
	if mediaType == MediaTypePDF {
		if d.unreadable[key] {
			d.mu.Unlock()
			return nil, ErrUnreadable
		}
		if _, ok := d.media[key]; !ok {
			d.mu.Unlock()
			return nil, ErrDocumentMissing
		}
		text := d.plain[key]
		d.mu.Unlock()
		return io.NopCloser(strings.NewReader(text)), nil
	}
	defer d.mu.Unlock()
	if mediaType == MediaTypeHTML {
		if body, ok := d.plain[key]; ok {
			return io.NopCloser(strings.NewReader(body)), nil
		}
	}
	if body, ok := d.bodies[key]; ok {
		return io.NopCloser(strings.NewReader(body)), nil
	}
	return nil, ErrDocumentMissing
}

func (d *stubDocs) put(id string, version int, content string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.bodies == nil {
		d.bodies = map[string]string{}
	}
	d.bodies[fmt.Sprintf("%s/%d", id, version)] = content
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
	if media == MediaTypePDF || plain != "" {
		d.plain[key] = plain
	}
}

func (d *stubDocs) markUnreadable(id string, version int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.unreadable == nil {
		d.unreadable = map[string]bool{}
	}
	d.unreadable[fmt.Sprintf("%s/%d", id, version)] = true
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
