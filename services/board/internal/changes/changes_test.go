package changes_test

import (
	"context"
	"errors"
	"math"
	"strconv"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/board/internal/changes" // pragma: allowlist secret
)

func TestChangeQuery(t *testing.T) {
	when := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	mem := &memFeed{}
	svc := changes.New(mem)
	svc.SetClock(func() time.Time { return when })
	ok := []struct {
		a, l   string
		wa, wl int64
	}{
		{"", "", 0, 200},
		{"1", "10", 1, 10},
		{strconv.FormatInt(math.MaxInt64, 10), "", math.MaxInt64, 200},
		{"0", "500", 0, 500},
		{"01", "1", 1, 1},
	}
	for _, tc := range ok {
		mem.called = false
		_, err := svc.List(context.Background(), opt(tc.a), opt(tc.l))
		if err != nil || !mem.called || mem.after != tc.wa || int64(mem.limit) != tc.wl || !mem.now.Equal(when) {
			t.Fatalf("%+v %v %d %d", tc, err, mem.after, mem.limit)
		}
	}
	for _, raw := range []string{"-1", "abc", "", " 1", "+1", "9223372036854775808"} {
		mem.called = false
		if _, err := svc.List(context.Background(), &raw, nil); !errors.Is(err, changes.ErrInvalid) || mem.called {
			t.Fatal(raw, err)
		}
	}
	for _, raw := range []string{"0", "501", "", "abc", "+2"} {
		mem.called = false
		if _, err := svc.List(context.Background(), nil, &raw); !errors.Is(err, changes.ErrInvalid) || mem.called {
			t.Fatal(raw, err)
		}
	}
}

func TestLatest(t *testing.T) {
	when := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	mem := &memFeed{rows: []changes.Entry{{Seq: 4}, {Seq: 9}}}
	svc := changes.New(mem)
	svc.SetClock(func() time.Time { return when })
	latest, one := "latest", "1"
	cases := []struct {
		after, limit *string
		end, wm      int64
		next         int64
		seqs         string
		err          error
		read, lat    bool
	}{
		{&latest, nil, 9, 0, 9, "", nil, false, true},
		{&latest, &one, 9, 0, 9, "", nil, false, true},
		{&latest, nil, 12, 12, 12, "", nil, false, true},
		{&latest, nil, 0, 0, 0, "", nil, false, true},
		{nil, nil, 0, 0, 9, "4,9", nil, true, false},
		{str("4"), nil, 0, 0, 9, "9", nil, true, false},
		{str("6"), nil, 0, 7, 0, "", changes.ErrCursorExpired, true, false},
	}
	for _, tc := range cases {
		mem.called, mem.latest, mem.end, mem.wm = false, false, tc.end, tc.wm
		page, err := svc.List(context.Background(), tc.after, tc.limit)
		if !errors.Is(err, tc.err) || mem.called != tc.read || mem.latest != tc.lat || (tc.lat && !mem.now.Equal(when)) {
			t.Fatalf("after %v limit %v err %v read %v latest %v", tc.after, tc.limit, err, mem.called, mem.latest)
		}
		if err != nil {
			continue
		}
		if seqs(page) != tc.seqs || page.Next != tc.next || page.Changes == nil {
			t.Fatalf("after %v %+v", tc.after, page)
		}
	}
	for _, raw := range []string{"0", "501", "", "abc"} {
		mem.called, mem.latest = false, false
		if _, err := svc.List(context.Background(), &latest, &raw); !errors.Is(err, changes.ErrInvalid) || mem.called || mem.latest {
			t.Fatal(raw, err)
		}
	}
	for _, raw := range []string{"Latest", "latestx"} {
		mem.called, mem.latest = false, false
		if _, err := svc.List(context.Background(), &raw, nil); !errors.Is(err, changes.ErrInvalid) || mem.called || mem.latest {
			t.Fatal(raw, err)
		}
	}
}

func TestChangePage(t *testing.T) {
	mem := &memFeed{rows: []changes.Entry{{Seq: 1}, {Seq: 2}, {Seq: 3}, {Seq: 4}, {Seq: 5}}}
	svc := changes.New(mem)
	check(t, svc, "2", "2", "3,4", 4)
	check(t, svc, "4", "2", "5", 5)
	check(t, svc, "5", "2", "", 5)
	check(t, svc, "9", "", "", 9)
	check(t, svc, "", "", "1,2,3,4,5", 5)
	mem.wm = 7
	if _, err := svc.List(context.Background(), str("6"), nil); !errors.Is(err, changes.ErrCursorExpired) {
		t.Fatal(err)
	}
	mem.rows = []changes.Entry{{Seq: 8}, {Seq: 9}}
	check(t, svc, "7", "", "8,9", 9)
	mem.err = errors.New("disk full")
	if _, err := svc.List(context.Background(), nil, nil); err == nil || errors.Is(err, changes.ErrInvalid) {
		t.Fatal(err)
	}
}

func check(t *testing.T, svc *changes.Service, after, limit, want string, next int64) {
	t.Helper()
	page, err := svc.List(context.Background(), opt(after), opt(limit))
	if err != nil || seqs(page) != want || page.Next != next || (want == "" && page.Changes == nil) {
		t.Fatalf("%s %v %+v", after, err, page)
	}
}

func seqs(page changes.Page) string {
	out := ""
	for i, e := range page.Changes {
		if i > 0 {
			out += ","
		}
		out += strconv.FormatInt(e.Seq, 10)
	}
	return out
}

func opt(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func str(s string) *string { return &s }

type memFeed struct {
	wm     int64
	rows   []changes.Entry
	err    error
	end    int64
	after  int64
	limit  int
	now    time.Time
	called bool
	latest bool
}

func (m *memFeed) Read(_ context.Context, after int64, limit int, now time.Time) (int64, []changes.Entry, error) {
	m.called, m.after, m.limit, m.now = true, after, limit, now
	if m.err != nil {
		return 0, nil, m.err
	}
	var out []changes.Entry
	for _, row := range m.rows {
		if row.Seq > after {
			out = append(out, row)
			if len(out) == limit {
				break
			}
		}
	}
	return m.wm, out, nil
}

func (m *memFeed) Latest(_ context.Context, now time.Time) (int64, error) {
	m.latest, m.now = true, now
	return m.end, nil
}
