package store_test

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
)

type stubDocs struct {
	mu     sync.Mutex
	calls  int
	bodies map[string]string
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
	if body, ok := d.bodies[fmt.Sprintf("%s/%d", artifactID, artifactVersion)]; ok {
		return body, nil
	}
	return "v1", nil
}

func (d *stubDocs) Version(_ context.Context, artifactID string, artifactVersion int) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, ok := d.bodies[fmt.Sprintf("%s/%d", artifactID, artifactVersion)]; ok {
		return "text/markdown", nil
	}
	return "text/markdown", nil
}

func (d *stubDocs) OpenPlain(_ context.Context, artifactID string, artifactVersion int, _ string) (io.ReadCloser, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if body, ok := d.bodies[fmt.Sprintf("%s/%d", artifactID, artifactVersion)]; ok {
		return io.NopCloser(strings.NewReader(body)), nil
	}
	return io.NopCloser(strings.NewReader("v1")), nil
}
