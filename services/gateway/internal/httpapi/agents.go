package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
)

// ListAgents implements ServerInterface.
func (h *Server) ListAgents(w http.ResponseWriter, r *http.Request) {
	if _, ok := userFrom(r.Context()); !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "authentication required")
		return
	}
	rows, err := h.stations.ListAgents(r.Context())
	if err != nil {
		h.writeStationError(w, err)
		return
	}
	out := make([]Agent, 0, len(rows))
	for _, row := range rows {
		out = append(out, toAgent(row))
	}
	writeJSON(w, http.StatusOK, AgentList{Agents: out})
}

// CreateAgent implements ServerInterface.
// The session is resolved before the CSRF header.
func (h *Server) CreateAgent(w http.ResponseWriter, r *http.Request, _ CreateAgentParams) {
	if _, ok := userFrom(r.Context()); !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "authentication required")
		return
	}
	if h.csrfRejected(r) {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil || !validAgentCreate(body) {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	created, err := h.stations.CreateAgent(r.Context(), body)
	if err != nil {
		h.writeStationError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toAgent(created))
}

// UpdateAgent implements ServerInterface.
// The session is resolved before the CSRF header.
func (h *Server) UpdateAgent(w http.ResponseWriter, r *http.Request, agentID string, _ UpdateAgentParams) {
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
	if err != nil || !validAgentPatch(body) {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	// user.ID is the session or API-key user. The public X-User-Id header is not forwarded.
	updated, err := h.stations.UpdateAgent(r.Context(), agentID, user.ID, body)
	if err != nil {
		h.writeStationError(w, err)
		return
	}
	h.publishStationsForAgent(r.Context(), agentID, "")
	writeJSON(w, http.StatusOK, toAgent(updated))
}

// validAgentCreate reports whether body is a JSON object whose keys are
// only name and instructions. The bytes are forwarded unchanged.
func validAgentCreate(body []byte) bool {
	return validAgentKeys(body, "name", "instructions")
}

// validAgentPatch reports whether body is a JSON object whose keys are
// only revision, name, and instructions. The bytes are forwarded unchanged.
func validAgentPatch(body []byte) bool {
	return validAgentKeys(body, "revision", "name", "instructions")
}

func validAgentKeys(body []byte, allowed ...string) bool {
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
		if _, found := ok[key]; !found {
			return false
		}
	}
	return true
}
