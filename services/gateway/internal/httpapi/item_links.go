package httpapi

import (
	"errors"
	"net/http"

	"github.com/Izmno/assemble/services/gateway/internal/accounts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/board"    // pragma: allowlist secret
)

// CreateItemLink implements ServerInterface.
// The signed-in user is sent to the board; the body cannot name another user.
func (h *Server) CreateItemLink(w http.ResponseWriter, r *http.Request, itemID string, _ CreateItemLinkParams) {
	user, ok := h.writer(w, r)
	if !ok {
		return
	}
	var body CreateItemLinkRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	link, err := h.items.CreateLink(r.Context(), itemID, board.NewLink{UserID: user.ID, Type: string(body.Type), TargetID: body.TargetId})
	if err != nil {
		h.writeLinkError(w, "create link", err)
		return
	}
	writeJSON(w, http.StatusCreated, ItemLink{Type: ItemLinkType(link.Type), TargetId: link.TargetID, CreatedAt: link.CreatedAt.UTC()})
}

// DeleteItemLink implements ServerInterface. The board checks the type.
func (h *Server) DeleteItemLink(w http.ResponseWriter, r *http.Request, itemID, linkType, targetID string, _ DeleteItemLinkParams) {
	if user, ok := h.writer(w, r); ok {
		h.noContent(w, "delete link", h.items.DeleteLink(r.Context(), itemID, linkType, targetID, user.ID))
	}
}

// DeleteItemFlag implements ServerInterface. A flag of any kind is cleared.
func (h *Server) DeleteItemFlag(w http.ResponseWriter, r *http.Request, itemID, flagID string, _ DeleteItemFlagParams) {
	if user, ok := h.writer(w, r); ok {
		h.noContent(w, "clear flag", h.items.ClearFlag(r.Context(), itemID, flagID, user.ID))
	}
}

// writer checks the CSRF header, then the caller, as on the other writes.
func (h *Server) writer(w http.ResponseWriter, r *http.Request) (accounts.User, bool) {
	if h.csrfRejected(r) {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return accounts.User{}, false
	}
	return h.currentUser(w, r)
}

func (h *Server) noContent(w http.ResponseWriter, op string, err error) {
	if err != nil {
		h.writeLinkError(w, op, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// writeLinkError passes the board's 400, 404, link_cycle and link_exists
// through with code and message. Anything else is logged and 500 internal.
func (h *Server) writeLinkError(w http.ResponseWriter, op string, err error) {
	var api *board.APIError
	if errors.As(err, &api) {
		switch {
		case api.Status == http.StatusBadRequest:
			writeError(w, api.Status, dispositionCode(api.Code, "invalid_request"), dispositionMessage(api.Message, "invalid request"))
			return
		case api.Status == http.StatusNotFound:
			writeError(w, api.Status, dispositionCode(api.Code, "not_found"), dispositionMessage(api.Message, "not found"))
			return
		case api.Status == http.StatusConflict && (api.Code == "link_cycle" || api.Code == "link_exists"):
			writeError(w, api.Status, api.Code, api.Message)
			return
		}
	}
	h.log.Error(op, "err", err)
	writeError(w, http.StatusInternalServerError, "internal", "internal error")
}

// itemLinks returns the board's links, or nil when it sent none.
func itemLinks(in *board.ItemLinks) *ItemLinks {
	if in == nil {
		return nil
	}
	out := ItemLinks(*in)
	return &out
}
