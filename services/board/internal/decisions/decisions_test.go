package decisions

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/item" // pragma: allowlist secret
)

const (
	itemID    = "9a3e1f00-0000-4000-8000-000000000001"
	stationID = "9b000000-0000-4000-8000-000000000003"
	targetID  = "7a20c1d4-0000-4000-8000-000000000001"
)

func TestParseQuery(t *testing.T) {
	got, cur, err := ParseQuery(nil, nil, nil, nil)
	if err != nil || cur != nil || got != (Filter{}) {
		t.Fatalf("%+v %+v %v", got, cur, err)
	}
	for _, tc := range []struct{ raw, stored string }{
		{DecisionApprove, storedApproved},
		{DecisionRequestChanges, storedChangesRequested},
		{DecisionSendBack, storedSentBack},
	} {
		got, _, err = ParseQuery(nil, &tc.raw, nil, nil)
		if err != nil || got.Decision != tc.stored || !got.Since.IsZero() {
			t.Fatalf("%s %+v %v", tc.raw, got, err)
		}
	}
	for _, raw := range []string{"", "approved", "Approve", "send_back "} {
		if _, _, err = ParseQuery(nil, &raw, nil, nil); msg(err) != "decision must be approve, request_changes or send_back" {
			t.Fatalf("%q %v", raw, err)
		}
	}
	since := "2026-12-05T00:00:00Z"
	day := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	got, _, err = ParseQuery(nil, nil, &since, nil)
	if err != nil || !got.Since.Equal(day) {
		t.Fatalf("%+v %v", got, err)
	}
	frac := "2026-12-05T00:00:00.123456789Z"
	got, _, err = ParseQuery(nil, nil, &frac, nil)
	if err != nil || !got.Since.Equal(day.Add(123456*time.Microsecond)) {
		t.Fatalf("frac %v %v", got.Since, err)
	}
	off := "2026-12-05T01:30:00+02:00"
	got, _, err = ParseQuery(nil, nil, &off, nil)
	if err != nil || !got.Since.Equal(time.Date(2026, 12, 4, 23, 30, 0, 0, time.UTC)) {
		t.Fatalf("offset %v %v", got.Since, err)
	}
	for _, raw := range []string{"1000-01-01T00:00:00Z", "9999-12-31T23:59:59.999999Z"} {
		if got, _, err = ParseQuery(nil, nil, &raw, nil); err != nil || got.Since.Year() < 1000 || got.Since.Year() > 9999 {
			t.Fatalf("%s %v %v", raw, got.Since, err)
		}
	}
	for _, raw := range []string{"", "2026-12-05", "2026-12-05T00:00:00", "2026-12-05 00:00:00Z", "0999-12-31T23:00:00Z", "1000-01-01T00:30:00+01:00", "9999-12-31T23:59:59-01:00", "10000-01-01T00:00:00Z"} {
		if _, _, err = ParseQuery(nil, nil, &raw, nil); msg(err) != "since must be an RFC 3339 timestamp" {
			t.Fatalf("%q %v", raw, err)
		}
	}
	back := DecisionSendBack
	cursor := encodeCursor(time.Date(2026, 12, 11, 20, 0, 0, 0, time.UTC), 42)
	got, cur, err = ParseQuery(nil, &back, &since, &cursor)
	if err != nil || got.Decision != storedSentBack || !got.Since.Equal(day) || cur == nil || cur.Seq != 42 {
		t.Fatalf("%+v %+v %v", got, cur, err)
	}
}

func TestCursor(t *testing.T) {
	at := time.Date(2026, 12, 11, 20, 0, 0, 42000, time.UTC)
	enc := encodeCursor(at, 42)
	got, seq, err := decodeCursor(enc)
	if err != nil || !got.Equal(at.Truncate(time.Microsecond)) || seq != 42 || encodeCursor(got, seq) != enc {
		t.Fatalf("%v %d %v", got, seq, err)
	}
	const sample = "MTc2NTQ4MDgwMDAwMDAwMC40Mg"
	if got, seq, err = decodeCursor(sample); err != nil || seq != 42 || encodeCursor(got, seq) != sample {
		t.Fatalf("sample %v %d %v", got, seq, err)
	}
	if got, seq, err = decodeCursor(encodeCursor(time.UnixMicro(0).UTC(), 1)); err != nil || got.Year() != 1970 || seq != 1 {
		t.Fatalf("epoch %v %d %v", got, seq, err)
	}
	end := time.Date(9999, 12, 31, 23, 59, 59, 999999000, time.UTC)
	if got, seq, err = decodeCursor(encodeCursor(end, 7)); err != nil || !got.Equal(end) || seq != 7 {
		t.Fatalf("end %v %v", got, err)
	}
	far := strconv.FormatInt(time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC).UnixMicro(), 10) + ".1"
	past := strconv.FormatInt(time.Date(1969, 12, 31, 23, 0, 0, 0, time.UTC).UnixMicro(), 10) + ".1"
	huge := strconv.FormatUint(uint64(math.MaxInt64)+1, 10) + ".1"
	bad := []string{"", "@@@", sample + "=", base64.StdEncoding.EncodeToString([]byte("12.3"))}
	for _, s := range []string{"1", "1.2.3", "1.", ".2", "-1.1", "+1.2", "1.2 ", "12", strings.Repeat("9", 30) + ".1", huge, far, past} {
		bad = append(bad, b64(s))
	}
	for _, raw := range bad {
		if _, _, err = decodeCursor(raw); msg(err) != "cursor is not valid" {
			t.Fatalf("%q %v", raw, err)
		}
	}
}

func TestListPages(t *testing.T) {
	rows := tieRows(250)
	mem := &memStore{rows: rows}
	got := collect(t, New(mem, &userStub{}), Query{})
	if len(got) != len(rows) || mem.lastLimit != PageSize+1 {
		t.Fatalf("len %d limit %d", len(got), mem.lastLimit)
	}
	for i, row := range rows {
		if got[i].StationID != row.StationID || !got[i].At.Equal(row.At) {
			t.Fatalf("row %d %+v", i, got[i])
		}
	}
	page, err := New(&memStore{}, &userStub{}).List(context.Background(), Query{})
	if err != nil || page.Next != nil || page.Decisions == nil || len(page.Decisions) != 0 {
		t.Fatalf("empty %#v %v", page, err)
	}
	one, err := New(&memStore{rows: tieRows(PageSize)}, &userStub{}).List(context.Background(), Query{})
	if err != nil || one.Next != nil || len(one.Decisions) != PageSize {
		t.Fatalf("exact %v %d", err, len(one.Decisions))
	}
}

func TestListMappingAndSince(t *testing.T) {
	target := targetID
	base := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	rows := []Record{
		{ItemID: itemID, StationID: stationID, Decision: storedSentBack, TargetStationID: &target, At: base.Add(2 * time.Second), Seq: 4},
		{ItemID: itemID, StationID: stationID, Decision: storedChangesRequested, At: base.Add(time.Second), Seq: 3},
		{ItemID: itemID, StationID: stationID, Decision: storedApproved, At: base.Add(time.Microsecond), Seq: 2},
		{ItemID: itemID, StationID: stationID, Decision: "other", TargetStationID: &target, At: base, Seq: 1},
	}
	mem := &memStore{rows: rows}
	page, err := New(mem, &userStub{}).List(context.Background(), Query{})
	if err != nil || len(page.Decisions) != 4 {
		t.Fatal(err)
	}
	want := []string{DecisionSendBack, DecisionRequestChanges, DecisionApprove, "other"}
	for i, word := range want {
		if page.Decisions[i].Decision != word {
			t.Fatalf("%d %s", i, page.Decisions[i].Decision)
		}
	}
	if page.Decisions[0].TargetStationID == nil || *page.Decisions[0].TargetStationID != target || page.Decisions[3].TargetStationID != nil {
		t.Fatalf("targets %+v %+v", page.Decisions[0], page.Decisions[3])
	}
	raw := DecisionRequestChanges
	page, err = New(mem, &userStub{}).List(context.Background(), Query{Decision: &raw})
	if err != nil || len(page.Decisions) != 1 || page.Decisions[0].Decision != raw || mem.last.Decision != storedChangesRequested {
		t.Fatalf("%+v %q %v", page.Decisions, mem.last.Decision, err)
	}
	edge := base.Add(time.Microsecond).Format(time.RFC3339Nano)
	page, err = New(mem, &userStub{}).List(context.Background(), Query{Since: &edge})
	if err != nil || len(page.Decisions) != 3 || !page.Decisions[2].At.Equal(base.Add(time.Microsecond)) || !mem.last.Since.Equal(base.Add(time.Microsecond)) {
		t.Fatalf("since %+v %v", page.Decisions, err)
	}
}

func tieRows(n int) []Record {
	base := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	rows := make([]Record, 0, n)
	for i := n - 1; i >= 0; i-- {
		rows = append(rows, Record{
			ItemID: itemID, StationID: fmt.Sprintf("9b000000-0000-4000-8000-%012x", i+1),
			Decision: storedApproved, At: base.Add(time.Duration(i/4) * time.Microsecond), Seq: uint64(i + 1),
		})
	}
	return rows
}

func collect(t *testing.T, svc *Service, q Query) []Decision {
	t.Helper()
	var all []Decision
	for range 5 {
		page, err := svc.List(context.Background(), q)
		if err != nil || page.Decisions == nil {
			t.Fatal(err)
		}
		all = append(all, page.Decisions...)
		if page.Next == nil {
			return all
		}
		if len(page.Decisions) != PageSize {
			t.Fatalf("short %d", len(page.Decisions))
		}
		q.Cursor = page.Next
	}
	t.Fatal("pages")
	return nil
}

func b64(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }

func msg(err error) string {
	var invalid *item.Invalid
	if errors.As(err, &invalid) {
		return invalid.Message
	}
	return ""
}

type memStore struct {
	rows      []Record
	last      Filter
	lastLimit int
}

func (m *memStore) List(_ context.Context, f Filter, beforeAt *time.Time, beforeSeq uint64, limit int) ([]Record, error) {
	m.last, m.lastLimit = f, limit
	var matched []Record
	for _, row := range m.rows {
		if f.ItemID != "" && row.ItemID != f.ItemID {
			continue
		}
		if f.Decision != "" && row.Decision != f.Decision {
			continue
		}
		if !f.Since.IsZero() && row.At.Before(f.Since) {
			continue
		}
		if beforeAt != nil && !beforeCursor(row, *beforeAt, beforeSeq) {
			continue
		}
		matched = append(matched, row)
		if len(matched) == limit {
			break
		}
	}
	return matched, nil
}

func beforeCursor(row Record, at time.Time, seq uint64) bool {
	return row.At.Before(at) || (row.At.Equal(at) && row.Seq < seq)
}

// userStub stands in for accounts. It records every lookup.
type userStub struct {
	names map[string]string
	err   error
	calls [][]string
}

func (u *userStub) DisplayNames(_ context.Context, ids []string) (map[string]string, error) {
	u.calls = append(u.calls, append([]string(nil), ids...))
	if u.err != nil {
		return nil, u.err
	}
	out := map[string]string{}
	for _, id := range ids {
		if name, ok := u.names[id]; ok {
			out[id] = name
		}
	}
	return out, nil
}
