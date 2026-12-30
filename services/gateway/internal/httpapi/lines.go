package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"

	"github.com/Izmno/assemble/services/gateway/internal/stations" // pragma: allowlist secret
)

// ListLines implements ServerInterface.
func (h *Server) ListLines(w http.ResponseWriter, r *http.Request) {
	if _, ok := userFrom(r.Context()); !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "authentication required")
		return
	}
	rows, err := h.stations.ListLines(r.Context())
	if err != nil {
		h.writeStationError(w, err)
		return
	}
	out := make([]Line, 0, len(rows))
	for _, row := range rows {
		out = append(out, toLine(row))
	}
	writeJSON(w, http.StatusOK, LineList{Lines: out})
}

// CreateLine implements ServerInterface.
// The session is resolved before the CSRF header.
func (h *Server) CreateLine(w http.ResponseWriter, r *http.Request, _ CreateLineParams) {
	if _, ok := userFrom(r.Context()); !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "authentication required")
		return
	}
	if h.csrfRejected(r) {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil || !validCreateLineBody(body) {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	created, err := h.stations.CreateLine(r.Context(), body)
	if err != nil {
		h.writeStationError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toLine(created))
}

// UpdateLine implements ServerInterface.
// The session is resolved before the CSRF header.
func (h *Server) UpdateLine(w http.ResponseWriter, r *http.Request, lineID string, _ UpdateLineParams) {
	if _, ok := userFrom(r.Context()); !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "authentication required")
		return
	}
	if h.csrfRejected(r) {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil || !validLineBody(body) {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	updated, err := h.stations.UpdateLine(r.Context(), lineID, body)
	if err != nil {
		h.writeStationError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toLine(updated))
}

// validCreateLineBody reports whether body is a JSON object whose only keys
// are name and copyFrom. The bytes are forwarded unchanged.
func validCreateLineBody(body []byte) bool {
	return validLineKeys(body, "name", "copyFrom")
}

// validLineBody reports whether body is a JSON object whose only key is
// name. The bytes are forwarded unchanged.
func validLineBody(body []byte) bool {
	return validLineKeys(body, "name")
}

func validLineKeys(body []byte, allowed ...string) bool {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	var fields map[string]json.RawMessage
	if err := dec.Decode(&fields); err != nil || dec.More() || fields == nil {
		return false
	}
	ok := make(map[string]struct{}, len(allowed))
	for _, key := range allowed {
		ok[key] = struct{}{}
	}
	for key := range fields {
		if _, exists := ok[key]; !exists {
			return false
		}
	}
	return true
}

func toLine(row stations.Line) Line {
	return Line{
		Id:        row.ID,
		Name:      row.Name,
		CreatedAt: row.CreatedAt,
	}
}
