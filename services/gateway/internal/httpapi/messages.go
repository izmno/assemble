package httpapi

import (
	"errors"
	"net/http"

	"github.com/Izmno/assemble/services/gateway/internal/board" // pragma: allowlist secret
)

// ListMessages implements ServerInterface.
func (h *Server) ListMessages(w http.ResponseWriter, r *http.Request, itemID string, params ListMessagesParams) {
	if _, ok := h.currentUser(w, r); !ok {
		return
	}
	list, err := h.items.ListMessages(r.Context(), itemID, params.StationId)
	if err != nil {
		h.writeMessageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, MessageList{Messages: toMessages(list)})
}

// CreateMessage implements ServerInterface.
// The CSRF header is checked before the caller, then the body.
func (h *Server) CreateMessage(w http.ResponseWriter, r *http.Request, itemID string, _ CreateMessageParams) {
	if h.csrfRejected(r) {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return
	}
	user, ok := h.currentUser(w, r)
	if !ok {
		return
	}
	var body CreateMessageRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	role := "human"
	if body.Role != nil {
		role = string(*body.Role)
	}
	if _, key := bearerToken(r); !key && role != "human" {
		writeError(w, http.StatusBadRequest, "invalid_request", "role must be human for a browser session")
		return
	}
	created, err := h.items.CreateMessage(r.Context(), itemID, board.NewMessage{
		Kind:      string(body.Kind),
		Role:      role,
		CreatedBy: user.ID,
		Body:      body.Body,
		ReplyTo:   body.ReplyTo,
	})
	if err != nil {
		h.writeMessageError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toMessage(created))
}

func (h *Server) writeMessageError(w http.ResponseWriter, err error) {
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
		}
	}
	h.log.Error("message", "err", err)
	writeError(w, http.StatusInternalServerError, "internal", "internal error")
}

func toMessages(list []board.Message) []Message {
	out := make([]Message, 0, len(list))
	for _, msg := range list {
		out = append(out, toMessage(msg))
	}
	return out
}

func toMessage(msg board.Message) Message {
	return Message{
		Id:        msg.ID,
		StationId: msg.StationID,
		Kind:      MessageKind(msg.Kind),
		Role:      MessageRole(msg.Role),
		Author:    msg.Author,
		Body:      msg.Body,
		ReplyTo:   msg.ReplyTo,
		Resolved:  msg.Resolved,
		CreatedAt: msg.CreatedAt,
	}
}
