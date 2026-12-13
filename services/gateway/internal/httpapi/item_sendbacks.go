package httpapi

import (
	"net/http"
	"time"

	"github.com/Izmno/assemble/services/gateway/internal/board" // pragma: allowlist secret
)

// itemSendBackSince is the earliest since the board accepts. since is
// inclusive, so this includes every decision. The zero time is rejected.
var itemSendBackSince = time.Date(1000, 1, 1, 0, 0, 0, 0, time.UTC)

// ListItemSendBacks implements ServerInterface.
func (h *Server) ListItemSendBacks(w http.ResponseWriter, r *http.Request, itemID string) {
	if _, ok := h.currentUser(w, r); !ok {
		return
	}
	if _, err := h.items.GetItem(r.Context(), itemID); err != nil {
		h.writeArtifactReadError(w, err)
		return
	}
	decisions, err := h.sendBacks(r.Context(), itemSendBackSince)
	if err != nil {
		h.summaryFailed(w, "list decisions", err)
		return
	}
	writeJSON(w, http.StatusOK, ItemSendBackList{SendBacks: itemSendBacks(decisions, itemID)})
}

func itemSendBacks(decisions []board.Decision, itemID string) []ItemSendBack {
	out := make([]ItemSendBack, 0)
	for _, d := range decisions {
		if d.ItemID != itemID || d.Decision != "send_back" || d.TargetStationID == nil {
			continue
		}
		out = append(out, ItemSendBack{
			FromStationId:   d.StationID,
			TargetStationId: *d.TargetStationID,
			At:              d.At.UTC(),
		})
	}
	return out
}
