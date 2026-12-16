package httpapi

import (
	"errors"
	"net/http"

	"github.com/Izmno/assemble/services/gateway/internal/board" // pragma: allowlist secret
)

// ListItemDecisions implements ServerInterface.
func (h *Server) ListItemDecisions(w http.ResponseWriter, r *http.Request, itemID string, params ListItemDecisionsParams) {
	if _, ok := h.currentUser(w, r); !ok {
		return
	}
	if _, err := h.items.GetItem(r.Context(), itemID); err != nil {
		h.writeArtifactReadError(w, err)
		return
	}
	page, err := h.items.ListItemDecisions(r.Context(), itemID, params.Cursor)
	if err != nil {
		var api *board.APIError
		if errors.As(err, &api) && api.Status == http.StatusBadRequest {
			writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
			return
		}
		h.summaryFailed(w, "list item decisions", err)
		return
	}
	writeJSON(w, http.StatusOK, toItemDecisions(page))
}

func toItemDecisions(page board.DecisionPage) ItemDecisionList {
	out := make([]ItemDecision, 0, len(page.Decisions))
	for _, d := range page.Decisions {
		out = append(out, ItemDecision{
			Decision:        ItemDecisionDecision(d.Decision),
			StationId:       d.StationID,
			TargetStationId: d.TargetStationID,
			ArtifactVersion: d.ArtifactVersion,
			Comment:         d.Comment,
			DecidedBy:       d.DecidedBy,
			At:              d.At.UTC(),
		})
	}
	return ItemDecisionList{Decisions: out, NextCursor: page.NextCursor}
}
