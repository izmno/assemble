package httpapi

import (
	"errors"
	"net/http"

	"github.com/Izmno/assemble/services/gateway/internal/board" // pragma: allowlist secret
)

// ListWork implements ServerInterface.
func (h *Server) ListWork(w http.ResponseWriter, r *http.Request, _ ListWorkParams) {
	user, ok := h.currentUser(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	if len(q["role"]) > 1 || len(q["stationId"]) > 1 || len(q["projectId"]) > 1 || len(q["agent"]) > 1 {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	projectID := firstQuery(q["projectId"])
	if projectID != "" && !validProjectFilter(projectID) {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	var agent *string
	if vals := q["agent"]; len(vals) == 1 {
		agent = &vals[0]
	}
	list, err := h.items.ListWork(r.Context(), firstQuery(q["role"]), firstQuery(q["stationId"]), user.ID, projectID, agent)
	if err != nil {
		h.writeWorkError(w, "list work", err)
		return
	}
	writeJSON(w, http.StatusOK, WorkList{Work: toWork(list.Work), Projects: toWorkProjects(list.Projects)})
}

// ClaimWork implements ServerInterface.
// The CSRF header is checked before the caller, then the body.
func (h *Server) ClaimWork(w http.ResponseWriter, r *http.Request, itemID string, _ ClaimWorkParams) {
	if h.csrfRejected(r) {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return
	}
	user, ok := h.currentUser(w, r)
	if !ok {
		return
	}
	var body WorkClaimRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	got, err := h.items.ClaimWork(r.Context(), itemID, string(body.Role), user.ID, body.Agent)
	if err != nil {
		h.writeWorkError(w, "claim work", err)
		return
	}
	writeJSON(w, http.StatusOK, ClaimResponse{Claim: toClaim(got)})
}

// ReleaseWork implements ServerInterface.
// The CSRF header is checked before the caller.
func (h *Server) ReleaseWork(w http.ResponseWriter, r *http.Request, itemID string, _ ReleaseWorkParams) {
	if h.csrfRejected(r) {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return
	}
	user, ok := h.currentUser(w, r)
	if !ok {
		return
	}
	if err := h.items.ReleaseWork(r.Context(), itemID, user.ID); err != nil {
		h.writeWorkError(w, "release work", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Server) writeWorkError(w http.ResponseWriter, op string, err error) {
	var api *board.APIError
	if errors.As(err, &api) {
		switch api.Status {
		case http.StatusBadRequest:
			message := api.Message
			if message == "" {
				message = "invalid request"
			}
			writeError(w, http.StatusBadRequest, "invalid_request", message)
			return
		case http.StatusNotFound:
			writeError(w, http.StatusNotFound, "not_found", "item not found")
			return
		case http.StatusConflict:
			switch api.Code {
			case "already_claimed", "not_claimable":
				writeError(w, http.StatusConflict, api.Code, api.Message)
				return
			case "no_stations":
				message := api.Message
				if message == "" {
					message = "the line has no stations"
				}
				writeError(w, http.StatusConflict, "no_stations", message)
				return
			}
		}
	}
	h.log.Error(op, "err", err)
	writeError(w, http.StatusInternalServerError, "internal", "internal error")
}

// workQueryRejected reports that the generated binder refused role, stationId,
// projectId, or agent on GET /api/work before the handler. ListWork still authenticates first.
func workQueryRejected(r *http.Request, err error) bool {
	if r == nil || r.Method != http.MethodGet || r.URL.Path != "/api/work" {
		return false
	}
	var invalid *InvalidParamFormatError
	if !errors.As(err, &invalid) {
		return false
	}
	return invalid.ParamName == "role" || invalid.ParamName == "stationId" || invalid.ParamName == "projectId" || invalid.ParamName == "agent"
}

func firstQuery(v []string) string {
	if len(v) == 0 {
		return ""
	}
	return v[0]
}

func toWork(list []board.WorkEntry) []WorkEntry {
	out := make([]WorkEntry, 0, len(list))
	for _, entry := range list {
		var current *Artifact
		if entry.CurrentArtifact != nil {
			art := toArtifact(*entry.CurrentArtifact)
			current = &art
		}
		out = append(out, WorkEntry{
			Item:            toItem(entry.Item),
			Station:         WorkStation{Id: entry.Station.ID, Name: entry.Station.Name, Artifact: entry.Station.Artifact},
			Instructions:    WorkInstructions{Guidelines: entry.Instructions.Guidelines, Role: entry.Instructions.Role},
			CurrentArtifact: current,
			Feedback:        toMessages(entry.Feedback),
			Claim:           toClaimPtr(entry.Claim),
			Worker:          toWorkerPtr(entry.Worker),
		})
	}
	return out
}

func toWorkProjects(list []board.WorkProject) []WorkProject {
	out := make([]WorkProject, 0, len(list))
	for _, p := range list {
		out = append(out, WorkProject{Id: p.ID, Name: p.Name, Rules: p.Rules})
	}
	return out
}

func toClaim(in board.Claim) Claim {
	out := Claim{By: in.By, Role: ClaimRole(in.Role), ExpiresAt: in.ExpiresAt}
	if in.Agent != nil {
		out.Agent = &AgentRef{Id: in.Agent.ID, Name: in.Agent.Name}
	}
	return out
}

func toClaimPtr(in *board.Claim) *Claim {
	if in == nil {
		return nil
	}
	out := toClaim(*in)
	return &out
}

func toWorkerPtr(in *board.WorkerRef) *WorkerRef {
	if in == nil {
		return nil
	}
	return &WorkerRef{Id: in.ID, Name: in.Name}
}
