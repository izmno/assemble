package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"

	"github.com/Izmno/assemble/services/gateway/internal/board" // pragma: allowlist secret
)

// UpdateStation implements ServerInterface.
// The session is resolved before the CSRF header.
func (h *Server) UpdateStation(w http.ResponseWriter, r *http.Request, stationID string, _ UpdateStationParams) {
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
	if err != nil || !validStationPatch(body) {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	// user.ID is the session or API-key user. The public X-User-Id header is not forwarded.
	updated, err := h.stations.Update(r.Context(), stationID, user.ID, body)
	if err != nil {
		h.writeStationError(w, err)
		return
	}
	h.publishStation(stationID)
	writeJSON(w, http.StatusOK, toStation(updated))
}

// DeleteStation implements ServerInterface.
// The session is resolved before the CSRF header. Items are checked before
// the station is removed. Any item blocks removal, whatever its status.
func (h *Server) DeleteStation(w http.ResponseWriter, r *http.Request, stationID string, _ DeleteStationParams) {
	if _, ok := userFrom(r.Context()); !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "authentication required")
		return
	}
	if h.csrfRejected(r) {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return
	}
	items, err := h.items.ListAtStation(r.Context(), stationID)
	if err != nil {
		if board.IsStatus(err, http.StatusBadRequest) {
			writeError(w, http.StatusNotFound, "not_found", "station not found")
			return
		}
		h.log.Error("list station items", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	if len(items) > 0 {
		writeError(w, http.StatusConflict, "station_not_empty", "the station still has items")
		return
	}
	if err := h.stations.Delete(r.Context(), stationID); err != nil {
		h.writeStationError(w, err)
		return
	}
	h.publishStation(stationID)
	w.WriteHeader(http.StatusNoContent)
}

// validStationPatch reports whether body is a JSON object whose keys are
// only name, artifact, position, wipLimit, and workerId. The bytes are forwarded unchanged.
func validStationPatch(body []byte) bool {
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
		case "name", "artifact", "position", "wipLimit", "workerId":
		default:
			return false
		}
	}
	return true
}
