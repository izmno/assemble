package httpapi

import (
	"errors"
	"net/http"

	"github.com/Izmno/assemble/services/gateway/internal/board" // pragma: allowlist secret
)

// GetItem implements ServerInterface.
// The path may be an id or a number. It is forwarded to the board, which
// accepts a number only on this read, and the board's answer is returned.
// Links are set only here; every other item response has links null.
func (h *Server) GetItem(w http.ResponseWriter, r *http.Request, itemID string) {
	if _, ok := h.currentUser(w, r); !ok {
		return
	}
	got, err := h.items.GetItem(r.Context(), itemID)
	if err != nil {
		h.writeArtifactReadError(w, err)
		return
	}
	out := toItem(got)
	out.Links = itemLinks(got.Links)
	writeJSON(w, http.StatusOK, out)
}

// ListItemRevisions implements ServerInterface.
func (h *Server) ListItemRevisions(w http.ResponseWriter, r *http.Request, itemID string) {
	if _, ok := h.currentUser(w, r); !ok {
		return
	}
	list, err := h.items.ListItemRevisions(r.Context(), itemID)
	if err != nil {
		h.writeItemTextError(w, "list revisions", err)
		return
	}
	writeJSON(w, http.StatusOK, ItemRevisionList{Revisions: toItemRevisions(list)})
}

// ListArtifacts implements ServerInterface.
func (h *Server) ListArtifacts(w http.ResponseWriter, r *http.Request, itemID string) {
	if _, ok := h.currentUser(w, r); !ok {
		return
	}
	list, err := h.items.ListArtifacts(r.Context(), itemID)
	if err != nil {
		h.writeArtifactReadError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toArtifactSummaries(list))
}

// GetArtifact implements ServerInterface.
func (h *Server) GetArtifact(w http.ResponseWriter, r *http.Request, itemID string, version int, params GetArtifactParams) {
	if _, ok := h.currentUser(w, r); !ok {
		return
	}
	got, err := h.items.GetArtifact(r.Context(), itemID, version, params.StationId)
	if err != nil {
		h.writeArtifactReadError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toArtifact(got))
}

func (h *Server) writeArtifactReadError(w http.ResponseWriter, err error) {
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
			message := "item not found"
			if api.Message == "item not found" || api.Message == "artifact not found" {
				message = api.Message
			}
			writeError(w, http.StatusNotFound, "not_found", message)
			return
		}
	}
	h.log.Error("board read", "err", err)
	writeError(w, http.StatusInternalServerError, "internal", "internal error")
}

func toArtifactSummaries(list []board.ArtifactSummary) ArtifactSummaryList {
	out := make([]ArtifactSummary, 0, len(list))
	for _, art := range list {
		out = append(out, ArtifactSummary{
			Version:         art.Version,
			StationId:       art.StationID,
			Type:            art.Type,
			Status:          art.Status,
			Note:            art.Note,
			CreatedBy:       art.CreatedBy,
			CreatedAt:       art.CreatedAt,
			Agent:           toAgentRef(art.Agent),
			ArtifactId:      art.ArtifactID,
			ArtifactVersion: art.ArtifactVersion,
			MediaType:       art.MediaType,
		})
	}
	return ArtifactSummaryList{Artifacts: out}
}
