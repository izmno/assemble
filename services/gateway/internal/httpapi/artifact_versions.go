package httpapi

import (
	"errors"
	"io"
	"net/http"
)

// AddArtifactVersion implements ServerInterface.
// Checks run in order: 401, 403, 413 for the raw body, 400, then 413 for content.
func (h *Server) AddArtifactVersion(w http.ResponseWriter, r *http.Request, artifactID string, _ AddArtifactVersionParams) {
	user, ok := h.currentUser(w, r)
	if !ok {
		return
	}
	if h.csrfRejected(r) {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return
	}
	if isPDFUpload(r) {
		h.addPDFVersion(w, r, user.ID, artifactID)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, h.artifactBodyLimit()))
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", tooLargeMessage(h.maxArtifactBytes()))
			return
		}
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	content, forwarded, err := parseAddArtifactVersion(body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if int64(len(content)) > h.maxArtifactBytes() {
		writeError(w, http.StatusRequestEntityTooLarge, "too_large", tooLargeMessage(h.maxArtifactBytes()))
		return
	}
	if h.artifacts == nil {
		h.writeArtifactDocError(w, errors.New("artifacts client is not configured"))
		return
	}
	created, err := h.artifacts.AddArtifactVersion(r.Context(), user.ID, artifactID, forwarded)
	if err != nil {
		h.writeArtifactDocError(w, err)
		return
	}
	converted, convErr := toArtifactVersion(created)
	if convErr != nil {
		h.writeArtifactDocError(w, convErr)
		return
	}
	writeJSON(w, http.StatusCreated, converted)
}

// GetLatestArtifact implements ServerInterface.
func (h *Server) GetLatestArtifact(w http.ResponseWriter, r *http.Request, artifactID string) {
	if _, ok := h.currentUser(w, r); !ok {
		return
	}
	if h.artifacts == nil {
		h.writeArtifactDocError(w, errors.New("artifacts client is not configured"))
		return
	}
	facts, err := h.artifacts.GetArtifact(r.Context(), artifactID)
	if err != nil {
		h.writeArtifactDocError(w, err)
		return
	}
	converted, convErr := toArtifactVersion(facts)
	if convErr != nil {
		h.writeArtifactDocError(w, convErr)
		return
	}
	writeJSON(w, http.StatusOK, converted)
}

// ListArtifactVersions implements ServerInterface.
func (h *Server) ListArtifactVersions(w http.ResponseWriter, r *http.Request, artifactID string) {
	if _, ok := h.currentUser(w, r); !ok {
		return
	}
	if h.artifacts == nil {
		h.writeArtifactDocError(w, errors.New("artifacts client is not configured"))
		return
	}
	rows, err := h.artifacts.ListArtifactVersions(r.Context(), artifactID)
	if err != nil {
		h.writeArtifactDocError(w, err)
		return
	}
	out := make([]ArtifactVersion, 0, len(rows))
	for _, row := range rows {
		converted, convErr := toArtifactVersion(row)
		if convErr != nil {
			h.writeArtifactDocError(w, convErr)
			return
		}
		out = append(out, converted)
	}
	writeJSON(w, http.StatusOK, ArtifactVersionList{Versions: out})
}
