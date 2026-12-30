package httpapi

import (
	"errors"
	"net/http"
	"unicode/utf8"

	"github.com/Izmno/assemble/services/board/internal/projects" // pragma: allowlist secret
)

// GetProjectRules implements ServerInterface.
func (h *Server) GetProjectRules(w http.ResponseWriter, r *http.Request, projectID string) {
	if h.projects == nil {
		h.log.Error("get project rules", "err", "projects are not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	got, err := h.projects.GetRules(r.Context(), projectID)
	if err != nil {
		h.writeProjectRulesError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ProjectRules{Rules: got.Rules, Revision: got.Revision})
}

// PutProjectRules implements ServerInterface. Body checks run before the
// project lookup so a malformed payload is 400 even for an unknown id.
func (h *Server) PutProjectRules(w http.ResponseWriter, r *http.Request, projectID string, params PutProjectRulesParams) {
	if h.projects == nil {
		h.log.Error("put project rules", "err", "projects are not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	var body struct {
		Rules    jsonField `json:"rules"`
		Revision jsonInt   `json:"revision"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	if !body.Rules.set || body.Rules.value == nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if !body.Revision.set || body.Revision.value == nil || *body.Revision.value < 0 {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if utf8.RuneCountInString(*body.Rules.value) > projects.MaxRules {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	got, err := h.projects.PutRules(r.Context(), projectID, *body.Rules.value, *body.Revision.value, params.XUserId)
	if err != nil {
		h.writeProjectRulesError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ProjectRules{Rules: got.Rules, Revision: got.Revision})
}

// GetProjectRulesHistory implements ServerInterface.
func (h *Server) GetProjectRulesHistory(w http.ResponseWriter, r *http.Request, projectID string) {
	if h.projects == nil {
		h.log.Error("get project rules history", "err", "projects are not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	list, err := h.projects.ListRulesHistory(r.Context(), projectID)
	if err != nil {
		h.writeProjectRulesError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ProjectRulesRevisionList{Revisions: toProjectRulesRevisions(list)})
}

// GetProjectRulesHistoryRevision implements ServerInterface. A revision
// that is not a whole number is rejected by parameter binding before this
// handler runs.
func (h *Server) GetProjectRulesHistoryRevision(w http.ResponseWriter, r *http.Request, projectID string, revision int) {
	if h.projects == nil {
		h.log.Error("get project rules history revision", "err", "projects are not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	got, err := h.projects.GetRulesHistoryRevision(r.Context(), projectID, revision)
	if err != nil {
		h.writeProjectRulesError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ProjectRules{Rules: got.Rules, Revision: got.Revision})
}

func toProjectRulesRevisions(list []projects.ProjectRulesRevision) []ProjectRulesRevision {
	out := make([]ProjectRulesRevision, 0, len(list))
	for _, rev := range list {
		out = append(out, ProjectRulesRevision{
			Revision: rev.Revision, SavedBy: rev.SavedBy, SavedAt: rev.SavedAt,
		})
	}
	return out
}

func (h *Server) writeProjectRulesError(w http.ResponseWriter, err error) {
	var invalid *projects.Invalid
	switch {
	case errors.As(err, &invalid):
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
	case errors.Is(err, projects.ErrStaleRevision):
		writeError(w, http.StatusConflict, "stale_revision", "rules were changed by someone else")
	case errors.Is(err, projects.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "project not found")
	default:
		h.log.Error("project rules", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
	}
}
