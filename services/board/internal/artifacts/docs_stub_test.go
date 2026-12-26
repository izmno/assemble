package artifacts

import (
	"context"

	"github.com/Izmno/assemble/services/board/internal/items" // pragma: allowlist secret
)

type stubDocs struct {
	calls   int
	userID  string
	content string
	err     error
	id      string
}

func (d *stubDocs) StoreMarkdown(_ context.Context, userID, content string) (string, int, error) {
	d.calls++
	d.userID = userID
	d.content = content
	if d.err != nil {
		return "", 0, d.err
	}
	id := d.id
	if id == "" {
		id = "99999999-9999-4999-8999-999999999999"
	}
	return id, 1, nil
}

func ready(store Store, users items.Users) *Service {
	s := New(store, users)
	s.SetDocs(&stubDocs{})
	return s
}
