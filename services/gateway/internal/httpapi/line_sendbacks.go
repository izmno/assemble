package httpapi

import (
	"context"
	"errors"
	"net/http"
	"sort"

	"github.com/Izmno/assemble/services/gateway/internal/board" // pragma: allowlist secret
)

const arcMessage = "fromStationId and toStationId are required"

// ListLineSendBacks implements ServerInterface.
// Authentication runs before query validation.
func (h *Server) ListLineSendBacks(w http.ResponseWriter, r *http.Request, _ ListLineSendBacksParams) {
	if _, ok := h.currentUser(w, r); !ok {
		return
	}
	from, to, ok := sendBackArc(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_request", arcMessage)
		return
	}
	since, ok := summaryWindow(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_request", daysMessage)
		return
	}
	decisions, err := h.sendBacks(r.Context(), since)
	if err != nil {
		h.summaryFailed(w, "list decisions", err)
		return
	}
	entries, err := h.sendBackEntries(r.Context(), decisions, from, to)
	if err != nil {
		h.summaryFailed(w, "get item", err)
		return
	}
	writeJSON(w, http.StatusOK, SendBackList{SendBacks: entries})
}

// lineSendBacksRejected reports that the generated binder refused days,
// fromStationId, or toStationId on GET /api/line/send-backs before the handler.
// ListLineSendBacks still authenticates first.
func lineSendBacksRejected(r *http.Request, err error) bool {
	if r == nil || r.URL == nil || r.Method != http.MethodGet || r.URL.Path != "/api/line/send-backs" {
		return false
	}
	var invalid *InvalidParamFormatError
	if !errors.As(err, &invalid) {
		return false
	}
	switch invalid.ParamName {
	case "days", "fromStationId", "toStationId":
		return true
	default:
		return false
	}
}

func sendBackArc(r *http.Request) (string, string, bool) {
	q := r.URL.Query()
	from, ok := oneValue(q["fromStationId"])
	if !ok {
		return "", "", false
	}
	to, ok := oneValue(q["toStationId"])
	if !ok {
		return "", "", false
	}
	return from, to, true
}

func oneValue(vals []string) (string, bool) {
	if len(vals) != 1 || vals[0] == "" {
		return "", false
	}
	return vals[0], true
}

func (h *Server) sendBackEntries(ctx context.Context, decisions []board.Decision, from, to string) ([]SendBackEntry, error) {
	matches := make([]board.Decision, 0)
	for _, d := range decisions {
		if d.Decision != "send_back" || d.TargetStationID == nil {
			continue
		}
		if d.StationID != from || *d.TargetStationID != to {
			continue
		}
		matches = append(matches, d)
	}
	found := map[string]board.Item{}
	missing := map[string]struct{}{}
	for _, d := range matches {
		if _, ok := found[d.ItemID]; ok {
			continue
		}
		if _, ok := missing[d.ItemID]; ok {
			continue
		}
		it, err := h.items.GetItem(ctx, d.ItemID)
		if err != nil {
			if board.IsStatus(err, http.StatusNotFound) {
				missing[d.ItemID] = struct{}{}
				continue
			}
			return nil, err
		}
		found[d.ItemID] = it
	}
	out := make([]SendBackEntry, 0)
	for _, d := range matches {
		it, ok := found[d.ItemID]
		if !ok {
			continue
		}
		out = append(out, SendBackEntry{
			ItemId: d.ItemID,
			Title:  it.Title,
			Status: ItemStatus(it.Status),
			At:     d.At.UTC(),
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].At.After(out[j].At)
	})
	return out, nil
}
