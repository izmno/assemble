package projects

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// MaxRules is the longest rules text, counted in Unicode code points.
	MaxRules = 10000
	// MaxRulesHistory is the most revision entries a history list returns.
	MaxRulesHistory = 100
)

// ErrStaleRevision means the expected rules revision is not the current one.
var ErrStaleRevision = errors.New("stale revision")

// ProjectRules is a project's current rules text and revision.
type ProjectRules struct {
	Rules    string
	Revision int
}

// ProjectRulesRevision is one saved rules text. The list API omits Rules.
type ProjectRulesRevision struct {
	Revision int
	SavedBy  *string
	SavedAt  time.Time
	Rules    string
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
// current revision is a no-op. savedBy is trimmed; omitted or blank stores
// null on the recorded history entry.
func (s *Service) PutRules(ctx context.Context, id, rules string, revision int, savedBy *string) (ProjectRules, error) {
	if revision < 0 || utf8.RuneCountInString(rules) > MaxRules {
		return ProjectRules{}, &Invalid{Message: "invalid request"}
	}
	if !canonicalUUID(id) {
		return ProjectRules{}, ErrNotFound
	}
	return s.store.PutRules(ctx, strings.ToLower(id), rules, revision, normalizeSavedBy(savedBy))
}

// ListRulesHistory returns saved rules revisions newest first, at most 100.
// A project that has never saved rules returns an empty list. A malformed
// or unknown id is ErrNotFound.
func (s *Service) ListRulesHistory(ctx context.Context, id string) ([]ProjectRulesRevision, error) {
	if !canonicalUUID(id) {
		return nil, ErrNotFound
	}
	list, err := s.store.ListRulesHistory(ctx, strings.ToLower(id))
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []ProjectRulesRevision{}
	}
	return list, nil
}

// GetRulesHistoryRevision returns the kept rules text of one revision,
// exactly as it was saved. A malformed or unknown id, revision 0, a
// negative revision, or a revision that was not kept is ErrNotFound.
func (s *Service) GetRulesHistoryRevision(ctx context.Context, id string, revision int) (ProjectRules, error) {
	if !canonicalUUID(id) {
		return ProjectRules{}, ErrNotFound
	}
	return s.store.GetRulesHistoryRevision(ctx, strings.ToLower(id), revision)
}

func normalizeSavedBy(savedBy *string) *string {
	if savedBy == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*savedBy)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}
