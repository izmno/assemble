package httpapi

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/Izmno/assemble/services/gateway/internal/board"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/stations" // pragma: allowlist secret
)

const daysMessage = "days must be an integer from 1 to 30"

// GetLineSummary implements ServerInterface.
func (h *Server) GetLineSummary(w http.ResponseWriter, r *http.Request, _ GetLineSummaryParams) {
	if _, ok := h.currentUser(w, r); !ok {
		return
	}
	since, ok := summaryWindow(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_request", daysMessage)
		return
	}
	rows, err := h.stations.List(r.Context())
	if err != nil {
		h.summaryFailed(w, "list stations", err)
		return
	}
	items, err := h.items.List(r.Context())
	if err != nil {
		h.summaryFailed(w, "list items", err)
		return
	}
	backs, err := h.sendBacks(r.Context(), since)
	if err != nil {
		h.summaryFailed(w, "list decisions", err)
		return
	}
	writeJSON(w, http.StatusOK, summarizeLine(rows, items, backs))
}

func (h *Server) summaryFailed(w http.ResponseWriter, op string, err error) {
	h.log.Error(op, "err", err)
	writeError(w, http.StatusInternalServerError, "internal", "internal error")
}

// lineDaysRejected reports that the generated binder refused days on
// GET /api/line/summary before the handler.
func lineDaysRejected(r *http.Request, err error) bool {
	if r == nil || r.URL == nil || r.Method != http.MethodGet || r.URL.Path != "/api/line/summary" {
		return false
	}
	var invalid *InvalidParamFormatError
	return errors.As(err, &invalid) && invalid.ParamName == "days"
}

func summaryWindow(r *http.Request) (time.Time, bool) {
	days, ok := summaryDays(r.URL.Query()["days"])
	if !ok {
		return time.Time{}, false
	}
	return time.Now().UTC().Add(-time.Duration(days) * 24 * time.Hour), true
}

func summaryDays(vals []string) (int, bool) {
	if len(vals) == 0 {
		return 7, true
	}
	if len(vals) != 1 || !decimalDays(vals[0]) {
		return 0, false
	}
	n, err := strconv.Atoi(vals[0])
	if err != nil || n < 1 || n > 30 {
		return 0, false
	}
	return n, true
}

func decimalDays(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func summarizeLine(rows []stations.Station, items []board.Item, decisions []board.Decision) LineSummary {
	index := make(map[string]int, len(rows))
	out := LineSummary{
		Stations:  make([]LineStationSummary, 0, len(rows)),
		SendBacks: []SendBackCount{},
	}
	for i, row := range rows {
		index[row.ID] = i
		out.Stations = append(out.Stations, LineStationSummary{StationId: row.ID})
	}
	for _, it := range items {
		if it.StationID == nil {
			continue
		}
		i, ok := index[*it.StationID]
		if !ok {
			continue
		}
		addLineCount(&out.Stations[i].Counts, it.Status)
	}
	out.SendBacks = sendBackCounts(index, decisions)
	return out
}

func addLineCount(c *LineCounts, status string) {
	switch status {
	case "changes_requested":
		c.ChangesRequested++
	case "inspecting":
		c.Inspecting++
	case "awaiting_review":
		c.AwaitingReview++
	case "done":
		c.Done++
	default:
		c.InProgress++
	}
}

func (h *Server) sendBacks(ctx context.Context, since time.Time) ([]board.Decision, error) {
	seen := map[string]bool{}
	var cursor *string
	var out []board.Decision
	for {
		page, err := h.items.ListDecisions(ctx, "send_back", since, cursor)
		if err != nil {
			return nil, err
		}
		out = append(out, page.Decisions...)
		if page.NextCursor == nil {
			return out, nil
		}
		next := *page.NextCursor
		if seen[next] {
			return nil, errors.New("repeated cursor")
		}
		seen[next] = true
		cursor = &next
	}
}

type backPair struct {
	from string
	to   string
}

func sendBackCounts(index map[string]int, decisions []board.Decision) []SendBackCount {
	counts := map[backPair]int{}
	for _, d := range decisions {
		if d.Decision != "send_back" || d.TargetStationID == nil {
			continue
		}
		from, to := d.StationID, *d.TargetStationID
		if _, ok := index[from]; !ok {
			continue
		}
		if _, ok := index[to]; !ok {
			continue
		}
		counts[backPair{from, to}]++
	}
	if len(counts) == 0 {
		return []SendBackCount{}
	}
	keys := make([]backPair, 0, len(counts))
	for key := range counts {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if index[keys[i].from] != index[keys[j].from] {
			return index[keys[i].from] < index[keys[j].from]
		}
		return index[keys[i].to] < index[keys[j].to]
	})
	out := make([]SendBackCount, 0, len(keys))
	for _, key := range keys {
		out = append(out, SendBackCount{
			FromStationId: key.from,
			ToStationId:   key.to,
			Count:         counts[key],
		})
	}
	return out
}
