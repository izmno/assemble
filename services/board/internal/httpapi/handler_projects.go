package httpapi

import (
	"errors"
	"net/http"

	"github.com/Izmno/assemble/services/board/internal/projects" // pragma: allowlist secret
)

// CreateProject implements ServerInterface.
func (h *Server) CreateProject(w http.ResponseWriter, r *http.Request) {
	if h.projects == nil {
		h.log.Error("create project", "err", "projects are not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	var body struct {
		Name        jsonField `json:"name"`
		Description jsonField `json:"description"`
		LineID      jsonField `json:"lineId"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	if !body.Name.set || body.Name.value == nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	var desc *string
	if body.Description.set {
		desc = body.Description.value
	}
	var lineID *string
	if body.LineID.set {
		lineID = body.LineID.value
	}
	created, err := h.projects.Create(r.Context(), *body.Name.value, desc, lineID)
	if err != nil {
		h.writeProjectError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toProject(created))
}

// ListProjects implements ServerInterface.
func (h *Server) ListProjects(w http.ResponseWriter, r *http.Request) {
	if h.projects == nil {
		h.log.Error("list projects", "err", "projects are not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	list, err := h.projects.List(r.Context())
	if err != nil {
		h.log.Error("list projects", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	writeJSON(w, http.StatusOK, ProjectList{Projects: toProjects(list)})
}

// UpdateProject implements ServerInterface.
func (h *Server) UpdateProject(w http.ResponseWriter, r *http.Request, projectID string) {
	if h.projects == nil {
		h.log.Error("update project", "err", "projects are not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	var body struct {
		Name        jsonField `json:"name"`
		Description jsonField `json:"description"`
		LineID      jsonField `json:"lineId"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	updated, err := h.projects.Update(r.Context(), projectID, projects.Patch{
		Name: body.Name.value, Description: body.Description.value, LineID: body.LineID.value,
		HasName: body.Name.set, HasDescription: body.Description.set, HasLineID: body.LineID.set,
	})
	if err != nil {
		h.writeProjectError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toProject(updated))
}

func (h *Server) writeProjectError(w http.ResponseWriter, err error) {
	var invalid *projects.Invalid
	switch {
	case errors.As(err, &invalid):
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
	case errors.Is(err, projects.ErrNameTaken):
		writeError(w, http.StatusConflict, "name_taken", "name taken")
	case errors.Is(err, projects.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "project not found")
	default:
		h.log.Error("project", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
	}
}

func toProject(p projects.Project) Project {
	return Project{Id: p.ID, Name: p.Name, Description: p.Description, LineId: p.LineID, CreatedAt: p.CreatedAt.UTC()}
}

func toProjects(list []projects.Project) []Project {
	out := make([]Project, 0, len(list))
	for _, p := range list {
		out = append(out, toProject(p))
	}
	return out
}
