package httpapi

import (
	"errors"
	"net/http"

	"github.com/Izmno/assemble/services/gateway/internal/board" // pragma: allowlist secret
)

// SubmitArtifact implements ServerInterface.
// The CSRF header is checked before the caller, then the body.
func (h *Server) SubmitArtifact(w http.ResponseWriter, r *http.Request, itemID string, _ SubmitArtifactParams) {
	if h.csrfRejected(r) {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return
	}
	user, ok := h.currentUser(w, r)
	if !ok {
		return
	}
	var body SubmitArtifactRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	in := board.NewArtifact{
		UserID:          user.ID,
		ArtifactID:      body.ArtifactId,
		ArtifactVersion: body.ArtifactVersion,
		Type:            body.Type,
		Note:            body.Note,
		Agent:           body.Agent,
	}
	if body.Content != nil {
		in.Content = *body.Content
		in.ContentSet = true
	}
	created, err := h.items.SubmitArtifact(r.Context(), itemID, in)
	if err != nil {
		h.writeArtifactError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toArtifact(created))
}

func (h *Server) writeArtifactError(w http.ResponseWriter, err error) {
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
			case "not_accepting_artifact":
				message := api.Message
				if message == "" {
					message = "item is not accepting an artifact"
				}
				writeError(w, http.StatusConflict, "not_accepting_artifact", message)
				return
			case "no_stations":
				message := api.Message
				if message == "" {
					message = "the line has no stations"
				}
				writeError(w, http.StatusConflict, "no_stations", message)
				return
			case "already_claimed":
				writeError(w, http.StatusConflict, "already_claimed", api.Message)
				return
			}
		case http.StatusServiceUnavailable:
			if api.Code == "storage_unavailable" {
				message := api.Message
				if message == "" {
					message = "artifact storage is unavailable"
				}
				writeError(w, http.StatusServiceUnavailable, "storage_unavailable", message)
				return
			}
		}
	}
	h.log.Error("submit artifact", "err", err)
	writeError(w, http.StatusInternalServerError, "internal", "internal error")
}

func toArtifact(art board.Artifact) Artifact {
	return Artifact{
		Version:     art.Version,
		StationId:   art.StationID,
		Type:        art.Type,
		Status:      art.Status,
		Content:     art.Content,
		Note:        art.Note,
		CreatedBy:   art.CreatedBy,
		CreatedAt:   art.CreatedAt,
		Inspections: toInspections(art.Inspections),
		Agent:       toAgentRef(art.Agent),
	}
}

func toAgentRef(in *board.AgentRef) *AgentRef {
	if in == nil {
		return nil
	}
	return &AgentRef{Id: in.ID, Name: in.Name}
}

func toInspections(in []board.Inspection) []Inspection {
	out := make([]Inspection, 0, len(in))
	for _, row := range in {
		findings := make([]Finding, 0, len(row.Findings))
		for _, finding := range row.Findings {
			findings = append(findings, Finding{Text: finding.Text, Severity: FindingSeverity(finding.Severity)})
		}
		out = append(out, Inspection{
			By:       row.By,
			UserId:   row.UserID,
			Kind:     InspectionKind(row.Kind),
			Verdict:  InspectionVerdict(row.Verdict),
			Findings: findings,
			Summary:  row.Summary,
			At:       row.At,
			Agent:    toAgentRef(row.Agent),
		})
	}
	return out
}
