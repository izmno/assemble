package decisions

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

const otherItemID = "9a3e1f00-0000-4000-8000-000000000002"

func TestParseQueryItemID(t *testing.T) {
	id := itemID
	got, _, err := ParseQuery(&id, nil, nil, nil)
	if err != nil || got.ItemID != itemID || got.Decision != "" || !got.Since.IsZero() {
		t.Fatalf("%+v %v", got, err)
	}
	upper := strings.ToUpper(itemID)
	if got, _, err = ParseQuery(&upper, nil, nil, nil); err != nil || got.ItemID != itemID {
		t.Fatalf("upper %+v %v", got, err)
	}
	for _, raw := range []string{"", "abc", itemID[:35], itemID + "0", "{" + itemID + "}", strings.ReplaceAll(itemID, "-", ""), strings.Replace(itemID, "9", "g", 1), "urn:uuid:" + itemID} {
		if _, _, err = ParseQuery(&raw, nil, nil, nil); msg(err) != "itemId must be an item id" {
			t.Fatalf("%q %v", raw, err)
		}
	}
}

func TestListOneItemNewestFirst(t *testing.T) {
	base := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	target := targetID
	mem := &memStore{rows: []Record{
		{ItemID: otherItemID, StationID: stationID, Decision: storedApproved, DecidedBy: "user-ada", At: base.Add(4 * time.Second), Seq: 5},
		{ItemID: itemID, StationID: stationID, Decision: storedSentBack, TargetStationID: &target, DecidedBy: "user-ada", At: base.Add(3 * time.Second), Seq: 4},
		{ItemID: otherItemID, StationID: stationID, Decision: storedSentBack, TargetStationID: &target, DecidedBy: "user-ada", At: base.Add(2 * time.Second), Seq: 3},
		{ItemID: itemID, StationID: stationID, Decision: storedApproved, DecidedBy: "user-ada", At: base.Add(time.Second), Seq: 2},
	}}
	users := &userStub{}
	svc := New(mem, users)
	id := itemID
	page, err := svc.List(context.Background(), Query{ItemID: &id})
	if err != nil || len(page.Decisions) != 2 || page.Next != nil || mem.last.ItemID != itemID {
		t.Fatalf("%+v %v", page, err)
	}
	if first, second := page.Decisions[0], page.Decisions[1]; first.ItemID != itemID || second.ItemID != itemID || first.Decision != DecisionSendBack || !first.At.After(second.At) {
		t.Fatalf("order %+v", page.Decisions)
	}

	back := DecisionSendBack
	page, err = svc.List(context.Background(), Query{ItemID: &id, Decision: &back})
	if err != nil || len(page.Decisions) != 1 || page.Decisions[0].ItemID != itemID || page.Decisions[0].Decision != DecisionSendBack {
		t.Fatalf("item and decision %+v %v", page.Decisions, err)
	}

	users.calls = nil
	unknown := "9a3e1f00-0000-4000-8000-0000000000ff"
	page, err = svc.List(context.Background(), Query{ItemID: &unknown})
	if err != nil || page.Decisions == nil || len(page.Decisions) != 0 || page.Next != nil || len(users.calls) != 0 {
		t.Fatalf("unknown item %#v %v calls %v", page, err, users.calls)
	}
}

func TestListReasonDeciderAndVersion(t *testing.T) {
	base := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	split := "Split it"
	rows := []Record{
		{ItemID: itemID, StationID: stationID, ArtifactVersion: 2, Decision: storedChangesRequested, Comment: &split, DecidedBy: "user-ada", At: base.Add(3 * time.Second), Seq: 3},
		{ItemID: itemID, StationID: stationID, ArtifactVersion: 1, Decision: storedApproved, DecidedBy: "user-gone", At: base.Add(2 * time.Second), Seq: 2},
		{ItemID: otherItemID, StationID: stationID, ArtifactVersion: 1, Decision: storedApproved, DecidedBy: "user-ada", At: base.Add(time.Second), Seq: 1},
	}
	users := &userStub{names: map[string]string{"user-ada": "Ada Lovelace"}}
	page, err := New(&memStore{rows: rows}, users).List(context.Background(), Query{})
	if err != nil || len(page.Decisions) != 3 {
		t.Fatalf("%+v %v", page, err)
	}
	first := page.Decisions[0]
	if first.ArtifactVersion != 2 || first.Comment == nil || *first.Comment != "Split it" || first.DecidedBy != "Ada Lovelace" {
		t.Fatalf("first %+v", first)
	}
	gone := page.Decisions[1]
	if gone.ArtifactVersion != 1 || gone.Comment != nil || gone.DecidedBy != "" {
		t.Fatalf("removed decider %+v", gone)
	}
	if page.Decisions[2].DecidedBy != "Ada Lovelace" || len(users.calls) != 1 || !slices.Equal(users.calls[0], []string{"user-ada", "user-gone"}) {
		t.Fatalf("lookups %v", users.calls)
	}

	users.err = errors.New("accounts down")
	if _, err = New(&memStore{rows: rows}, users).List(context.Background(), Query{}); err == nil || !strings.Contains(err.Error(), "accounts down") {
		t.Fatalf("lookup error %v", err)
	}
}

func TestListLooksUpNamesOncePerPage(t *testing.T) {
	rows := tieRows(150)
	for i := range rows {
		rows[i].DecidedBy = []string{"user-ada", "user-grace"}[i%2]
	}
	users := &userStub{names: map[string]string{"user-ada": "Ada", "user-grace": "Grace"}}
	got := collect(t, New(&memStore{rows: rows}, users), Query{})
	if len(got) != 150 || len(users.calls) != 2 {
		t.Fatalf("len %d calls %v", len(got), users.calls)
	}
	if len(users.calls[0]) != 2 || len(users.calls[1]) != 2 || got[0].DecidedBy != "Ada" || got[149].DecidedBy != "Grace" {
		t.Fatalf("ids %v", users.calls)
	}
}
