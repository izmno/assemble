package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"unicode/utf8"

	"github.com/Izmno/assemble/services/artifacts/internal/types" // pragma: allowlist secret
)

// AddArtifactVersion implements ServerInterface.
func (h *Server) AddArtifactVersion(w http.ResponseWriter, r *http.Request, artifactID string, params AddArtifactVersionParams) {
	caller, ok := types.ValidCaller(params.XUserId)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if h.docs == nil {
		h.log.Error("add artifact version", "err", "artifacts are not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	if isPDFRequest(r) {
		h.addPDFVersion(w, r, artifactID, caller)
		return
	}
	limit := h.bodyLimit()
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", tooLargeMessage(h.limits.MaxArtifactBytes))
			return
		}
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	content, err := decodeAddArtifactVersion(body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	created, err := h.docs.Append(r.Context(), artifactID, content, caller)
	if err != nil {
		h.writeDocError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toArtifactVersion(created))
}

// GetArtifact implements ServerInterface.
func (h *Server) GetArtifact(w http.ResponseWriter, r *http.Request, artifactID string) {
	if h.docs == nil {
		h.log.Error("get artifact", "err", "artifacts are not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	facts, err := h.docs.Latest(r.Context(), artifactID)
	if err != nil {
		h.writeDocError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toArtifactVersion(facts))
}

// ListArtifactVersions implements ServerInterface.
func (h *Server) ListArtifactVersions(w http.ResponseWriter, r *http.Request, artifactID string) {
	if h.docs == nil {
		h.log.Error("list artifact versions", "err", "artifacts are not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	rows, err := h.docs.List(r.Context(), artifactID)
	if err != nil {
		h.writeDocError(w, err)
		return
	}
	out := make([]ArtifactVersion, 0, len(rows))
	for _, row := range rows {
		out = append(out, toArtifactVersion(row))
	}
	writeJSON(w, http.StatusOK, ArtifactVersionList{Versions: out})
}

type rawAddArtifactVersion struct {
	Content json.RawMessage `json:"content"`
}

func decodeAddArtifactVersion(body []byte) ([]byte, error) {
	if !utf8.Valid(body) {
		return nil, errors.New("invalid utf-8")
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, errors.New("expected object")
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	var raw rawAddArtifactVersion
	if err := dec.Decode(&raw); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, errors.New("trailing json")
	}
	content, err := jsonUTF8String(raw.Content)
	if err != nil {
		return nil, err
	}
	if content == "" {
		return nil, errors.New("empty content")
	}
	return []byte(content), nil
}
