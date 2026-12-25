package httpapi_test

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/gateway/internal/accounts"            // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/auth"                // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/board"               // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/httpapi"             // pragma: allowlist secret
	gwstations "github.com/Izmno/assemble/services/gateway/internal/stations" // pragma: allowlist secret
)

const (
	eventItem   = "11111111-1111-4111-8111-111111111111"
	eventAt     = "2026-12-13T15:04:05Z"
	stationWhen = "2026-12-13T16:00:00Z"
)

func TestEventFormatSkipsUnknownKinds(t *testing.T) {
	station := "33333333-3333-4333-8333-333333333333"
	at := time.Date(2026, 12, 13, 15, 4, 5, 0, time.UTC)
	feed := &fnFeed{fn: script(
		board.ChangePage{Next: 7},
		board.ChangePage{Changes: []board.Change{
			{Seq: 8, Kind: "item.changed", ItemID: eventItem, At: at},
			{Seq: 9, Kind: "message.created", ItemID: eventItem, StationID: &station, At: at},
			{Seq: 10, Kind: "other", ItemID: eventItem, At: at},
			{Seq: 11, Kind: "item.changed", ItemID: eventItem, StationID: &station, At: at},
		}, Next: 11},
	)}
	srv, hub := eventGateway(t, nil, feed, nil)
	hub.SetIntervals(time.Hour, time.Hour)
	hub.SetWait(blockWait)
	body := openStream(t, srv, "sess", "", nil)
	frames := readFrames(body)
	if got := mustFrame(t, frames, time.Second); got != "retry: 3000\n" {
		t.Fatalf("retry %q", got)
	}
	want := []string{
		"id: 8\nevent: item.changed\ndata: {\"itemId\":\"" + eventItem + "\",\"stationId\":null,\"at\":\"" + eventAt + "\"}\n",
		"id: 9\nevent: message.created\ndata: {\"itemId\":\"" + eventItem + "\",\"stationId\":\"" + station + "\",\"at\":\"" + eventAt + "\"}\n",
		"id: 11\nevent: item.changed\ndata: {\"itemId\":\"" + eventItem + "\",\"stationId\":\"" + station + "\",\"at\":\"" + eventAt + "\"}\n",
	}
	for _, frame := range want {
		if got := mustFrame(t, frames, time.Second); got != frame {
			t.Fatalf("frame\n%s\nwant\n%s", got, frame)
		}
	}
	feed.mu.Lock()
	calls := append([][2]string(nil), feed.calls...)
	feed.mu.Unlock()
	if len(calls) < 2 || calls[0] != [2]string{"latest", "0"} || calls[1] != [2]string{"7", "500"} {
		t.Fatalf("calls %v", calls)
	}
}

func TestStreamAuth(t *testing.T) {
	feed := &fnFeed{fn: func(string, int) (board.ChangePage, error) {
		return board.ChangePage{Next: 1}, nil
	}}
	user := accounts.User{ID: "user-1", Email: "ada@example.com", DisplayName: "Ada"}
	users := &fakeAccounts{user: user, keys: map[string]accounts.User{apiKeySecret: user}, keyID: apiKeyID}
	srv, hub := eventGateway(t, users, feed, nil)
	hub.SetIntervals(time.Hour, time.Hour)
	hub.SetWait(blockWait)

	for _, tc := range []struct {
		name    string
		cookie  string
		auth    string
		last    []string
		want    int
		message string
		stream  bool
		csrf    string
	}{
		{name: "session", cookie: "sess", want: http.StatusOK, stream: true},
		{name: "session without csrf", cookie: "sess", csrf: "", want: http.StatusOK, stream: true},
		{name: "api key", auth: bearer(apiKeySecret), want: http.StatusOK, stream: true},
		{name: "api key without csrf", auth: bearer(apiKeySecret), csrf: "nope", want: http.StatusOK, stream: true},
		{name: "no credentials", want: http.StatusUnauthorized, message: "authentication required"},
		{name: "no credentials bad id", last: []string{"nope"}, want: http.StatusUnauthorized, message: "authentication required"},
		{name: "bad key", auth: bearer("asm_bad"), want: http.StatusUnauthorized, message: "invalid API key"},
		{name: "bad key bad id", auth: bearer("asm_bad"), last: []string{"12x"}, want: http.StatusUnauthorized, message: "invalid API key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/events", nil)
			if err != nil {
				t.Fatal(err)
			}
			if tc.cookie != "" {
				req.AddCookie(&http.Cookie{Name: "assemble_session", Value: tc.cookie})
			}
			if tc.auth != "" {
				req.Header.Set("Authorization", tc.auth)
			}
			if tc.csrf != "" {
				req.Header.Set("X-Requested-With", tc.csrf)
			}
			for _, id := range tc.last {
				req.Header.Add("Last-Event-ID", id)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != tc.want {
				b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
				t.Fatalf("status %d %s", resp.StatusCode, b)
			}
			if !tc.stream {
				var raw bytes.Buffer
				if _, err := io.Copy(&raw, resp.Body); err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(raw.String(), tc.message) || strings.Contains(resp.Header.Get("Content-Type"), "text/event-stream") {
					t.Fatalf("body %s type %s", raw.String(), resp.Header.Get("Content-Type"))
				}
				return
			}
			if resp.Header.Get("Content-Type") != "text/event-stream" || resp.Header.Get("Cache-Control") != "no-cache, no-transform" || resp.Header.Get("X-Accel-Buffering") != "no" {
				t.Fatalf("headers %v", resp.Header)
			}
			frames := readFrames(resp.Body)
			if got := mustFrame(t, frames, time.Second); got != "retry: 3000\n" {
				t.Fatalf("retry %q", got)
			}
		})
	}
}

func TestStreamHeadersOnWriter(t *testing.T) {
	feed := holdFeed(t)
	h, _ := directServer(t, feed)
	w := &syncWriter{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go h.StreamEvents(w, eventRequest(t, "sess", nil).WithContext(ctx))
	waitFor(t, time.Second, func() bool { return strings.Contains(w.String(), "retry: 3000\n") })
	if w.code != http.StatusOK {
		t.Fatalf("status %d", w.code)
	}
	for key, want := range map[string]string{
		"Content-Type":      "text/event-stream",
		"Cache-Control":     "no-cache, no-transform",
		"Connection":        "keep-alive",
		"X-Accel-Buffering": "no",
	} {
		if w.Header().Get(key) != want {
			t.Fatalf("%s %q", key, w.Header().Get(key))
		}
	}
}

func TestStreamPingAndServerTimeouts(t *testing.T) {
	feed := &fnFeed{fn: func(after string, _ int) (board.ChangePage, error) {
		next := int64(0)
		if after != "latest" {
			n, _ := strconv.ParseInt(after, 10, 64)
			next = n
		}
		return board.ChangePage{Next: next}, nil
	}}
	h, hub := directServer(t, feed)
	hub.SetIntervals(time.Hour, 20*time.Millisecond)
	hub.SetWait(blockWait)
	w := &syncWriter{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go h.StreamEvents(w, eventRequest(t, "sess", nil).WithContext(ctx))
	waitFor(t, time.Second, func() bool { return strings.Contains(w.String(), ": ping\n") })
	if !strings.HasPrefix(w.String(), "retry: 3000\n\n") {
		t.Fatalf("start %q", w.String())
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	httpSrv := &http.Server{
		Handler:           httpapi.Router(h),
		ReadHeaderTimeout: time.Second,
		ReadTimeout:       40 * time.Millisecond,
		WriteTimeout:      40 * time.Millisecond,
	}
	go httpSrv.Serve(ln)
	t.Cleanup(func() { httpSrv.Close() })
	req, err := http.NewRequest(http.MethodGet, "http://"+ln.Addr().String()+"/api/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: "assemble_session", Value: "sess"})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	frames := readFrames(resp.Body)
	if got := mustFrame(t, frames, time.Second); got != "retry: 3000\n" {
		t.Fatalf("retry %q", got)
	}
	deadline := time.Now().Add(250 * time.Millisecond)
	pings := 0
	for time.Now().Before(deadline) {
		got := mustFrame(t, frames, time.Second)
		if got == ": ping\n" {
			pings++
		}
	}
	if pings < 3 {
		t.Fatalf("pings %d", pings)
	}
}

func TestFullPagesAndFanout(t *testing.T) {
	release := make(chan struct{})
	at := time.Date(2026, 12, 13, 15, 4, 5, 0, time.UTC)
	var traceMu sync.Mutex
	var trace []string
	note := func(s string) {
		traceMu.Lock()
		trace = append(trace, s)
		traceMu.Unlock()
	}
	feed := &fnFeed{fn: func(after string, _ int) (board.ChangePage, error) {
		if after == "latest" {
			note("latest")
			return board.ChangePage{Next: 0}, nil
		}
		switch after {
		case "0":
			<-release
			note("page")
			return mixedPage(1, 500, 20, at), nil
		case "500":
			note("page")
			return mixedPage(501, 500, 20, at), nil
		case "1000":
			note("page")
			return mixedPage(1001, 8, 8, at), nil
		default:
			n, _ := strconv.ParseInt(after, 10, 64)
			return board.ChangePage{Next: n}, nil
		}
	}}
	h, hub := directServer(t, feed)
	hub.SetIntervals(time.Hour, time.Hour)
	hub.SetWait(func(ctx context.Context, d time.Duration) error {
		note("wait " + d.String())
		<-ctx.Done()
		return ctx.Err()
	})
	a := &syncWriter{}
	b := &syncWriter{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go h.StreamEvents(a, eventRequest(t, "sess", nil).WithContext(ctx))
	go h.StreamEvents(b, eventRequest(t, "sess", nil).WithContext(ctx))
	waitFor(t, time.Second, func() bool {
		return strings.Contains(a.String(), "retry: 3000\n") && strings.Contains(b.String(), "retry: 3000\n")
	})
	close(release)
	wantIDs := make([]int, 0, 48)
	for _, span := range [][2]int{{1, 20}, {501, 20}, {1001, 8}} {
		for i := 0; i < span[1]; i++ {
			wantIDs = append(wantIDs, span[0]+i)
		}
	}
	waitFor(t, 2*time.Second, func() bool {
		return strings.Count(a.String(), "\nid: ") >= len(wantIDs) && strings.Count(b.String(), "\nid: ") >= len(wantIDs)
	})
	if a.String() != b.String() {
		t.Fatal("clients differ")
	}
	body := a.String()
	for _, id := range wantIDs {
		needle := "id: " + strconv.Itoa(id) + "\n"
		if strings.Count(body, needle) != 1 {
			t.Fatalf("id %d count %d", id, strings.Count(body, needle))
		}
	}
	if strings.Contains(body, "id: 21\n") || strings.Contains(body, "id: 521\n") {
		t.Fatal("unknown kind was forwarded")
	}
	var prev int
	for _, id := range wantIDs {
		at := strings.Index(body, "id: "+strconv.Itoa(id)+"\n")
		if at < prev {
			t.Fatalf("id %d out of order", id)
		}
		prev = at
	}
	traceMu.Lock()
	got := append([]string(nil), trace...)
	traceMu.Unlock()
	wantTrace := []string{"latest", "page", "page", "page", "wait 1h0m0s"}
	if len(got) < len(wantTrace) {
		t.Fatalf("trace %v", got)
	}
	for i, want := range wantTrace {
		if got[i] != want {
			t.Fatalf("trace %v", got)
		}
	}
	feed.mu.Lock()
	calls := append([][2]string(nil), feed.calls...)
	feed.mu.Unlock()
	wantCalls := [][2]string{{"latest", "0"}, {"0", "500"}, {"500", "500"}, {"1000", "500"}}
	for i, want := range wantCalls {
		if i >= len(calls) || calls[i] != want {
			t.Fatalf("calls %v", calls)
		}
	}
}

func TestCursorExpiredAndBackoff(t *testing.T) {
	var step atomic.Int32
	release := make(chan struct{})
	entered := make(chan struct{})
	var enterOnce sync.Once
	at := time.Date(2026, 12, 13, 15, 4, 5, 0, time.UTC)
	gone := &board.APIError{Status: http.StatusGone, Code: "cursor_expired", Message: "cursor expired"}
	feed := &fnFeed{fn: func(after string, limit int) (board.ChangePage, error) {
		switch step.Add(1) {
		case 1:
			if after != "latest" || limit != 0 {
				t.Errorf("prime %s %d", after, limit)
			}
			return board.ChangePage{Next: 4}, nil
		case 2:
			enterOnce.Do(func() { close(entered) })
			<-release
			return board.ChangePage{}, gone
		case 3:
			if after != "latest" {
				t.Errorf("restart %s", after)
			}
			return board.ChangePage{Next: 9}, nil
		case 4:
			if after != "9" || limit != 500 {
				t.Errorf("poll %s %d", after, limit)
			}
			return board.ChangePage{Changes: []board.Change{{Seq: 10, Kind: "item.changed", ItemID: eventItem, At: at}}, Next: 10}, nil
		default:
			return board.ChangePage{Next: 10}, nil
		}
	}}
	srv, hub := eventGateway(t, nil, feed, nil)
	hub.SetIntervals(time.Hour, time.Hour)
	hub.SetWait(blockWait)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	one := dialStream(ctx, t, srv, nil)
	<-entered
	two := dialStream(ctx, t, srv, nil)
	if mustFrame(t, one, time.Second) != "retry: 3000\n" || mustFrame(t, two, time.Second) != "retry: 3000\n" {
		t.Fatal("retry")
	}
	close(release)
	for _, frames := range []<-chan string{one, two} {
		if got := mustFrame(t, frames, time.Second); got != "event: resync\ndata: {}\n" {
			t.Fatalf("resync %q", got)
		}
		if got := mustFrame(t, frames, time.Second); !strings.Contains(got, "id: 10\n") {
			t.Fatalf("after resync %q", got)
		}
	}

	logs := &safeBuf{}
	log := slog.New(slog.NewTextHandler(logs, nil))
	waits := make(chan time.Duration, 32)
	latestFails := 0
	pollFails := 0
	var mu sync.Mutex
	back := &fnFeed{fn: func(after string, _ int) (board.ChangePage, error) {
		mu.Lock()
		defer mu.Unlock()
		if after == "latest" {
			latestFails++
			if latestFails <= 2 {
				return board.ChangePage{}, &board.APIError{Status: http.StatusInternalServerError, Code: "internal", Message: "latest down"}
			}
			return board.ChangePage{Next: 3}, nil
		}
		pollFails++
		if pollFails <= 3 {
			return board.ChangePage{}, &board.APIError{Status: http.StatusInternalServerError, Code: "internal", Message: "poll down"}
		}
		if pollFails == 4 {
			return board.ChangePage{Next: 3}, nil
		}
		return board.ChangePage{}, &board.APIError{Status: http.StatusInternalServerError, Code: "internal", Message: "poll down"}
	}}
	hb := httpapi.NewEventHub(back, log)
	hb.SetWait(func(ctx context.Context, d time.Duration) error {
		select {
		case waits <- d:
		default:
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return nil
	})
	t.Cleanup(hb.Close)
	users := &fakeAccounts{user: accounts.User{ID: "user-1", Email: "ada@example.com", DisplayName: "Ada"}}
	hs := httpapi.New(&fakeOIDC{}, users, &fakeStations{}, &fakeBoard{}, eventCookies(), nil, log).WithEvents(hb)
	go hs.StreamEvents(&syncWriter{}, eventRequest(t, "sess", nil))
	want := []time.Duration{time.Second, 2 * time.Second, time.Second, 2 * time.Second, 4 * time.Second, time.Second, time.Second}
	var got []time.Duration
	deadline := time.After(2 * time.Second)
	for len(got) < len(want) {
		select {
		case d := <-waits:
			got = append(got, d)
		case <-deadline:
			t.Fatalf("waits %v log %s", got, logs.String())
		}
	}
	for i, d := range want {
		if got[i] != d {
			t.Fatalf("backoff %v", got)
		}
	}
	if !strings.Contains(logs.String(), "changes latest") || !strings.Contains(logs.String(), "latest down") || !strings.Contains(logs.String(), "list changes") || !strings.Contains(logs.String(), "poll down") {
		t.Fatalf("log %s", logs.String())
	}
}

func TestLastEventID(t *testing.T) {
	at := time.Date(2026, 12, 13, 15, 4, 5, 0, time.UTC)
	feed := &fnFeed{fn: script(
		board.ChangePage{Next: 5},
		board.ChangePage{Changes: []board.Change{
			{Seq: 6, Kind: "item.changed", ItemID: eventItem, At: at},
			{Seq: 7, Kind: "message.created", ItemID: eventItem, At: at},
			{Seq: 8, Kind: "item.changed", ItemID: eventItem, At: at},
		}, Next: 8},
	)}
	srv, hub := eventGateway(t, nil, feed, nil)
	hub.SetIntervals(time.Hour, time.Hour)
	hub.SetWait(blockWait)
	primer := openStream(t, srv, "sess", "", nil)
	frames := readFrames(primer)
	if mustFrame(t, frames, time.Second) != "retry: 3000\n" {
		t.Fatal("retry")
	}
	for _, id := range []string{"id: 6\n", "id: 7\n", "id: 8\n"} {
		if got := mustFrame(t, frames, time.Second); !strings.Contains(got, id) {
			t.Fatalf("prime %q", got)
		}
	}
	primer.Close()

	frame6 := "id: 6\nevent: item.changed\ndata: {\"itemId\":\"" + eventItem + "\",\"stationId\":null,\"at\":\"" + eventAt + "\"}\n"
	frame7 := "id: 7\nevent: message.created\ndata: {\"itemId\":\"" + eventItem + "\",\"stationId\":null,\"at\":\"" + eventAt + "\"}\n"
	frame8 := "id: 8\nevent: item.changed\ndata: {\"itemId\":\"" + eventItem + "\",\"stationId\":null,\"at\":\"" + eventAt + "\"}\n"
	cases := []struct {
		name   string
		header []string
		replay []string
		resync bool
	}{
		{name: "missing"},
		{name: "empty", header: []string{""}},
		{name: "not decimal", header: []string{"nope"}},
		{name: "sign", header: []string{"-1"}},
		{name: "plus", header: []string{"+8"}},
		{name: "fraction", header: []string{"8.0"}},
		{name: "repeated", header: []string{"6", "7"}},
		{name: "floor", header: []string{"5"}, replay: []string{frame6, frame7, frame8}},
		{name: "between", header: []string{"6"}, replay: []string{frame7, frame8}},
		{name: "current", header: []string{"8"}},
		{name: "leading zero", header: []string{"08"}},
		{name: "below floor", header: []string{"4"}, resync: true},
		{name: "above current", header: []string{"9"}, resync: true},
		{name: "zero", header: []string{"0"}, resync: true},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			frames := dialStream(ctx, t, srv, tc.header)
			if got := mustFrame(t, frames, time.Second); got != "retry: 3000\n" {
				t.Fatalf("retry %q", got)
			}
			for _, want := range tc.replay {
				if got := mustFrame(t, frames, time.Second); got != want {
					t.Fatalf("replay %q\nwant %q", got, want)
				}
			}
			if tc.resync {
				if got := mustFrame(t, frames, time.Second); got != "event: resync\ndata: {}\n" {
					t.Fatalf("resync %q", got)
				}
			}
			id := "case-" + strconv.Itoa(i)
			hub.PublishStation(id, time.Date(2026, 12, 13, 16, 0, 0, 0, time.UTC))
			got := mustFrame(t, frames, time.Second)
			want := "event: station.changed\ndata: {\"stationId\":\"" + id + "\",\"at\":\"" + stationWhen + "\"}\n"
			if got != want {
				t.Fatalf("live %q\nwant %q", got, want)
			}
		})
	}
}

func TestReplayLargerThanBufferResyncs(t *testing.T) {
	at := time.Date(2026, 12, 13, 15, 4, 5, 0, time.UTC)
	changes := make([]board.Change, 70)
	for i := range changes {
		changes[i] = board.Change{Seq: int64(i + 1), Kind: "item.changed", ItemID: eventItem, At: at}
	}
	feed := &fnFeed{fn: script(
		board.ChangePage{Next: 0},
		board.ChangePage{Changes: changes, Next: 70},
	)}
	srv, hub := eventGateway(t, nil, feed, nil)
	hub.SetIntervals(time.Hour, time.Hour)
	ingested := make(chan struct{})
	var once sync.Once
	hub.SetWait(func(ctx context.Context, _ time.Duration) error {
		once.Do(func() { close(ingested) })
		<-ctx.Done()
		return ctx.Err()
	})
	openStream(t, srv, "sess", "", nil)
	select {
	case <-ingested:
	case <-time.After(2 * time.Second):
		t.Fatal("page was not ingested")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	frames := dialStream(ctx, t, srv, []string{"0"})
	if mustFrame(t, frames, time.Second) != "retry: 3000\n" {
		t.Fatal("retry")
	}
	if got := mustFrame(t, frames, time.Second); got != "event: resync\ndata: {}\n" {
		t.Fatalf("oversized replay %q", got)
	}
}

func TestSlowClientDropped(t *testing.T) {
	releaseClients := make(chan struct{})
	var seq atomic.Int64
	at := time.Date(2026, 12, 13, 15, 4, 5, 0, time.UTC)
	feed := &fnFeed{fn: func(after string, _ int) (board.ChangePage, error) {
		if after == "latest" {
			return board.ChangePage{Next: 0}, nil
		}
		n := seq.Add(1)
		if n == 1 {
			<-releaseClients
		}
		return board.ChangePage{Changes: []board.Change{{Seq: n, Kind: "item.changed", ItemID: eventItem, At: at}}, Next: n}, nil
	}}
	h, hub := directServer(t, feed)
	hub.SetIntervals(time.Hour, time.Hour)
	next := make(chan struct{}, 1)
	hub.SetWait(func(ctx context.Context, _ time.Duration) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-next:
			return nil
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fast := &syncWriter{}
	releaseSlow := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(releaseSlow) }) }
	t.Cleanup(unblock)
	slow := &gateWriter{release: releaseSlow, blocked: make(chan struct{})}
	slowDone := make(chan struct{})
	go func() {
		h.StreamEvents(fast, eventRequest(t, "sess", nil).WithContext(ctx))
	}()
	go func() {
		h.StreamEvents(slow, eventRequest(t, "sess", nil).WithContext(ctx))
		close(slowDone)
	}()
	waitFor(t, time.Second, func() bool {
		return strings.Contains(fast.String(), "retry: 3000\n") && strings.Contains(slow.String(), "retry: 3000\n")
	})
	close(releaseClients)
	<-slow.blocked
	waitFor(t, time.Second, func() bool { return strings.Contains(fast.String(), "id: 1\n") })
	for n := int64(2); n <= 80; n++ {
		next <- struct{}{}
		id := "id: " + strconv.FormatInt(n, 10) + "\n"
		waitFor(t, time.Second, func() bool { return strings.Contains(fast.String(), id) })
	}
	unblock()
	select {
	case <-slowDone:
	case <-time.After(2 * time.Second):
		t.Fatal("slow client still open")
	}
	if strings.Contains(slow.String(), "id: 80\n") || !strings.Contains(fast.String(), "id: 80\n") {
		t.Fatalf("slow has 80=%v fast has 80=%v", strings.Contains(slow.String(), "id: 80\n"), strings.Contains(fast.String(), "id: 80\n"))
	}
}

func TestStationEvents(t *testing.T) {
	feed := &fnFeed{fn: func(after string, _ int) (board.ChangePage, error) {
		if after == "latest" {
			return board.ChangePage{Next: 0}, nil
		}
		n, _ := strconv.ParseInt(after, 10, 64)
		return board.ChangePage{Next: n}, nil
	}}
	line := &fakeStations{}
	srv, hub := eventGateway(t, nil, feed, line)
	hub.SetIntervals(time.Hour, time.Hour)
	hub.SetWait(blockWait)
	body := openStream(t, srv, "sess", "", nil)
	frames := readFrames(body)
	if mustFrame(t, frames, time.Second) != "retry: 3000\n" {
		t.Fatal("retry")
	}
	ids := []string{
		"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1",
		"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa2",
		"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa3",
		"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa4",
	}
	failID := "ffffffff-ffff-4fff-8fff-ffffffffffff"
	up := errors.New("stations down")
	steps := []struct {
		name string
		call func() int
		id   string
		ok   bool
	}{
		{name: "create csrf", call: func() int {
			return stationCall(t, srv, http.MethodPost, "/api/stations", `{"name":"Input","artifact":"entry"}`, false)
		}},
		{name: "create error", call: func() int {
			line.createErr = up
			return stationCall(t, srv, http.MethodPost, "/api/stations", `{"name":"Input","artifact":"entry"}`, true)
		}},
		{name: "create", ok: true, id: ids[0], call: func() int {
			line.createErr = nil
			line.createStation = gwstations.Station{ID: ids[0], Name: "Input", Artifact: "entry", Position: 1}
			return stationCall(t, srv, http.MethodPost, "/api/stations", `{"name":"Input","artifact":"entry"}`, true)
		}},
		{name: "update error", call: func() int {
			line.updateErr = up
			return stationCall(t, srv, http.MethodPatch, "/api/stations/"+failID, `{"name":"Review"}`, true)
		}},
		{name: "update", ok: true, id: ids[1], call: func() int {
			line.updateErr = nil
			return stationCall(t, srv, http.MethodPatch, "/api/stations/"+ids[1], `{"name":"Review"}`, true)
		}},
		{name: "delete error", call: func() int {
			line.deleteErr = up
			return stationCall(t, srv, http.MethodDelete, "/api/stations/"+failID, "", true)
		}},
		{name: "delete", ok: true, id: ids[2], call: func() int {
			line.deleteErr = nil
			return stationCall(t, srv, http.MethodDelete, "/api/stations/"+ids[2], "", true)
		}},
		{name: "config error", call: func() int {
			line.putErr = up
			return stationCall(t, srv, http.MethodPut, "/api/stations/"+failID+"/config", `{"revision":0}`, true)
		}},
		{name: "config", ok: true, id: ids[3], call: func() int {
			line.putErr = nil
			return stationCall(t, srv, http.MethodPut, "/api/stations/"+ids[3]+"/config", `{"revision":0}`, true)
		}},
	}
	for _, step := range steps {
		status := step.call()
		if step.ok {
			if status != http.StatusCreated && status != http.StatusOK && status != http.StatusNoContent {
				t.Fatalf("%s status %d", step.name, status)
			}
			want := "event: station.changed\ndata: {\"stationId\":\"" + step.id + "\",\"at\":\"" + stationWhen + "\"}\n"
			if got := mustFrame(t, frames, time.Second); got != want {
				t.Fatalf("%s %q", step.name, got)
			}
			continue
		}
		if status < 400 {
			t.Fatalf("%s status %d", step.name, status)
		}
	}
}

func TestWorkerChangeFanout(t *testing.T) {
	feed := holdFeed(t)
	agentA := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1"
	agentB := "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb1"
	s1 := "11111111-1111-4111-8111-111111111111"
	s2 := "22222222-2222-4222-8222-222222222222"
	s3 := "33333333-3333-4333-8333-333333333333"
	workerA := &gwstations.WorkerRef{ID: agentA, Name: "Writer"}
	workerB := &gwstations.WorkerRef{ID: agentB, Name: "Reviewer"}
	now := time.Date(2026, 12, 13, 16, 0, 0, 0, time.UTC)
	saved := gwstations.Agent{ID: agentA, Name: "Lead", Instructions: "edit", Revision: 2, UpdatedAt: now}

	line := &fakeStations{
		rows: []gwstations.Station{
			{ID: s1, Name: "Draft", Worker: workerA},
			{ID: s2, Name: "Edit", Worker: workerA},
			{ID: s3, Name: "Review", Worker: workerB},
		},
		updateAgent: saved,
	}
	logs := &safeBuf{}
	log := slog.New(slog.NewTextHandler(logs, nil))
	users := &fakeAccounts{user: accounts.User{ID: "user-1", Email: "ada@example.com", DisplayName: "Ada"}}
	hub := httpapi.NewEventHub(feed, log)
	hub.SetIntervals(time.Hour, time.Hour)
	hub.SetWait(blockWait)
	h := httpapi.New(&fakeOIDC{}, users, line, &fakeBoard{}, eventCookies(), nil, log).WithEvents(hub).WithClock(func() time.Time { return now })
	srv := httptest.NewServer(httpapi.Router(h))
	t.Cleanup(func() {
		hub.Close()
		srv.Close()
	})

	body := openStream(t, srv, "sess", "", nil)
	frames := readFrames(body)
	if mustFrame(t, frames, time.Second) != "retry: 3000\n" {
		t.Fatal("retry")
	}

	status, raw := stationCallBody(t, srv, http.MethodPatch, "/api/agents/"+agentA, `{"revision":1,"name":"Lead"}`, true)
	if status != http.StatusOK || !strings.Contains(raw, `"name":"Lead"`) {
		t.Fatalf("name patch %d %s", status, raw)
	}
	assertStationEvents(t, frames, s1, s2)

	status, raw = stationCallBody(t, srv, http.MethodPatch, "/api/agents/"+agentA, `{"revision":2,"instructions":"edit"}`, true)
	if status != http.StatusOK || !strings.Contains(raw, `"instructions":"edit"`) {
		t.Fatalf("instructions patch %d %s", status, raw)
	}
	assertStationEvents(t, frames, s1, s2)

	line.rows = []gwstations.Station{{ID: s3, Name: "Review", Worker: workerB}}
	status, _ = stationCallBody(t, srv, http.MethodPatch, "/api/agents/"+agentA, `{"revision":2,"name":"Lead"}`, true)
	if status != http.StatusOK {
		t.Fatalf("unused agent %d", status)
	}
	expectNoStationEvent(t, hub, frames)

	line.updateAgentErr = &gwstations.APIError{Status: http.StatusConflict, Code: "revision_conflict", Message: "the agent was changed"}
	status, _ = stationCallBody(t, srv, http.MethodPatch, "/api/agents/"+agentA, `{"revision":1,"name":"Lead"}`, true)
	if status != http.StatusConflict {
		t.Fatalf("conflict %d", status)
	}
	expectNoStationEvent(t, hub, frames)

	line.updateAgentErr = &gwstations.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "agent not found"}
	status, _ = stationCallBody(t, srv, http.MethodPatch, "/api/agents/"+agentA, `{"revision":1,"name":"Lead"}`, true)
	if status != http.StatusNotFound {
		t.Fatalf("missing %d", status)
	}
	expectNoStationEvent(t, hub, frames)

	line.updateAgentErr = nil
	line.rows = []gwstations.Station{
		{ID: s1, Name: "Draft", Worker: workerA},
		{ID: s2, Name: "Edit", Worker: workerA},
	}
	line.listErr = errors.New("stations down")
	status, raw = stationCallBody(t, srv, http.MethodPatch, "/api/agents/"+agentA, `{"revision":2,"name":"Lead"}`, true)
	if status != http.StatusOK || !strings.Contains(raw, `"name":"Lead"`) {
		t.Fatalf("list fail patch %d %s", status, raw)
	}
	expectNoStationEvent(t, hub, frames)
	if !strings.Contains(logs.String(), "list stations for agent event") || !strings.Contains(logs.String(), "stations down") {
		t.Fatalf("log %s", logs.String())
	}

	line.listErr = nil
	line.rows = []gwstations.Station{
		{ID: s1, Name: "Draft", Worker: workerA},
		{ID: s2, Name: "Edit", Worker: workerA},
		{ID: s3, Name: "Review", Worker: workerB},
	}
	status, raw = stationCallBody(t, srv, http.MethodPut, "/api/stations/"+s1+"/config", `{"revision":0}`, true)
	if status != http.StatusOK || !strings.Contains(raw, `"revision":1`) {
		t.Fatalf("shared config %d %s", status, raw)
	}
	got := takeStationEvents(t, frames, 2)
	if stationEventID(got[0]) != s1 {
		t.Fatalf("saved station first %q", got[0])
	}
	assertStationIDs(t, got, s1, s2)
	if strings.Contains(got[0]+got[1], s3) {
		t.Fatalf("unrelated station %v", got)
	}

	line.rows = []gwstations.Station{
		{ID: s1, Name: "Draft"},
		{ID: s2, Name: "Edit", Worker: workerA},
	}
	status, raw = stationCallBody(t, srv, http.MethodPut, "/api/stations/"+s1+"/config", `{"revision":0}`, true)
	if status != http.StatusOK || !strings.Contains(raw, `"revision":1`) {
		t.Fatalf("no worker config %d %s", status, raw)
	}
	assertStationEvents(t, frames, s1)

	line.rows = []gwstations.Station{
		{ID: s1, Name: "Draft", Worker: workerA},
		{ID: s2, Name: "Edit", Worker: workerA},
	}
	line.listErr = errors.New("stations down")
	status, raw = stationCallBody(t, srv, http.MethodPut, "/api/stations/"+s1+"/config", `{"revision":0}`, true)
	if status != http.StatusOK || !strings.Contains(raw, `"revision":1`) {
		t.Fatalf("list fail config %d %s", status, raw)
	}
	assertStationEvents(t, frames, s1)
	if !strings.Contains(logs.String(), "list stations for station event") {
		t.Fatalf("log %s", logs.String())
	}

	line.listErr = nil
	line.putErr = &gwstations.APIError{Status: http.StatusConflict, Code: "revision_conflict", Message: "the station was changed"}
	status, _ = stationCallBody(t, srv, http.MethodPut, "/api/stations/"+s1+"/config", `{"revision":0}`, true)
	if status != http.StatusConflict {
		t.Fatalf("config conflict %d", status)
	}
	expectNoStationEvent(t, hub, frames)
}

func TestHubCloseAndDisconnect(t *testing.T) {
	feed := holdFeed(t)
	h, hub := directServer(t, feed)
	ctx, cancel := context.WithCancel(context.Background())
	w := &syncWriter{}
	done := make(chan struct{})
	go func() {
		h.StreamEvents(w, eventRequest(t, "sess", nil).WithContext(ctx))
		close(done)
	}()
	waitFor(t, time.Second, func() bool { return strings.Contains(w.String(), "retry: 3000\n") })
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("disconnect did not end the stream")
	}

	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	w2 := &syncWriter{}
	done2 := make(chan struct{})
	go func() {
		h.StreamEvents(w2, eventRequest(t, "sess", nil).WithContext(ctx2))
		close(done2)
	}()
	waitFor(t, time.Second, func() bool { return strings.Contains(w2.String(), "retry: 3000\n") })
	hub.Close()
	select {
	case <-done2:
	case <-time.After(2 * time.Second):
		t.Fatal("close did not end the stream")
	}
}

func TestStreamRequiresFlush(t *testing.T) {
	feed := holdFeed(t)
	h, _ := directServer(t, feed)
	w := &noFlush{}
	h.StreamEvents(w, eventRequest(t, "sess", nil))
	if w.code != http.StatusInternalServerError || !strings.Contains(w.buf.String(), `"internal"`) {
		t.Fatalf("%d %s", w.code, w.buf.String())
	}
}

type fnFeed struct {
	mu    sync.Mutex
	fn    func(after string, limit int) (board.ChangePage, error)
	calls [][2]string
}

func (f *fnFeed) ListChanges(ctx context.Context, after string, limit int) (board.ChangePage, error) {
	if err := ctx.Err(); err != nil {
		return board.ChangePage{}, err
	}
	f.mu.Lock()
	f.calls = append(f.calls, [2]string{after, strconv.Itoa(limit)})
	fn := f.fn
	f.mu.Unlock()
	page, err := fn(after, limit)
	if err == nil && page.Changes == nil {
		page.Changes = []board.Change{}
	}
	return page, err
}

func script(pages ...board.ChangePage) func(string, int) (board.ChangePage, error) {
	var n atomic.Int32
	return func(string, int) (board.ChangePage, error) {
		i := int(n.Add(1)) - 1
		if i >= len(pages) {
			last := pages[len(pages)-1].Next
			return board.ChangePage{Next: last}, nil
		}
		return pages[i], nil
	}
}

func holdFeed(t *testing.T) *fnFeed {
	t.Helper()
	return &fnFeed{fn: func(after string, _ int) (board.ChangePage, error) {
		if after == "latest" {
			return board.ChangePage{Next: 0}, nil
		}
		n, _ := strconv.ParseInt(after, 10, 64)
		return board.ChangePage{Next: n}, nil
	}}
}

func blockWait(ctx context.Context, _ time.Duration) error {
	<-ctx.Done()
	return ctx.Err()
}

func mixedPage(from, n, known int, at time.Time) board.ChangePage {
	if known > n {
		known = n
	}
	changes := make([]board.Change, n)
	for i := range changes {
		kind := "other"
		if i < known {
			kind = "item.changed"
		}
		changes[i] = board.Change{Seq: int64(from + i), Kind: kind, ItemID: eventItem, At: at}
	}
	return board.ChangePage{Changes: changes, Next: int64(from + n - 1)}
}

func eventCookies() auth.Cookies {
	return auth.Cookies{
		SessionName: "assemble_session",
		TxnName:     "assemble_oidc",
		Secret:      []byte("0123456789abcdef0123456789abcdef"),
		Secure:      false,
	}
}

func eventGateway(t *testing.T, users *fakeAccounts, feed *fnFeed, line *fakeStations) (*httptest.Server, *httpapi.EventHub) {
	t.Helper()
	h, hub := directParts(t, users, feed, line)
	srv := httptest.NewServer(httpapi.Router(h))
	t.Cleanup(func() {
		hub.Close()
		srv.Close()
	})
	return srv, hub
}

func directServer(t *testing.T, feed *fnFeed) (*httpapi.Server, *httpapi.EventHub) {
	t.Helper()
	h, hub := directParts(t, nil, feed, nil)
	t.Cleanup(hub.Close)
	return h, hub
}

func directParts(t *testing.T, users *fakeAccounts, feed *fnFeed, line *fakeStations) (*httpapi.Server, *httpapi.EventHub) {
	t.Helper()
	if users == nil {
		users = &fakeAccounts{user: accounts.User{ID: "user-1", Email: "ada@example.com", DisplayName: "Ada"}}
	}
	if line == nil {
		line = &fakeStations{}
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	hub := httpapi.NewEventHub(feed, log)
	when := time.Date(2026, 12, 13, 16, 0, 0, 0, time.UTC)
	h := httpapi.New(&fakeOIDC{}, users, line, &fakeBoard{}, eventCookies(), nil, log).WithEvents(hub).WithClock(func() time.Time { return when })
	return h, hub
}

func eventRequest(t *testing.T, cookie string, last []string) *http.Request {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/events", nil)
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: "assemble_session", Value: cookie})
	}
	for _, id := range last {
		req.Header.Add("Last-Event-ID", id)
	}
	return req
}

func openStream(t *testing.T, srv *httptest.Server, cookie, auth string, last []string) io.ReadCloser {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: "assemble_session", Value: cookie})
	}
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	for _, id := range last {
		req.Header.Add("Last-Event-ID", id)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		t.Fatalf("status %d %s", resp.StatusCode, b)
	}
	return resp.Body
}

func dialStream(ctx context.Context, t *testing.T, srv *httptest.Server, last []string) <-chan string {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: "assemble_session", Value: "sess"})
	for _, id := range last {
		req.Header.Add("Last-Event-ID", id)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	return readFrames(resp.Body)
}

func readFrames(r io.Reader) <-chan string {
	out := make(chan string)
	go func() {
		defer close(out)
		br := bufio.NewReader(r)
		var b strings.Builder
		for {
			line, err := br.ReadString('\n')
			if line != "" {
				if line == "\n" && b.Len() > 0 {
					out <- b.String()
					b.Reset()
				} else {
					b.WriteString(line)
				}
			}
			if err != nil {
				return
			}
		}
	}()
	return out
}

func mustFrame(t *testing.T, frames <-chan string, d time.Duration) string {
	t.Helper()
	select {
	case s, ok := <-frames:
		if !ok {
			t.Fatal("stream closed")
		}
		return s
	case <-time.After(d):
		t.Fatal("timeout waiting for event")
	}
	return ""
}

func waitFor(t *testing.T, d time.Duration, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if ready() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not met")
}

func stationCall(t *testing.T, srv *httptest.Server, method, path, body string, csrf bool) int {
	t.Helper()
	status, _ := stationCallBody(t, srv, method, path, body, csrf)
	return status
}

func stationCallBody(t *testing.T, srv *httptest.Server, method, path, body string, csrf bool) (int, string) {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, srv.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if csrf {
		req.Header.Set("X-Requested-With", "assemble")
	}
	req.AddCookie(&http.Cookie{Name: "assemble_session", Value: "sess"})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, string(raw)
}

func takeStationEvents(t *testing.T, frames <-chan string, n int) []string {
	t.Helper()
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		got := mustFrame(t, frames, time.Second)
		if !strings.HasPrefix(got, "event: station.changed\n") {
			t.Fatalf("frame %q", got)
		}
		out = append(out, got)
	}
	return out
}

func stationEventID(frame string) string {
	const key = `"stationId":"`
	i := strings.Index(frame, key)
	if i < 0 {
		return ""
	}
	rest := frame[i+len(key):]
	j := strings.IndexByte(rest, '"')
	if j < 0 {
		return ""
	}
	return rest[:j]
}

func assertStationIDs(t *testing.T, frames []string, want ...string) {
	t.Helper()
	got := map[string]int{}
	for _, frame := range frames {
		id := stationEventID(frame)
		if id == "" {
			t.Fatalf("frame %q", frame)
		}
		got[id]++
	}
	if len(got) != len(want) {
		t.Fatalf("ids %v want %v", got, want)
	}
	for _, id := range want {
		if got[id] != 1 {
			t.Fatalf("id %s count %d in %v", id, got[id], got)
		}
	}
}

func assertStationEvents(t *testing.T, frames <-chan string, want ...string) {
	t.Helper()
	assertStationIDs(t, takeStationEvents(t, frames, len(want)), want...)
}

func expectNoStationEvent(t *testing.T, hub *httpapi.EventHub, frames <-chan string) {
	t.Helper()
	hub.PublishStation("sentinel", time.Date(2026, 12, 13, 16, 0, 0, 0, time.UTC))
	got := mustFrame(t, frames, time.Second)
	want := "event: station.changed\ndata: {\"stationId\":\"sentinel\",\"at\":\"" + stationWhen + "\"}\n"
	if got != want {
		t.Fatalf("unexpected event %q", got)
	}
}

type safeBuf struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *safeBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *safeBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}

type syncWriter struct {
	mu   sync.Mutex
	buf  bytes.Buffer
	hdr  http.Header
	code int
}

func (w *syncWriter) Header() http.Header {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.hdr == nil {
		w.hdr = http.Header{}
	}
	return w.hdr
}

func (w *syncWriter) WriteHeader(code int) {
	w.mu.Lock()
	w.code = code
	w.mu.Unlock()
}

func (w *syncWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(p)
}

func (w *syncWriter) Flush() {}

func (w *syncWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

type gateWriter struct {
	syncWriter
	once    sync.Once
	blocked chan struct{}
	release <-chan struct{}
}

func (g *gateWriter) Write(p []byte) (int, error) {
	if bytes.Contains(p, []byte("event:")) {
		g.once.Do(func() {
			close(g.blocked)
			<-g.release
		})
	}
	return g.syncWriter.Write(p)
}

func (g *gateWriter) Flush() {}

type noFlush struct {
	hdr  http.Header
	code int
	buf  bytes.Buffer
}

func (w *noFlush) Header() http.Header {
	if w.hdr == nil {
		w.hdr = http.Header{}
	}
	return w.hdr
}

func (w *noFlush) WriteHeader(code int) { w.code = code }

func (w *noFlush) Write(p []byte) (int, error) { return w.buf.Write(p) }
