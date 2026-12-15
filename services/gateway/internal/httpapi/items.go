package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/Izmno/assemble/pkg/item"                        // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/board" // pragma: allowlist secret
)

type itemAPI interface {
	Create(ctx context.Context, in board.NewItem) (board.Item, error)
	List(ctx context.Context) ([]board.Item, error)
	ListDecisions(ctx context.Context, decision string, since time.Time, cursor *string) (board.DecisionPage, error)
	ListAtStation(ctx context.Context, stationID string) ([]board.Item, error)
	Ready(ctx context.Context) error
	SubmitArtifact(ctx context.Context, itemID string, in board.NewArtifact) (board.Artifact, error)
	GetItem(ctx context.Context, itemID string) (board.Item, error)
	ListArtifacts(ctx context.Context, itemID string) ([]board.ArtifactSummary, error)
	GetArtifact(ctx context.Context, itemID string, version int, stationID string) (board.Artifact, error)
	RecordInspection(ctx context.Context, itemID string, version int, in board.NewInspection) (board.Artifact, error)
	ListMessages(ctx context.Context, itemID string, stationID *string) ([]board.Message, error)
	CreateMessage(ctx context.Context, itemID string, in board.NewMessage) (board.Message, error)
	ReviewItem(ctx context.Context, itemID string, in board.ReviewDecision) (board.Item, error)
	ListWork(ctx context.Context, role, stationID, userID string) ([]board.WorkEntry, error)
	ClaimWork(ctx context.Context, itemID, role, userID string) (board.Claim, error)
	ReleaseWork(ctx context.Context, itemID, userID string) error
	RejectItem(ctx context.Context, itemID string, in board.ItemReject) (board.Item, error)
	ReopenItem(ctx context.Context, itemID, userID string) (board.Item, error)
	DeleteItem(ctx context.Context, itemID, userID string) error
}

// ListItems implements ServerInterface.
func (h *Server) ListItems(w http.ResponseWriter, r *http.Request, params ListItemsParams) {
	if _, ok := h.currentUser(w, r); !ok {
		return
	}
	var (
		list []board.Item
		err  error
	)
	if params.StationId != nil {
		list, err = h.items.ListAtStation(r.Context(), *params.StationId)
	} else {
		list, err = h.items.List(r.Context())
	}
	if err != nil {
		h.writeBoardError(w, "list items", err)
		return
	}
	if len(list) > 200 {
		list = list[:200]
	}
	writeJSON(w, http.StatusOK, ItemList{Items: toItems(list)})
}

// CreateItem implements ServerInterface.
// The CSRF header is checked before the session, then the body.
func (h *Server) CreateItem(w http.ResponseWriter, r *http.Request, _ CreateItemParams) {
	if h.csrfRejected(r) {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return
	}
	user, ok := h.currentUser(w, r)
	if !ok {
		return
	}
	var body CreateItemRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	norm, err := item.Normalize(item.Input{
		Title:       body.Title,
		Description: body.Description,
		Source:      body.Source,
	})
	if err != nil {
		var invalid *item.Invalid
		message := "invalid request"
		if errors.As(err, &invalid) && invalid.Message != "" {
			message = invalid.Message
		}
		writeError(w, http.StatusBadRequest, "invalid_request", message)
		return
	}
	created, err := h.items.Create(r.Context(), board.NewItem{
		UserID:      user.ID,
		Title:       norm.Title,
		Description: norm.Description,
		Source:      norm.Source,
		StationID:   body.StationId,
	})
	if err != nil {
		h.writeBoardError(w, "create item", err)
		return
	}
	writeJSON(w, http.StatusCreated, toItem(created))
}

// RejectItem implements ServerInterface.
// The CSRF header is checked before the caller, then the body. The reason
// is forwarded as sent; the board trims and checks its length.
func (h *Server) RejectItem(w http.ResponseWriter, r *http.Request, itemID string, _ RejectItemParams) {
	if h.csrfRejected(r) {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return
	}
	user, ok := h.currentUser(w, r)
	if !ok {
		return
	}
	var body RejectItemRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	updated, err := h.items.RejectItem(r.Context(), itemID, board.ItemReject{
		UserID: user.ID,
		Reason: body.Reason,
	})
	if err != nil {
		h.writeItemDispositionError(w, "reject item", err)
		return
	}
	writeJSON(w, http.StatusOK, toItem(updated))
}

// ReopenItem implements ServerInterface.
// The CSRF header is checked before the caller. There is no request body.
func (h *Server) ReopenItem(w http.ResponseWriter, r *http.Request, itemID string, _ ReopenItemParams) {
	if h.csrfRejected(r) {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return
	}
	user, ok := h.currentUser(w, r)
	if !ok {
		return
	}
	updated, err := h.items.ReopenItem(r.Context(), itemID, user.ID)
	if err != nil {
		h.writeItemDispositionError(w, "reopen item", err)
		return
	}
	writeJSON(w, http.StatusOK, toItem(updated))
}

// DeleteItem implements ServerInterface.
// The CSRF header is checked before the caller. Success is 204.
func (h *Server) DeleteItem(w http.ResponseWriter, r *http.Request, itemID string, _ DeleteItemParams) {
	if h.csrfRejected(r) {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return
	}
	user, ok := h.currentUser(w, r)
	if !ok {
		return
	}
	if err := h.items.DeleteItem(r.Context(), itemID, user.ID); err != nil {
		h.writeItemDispositionError(w, "delete item", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Server) writeItemDispositionError(w http.ResponseWriter, op string, err error) {
	var api *board.APIError
	if errors.As(err, &api) {
		switch api.Status {
		case http.StatusBadRequest:
			writeError(w, http.StatusBadRequest, dispositionCode(api.Code, "invalid_request"), dispositionMessage(api.Message, "invalid request"))
			return
		case http.StatusNotFound:
			writeError(w, http.StatusNotFound, dispositionCode(api.Code, "not_found"), dispositionMessage(api.Message, "item not found"))
			return
		case http.StatusConflict:
			switch api.Code {
			case "already_rejected", "not_rejected", "has_history":
				writeError(w, http.StatusConflict, api.Code, api.Message)
				return
			}
		}
	}
	h.log.Error(op, "err", err)
	writeError(w, http.StatusInternalServerError, "internal", "internal error")
}

func dispositionCode(code, fallback string) string {
	if code == "" {
		return fallback
	}
	return code
}

func dispositionMessage(message, fallback string) string {
	if message == "" {
		return fallback
	}
	return message
}

func (h *Server) writeBoardError(w http.ResponseWriter, op string, err error) {
	var api *board.APIError
	if errors.As(err, &api) && api.Status == http.StatusBadRequest {
		message := api.Message
		if message == "" {
			message = "invalid request"
		}
		writeError(w, http.StatusBadRequest, "invalid_request", message)
		return
	}
	h.log.Error(op, "err", err)
	writeError(w, http.StatusInternalServerError, "internal", "internal error")
}

func toItems(list []board.Item) []Item {
	out := make([]Item, 0, len(list))
	for _, it := range list {
		out = append(out, toItem(it))
	}
	return out
}

func toItem(it board.Item) Item {
	status := ItemStatus(it.Status)
	changed := it.StatusChangedAt
	return Item{
		Id:              it.ID,
		Title:           it.Title,
		Description:     it.Description,
		Source:          it.Source,
		CreatedBy:       it.CreatedBy,
		CreatedAt:       it.CreatedAt,
		StationId:       it.StationID,
		Status:          &status,
		StatusChangedAt: &changed,
		RejectedAt:      it.RejectedAt,
		Claim:           toClaimPtr(it.Claim),
	}
}
