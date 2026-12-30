package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/Izmno/assemble/services/gateway/internal/board" // pragma: allowlist secret
)

type projectAPI interface {
	ListProjects(ctx context.Context) ([]board.Project, error)
	CreateProject(ctx context.Context, body []byte) (board.Project, error)
	UpdateProject(ctx context.Context, id string, body []byte) (board.Project, error)
	GetProjectRules(ctx context.Context, projectID string) (board.ProjectRules, error)
	PutProjectRules(ctx context.Context, projectID, userID string, body []byte) (board.ProjectRules, error)
	ListProjectRulesHistory(ctx context.Context, projectID string) ([]board.ProjectRulesRevision, error)
	GetProjectRulesHistoryRevision(ctx context.Context, projectID string, revision int) (board.ProjectRules, error)
}

// ListProjects implements ServerInterface.
func (h *Server) ListProjects(w http.ResponseWriter, r *http.Request) {
	if _, ok := userFrom(r.Context()); !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "authentication required")
		return
	}
	if h.projects == nil {
		h.log.Error("list projects", "err", "projects are not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	rows, err := h.projects.ListProjects(r.Context())
	if err != nil {
		h.writeProjectError(w, "list projects", err)
		return
	}
	out := make([]Project, 0, len(rows))
	for _, row := range rows {
		out = append(out, toProject(row))
	}
	writeJSON(w, http.StatusOK, ProjectList{Projects: out})
}

// CreateProject implements ServerInterface.
// The session is resolved before the CSRF header.
func (h *Server) CreateProject(w http.ResponseWriter, r *http.Request, _ CreateProjectParams) {
	if _, ok := userFrom(r.Context()); !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "authentication required")
		return
	}
	if h.csrfRejected(r) {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil || !validProjectBody(body) {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if h.projects == nil {
		h.log.Error("create project", "err", "projects are not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	created, err := h.projects.CreateProject(r.Context(), body)
	if err != nil {
		h.writeProjectError(w, "create project", err)
		return
	}
	writeJSON(w, http.StatusCreated, toProject(created))
}

// UpdateProject implements ServerInterface.
// The session is resolved before the CSRF header.
func (h *Server) UpdateProject(w http.ResponseWriter, r *http.Request, projectID string, _ UpdateProjectParams) {
	if _, ok := userFrom(r.Context()); !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "authentication required")
		return
	}
	if h.csrfRejected(r) {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil || !validProjectBody(body) {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if h.projects == nil {
		h.log.Error("update project", "err", "projects are not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	updated, err := h.projects.UpdateProject(r.Context(), projectID, body)
	if err != nil {
		h.writeProjectError(w, "update project", err)
		return
	}
	writeJSON(w, http.StatusOK, toProject(updated))
}

// validProjectBody reports whether body is a JSON object whose keys are
// only name, description, and lineId. The bytes are forwarded unchanged.
func validProjectBody(body []byte) bool {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	var fields map[string]json.RawMessage
	if err := dec.Decode(&fields); err != nil || dec.More() || fields == nil {
		return false
	}
	for key := range fields {
		switch key {
		case "name", "description", "lineId":
		default:
			return false
		}
	}
	return true
}

func (h *Server) writeProjectError(w http.ResponseWriter, op string, err error) {
	var api *board.APIError
	if errors.As(err, &api) {
		switch api.Status {
		case http.StatusBadRequest:
			writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
			return
		case http.StatusNotFound:
			writeError(w, http.StatusNotFound, "not_found", projectMessage(api.Message, "project not found"))
			return
		case http.StatusConflict:
			writeError(w, http.StatusConflict, "name_taken", projectMessage(api.Message, "name taken"))
			return
		}
	}
	h.log.Error(op, "err", err)
	writeError(w, http.StatusInternalServerError, "internal", "internal error")
}

func projectMessage(message, fallback string) string {
	if message == "" {
		return fallback
	}
	return message
}

func toProject(p board.Project) Project {
	return Project{
		Id:          p.ID,
		Name:        p.Name,
		Description: p.Description,
		LineId:      p.LineID,
		CreatedAt:   p.CreatedAt,
	}
}

// GetProjectRules implements ServerInterface.
func (h *Server) GetProjectRules(w http.ResponseWriter, r *http.Request, projectID string) {
	if _, ok := h.currentUser(w, r); !ok {
		return
	}
	if h.projects == nil {
		h.log.Error("get project rules", "err", "projects are not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	got, err := h.projects.GetProjectRules(r.Context(), projectID)
	if err != nil {
		h.writeProjectRulesError(w, "get project rules", err)
		return
	}
	writeJSON(w, http.StatusOK, ProjectRules{Rules: got.Rules, Revision: got.Revision})
}

// PutProjectRules implements ServerInterface.
// The session is resolved before the CSRF header.
func (h *Server) PutProjectRules(w http.ResponseWriter, r *http.Request, projectID string, _ PutProjectRulesParams) {
	user, ok := userFrom(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "authentication required")
		return
	}
	if h.csrfRejected(r) {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil || !validProjectRulesBody(body) {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if h.projects == nil {
		h.log.Error("put project rules", "err", "projects are not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	// user.ID is the session or API-key user. The public X-User-Id header is not forwarded.
	got, err := h.projects.PutProjectRules(r.Context(), projectID, user.ID, body)
	if err != nil {
		h.writeProjectRulesError(w, "put project rules", err)
		return
	}
	writeJSON(w, http.StatusOK, ProjectRules{Rules: got.Rules, Revision: got.Revision})
}

// ListProjectRulesRevisions implements ServerInterface.
func (h *Server) ListProjectRulesRevisions(w http.ResponseWriter, r *http.Request, projectID string) {
	if _, ok := h.currentUser(w, r); !ok {
		return
	}
	if h.projects == nil {
		h.log.Error("list project rules history", "err", "projects are not configured")
		writeError(w, http.StatusServiceUnavailable, "unavailable", "board service is unavailable")
		return
	}
	revs, err := h.projects.ListProjectRulesHistory(r.Context(), projectID)
	if err != nil {
		h.writeProjectRulesHistoryError(w, "list project rules history", err)
		return
	}
	if len(revs) > 100 {
		revs = revs[:100]
	}
	names, ok := h.rulesRevisionNames(w, r, revs)
	if !ok {
		return
	}
	out := make([]ProjectRulesRevision, 0, len(revs))
	for _, rev := range revs {
		out = append(out, ProjectRulesRevision{
			Revision: rev.Revision,
			SavedBy:  displayName(rev.SavedBy, names),
			SavedAt:  rev.SavedAt,
		})
	}
	writeJSON(w, http.StatusOK, ProjectRulesRevisionList{Revisions: out})
}

// GetProjectRulesRevision implements ServerInterface.
func (h *Server) GetProjectRulesRevision(w http.ResponseWriter, r *http.Request, projectID string, revision int) {
	if _, ok := h.currentUser(w, r); !ok {
		return
	}
	if h.projects == nil {
		h.log.Error("get project rules history revision", "err", "projects are not configured")
		writeError(w, http.StatusServiceUnavailable, "unavailable", "board service is unavailable")
		return
	}
	got, err := h.projects.GetProjectRulesHistoryRevision(r.Context(), projectID, revision)
	if err != nil {
		h.writeProjectRulesHistoryError(w, "get project rules history revision", err)
		return
	}
	writeJSON(w, http.StatusOK, ProjectRules{Rules: got.Rules, Revision: got.Revision})
}

// rulesRevisionNames maps saver user ids to display names. Accounts is not
// called when no revision names a saver. ok is false when the lookup fails;
// the 500 response is already written and no revision list is returned.
func (h *Server) rulesRevisionNames(w http.ResponseWriter, r *http.Request, revs []board.ProjectRulesRevision) (map[string]string, bool) {
	ids := distinctRulesSavers(revs)
	if len(ids) == 0 {
		return nil, true
	}
	users, err := h.users.Users(r.Context(), ids)
	if err != nil {
		h.log.Error("project rules history users", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return nil, false
	}
	names := make(map[string]string, len(users))
	for _, user := range users {
		names[user.ID] = user.DisplayName
	}
	return names, true
}

func distinctRulesSavers(revs []board.ProjectRulesRevision) []string {
	seen := make(map[string]struct{}, len(revs))
	ids := make([]string, 0)
	for _, rev := range revs {
		if rev.SavedBy == nil {
			continue
		}
		id := *rev.SavedBy
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	return ids
}

// validProjectRulesBody reports whether body is a JSON object whose keys are
// only rules and revision. The bytes are forwarded unchanged.
func validProjectRulesBody(body []byte) bool {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	var fields map[string]json.RawMessage
	if err := dec.Decode(&fields); err != nil || dec.More() || fields == nil {
		return false
	}
	for key := range fields {
		switch key {
		case "rules", "revision":
		default:
			return false
		}
	}
	return true
}

func (h *Server) writeProjectRulesError(w http.ResponseWriter, op string, err error) {
	var api *board.APIError
	if errors.As(err, &api) {
		switch api.Status {
		case http.StatusBadRequest:
			writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
			return
		case http.StatusNotFound:
			writeError(w, http.StatusNotFound, "not_found", projectMessage(api.Message, "project not found"))
			return
		case http.StatusConflict:
			writeError(w, http.StatusConflict, "stale_revision", projectMessage(api.Message, "rules were changed by someone else"))
			return
		}
	}
	h.log.Error(op, "err", err)
	writeError(w, http.StatusInternalServerError, "internal", "internal error")
}

func (h *Server) writeProjectRulesHistoryError(w http.ResponseWriter, op string, err error) {
	var api *board.APIError
	if errors.As(err, &api) {
		switch api.Status {
		case http.StatusBadRequest:
			writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
			return
		case http.StatusNotFound:
			writeError(w, http.StatusNotFound, "not_found", projectMessage(api.Message, "project not found"))
			return
		case http.StatusServiceUnavailable:
			writeError(w, http.StatusServiceUnavailable, "unavailable", "board service is unavailable")
			return
		}
		h.log.Error(op, "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	h.log.Error(op, "err", err)
	writeError(w, http.StatusServiceUnavailable, "unavailable", "board service is unavailable")
}

// projectRulesHistoryRevisionRejected reports a GET of one rules revision
// whose path parameter failed binding. Authentication still runs first.
func projectRulesHistoryRevisionRejected(r *http.Request) bool {
	if r == nil || r.Method != http.MethodGet {
		return false
	}
	rest, ok := strings.CutPrefix(r.URL.Path, "/api/projects/")
	if !ok {
		return false
	}
	id, tail, found := strings.Cut(rest, "/")
	if !found || id == "" {
		return false
	}
	rev, ok := strings.CutPrefix(tail, "rules/history/")
	return ok && rev != "" && !strings.Contains(rev, "/")
}
