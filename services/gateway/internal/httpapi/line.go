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

const (
	daysMessage     = "days must be an integer from 1 to 30"
	itemPageLimit   = "200"
	workingStatuses = "in_progress,changes_requested,inspecting,awaiting_review"
)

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
	targetID, firstID, rows, ok := h.summaryLine(w, r)
	if !ok {
		return
	}
	items, err := h.items.List(r.Context())
	if err != nil {
		h.summaryFailed(w, "list items", err)
		return
	}
	inbox, err := h.pageItems(r.Context(), board.ItemQuery{StationID: strPtr("inbox"), Limit: strPtr(itemPageLimit)})
	if err != nil {
		h.summaryFailed(w, "list inbox", err)
		return
	}
	working, err := h.pageItems(r.Context(), board.ItemQuery{Status: strPtr(workingStatuses), Limit: strPtr(itemPageLimit)})
	if err != nil {
		h.summaryFailed(w, "list working", err)
		return
	}
	backs, err := h.sendBacks(r.Context(), since)
	if err != nil {
		h.summaryFailed(w, "list decisions", err)
		return
	}
	projectLines, err := h.projectLineIDs(r.Context())
	if err != nil {
		h.summaryFailed(w, "list projects", err)
		return
	}
	writeJSON(w, http.StatusOK, summarizeLine(rows, items, backs, inbox, working, h.clock().UTC(), targetID, firstID, projectLines))
}

// summaryLine resolves the line of the summary. An omitted lineId is the
// first line. An unknown line writes 404 and reports false.
func (h *Server) summaryLine(w http.ResponseWriter, r *http.Request) (string, string, []stations.Station, bool) {
	lines, err := h.stations.ListLines(r.Context())
	if err != nil {
		h.summaryFailed(w, "list lines", err)
		return "", "", nil, false
	}
	firstID := ""
	if len(lines) > 0 {
		firstID = lines[0].ID
	}
	requested, specified, valid := summaryLineID(r)
	if !valid {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return "", "", nil, false
	}
	query := ""
	targetID := firstID
	if specified {
		if !knownSummaryLine(lines, requested) {
			writeError(w, http.StatusNotFound, "not_found", "line not found")
			return "", "", nil, false
		}
		query = requested
		targetID = requested
	}
	rows, err := h.stations.ListLine(r.Context(), query)
	if err != nil {
		if stations.IsStatus(err, http.StatusNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "line not found")
			return "", "", nil, false
		}
		h.summaryFailed(w, "list stations", err)
		return "", "", nil, false
	}
	if firstID == "" && len(rows) > 0 {
		firstID = rows[0].LineID
		if !specified {
			targetID = firstID
		}
	}
	return targetID, firstID, rows, true
}

func knownSummaryLine(lines []stations.Line, id string) bool {
	for _, line := range lines {
		if line.ID == id {
			return true
		}
	}
	return false
}

func summaryLineID(r *http.Request) (string, bool, bool) {
	vals := r.URL.Query()["lineId"]
	if len(vals) == 0 {
		return "", false, true
	}
	if len(vals) != 1 {
		return "", true, false
	}
	return vals[0], true, true
}

func (h *Server) projectLineIDs(ctx context.Context) (map[string]*string, error) {
	out := map[string]*string{}
	if h.projects == nil {
		return out, nil
	}
	rows, err := h.projects.ListProjects(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.ID] = row.LineID
	}
	return out, nil
}

func (h *Server) summaryFailed(w http.ResponseWriter, op string, err error) {
	h.log.Error(op, "err", err)
	writeError(w, http.StatusInternalServerError, "internal", "internal error")
}

// lineSummaryRejected reports that the generated binder refused days or
// lineId on GET /api/line/summary before the handler.
func lineSummaryRejected(r *http.Request, err error) bool {
	if r == nil || r.URL == nil || r.Method != http.MethodGet || r.URL.Path != "/api/line/summary" {
		return false
	}
	var invalid *InvalidParamFormatError
	if !errors.As(err, &invalid) {
		return false
	}
	return invalid.ParamName == "days" || invalid.ParamName == "lineId"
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

func summarizeLine(rows []stations.Station, items []board.Item, decisions []board.Decision, inbox, working []board.Item, now time.Time, targetID, firstID string, projectLines map[string]*string) LineSummary {
	index := make(map[string]int, len(rows))
	out := LineSummary{
		Inbox:     LineInboxSummary{Waiting: waitingInbox(inbox, len(rows) > 0, now, targetID, firstID, projectLines)},
		Stations:  make([]LineStationSummary, 0, len(rows)),
		SendBacks: []SendBackCount{},
	}
	for i, row := range rows {
		index[row.ID] = i
		out.Stations = append(out.Stations, LineStationSummary{StationId: row.ID, Working: []LineWorker{}})
	}
	for _, it := range items {
		if it.StationID == nil || rejectedItem(it) {
			continue
		}
		i, ok := index[*it.StationID]
		if !ok {
			continue
		}
		addLineCount(&out.Stations[i].Counts, it.Status)
	}
	addWorking(out.Stations, index, rows, working, now, targetID, firstID, projectLines)
	out.SendBacks = sendBackCounts(index, decisions)
	return out
}

func waitingInbox(items []board.Item, hasStations bool, now time.Time, targetID, firstID string, projectLines map[string]*string) int {
	n := 0
	for _, it := range items {
		if it.StationID != nil || rejectedItem(it) {
			continue
		}
		if itemStartLine(it, firstID, projectLines) != targetID {
			continue
		}
		if hasStations && activeClaim(it.Claim, now) {
			continue
		}
		n++
	}
	return n
}

func addWorking(stations []LineStationSummary, index map[string]int, rows []stations.Station, items []board.Item, now time.Time, targetID, firstID string, projectLines map[string]*string) {
	for _, it := range items {
		if rejectedItem(it) || !activeClaim(it.Claim, now) {
			continue
		}
		stationID, ok := workingStation(it, rows, targetID, firstID, projectLines)
		if !ok {
			continue
		}
		i, ok := index[stationID]
		if !ok {
			continue
		}
		worker := LineWorker{
			ItemId:     it.ID,
			ItemNumber: it.Number,
			By:         it.Claim.By,
			Role:       LineWorkerRole(it.Claim.Role),
			ExpiresAt:  it.Claim.ExpiresAt.UTC(),
		}
		if it.Claim.Agent != nil {
			worker.Agent = &AgentRef{Id: it.Claim.Agent.ID, Name: it.Claim.Agent.Name}
		}
		stations[i].Working = append(stations[i].Working, worker)
	}
	for i := range stations {
		sort.Slice(stations[i].Working, func(a, b int) bool {
			return stations[i].Working[a].ItemNumber < stations[i].Working[b].ItemNumber
		})
	}
}

func workingStation(it board.Item, rows []stations.Station, targetID, firstID string, projectLines map[string]*string) (string, bool) {
	if it.StationID != nil {
		return *it.StationID, true
	}
	if itemStartLine(it, firstID, projectLines) != targetID {
		return "", false
	}
	if len(rows) == 0 {
		return "", false
	}
	return rows[0].ID, true
}

// itemStartLine is the line an Inbox item will start on. An item without a
// project, or whose project uses the first line, starts on the first line.
func itemStartLine(it board.Item, firstID string, projectLines map[string]*string) string {
	if it.Project == nil {
		return firstID
	}
	lineID, ok := projectLines[it.Project.ID]
	if !ok || lineID == nil || *lineID == "" {
		return firstID
	}
	return *lineID
}

func rejectedItem(it board.Item) bool {
	return it.Status == "rejected" || it.RejectedAt != nil
}

func activeClaim(claim *board.Claim, now time.Time) bool {
	return claim != nil && claim.ExpiresAt.After(now)
}

func (h *Server) pageItems(ctx context.Context, query board.ItemQuery) ([]board.Item, error) {
	seen := map[string]bool{}
	var out []board.Item
	for {
		page, err := h.items.ListPage(ctx, query)
		if err != nil {
			return nil, err
		}
		out = append(out, page.Items...)
		if page.NextCursor == nil {
			return out, nil
		}
		next := *page.NextCursor
		if seen[next] {
			return nil, errors.New("repeated cursor")
		}
		seen[next] = true
		query.Cursor = &next
	}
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

func strPtr(s string) *string { return &s }
