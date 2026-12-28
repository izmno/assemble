package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/Izmno/assemble/services/gateway/internal/board" // pragma: allowlist secret
)

const (
	changePageLimit = 500
	replayLimit     = 1000
	clientBuffer    = 64

	kindItemChanged    = "item.changed"
	kindMessageCreated = "message.created"
)

var (
	retryFrame  = []byte("retry: 3000\n\n")
	pingFrame   = []byte(": ping\n\n")
	resyncFrame = []byte("event: resync\ndata: {}\n\n")
)

// changeSource is the board change feed. after is a decimal sequence or latest.
type changeSource interface {
	ListChanges(ctx context.Context, after string, limit int) (board.ChangePage, error)
}

// EventHub fans one board poller out to live streams on this process.
type EventHub struct {
	feed         changeSource
	log          *slog.Logger
	pollEvery    time.Duration
	pingEvery    time.Duration
	writeTimeout time.Duration
	wait         func(context.Context, time.Duration) error

	mu          sync.Mutex
	started     bool
	closed      bool
	synced      bool
	forceResync bool
	cancel      context.CancelFunc
	floor       int64
	current     int64
	ring        []ringEvent
	clients     map[*streamClient]struct{}
}

type ringEvent struct {
	seq   int64
	frame []byte
}

type streamClient struct {
	ids          []string
	initial      [][]byte
	pending      [][]byte
	ready        chan struct{}
	live         chan []byte
	done         chan struct{}
	once         sync.Once
	active       bool
	readyClosed  bool
	dropReplay   bool
	ping         time.Duration
	writeTimeout time.Duration
}

// NewEventHub returns a hub that polls feed. The poller starts on the first stream.
func NewEventHub(feed changeSource, log *slog.Logger) *EventHub {
	if log == nil {
		log = slog.Default()
	}
	return &EventHub{
		feed:         feed,
		log:          log,
		pollEvery:    time.Second,
		pingEvery:    25 * time.Second,
		writeTimeout: 10 * time.Second,
		wait:         sleepCtx,
		clients:      map[*streamClient]struct{}{},
	}
}

// SetIntervals sets how often the poller reads the board and how often a
// quiet stream sends a ping. Non-positive values are ignored.
func (h *EventHub) SetIntervals(poll, ping time.Duration) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if poll > 0 {
		h.pollEvery = poll
	}
	if ping > 0 {
		h.pingEvery = ping
	}
}

// SetWait replaces the poller's pause. Tests use it to record backoff without sleeping.
// A nil wait keeps the current pause.
func (h *EventHub) SetWait(wait func(context.Context, time.Duration) error) {
	if h == nil || wait == nil {
		return
	}
	h.mu.Lock()
	h.wait = wait
	h.mu.Unlock()
}

// PublishStation sends station.changed to clients on this hub.
// Streams on other processes do not see it.
func (h *EventHub) PublishStation(id string, at time.Time) {
	if h == nil {
		return
	}
	frame := stationFrame(id, at)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	h.sendLocked(frame)
}

// Close ends every stream and stops the poller.
func (h *EventHub) Close() {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	h.closed = true
	if h.cancel != nil {
		h.cancel()
	}
	for c := range h.clients {
		delete(h.clients, c)
		c.close()
	}
}

func (h *EventHub) subscribe(ids []string) *streamClient {
	c := newStreamClient(ids)
	h.mu.Lock()
	defer h.mu.Unlock()
	c.ping = h.pingEvery
	c.writeTimeout = h.writeTimeout
	if h.closed {
		c.close()
		return c
	}
	c.dropReplay = h.forceResync && !h.synced
	h.clients[c] = struct{}{}
	if h.synced {
		h.activateLocked(c)
	}
	h.startPollerLocked()
	return c
}

func (h *EventHub) disconnect(c *streamClient) {
	if h == nil || c == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.clients, c)
	c.close()
}

func (h *EventHub) startPollerLocked() {
	if h.started || h.closed {
		return
	}
	h.started = true
	ctx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
	go h.poll(ctx)
}

func (h *EventHub) poll(ctx context.Context) {
	cursor, ok := h.prime(ctx)
	if !ok {
		return
	}
	fails := 0
	for {
		page, err := h.list(ctx, cursor, changePageLimit)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			if board.IsStatus(err, http.StatusGone) {
				h.broadcastResync()
				cursor, ok = h.prime(ctx)
				if !ok {
					return
				}
				fails = 0
				continue
			}
			h.log.Error("list changes", "err", err)
			fails++
			if h.pause(ctx, h.backoff(fails)) != nil {
				return
			}
			continue
		}
		fails = 0
		h.ingest(page)
		next := strconv.FormatInt(page.Next, 10)
		if len(page.Changes) >= changePageLimit && next != cursor {
			cursor = next
			continue
		}
		if len(page.Changes) >= changePageLimit && next == cursor {
			h.log.Error("list changes", "err", errors.New("cursor did not advance"))
		}
		cursor = next
		if h.pause(ctx, h.pollGap()) != nil {
			return
		}
	}
}

func (h *EventHub) prime(ctx context.Context) (string, bool) {
	fails := 0
	for {
		page, err := h.list(ctx, "latest", 0)
		if ctx.Err() != nil {
			return "", false
		}
		if err != nil {
			h.log.Error("changes latest", "err", err)
			fails++
			if h.pause(ctx, h.backoff(fails)) != nil {
				return "", false
			}
			continue
		}
		h.setStart(page.Next)
		return strconv.FormatInt(page.Next, 10), true
	}
}

func (h *EventHub) list(ctx context.Context, after string, limit int) (board.ChangePage, error) {
	if h.feed == nil {
		return board.ChangePage{}, errors.New("board client is not configured")
	}
	return h.feed.ListChanges(ctx, after, limit)
}

func (h *EventHub) setStart(next int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	h.floor = next
	h.current = next
	h.synced = true
	for c := range h.clients {
		if !c.active {
			h.activateLocked(c)
		}
	}
	h.forceResync = false
}

func (h *EventHub) broadcastResync() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	h.ring = nil
	h.synced = false
	h.forceResync = true
	for c := range h.clients {
		if c.active {
			h.offerLocked(c, resyncFrame)
			continue
		}
		c.dropReplay = true
	}
}

func (h *EventHub) ingest(page board.ChangePage) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	for _, change := range page.Changes {
		if change.Kind != kindItemChanged && change.Kind != kindMessageCreated {
			continue
		}
		frame := boardFrame(change)
		h.ring = append(h.ring, ringEvent{seq: change.Seq, frame: frame})
		if len(h.ring) > replayLimit {
			dropped := h.ring[0]
			h.ring = h.ring[1:]
			if dropped.seq > h.floor {
				h.floor = dropped.seq
			}
		}
		h.sendLocked(frame)
	}
	h.current = page.Next
}

// sendLocked delivers frame. The caller holds h.mu. A client whose buffer is
// full is removed. The hub does not wait for it.
func (h *EventHub) sendLocked(frame []byte) {
	for c := range h.clients {
		h.offerLocked(c, frame)
	}
}

func (h *EventHub) offerLocked(c *streamClient, frame []byte) {
	if !h.deliverLocked(c, frame) {
		h.disconnectLocked(c)
	}
}

func (h *EventHub) deliverLocked(c *streamClient, frame []byte) bool {
	if !c.active {
		if len(c.pending) >= clientBuffer {
			h.disconnectLocked(c)
			return true
		}
		c.pending = append(c.pending, frame)
		return true
	}
	select {
	case c.live <- frame:
		return true
	default:
		return false
	}
}

func (h *EventHub) activateLocked(c *streamClient) {
	var initial [][]byte
	if c.dropReplay {
		rest := make([][]byte, 0, len(c.pending))
		for _, frame := range c.pending {
			if bytes.HasPrefix(frame, []byte("event: resync\n")) {
				continue
			}
			rest = append(rest, frame)
		}
		initial = append([][]byte{resyncFrame}, rest...)
	} else {
		replay := h.replayLocked(c.ids)
		if len(replay) > clientBuffer {
			replay = [][]byte{resyncFrame}
		}
		initial = append(replay, c.pending...)
	}
	c.initial = initial
	c.pending = nil
	c.active = true
	c.readyClosed = true
	close(c.ready)
}

func (h *EventHub) replayLocked(ids []string) [][]byte {
	n, ok := parseEventID(ids)
	if !ok {
		return nil
	}
	if n < h.floor || n > h.current {
		return [][]byte{resyncFrame}
	}
	out := make([][]byte, 0)
	for _, ev := range h.ring {
		if ev.seq > n {
			out = append(out, ev.frame)
		}
	}
	return out
}

func (h *EventHub) disconnectLocked(c *streamClient) {
	delete(h.clients, c)
	c.close()
}

func (h *EventHub) backoff(failures int) time.Duration {
	h.mu.Lock()
	base := h.pollEvery
	h.mu.Unlock()
	return backoffAfter(base, failures)
}

func (h *EventHub) pollGap() time.Duration {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.pollEvery <= 0 {
		return time.Second
	}
	return h.pollEvery
}

func (h *EventHub) pause(ctx context.Context, d time.Duration) error {
	h.mu.Lock()
	wait := h.wait
	h.mu.Unlock()
	if wait == nil {
		wait = sleepCtx
	}
	return wait(ctx, d)
}

func backoffAfter(base time.Duration, failures int) time.Duration {
	if base <= 0 {
		base = time.Second
	}
	if failures < 1 {
		failures = 1
	}
	limit := 10 * base
	d := base
	for i := 1; i < failures; i++ {
		if d > limit/2 {
			return limit
		}
		d *= 2
	}
	if d > limit {
		return limit
	}
	return d
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
			return nil
		}
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func newStreamClient(ids []string) *streamClient {
	return &streamClient{
		ids:   append([]string(nil), ids...),
		ready: make(chan struct{}),
		live:  make(chan []byte, clientBuffer),
		done:  make(chan struct{}),
	}
}

func (c *streamClient) close() {
	c.once.Do(func() {
		close(c.done)
		if !c.readyClosed {
			c.readyClosed = true
			close(c.ready)
		}
		close(c.live)
	})
}

func parseEventID(ids []string) (int64, bool) {
	if len(ids) != 1 || ids[0] == "" {
		return 0, false
	}
	s := ids[0]
	if len(s) > 19 {
		return 0, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

func boardFrame(change board.Change) []byte {
	payload, err := json.Marshal(struct {
		ItemID    string  `json:"itemId"`
		StationID *string `json:"stationId"`
		At        string  `json:"at"`
	}{
		ItemID:    change.ItemID,
		StationID: change.StationID,
		At:        formatAt(change.At),
	})
	if err != nil {
		payload = []byte(`{"itemId":"","stationId":null,"at":""}`)
	}
	var buf bytes.Buffer
	buf.Grow(len(payload) + 64)
	buf.WriteString("id: ")
	buf.WriteString(strconv.FormatInt(change.Seq, 10))
	buf.WriteByte('\n')
	buf.WriteString("event: ")
	buf.WriteString(change.Kind)
	buf.WriteByte('\n')
	buf.WriteString("data: ")
	buf.Write(payload)
	buf.WriteString("\n\n")
	return buf.Bytes()
}

func stationFrame(id string, at time.Time) []byte {
	payload, err := json.Marshal(struct {
		StationID string `json:"stationId"`
		At        string `json:"at"`
	}{
		StationID: id,
		At:        formatAt(at),
	})
	if err != nil {
		payload = []byte(`{"stationId":"","at":""}`)
	}
	var buf bytes.Buffer
	buf.WriteString("event: station.changed\ndata: ")
	buf.Write(payload)
	buf.WriteString("\n\n")
	return buf.Bytes()
}

func formatAt(at time.Time) string {
	return at.UTC().Format(time.RFC3339Nano)
}

func (h *Server) eventHub() *EventHub {
	if h.events != nil {
		return h.events
	}
	h.eventsOnce.Do(func() {
		var feed changeSource
		if h.items != nil {
			feed, _ = h.items.(changeSource)
		}
		h.events = NewEventHub(feed, h.log)
	})
	return h.events
}

func (h *Server) publishStation(id string) {
	if h.events == nil {
		return
	}
	h.events.PublishStation(id, h.clock())
}

// publishStationsForAgent sends station.changed for every station whose
// worker is agentID, skipping excludeStationID. A list failure is logged
// and does not fail the write that already succeeded.
func (h *Server) publishStationsForAgent(ctx context.Context, agentID, excludeStationID string) {
	rows, err := h.stations.ListLine(ctx, "all")
	if err != nil {
		h.log.Warn("list stations for agent event", "agentId", agentID, "err", err)
		return
	}
	for _, s := range rows {
		if s.ID == excludeStationID {
			continue
		}
		if s.Worker != nil && s.Worker.ID == agentID {
			h.publishStation(s.ID)
		}
	}
}

// publishStationsSharingWorker notifies other stations that share stationID's
// current worker. The saved station is published by the caller.
func (h *Server) publishStationsSharingWorker(ctx context.Context, stationID string) {
	rows, err := h.stations.ListLine(ctx, "all")
	if err != nil {
		h.log.Warn("list stations for station event", "stationId", stationID, "err", err)
		return
	}
	var workerID string
	for _, s := range rows {
		if s.ID == stationID && s.Worker != nil {
			workerID = s.Worker.ID
			break
		}
	}
	if workerID == "" {
		return
	}
	for _, other := range rows {
		if other.ID != stationID && other.Worker != nil && other.Worker.ID == workerID {
			h.publishStation(other.ID)
		}
	}
}

// StreamEvents implements ServerInterface.
func (h *Server) StreamEvents(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.currentUser(w, r); !ok {
		return
	}
	ids := append([]string(nil), r.Header.Values("Last-Event-ID")...)
	if !flushable(w) {
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	hub := h.eventHub()
	sub := hub.subscribe(ids)
	defer hub.disconnect(sub)

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	if err := rc.SetReadDeadline(time.Time{}); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return
	}
	limit := sub.writeTimeout
	if limit <= 0 {
		limit = 10 * time.Second
	}
	if err := writeFrame(rc, w, limit, retryFrame); err != nil {
		return
	}
	if !waitReady(r.Context(), rc, sub, limit) {
		return
	}
	for _, frame := range sub.initial {
		if r.Context().Err() != nil {
			return
		}
		select {
		case <-sub.done:
			return
		default:
		}
		if err := writeFrame(rc, w, limit, frame); err != nil {
			return
		}
	}
	liveLoop(r, rc, w, sub, limit)
}

func waitReady(ctx context.Context, rc *http.ResponseController, sub *streamClient, limit time.Duration) bool {
	refresh := time.NewTimer(refreshEvery(limit))
	defer refresh.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-sub.done:
			return false
		case <-sub.ready:
			return true
		case <-refresh.C:
			if err := rc.SetWriteDeadline(time.Now().Add(limit)); err != nil && !errors.Is(err, http.ErrNotSupported) {
				return false
			}
			refresh.Reset(refreshEvery(limit))
		}
	}
}

func liveLoop(r *http.Request, rc *http.ResponseController, w http.ResponseWriter, sub *streamClient, limit time.Duration) {
	ping := sub.ping
	if ping <= 0 {
		ping = 25 * time.Second
	}
	last := time.Now()
	timer := time.NewTimer(nextWait(last, ping, limit))
	defer timer.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-sub.done:
			return
		case frame, ok := <-sub.live:
			if !ok {
				return
			}
			if err := writeFrame(rc, w, limit, frame); err != nil {
				return
			}
			last = time.Now()
			resetTimer(timer, nextWait(last, ping, limit))
		case <-timer.C:
			if time.Since(last) >= ping {
				if err := writeFrame(rc, w, limit, pingFrame); err != nil {
					return
				}
				last = time.Now()
			} else if err := rc.SetWriteDeadline(time.Now().Add(limit)); err != nil && !errors.Is(err, http.ErrNotSupported) {
				return
			}
			resetTimer(timer, nextWait(last, ping, limit))
		}
	}
}

func writeFrame(rc *http.ResponseController, w http.ResponseWriter, limit time.Duration, frame []byte) error {
	if limit <= 0 {
		limit = 10 * time.Second
	}
	if err := rc.SetWriteDeadline(time.Now().Add(limit)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return err
	}
	if _, err := w.Write(frame); err != nil {
		return err
	}
	if err := rc.Flush(); err != nil {
		return err
	}
	return nil
}

func nextWait(last time.Time, ping, limit time.Duration) time.Duration {
	untilPing := ping - time.Since(last)
	if untilPing < 0 {
		untilPing = 0
	}
	refresh := refreshEvery(limit)
	if refresh < untilPing {
		return refresh
	}
	return untilPing
}

func refreshEvery(limit time.Duration) time.Duration {
	d := limit / 2
	if d <= 0 {
		d = limit
	}
	if d <= 0 {
		d = time.Second
	}
	return d
}

func resetTimer(timer *time.Timer, d time.Duration) {
	if !timer.Stop() {
		select {
		case <-timer.C:
		default:
		}
	}
	timer.Reset(d)
}

func flushable(w http.ResponseWriter) bool {
	seen := map[http.ResponseWriter]struct{}{}
	for w != nil {
		if _, ok := seen[w]; ok {
			return false
		}
		seen[w] = struct{}{}
		if _, ok := w.(http.Flusher); ok {
			return true
		}
		u, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			return false
		}
		w = u.Unwrap()
	}
	return false
}
