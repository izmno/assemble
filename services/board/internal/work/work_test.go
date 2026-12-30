package work_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/board/internal/artifacts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/httpapi"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/messages"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/stations"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/work"      // pragma: allowlist secret
)

const (
	s1   = "7a20c1d4-0000-4000-8000-000000000001"
	s2   = "7a20c1d4-0000-4000-8000-000000000002"
	gone = "7a20c1d4-0000-4000-8000-000000000003"
	ada  = "user-ada"
	uma  = "4f1c2b00-0000-4000-8000-000000000007"
	vera = "4f1c2b00-0000-4000-8000-000000000008"
)

func TestWorkList(t *testing.T) {
	base := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	at := func(h int) time.Time { return base.Add(time.Duration(h) * time.Hour) }
	desc, source := "notes", "https://example.com/board"
	note := "keep"
	b := &box{
		names: map[string]string{ada: "Ada", uma: "Uma", vera: "Vera"},
		line:  []stations.Station{{ID: s1, Name: "Spec", Artifact: "Spec page"}, {ID: s2, Name: "Build", Artifact: "Code"}},
		cfg:   map[string]stations.Config{s1: {Guidelines: "Be clear", BuilderInstructions: "Write the spec", InspectorInstructions: "Check the spec", InspectorEnabled: true}, s2: {Guidelines: "Build it", BuilderInstructions: "Implement", InspectorInstructions: "Skip", InspectorEnabled: false}},
	}
	b.add(items.Record{ID: "inbox", Title: "inbox", UserID: ada, CreatedAt: at(0), Status: "in_progress", StatusChangedAt: at(0)})
	b.add(items.Record{ID: "b-none", Title: "Dark mode", Description: &desc, Source: &source, UserID: ada, CreatedAt: at(1), StationID: p(s1), Status: "in_progress", StatusChangedAt: at(1), Revision: 4})
	b.add(items.Record{ID: "b-feed", Title: "b-feed", UserID: ada, CreatedAt: at(2), StationID: p(s1), Status: "changes_requested", StatusChangedAt: at(2)})
	b.add(items.Record{ID: "b-s2", Title: "b-s2", UserID: ada, CreatedAt: at(3), StationID: p(s2), Status: "in_progress", StatusChangedAt: at(3)})
	b.add(items.Record{ID: "b-gone", Title: "b-gone", UserID: ada, CreatedAt: at(4), StationID: p(gone), Status: "in_progress", StatusChangedAt: at(4)})
	b.add(items.Record{ID: "b-done", Title: "b-done", UserID: ada, CreatedAt: at(5), StationID: p(s1), Status: "done", StatusChangedAt: at(5)})
	b.add(items.Record{ID: "b-rej", Title: "Abandoned", UserID: ada, CreatedAt: at(13), StationID: p(s1), Status: "rejected", StatusChangedAt: at(13)})
	b.add(items.Record{ID: "i-open", Title: "i-open", UserID: ada, CreatedAt: at(6), StationID: p(s1), Status: "inspecting", StatusChangedAt: at(6)})
	b.add(items.Record{ID: "i-vera", Title: "i-vera", UserID: ada, CreatedAt: at(7), StationID: p(s1), Status: "awaiting_review", StatusChangedAt: at(7)})
	b.add(items.Record{ID: "i-uma", Title: "i-uma", UserID: ada, CreatedAt: at(8), StationID: p(s1), Status: "awaiting_review", StatusChangedAt: at(8)})
	b.add(items.Record{ID: "i-back", Title: "i-back", UserID: ada, CreatedAt: at(9), StationID: p(s1), Status: "inspecting", StatusChangedAt: at(9)})
	b.add(items.Record{ID: "i-off", Title: "i-off", UserID: ada, CreatedAt: at(10), StationID: p(s2), Status: "inspecting", StatusChangedAt: at(10)})
	b.add(items.Record{ID: "i-bare", Title: "i-bare", UserID: ada, CreatedAt: at(11), StationID: p(s1), Status: "inspecting", StatusChangedAt: at(11)})
	b.add(items.Record{ID: "i-agent", Title: "i-agent", UserID: ada, CreatedAt: at(12), StationID: p(s1), Status: "awaiting_review", StatusChangedAt: at(12)})
	docs := &workDocs{body: map[string]string{}}
	b.art["b-feed/"+s1] = pin(docs, artifacts.Record{ItemID: "b-feed", StationID: s1, Version: 1, Type: "text", Status: "current", Content: "prev", Note: &note, UserID: ada, CreatedAt: at(2)})
	b.art["i-open/"+s1] = pin(docs, artifacts.Record{ItemID: "i-open", StationID: s1, Version: 1, Type: "text", Status: "current", Content: "v1", UserID: ada, CreatedAt: at(6)})
	b.art["i-vera/"+s1] = pin(docs, artifacts.Record{ItemID: "i-vera", StationID: s1, Version: 2, Type: "text", Status: "current", Content: "v2", UserID: ada, CreatedAt: at(7)})
	b.art["i-uma/"+s1] = pin(docs, artifacts.Record{ItemID: "i-uma", StationID: s1, Version: 1, Type: "text", Status: "current", Content: "v1", UserID: ada, CreatedAt: at(8)})
	b.art["i-back/"+s1] = pin(docs, artifacts.Record{ItemID: "i-back", StationID: s1, Version: 2, Type: "text", Status: "current", Content: "v2", UserID: ada, CreatedAt: at(9)})
	b.art["i-off/"+s2] = pin(docs, artifacts.Record{ItemID: "i-off", StationID: s2, Version: 1, Type: "text", Status: "current", Content: "x", UserID: ada, CreatedAt: at(10)})
	b.art["i-agent/"+s1] = pin(docs, artifacts.Record{ItemID: "i-agent", StationID: s1, Version: 1, Type: "text", Status: "current", Content: "v1", UserID: ada, CreatedAt: at(12)})
	b.insp["i-vera/"+s1+"/2"] = []artifacts.InspectionRecord{{UserID: vera, Kind: "human", Verdict: "findings", Findings: []artifacts.Finding{{Text: "gap", Severity: "major"}}, At: at(7)}}
	b.insp["i-uma/"+s1+"/1"] = []artifacts.InspectionRecord{{UserID: uma, Kind: "human", Verdict: "pass", At: at(8)}}
	b.insp["i-back/"+s1+"/2"] = []artifacts.InspectionRecord{{UserID: vera, Kind: "human", Verdict: "pass", At: at(9)}}
	b.insp["i-agent/"+s1+"/1"] = []artifacts.InspectionRecord{{UserID: uma, Kind: "agent", Verdict: "pass", Findings: nil, At: at(12)}}
	b.msg["inbox/inbox"] = []messages.Record{
		{ID: "iq", ItemID: "inbox", Kind: "question", Role: "human", CreatedBy: ada, Body: "which limit?", CreatedAt: at(0)},
		{ID: "iaq", ItemID: "inbox", Kind: "question", Role: "human", CreatedBy: ada, Body: "answered", HasReply: true, CreatedAt: at(0)},
	}
	b.msg["inbox/"+s1] = []messages.Record{
		{ID: "wrong", ItemID: "inbox", StationID: p(s1), Kind: "question", Role: "human", CreatedBy: ada, Body: "at the station", CreatedAt: at(0)},
	}
	b.msg["b-none/"+s1] = []messages.Record{
		{ID: "c1", ItemID: "b-none", StationID: p(s1), Kind: "comment", Role: "human", CreatedBy: ada, Body: "note", CreatedAt: at(1)},
		{ID: "q1", ItemID: "b-none", StationID: p(s1), Kind: "question", Role: "human", CreatedBy: "user-nope", Body: "why", CreatedAt: at(1).Add(time.Minute)},
		{ID: "q2", ItemID: "b-none", StationID: p(s1), Kind: "question", Role: "human", CreatedBy: ada, Body: "old?", HasReply: true, CreatedAt: at(1).Add(2 * time.Minute)},
		{ID: "a1", ItemID: "b-none", StationID: p(s1), Kind: "answer", Role: "human", CreatedBy: ada, Body: "because", ReplyTo: p("q2"), CreatedAt: at(1).Add(3 * time.Minute)},
	}
	ver := at(2)
	b.msg["b-feed/"+s1] = []messages.Record{
		{ID: "fq", ItemID: "b-feed", StationID: p(s1), Kind: "question", Role: "inspector", CreatedBy: vera, Body: "still?", CreatedAt: ver.Add(-time.Hour)},
		{ID: "fr", ItemID: "b-feed", StationID: p(s1), Kind: "question", Role: "human", CreatedBy: ada, Body: "fixed?", HasReply: true, CreatedAt: ver.Add(-time.Minute)},
		{ID: "fa", ItemID: "b-feed", StationID: p(s1), Kind: "answer", Role: "builder", CreatedBy: ada, Body: "yes", ReplyTo: p("fr"), CreatedAt: ver.Add(-time.Second)},
		{ID: "fb", ItemID: "b-feed", StationID: p(s1), Kind: "comment", Role: "human", CreatedBy: ada, Body: "before", CreatedAt: ver.Add(-time.Microsecond)},
		{ID: "fc", ItemID: "b-feed", StationID: p(s1), Kind: "comment", Role: "inspector", CreatedBy: vera, Body: "after", CreatedAt: ver},
	}
	svc := work.New(b, b, b)
	svc.SetDocs(docs)
	ctx := context.Background()
	builders, err := svc.List(ctx, work.RoleBuilder, "", uma, nil, nil)
	if err != nil || join(builders) != "b-none,b-feed,inbox,b-s2" || b.users != 1 || b.configs[s1] != 1 || b.configs[s2] != 1 || b.configs[gone] != 0 {
		t.Fatalf("builder %v %s users %d cfg %v", err, join(builders), b.users, b.configs)
	}
	none := find(builders, "b-none")
	if none.Current != nil || none.Item.CreatedBy != "Ada" || none.Item.Description == nil || *none.Item.Description != desc || none.Item.Source == nil || *none.Item.Source != source || none.Station.Name != "Spec" || none.Station.Artifact != "Spec page" || none.Instructions.Guidelines != "Be clear" || none.Instructions.Role != "Write the spec" || len(none.Feedback) != 2 || none.Feedback[0].Body != "note" || none.Feedback[1].Body != "why" || none.Feedback[1].Author != "" || none.Feedback[1].Resolved {
		t.Fatalf("none %+v", none)
	}
	feed := find(builders, "b-feed")
	if feed.Current == nil || feed.Current.Content != "prev" || feed.Current.Note == nil || *feed.Current.Note != note || len(feed.Current.Inspections) != 0 || len(feed.Feedback) != 2 || feed.Feedback[0].Body != "still?" || feed.Feedback[1].Body != "after" || feed.Feedback[0].CreatedBy != vera || feed.Feedback[1].Author != "Vera" {
		t.Fatalf("feed %+v", feed)
	}
	if find(builders, "b-s2").Instructions.Role != "Implement" || find(builders, "b-s2").Feedback == nil {
		t.Fatal("s2")
	}
	b.users = 0
	only, err := svc.List(ctx, work.RoleBuilder, strings.ToUpper(s1), "", nil, nil)
	if err != nil || join(only) != "b-none,b-feed,inbox" {
		t.Fatalf("filter %v %s", err, join(only))
	}
	inbox := find(builders, "inbox")
	if inbox.Item.StationID == nil || *inbox.Item.StationID != s1 || inbox.Station.ID != s1 || inbox.Station.Name != "Spec" || len(inbox.Feedback) != 1 || inbox.Feedback[0].Body != "which limit?" || inbox.Feedback[0].StationID != nil {
		t.Fatalf("inbox %+v %+v", inbox.Item, inbox.Station)
	}
	s2only, err := svc.List(ctx, work.RoleBuilder, s2, "", nil, nil)
	if err != nil || join(s2only) != "b-s2" {
		t.Fatalf("s2 %v %s", err, join(s2only))
	}
	umaList, err := svc.List(ctx, work.RoleInspector, "", uma, nil, nil)
	veraList, err2 := svc.List(ctx, work.RoleInspector, "", vera, nil, nil)
	if err != nil || err2 != nil || join(umaList) != "i-open,i-vera,i-back" || join(veraList) != "i-open,i-uma,i-agent" {
		t.Fatalf("inspectors %v %v uma %s vera %s", err, err2, join(umaList), join(veraList))
	}
	seen := find(umaList, "i-vera")
	if seen.Current == nil || seen.Current.Version != 2 || seen.Current.Content != "v2" || seen.Current.CreatedBy != "Ada" || len(seen.Current.Inspections) != 1 || seen.Current.Inspections[0].UserID != vera || seen.Current.Inspections[0].By != "Vera" || seen.Current.Inspections[0].Kind != "human" || len(seen.Current.Inspections[0].Findings) != 1 || seen.Instructions.Role != "Check the spec" || seen.Feedback == nil {
		t.Fatalf("vera item %+v", seen)
	}
	agent := find(veraList, "i-agent")
	if agent.Current == nil || len(agent.Current.Inspections) != 1 || agent.Current.Inspections[0].Findings == nil || agent.Current.Inspections[0].Kind != "agent" {
		t.Fatalf("agent %+v", agent)
	}
	unknown, err := svc.List(ctx, work.RoleBuilder, "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", "", nil, nil)
	if err != nil || len(unknown.Work) != 0 || unknown.Work == nil || unknown.Projects == nil {
		t.Fatalf("unknown %v %d", err, len(unknown.Work))
	}
	status, raw := workGET(t, httpapi.Router(httpapi.New(nil, nil, nil, nil, nil, nil, slog.Default()).WithWork(svc)), "/v1/work?role=builder")
	if status != http.StatusOK || !strings.Contains(raw, `"title":"Dark mode"`) || strings.Contains(raw, `"title":"Abandoned"`) || !strings.Contains(raw, `"revision":4`) || !strings.Contains(raw, `"currentArtifact":null`) || !strings.Contains(raw, `"name":"Spec"`) || !strings.Contains(raw, `"guidelines":"Be clear"`) || !strings.Contains(raw, `"feedback":[`) || !strings.Contains(raw, `"projects":[]`) {
		t.Fatalf("json %d %s", status, raw)
	}
}

func TestInboxWorkOmitted(t *testing.T) {
	at := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	b := &box{
		names: map[string]string{ada: "Ada"},
		line:  []stations.Station{{ID: s1, Name: "Spec", Artifact: "Page"}, {ID: s2, Name: "Build", Artifact: "Code"}},
		cfg:   map[string]stations.Config{s1: {BuilderInstructions: "Write"}, s2: {BuilderInstructions: "Implement"}},
	}
	b.add(items.Record{ID: "inbox", Title: "inbox", UserID: ada, Status: "in_progress", StatusChangedAt: at, CreatedAt: at})
	got, err := work.New(b, b, b).List(context.Background(), work.RoleBuilder, s2, "", nil, nil)
	if err != nil || len(got.Work) != 0 {
		t.Fatalf("s2 %v %d", err, len(got.Work))
	}
	insp, err := work.New(b, b, b).List(context.Background(), work.RoleInspector, "", ada, nil, nil)
	if err != nil || len(insp.Work) != 0 {
		t.Fatalf("inspector %v %d", err, len(insp.Work))
	}
	empty := &box{names: map[string]string{ada: "Ada"}}
	empty.add(items.Record{ID: "inbox", Title: "inbox", UserID: ada, Status: "in_progress", StatusChangedAt: at, CreatedAt: at})
	got, err = work.New(empty, empty, empty).List(context.Background(), work.RoleBuilder, "", "", nil, nil)
	if err != nil || len(got.Work) != 0 {
		t.Fatalf("empty line %v %d", err, len(got.Work))
	}
}

func TestWorkFeedbackCapAndLimit(t *testing.T) {
	base := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
	b := &box{
		names: map[string]string{ada: "Ada"},
		line:  []stations.Station{{ID: s1, Name: "Spec", Artifact: "Page"}},
		cfg:   map[string]stations.Config{s1: {Guidelines: "g", BuilderInstructions: "b", InspectorEnabled: true}},
	}
	b.add(items.Record{ID: "cap", Title: "cap", UserID: ada, StationID: p(s1), Status: "in_progress", StatusChangedAt: base, CreatedAt: base})
	b.art["cap/"+s1] = artifacts.Record{StationID: s1, Version: 1, Type: "text", Status: "current", UserID: ada, CreatedAt: base}
	msgs := make([]messages.Record, 60)
	for i := range msgs {
		msgs[i] = messages.Record{ID: fmt.Sprintf("m%02d", i), ItemID: "cap", StationID: p(s1), Kind: "comment", Role: "human", CreatedBy: ada, Body: fmt.Sprintf("c%02d", i), CreatedAt: base.Add(time.Duration(i) * time.Second)}
	}
	b.msg["cap/"+s1] = msgs
	got, err := work.New(b, b, b).List(context.Background(), work.RoleBuilder, "", "", nil, nil)
	if err != nil || len(got.Work) != 1 || len(got.Work[0].Feedback) != 50 || got.Work[0].Feedback[0].Body != "c10" || got.Work[0].Feedback[49].Body != "c59" {
		t.Fatalf("%v len %d", err, len(got.Work))
	}
	b.items, b.art, b.msg = nil, nil, nil
	for i := 0; i < 201; i++ {
		id := fmt.Sprintf("w%03d", i)
		at := base.Add(time.Duration(i) * time.Millisecond)
		b.add(items.Record{ID: id, Title: id, UserID: ada, StationID: p(s1), Status: "changes_requested", StatusChangedAt: at, CreatedAt: at})
	}
	got, err = work.New(b, b, b).List(context.Background(), work.RoleBuilder, "", "", nil, nil)
	if err != nil || len(got.Work) != 200 || got.Work[0].Item.ID != "w000" || got.Work[199].Item.ID != "w199" {
		t.Fatalf("limit %v %d", err, len(got.Work))
	}
}

func TestWorkHTTP(t *testing.T) {
	logs := &bytes.Buffer{}
	log := slog.New(slog.NewTextHandler(logs, nil))
	h := httpapi.Router(httpapi.New(nil, nil, nil, nil, nil, nil, log).WithWork(work.New(&box{}, &box{}, &box{})))
	for _, tc := range []struct{ query, want string }{
		{"", "role must be builder or inspector"},
		{"role=reviewer", "role must be builder or inspector"},
		{"role=Builder", "role must be builder or inspector"},
		{"role=builder&stationId=inbox", "stationId must be a station id"},
		{"role=builder&stationId=abc", "stationId must be a station id"},
		{"role=inspector", "userId is required for inspector"},
		{"role=inspector&userId=", "userId is required for inspector"},
		{"role=builder&role=inspector", "invalid request"},
		{"role=builder&stationId=a&stationId=b", "invalid request"},
		{"role=inspector&userId=u&userId=v", "invalid request"},
		{"role=builder&projectId=", "projectId must be a project id or none"},
		{"role=builder&projectId=abc", "projectId must be a project id or none"},
		{"role=builder&projectId=NONE", "projectId must be a project id or none"},
		{"role=builder&projectId=bad", "projectId must be a project id or none"},
	} {
		status, raw := workGET(t, h, "/v1/work?"+tc.query)
		if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) || !strings.Contains(raw, tc.want) {
			t.Fatalf("%s -> %d %s", tc.query, status, raw)
		}
	}
	status, raw := workGET(t, h, "/v1/work?role=builder&userId=user-ada&stationId=")
	if status != http.StatusOK || !strings.Contains(raw, `"work":[]`) || !strings.Contains(raw, `"projects":[]`) || strings.Contains(raw, `"projects":null`) {
		t.Fatalf("empty %d %s", status, raw)
	}
	rec := httptest.NewRecorder()
	httpapi.New(nil, nil, nil, nil, nil, nil, log).WithWork(work.New(&box{}, &box{}, &box{})).ListWork(rec, httptest.NewRequest(http.MethodGet, "/v1/work?role=builder&role=builder", nil), httpapi.ListWorkParams{})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("repeat %d %s", rec.Code, rec.Body.String())
	}
	logs.Reset()
	status, raw = workGET(t, httpapi.Router(httpapi.New(nil, nil, nil, nil, nil, nil, log)), "/v1/work?role=builder")
	if status != http.StatusInternalServerError || strings.Contains(raw, "configured") || !strings.Contains(logs.String(), "not configured") {
		t.Fatalf("bare %d %s", status, raw)
	}
	down := &box{lineErr: errors.New("stations down")}
	logs.Reset()
	status, raw = workGET(t, httpapi.Router(httpapi.New(nil, nil, nil, nil, nil, nil, log).WithWork(work.New(down, down, down))), "/v1/work?role=builder")
	if status != http.StatusInternalServerError || strings.Contains(raw, "stations down") || !strings.Contains(logs.String(), "stations down") {
		t.Fatalf("stations %d %s", status, raw)
	}
}

func workGET(t *testing.T, h http.Handler, url string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, url, nil))
	return rec.Code, rec.Body.String()
}

func TestWorkParametersAndFailures(t *testing.T) {
	b := &box{line: []stations.Station{{ID: s1, Name: "Spec", Artifact: "Page"}}, cfg: map[string]stations.Config{s1: {InspectorEnabled: true}}}
	b.add(items.Record{ID: "x", Title: "x", UserID: ada, StationID: p(s1), Status: "in_progress", StatusChangedAt: time.Unix(0, 0).UTC(), CreatedAt: time.Unix(0, 0).UTC()})
	svc := work.New(b, b, b)
	ctx := context.Background()
	bare := work.New(b, nil, b)
	if _, err := bare.List(ctx, "builder", "", "", nil, nil); err == nil || invalid(err, "") || b.store != 0 {
		t.Fatal(err)
	}
	b.cfgErr = map[string]error{s1: stations.ErrNotFound}
	if _, err := svc.List(ctx, "builder", "", "", nil, nil); !errors.Is(err, stations.ErrNotFound) {
		t.Fatal(err)
	}
	b.cfgErr = nil
	b.storeErr = errors.New("disk full")
	if _, err := svc.List(ctx, "builder", "", "", nil, nil); err == nil || !strings.Contains(err.Error(), "disk") {
		t.Fatal(err)
	}
	b.storeErr = nil
	b.userErr = errors.New("accounts down")
	if _, err := svc.List(ctx, "builder", "", "", nil, nil); err == nil || invalid(err, "") || !strings.Contains(err.Error(), "accounts") {
		t.Fatal(err)
	}
}

func invalid(err error, want string) bool {
	var inv *work.Invalid
	return errors.As(err, &inv) && inv != nil && (want == "" || inv.Message == want)
}

func join(list work.Listed) string {
	ids := make([]string, len(list.Work))
	for i, e := range list.Work {
		ids[i] = e.Item.ID
	}
	return strings.Join(ids, ",")
}

func find(list work.Listed, id string) work.Entry {
	for _, e := range list.Work {
		if e.Item.ID == id {
			return e
		}
	}
	return work.Entry{}
}

func p(s string) *string { return &s }

type workDocs struct {
	body map[string]string
	err  error
}

func (d *workDocs) StoreMarkdown(context.Context, string, string) (string, int, error) {
	return "99999999-9999-4999-8999-999999999999", 1, nil
}

func (d *workDocs) Raw(_ context.Context, artifactID string, _ int) (string, error) {
	if d.err != nil {
		return "", d.err
	}
	return d.body[artifactID], nil
}

func (d *workDocs) Version(context.Context, string, int) (string, error) {
	return "text/markdown", nil
}

func (d *workDocs) OpenPlain(_ context.Context, artifactID string, _ int, _ string) (io.ReadCloser, error) {
	if d.err != nil {
		return nil, d.err
	}
	return io.NopCloser(strings.NewReader(d.body[artifactID])), nil
}

func pin(docs *workDocs, rec artifacts.Record) artifacts.Record {
	rec.ArtifactID = rec.ItemID + "-art"
	rec.ArtifactVersion = 1
	if docs.body == nil {
		docs.body = map[string]string{}
	}
	docs.body[rec.ArtifactID] = rec.Content
	return rec
}

type box struct {
	items                                          []items.Record
	art                                            map[string]artifacts.Record
	insp                                           map[string][]artifacts.InspectionRecord
	msg                                            map[string][]messages.Record
	line                                           []stations.Station
	cfg                                            map[string]stations.Config
	names                                          map[string]string
	cfgErr                                         map[string]error
	lineErr, storeErr, userErr, rulesErr, agentErr error
	store, stations, users, rulesCalls, agentCalls int
	agents                                         []stations.Agent
	configs                                        map[string]int
	rules                                          map[string]string
	rulesIDs                                       []string
}

func (b *box) add(it items.Record) {
	if b.art == nil {
		b.art, b.insp, b.msg, b.configs = map[string]artifacts.Record{}, map[string][]artifacts.InspectionRecord{}, map[string][]messages.Record{}, map[string]int{}
	}
	b.items = append(b.items, it)
}

func (b *box) ListBuilder(_ context.Context, station string) ([]items.Record, error) {
	return b.pick(station, "in_progress", "changes_requested")
}

func (b *box) ListInbox(context.Context) ([]items.Record, error) {
	b.store++
	if b.storeErr != nil {
		return nil, b.storeErr
	}
	var out []items.Record
	for _, it := range b.items {
		if it.StationID == nil && it.Status == "in_progress" {
			out = append(out, it)
		}
	}
	return out, nil
}
func (b *box) ListInspector(_ context.Context, station string) ([]items.Record, error) {
	return b.pick(station, "inspecting", "awaiting_review")
}

func (b *box) pick(station string, status ...string) ([]items.Record, error) {
	b.store++
	if b.storeErr != nil {
		return nil, b.storeErr
	}
	ok := map[string]bool{}
	for _, s := range status {
		ok[s] = true
	}
	var out []items.Record
	for _, it := range b.items {
		if !ok[it.Status] || (station != "" && (it.StationID == nil || *it.StationID != station)) {
			continue
		}
		out = append(out, it)
	}
	return out, nil
}

func (b *box) Current(_ context.Context, itemID, stationID string) (artifacts.Record, bool, error) {
	rec, ok := b.art[itemID+"/"+stationID]
	return rec, ok, nil
}
func (b *box) Inspections(_ context.Context, itemID, stationID string, version int) ([]artifacts.InspectionRecord, error) {
	return b.insp[fmt.Sprintf("%s/%s/%d", itemID, stationID, version)], nil
}
func (b *box) Messages(_ context.Context, itemID, stationID string) ([]messages.Record, error) {
	return b.msg[itemID+"/"+stationID], nil
}

func (b *box) InboxMessages(_ context.Context, itemID string) ([]messages.Record, error) {
	return b.msg[itemID+"/inbox"], nil
}

func (b *box) Stations(context.Context) ([]stations.Station, error) {
	b.stations++
	if b.lineErr != nil {
		return nil, b.lineErr
	}
	return b.line, nil
}

func (b *box) Line(context.Context) ([]string, error) {
	if b.lineErr != nil {
		return nil, b.lineErr
	}
	if len(b.line) == 0 {
		return nil, nil
	}
	first := b.line[0].LineID
	ids := make([]string, 0, len(b.line))
	for _, st := range b.line {
		if st.LineID == first {
			ids = append(ids, st.ID)
		}
	}
	return ids, nil
}

func (b *box) Config(_ context.Context, id string) (stations.Config, error) {
	b.configs[id]++
	if err := b.cfgErr[id]; err != nil {
		return stations.Config{}, err
	}
	return b.cfg[id], nil
}

func (b *box) Agents(context.Context) ([]stations.Agent, error) {
	b.agentCalls++
	if b.agentErr != nil {
		return nil, b.agentErr
	}
	return b.agents, nil
}

func (b *box) DisplayNames(context.Context, []string) (map[string]string, error) {
	b.users++
	if b.userErr != nil {
		return nil, b.userErr
	}
	return b.names, nil
}

func (b *box) RulesByProjectIDs(_ context.Context, ids []string) (map[string]string, error) {
	b.rulesCalls++
	b.rulesIDs = append([]string{}, ids...)
	if b.rulesErr != nil {
		return nil, b.rulesErr
	}
	out := map[string]string{}
	for _, id := range ids {
		if rules, ok := b.rules[id]; ok {
			out[id] = rules
		}
	}
	return out, nil
}
