package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/Izmno/assemble/services/stations/internal/agents" // pragma: allowlist secret
)

// CreateAgent implements ServerInterface.
func (h *Server) CreateAgent(w http.ResponseWriter, r *http.Request) {
	if h.agents == nil {
		h.log.Error("create agent", "err", "agents are not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	name, instructions, err := decodeCreateAgent(body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	created, err := h.agents.Create(r.Context(), name, instructions)
	if err != nil {
		h.writeAgentError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toAgent(created))
}

// ListAgents implements ServerInterface.
func (h *Server) ListAgents(w http.ResponseWriter, r *http.Request) {
	if h.agents == nil {
		h.log.Error("list agents", "err", "agents are not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	rows, err := h.agents.List(r.Context())
	if err != nil {
		h.log.Error("list agents", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	out := make([]Agent, 0, len(rows))
	for _, row := range rows {
		out = append(out, toAgent(row))
	}
	writeJSON(w, http.StatusOK, AgentList{Agents: out})
}

func (h *Server) writeAgentError(w http.ResponseWriter, err error) {
	var invalid *agents.Invalid
	switch {
	case errors.As(err, &invalid):
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
	case errors.Is(err, agents.ErrNameTaken):
		writeError(w, http.StatusConflict, "name_taken", "an agent with this name already exists")
	default:
		h.log.Error("agent", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
	}
}

func toAgent(a agents.Agent) Agent {
	return Agent{
		Id:           a.ID,
		Name:         a.Name,
		Instructions: a.Instructions,
		Revision:     a.Revision,
		UpdatedAt:    a.UpdatedAt.UTC(),
	}
}

type rawAgentFields struct {
	Name         json.RawMessage `json:"name"`
	Instructions json.RawMessage `json:"instructions"`
}

func decodeCreateAgent(body []byte) (string, string, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	var raw rawAgentFields
	if err := dec.Decode(&raw); err != nil {
		return "", "", err
	}
	if dec.More() {
		return "", "", errors.New("trailing json")
	}
	name, err := jsonString(raw.Name)
	if err != nil {
		return "", "", err
	}
	instructions, err := jsonOptionalString(raw.Instructions)
	if err != nil {
		return "", "", err
	}
	return name, instructions, nil
}

func jsonOptionalString(raw json.RawMessage) (string, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return "", nil
	}
	return jsonString(raw)
}
