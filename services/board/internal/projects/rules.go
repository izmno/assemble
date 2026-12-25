package projects

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"
)

const (
	// MaxRules is the longest rules text, counted in Unicode code points.
	MaxRules = 10000
)

// ErrStaleRevision means the expected rules revision is not the current one.
var ErrStaleRevision = errors.New("stale revision")

// ProjectRules is a project's current rules text and revision.
type ProjectRules struct {
	Rules    string
	Revision int
}

// GetRules returns the project's rules. A project that has never saved
// rules reads as empty text at revision 0. A malformed or unknown id is
// ErrNotFound.
func (s *Service) GetRules(ctx context.Context, id string) (ProjectRules, error) {
	if !canonicalUUID(id) {
		return ProjectRules{}, ErrNotFound
	}
	return s.store.GetRules(ctx, strings.ToLower(id))
}

// PutRules replaces the project's rules when revision matches. Field checks
// run first. A malformed or unknown id is ErrNotFound. The same text at the
// current revision is a no-op.
func (s *Service) PutRules(ctx context.Context, id, rules string, revision int) (ProjectRules, error) {
	if revision < 0 || utf8.RuneCountInString(rules) > MaxRules {
		return ProjectRules{}, &Invalid{Message: "invalid request"}
	}
	if !canonicalUUID(id) {
		return ProjectRules{}, ErrNotFound
	}
	return s.store.PutRules(ctx, strings.ToLower(id), rules, revision)
}
