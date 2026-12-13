package httpapi

import (
	"errors"
	"net/http"

	"github.com/Izmno/assemble/services/gateway/internal/board" // pragma: allowlist secret
)

// ReviewItem implements ServerInterface.
// An API key is refused, then the CSRF header, then the session, then the body.
func (h *Server) ReviewItem(w http.ResponseWriter, r *http.Request, itemID string, _ ReviewItemParams) {
	if h.rejectKey(w, r) {
		return
	}
	if h.csrfRejected(r) {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return
	}
	user, ok := h.currentUser(w, r)
	if !ok {
		return
	}
	var body ReviewRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	if body.Decision != "approve" && body.Decision != "request_changes" && body.Decision != "send_back" {
		writeError(w, http.StatusBadRequest, "invalid_request", "decision must be approve, request_changes or send_back")
		return
	}
	updated, err := h.items.ReviewItem(r.Context(), itemID, board.ReviewDecision{
		UserID:          user.ID,
		Decision:        string(body.Decision),
		Comment:         body.Comment,
		TargetStationID: body.TargetStationId,
	})
	if err != nil {
		h.writeReviewError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toItem(updated))
}

func (h *Server) writeReviewError(w http.ResponseWriter, err error) {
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
			if api.Code == "not_reviewable" || api.Code == "open_questions" || api.Code == "inspection_blocking" || api.Code == "send_back_not_allowed" {
				writeError(w, http.StatusConflict, api.Code, api.Message)
				return
			}
		}
	}
	h.log.Error("review item", "err", err)
	writeError(w, http.StatusInternalServerError, "internal", "internal error")
}
