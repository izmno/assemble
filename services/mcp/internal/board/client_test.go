package board

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNew(t *testing.T) {
	c := New("http://board.example/board/")
	if c.base != "http://board.example/board" || c.http == nil || c.http.Timeout != requestTimeout {
		t.Fatalf("base %s timeout %s", c.base, c.http.Timeout)
	}
	custom := &http.Client{Timeout: time.Second}
	c = NewWithClient("http://board.example", custom)
	if c.http != custom {
		t.Fatal("custom client was replaced")
	}
	c = NewWithClient("http://board.example", nil)
	if c.http.Timeout != requestTimeout {
		t.Fatal(c.http.Timeout)
	}
}

func TestClientReads(t *testing.T) {
	var method, path, rawQuery string
	var status int
	var reply string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path, rawQuery = r.Method, r.URL.EscapedPath(), r.URL.RawQuery
		if r.Body != nil {
			buf, _ := io.ReadAll(r.Body)
			if len(buf) != 0 {
				t.Errorf("body %q", buf)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))
	defer srv.Close()

	status = http.StatusOK
	reply = `{
		"work":[{
			"item":{"id":"33333333-3333-4333-8333-333333333333","title":"Rate limit","description":null,"source":null,"createdBy":"Ada","createdAt":"2026-12-13T12:00:00.123456Z","stationId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","status":"in_progress","statusChangedAt":"2026-12-13T12:05:00Z","claim":{"by":"Ada","role":"builder","expiresAt":"2026-12-13T14:30:00Z"}},
			"station":{"id":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Spec","artifact":"Spec page"},
			"instructions":{"guidelines":"Write it.","role":"builder"},
			"currentArtifact":{"version":1,"stationId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","type":"text","status":"current","content":"# spec","note":null,"createdBy":"Ada","createdAt":"2026-12-13T12:00:00.123456Z","inspections":[{"by":"Ada","userId":"11111111-1111-4111-8111-111111111111","kind":"human","verdict":"pass","findings":null,"summary":null,"at":"2026-12-13T12:00:00.123456Z"}]},
			"feedback":[{"id":"66666666-6666-4666-8666-666666666666","itemId":"33333333-3333-4333-8333-333333333333","stationId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","kind":"comment","role":"inspector","createdBy":"22222222-2222-4222-8222-222222222222","author":"Grace","body":"Tighten it.","replyTo":null,"resolved":false,"createdAt":"2026-12-13T12:04:00Z"}],
			"claim":{"by":"Ada","role":"builder","expiresAt":"2026-12-13T14:30:00Z"}
		}]
	}`
	c := New(srv.URL + "/")
	got, err := c.ListWork(context.Background(), "builder", "s 1", "user/ada", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if method != http.MethodGet || path != "/v1/work" || rawQuery != "role=builder&stationId=s+1&userId=user%2Fada" {
		t.Fatalf("%s %s %s", method, path, rawQuery)
	}
	if len(got.Work) != 1 || got.Work[0].Item.CreatedAt != "2026-12-13T12:00:00.123456Z" || got.Work[0].Item.Claim == nil || got.Work[0].Item.Claim.ExpiresAt != "2026-12-13T14:30:00Z" || got.Work[0].Item.Claim.Agent != nil || got.Work[0].Claim == nil || got.Work[0].Claim.Agent != nil {
		t.Fatalf("item %+v", got)
	}
	if got.Work[0].Item.Project != nil || got.Projects == nil || len(got.Projects) != 0 {
		t.Fatalf("projects %+v", got)
	}
	if got.Work[0].Station.Name != "Spec" || got.Work[0].Instructions.Role != "builder" || got.Work[0].CurrentArtifact == nil || got.Work[0].CurrentArtifact.Content != "# spec" || got.Work[0].CurrentArtifact.CreatedAt != "2026-12-13T12:00:00.123456Z" {
		t.Fatalf("shape %+v", got.Work[0])
	}
	if got.Work[0].CurrentArtifact.Inspections == nil || len(got.Work[0].CurrentArtifact.Inspections) != 1 || got.Work[0].CurrentArtifact.Inspections[0].Findings == nil || len(got.Work[0].CurrentArtifact.Inspections[0].Findings) != 0 || got.Work[0].CurrentArtifact.Agent != nil || got.Work[0].CurrentArtifact.Inspections[0].Agent != nil {
		t.Fatalf("inspections %+v", got.Work[0].CurrentArtifact.Inspections)
	}
	if got.Work[0].Feedback == nil || len(got.Work[0].Feedback) != 1 || got.Work[0].Feedback[0].Author != "Grace" || got.Work[0].Feedback[0].CreatedAt != "2026-12-13T12:04:00Z" {
		t.Fatalf("feedback %+v", got.Work[0].Feedback)
	}
	if got.Work[0].Worker != nil {
		t.Fatalf("omitted worker %+v", got.Work[0].Worker)
	}
	raw, err := json.Marshal(got.Work[0].Feedback[0])
	if err != nil || strings.Contains(string(raw), `"itemId"`) || strings.Contains(string(raw), `"createdBy"`) {
		t.Fatalf("message %s %v", raw, err)
	}

	reply = `{"work":[{"item":{"id":"44444444-4444-4444-8444-444444444444","title":"Check","description":null,"source":null,"createdBy":"Ada","createdAt":"2026-12-13T12:00:00Z","stationId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","status":"inspecting","statusChangedAt":"2026-12-13T12:00:00Z","claim":null,"project":{"id":"7a31aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Goblinery"}},"station":{"id":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Spec","artifact":"Spec page"},"instructions":{"guidelines":"Check it.","role":"inspector"},"currentArtifact":null,"feedback":[],"claim":null}],"projects":[{"id":"7a31aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Goblinery","rules":"Keep maps printable."}]}`
	got, err = c.ListWork(context.Background(), "inspector", "", "11111111-1111-4111-8111-111111111111", "7a31aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", nil)
	if err != nil || rawQuery != "projectId=7a31aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa&role=inspector&userId=11111111-1111-4111-8111-111111111111" || len(got.Work) != 1 || got.Work[0].CurrentArtifact != nil || got.Work[0].Claim != nil || got.Work[0].Feedback == nil {
		t.Fatalf("%v %s %+v", err, rawQuery, got)
	}
	if got.Work[0].Item.Project == nil || got.Work[0].Item.Project.ID != "7a31aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" || got.Work[0].Item.Project.Name != "Goblinery" {
		t.Fatalf("project %+v", got.Work[0].Item.Project)
	}
	if len(got.Projects) != 1 || got.Projects[0].Rules != "Keep maps printable." {
		t.Fatalf("rules %+v", got.Projects)
	}
	if got.Work[0].Worker != nil {
		t.Fatalf("inspector worker %+v", got.Work[0].Worker)
	}
	_, err = c.ListWork(context.Background(), "builder", "", "11111111-1111-4111-8111-111111111111", "none", nil)
	if err != nil || rawQuery != "projectId=none&role=builder&userId=11111111-1111-4111-8111-111111111111" {
		t.Fatalf("%v %s", err, rawQuery)
	}
	for _, body := range []string{`{"work":null}`, `{"work":null,"projects":null}`, `{}`, ``} {
		reply = body
		got, err = c.ListWork(context.Background(), "builder", "", "11111111-1111-4111-8111-111111111111", "", nil)
		if err != nil || got.Work == nil || len(got.Work) != 0 || got.Projects == nil || len(got.Projects) != 0 {
			t.Fatalf("%q %#v %v", body, got, err)
		}
	}

	reply = `{"id":"33333333-3333-4333-8333-333333333333","title":"Rate limit","description":"Limit requests.","source":null,"createdBy":"Ada","createdAt":"2026-12-13T12:00:00.123456Z","stationId":null,"status":"in_progress","statusChangedAt":"2026-12-13T12:00:00Z","claim":null}`
	item, err := c.GetItem(context.Background(), "a/b")
	if err != nil || method != http.MethodGet || path != "/v1/items/a%2Fb" || rawQuery != "" || item.StationID != nil || item.CreatedAt != "2026-12-13T12:00:00.123456Z" || item.Description == nil || *item.Description != "Limit requests." || item.Project != nil {
		t.Fatalf("%s %s %q %+v %v", method, path, rawQuery, item, err)
	}
	reply = `{"id":"33333333-3333-4333-8333-333333333333","title":"Rate limit","description":null,"source":null,"createdBy":"Ada","createdAt":"2026-12-13T12:00:00.123456Z","stationId":null,"status":"in_progress","statusChangedAt":"2026-12-13T12:00:00Z","claim":null,"project":{"id":"7a31aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Goblinery"}}`
	item, err = c.GetItem(context.Background(), "item")
	if err != nil || item.Project == nil || item.Project.ID != "7a31aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" || item.Project.Name != "Goblinery" {
		t.Fatalf("%+v %v", item, err)
	}
	reply = `{"rules":"Keep maps printable.","revision":1}`
	rules, err := c.GetProjectRules(context.Background(), "7a31aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa")
	if err != nil || method != http.MethodGet || path != "/v1/projects/7a31aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa/rules" || rawQuery != "" || rules != "Keep maps printable." {
		t.Fatalf("%s %s %q %q %v", method, path, rawQuery, rules, err)
	}
	reply = `{"rules":"","revision":0}`
	rules, err = c.GetProjectRules(context.Background(), "p/q")
	if err != nil || path != "/v1/projects/p%2Fq/rules" || rules != "" {
		t.Fatalf("%s %q %v", path, rules, err)
	}
	status, reply = http.StatusServiceUnavailable, `{"error":{"code":"unavailable","message":"board request failed"}}`
	_, err = c.GetProjectRules(context.Background(), "7a31aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa")
	var api *APIError
	if !errors.As(err, &api) || api.Status != http.StatusServiceUnavailable {
		t.Fatalf("%v", err)
	}
	status = http.StatusOK

	note := "keep"
	reply = `{"artifacts":[
		{"version":2,"stationId":"bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb","type":"text","status":"current","note":null,"createdBy":"Ada","createdAt":"2026-12-13T12:02:00Z"},
		{"version":1,"stationId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","type":"text","status":"superseded","note":"keep","createdBy":"Grace","createdAt":"2026-12-13T12:00:00.123456Z"}
	]}`
	arts, err := c.ListArtifacts(context.Background(), "a/b")
	if err != nil || path != "/v1/items/a%2Fb/artifacts" || len(arts) != 2 || arts[0].Version != 2 || arts[0].Note != nil || arts[1].Note == nil || *arts[1].Note != note || arts[1].CreatedAt != "2026-12-13T12:00:00.123456Z" || arts[0].Agent != nil || arts[1].Agent != nil {
		t.Fatalf("%s %+v %v", path, arts, err)
	}
	reply = `{"artifacts":[
		{"version":2,"stationId":"bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb","type":"text","status":"current","note":null,"createdBy":"Ada","createdAt":"2026-12-13T12:02:00Z","agent":{"id":"7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Proposal writer"}},
		{"version":1,"stationId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","type":"text","status":"superseded","note":"keep","createdBy":"Grace","createdAt":"2026-12-13T12:00:00.123456Z","agent":null}
	]}`
	arts, err = c.ListArtifacts(context.Background(), "a/b")
	if err != nil || len(arts) != 2 || arts[0].Agent == nil || arts[0].Agent.Name != "Proposal writer" || arts[1].Agent != nil {
		t.Fatalf("%+v %v", arts, err)
	}
	for _, body := range []string{`{"artifacts":null}`, `{}`} {
		reply = body
		arts, err = c.ListArtifacts(context.Background(), "item")
		if err != nil || arts == nil || len(arts) != 0 {
			t.Fatalf("%q %#v %v", body, arts, err)
		}
	}

	reply = `{"messages":[
		{"id":"66666666-6666-4666-8666-666666666666","itemId":"33333333-3333-4333-8333-333333333333","stationId":null,"kind":"comment","role":"human","createdBy":"11111111-1111-4111-8111-111111111111","author":"Ada","body":"first","replyTo":null,"resolved":false,"createdAt":"2026-12-13T12:00:00.123456Z"},
		{"id":"77777777-7777-4777-8777-777777777777","itemId":"33333333-3333-4333-8333-333333333333","stationId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","kind":"answer","role":"inspector","createdBy":"22222222-2222-4222-8222-222222222222","author":"Grace","body":"second","replyTo":"66666666-6666-4666-8666-666666666666","resolved":false,"createdAt":"2026-12-13T12:01:00Z"}
	]}`
	msgs, err := c.ListMessages(context.Background(), "a/b")
	if err != nil || method != http.MethodGet || path != "/v1/items/a%2Fb/messages" || rawQuery != "" || len(msgs) != 2 || msgs[0].StationID != nil || msgs[0].CreatedAt != "2026-12-13T12:00:00.123456Z" || msgs[1].StationID == nil || msgs[1].ReplyTo == nil {
		t.Fatalf("%s %q %+v %v", path, rawQuery, msgs, err)
	}
	raw, err = json.Marshal(msgs[0])
	if err != nil || strings.Contains(string(raw), `"itemId"`) || strings.Contains(string(raw), `"createdBy"`) {
		t.Fatalf("message %s %v", raw, err)
	}
	for _, body := range []string{`{"messages":null}`, `{}`} {
		reply = body
		msgs, err = c.ListMessages(context.Background(), "item")
		if err != nil || msgs == nil || len(msgs) != 0 || rawQuery != "" {
			t.Fatalf("%q %#v %v %q", body, msgs, err, rawQuery)
		}
	}

	reply = `{"version":1,"stationId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","type":"text","status":"superseded","content":"version one","note":"keep","createdBy":"Ada Lovelace","createdAt":"2026-12-13T12:00:00.123456Z","inspections":[{"by":"Grace Hopper","userId":"22222222-2222-4222-8222-222222222222","kind":"human","verdict":"findings","findings":null,"summary":null,"at":"2026-12-13T12:01:00Z"}]}`
	gotArt, err := c.GetArtifact(context.Background(), "a/b", 1, "s 1")
	if err != nil || method != http.MethodGet || path != "/v1/items/a%2Fb/artifacts/1" || rawQuery != "stationId=s+1" {
		t.Fatalf("%s %s %q %v", method, path, rawQuery, err)
	}
	if gotArt.Version != 1 || gotArt.Status != "superseded" || gotArt.Content != "version one" || gotArt.Note == nil || *gotArt.Note != "keep" || gotArt.CreatedBy != "Ada Lovelace" || len(gotArt.Inspections) != 1 || gotArt.Inspections[0].Findings == nil || gotArt.Inspections[0].By != "Grace Hopper" || gotArt.Agent != nil || gotArt.Inspections[0].Agent != nil {
		t.Fatalf("%+v", gotArt)
	}
	reply = `{"version":2,"stationId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","type":"text","status":"current","content":"version two","note":null,"createdBy":"Ada","createdAt":"2026-12-13T12:02:00Z","agent":{"id":"7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Proposal writer"},"inspections":[{"by":"Ada","userId":"11111111-1111-4111-8111-111111111111","kind":"agent","verdict":"pass","findings":[],"summary":null,"at":"2026-12-13T12:03:00Z","agent":{"id":"51d0aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Size checker"}}]}`
	gotArt, err = c.GetArtifact(context.Background(), "item", 2, "station")
	if err != nil || gotArt.Agent == nil || gotArt.Agent.Name != "Proposal writer" || len(gotArt.Inspections) != 1 || gotArt.Inspections[0].Agent == nil || gotArt.Inspections[0].Agent.Name != "Size checker" {
		t.Fatalf("%+v %v", gotArt, err)
	}
	reply = `{"version":2,"stationId":"s","type":"text","status":"current","content":"version two","note":null,"createdBy":"Ada Lovelace","createdAt":"2026-12-13T12:02:00Z"}`
	gotArt, err = c.GetArtifact(context.Background(), "item", 2, "station")
	if err != nil || gotArt.Content != "version two" || gotArt.Note != nil || gotArt.Inspections == nil || len(gotArt.Inspections) != 0 || path != "/v1/items/item/artifacts/2" || rawQuery != "stationId=station" {
		t.Fatalf("%+v %v %s %s", gotArt, err, path, rawQuery)
	}
}

func TestClientListWorkWorker(t *testing.T) {
	const writer = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1"
	var reply string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, reply)
	}))
	defer srv.Close()
	c := New(srv.URL)

	entry := func(worker string) string {
		return `{"work":[{"item":{"id":"33333333-3333-4333-8333-333333333333","title":"Rate limit","description":null,"source":null,"createdBy":"Ada","createdAt":"2026-12-13T12:00:00Z","stationId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","status":"in_progress","statusChangedAt":"2026-12-13T12:00:00Z","claim":null},"station":{"id":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Spec","artifact":"Spec page"},"instructions":{"guidelines":"Write it.","role":"builder"},"currentArtifact":null,"feedback":[],"claim":null` + worker + `}]}`
	}

	reply = entry(`,"worker":{"id":"` + writer + `","name":"Proposal writer"}`)
	got, err := c.ListWork(context.Background(), "builder", "", "11111111-1111-4111-8111-111111111111", "", nil)
	if err != nil || len(got.Work) != 1 || got.Work[0].Worker == nil || got.Work[0].Worker.ID != writer || got.Work[0].Worker.Name != "Proposal writer" {
		t.Fatalf("assigned %+v %v", got, err)
	}

	reply = entry(`,"worker":null`)
	got, err = c.ListWork(context.Background(), "builder", "", "11111111-1111-4111-8111-111111111111", "", nil)
	if err != nil || len(got.Work) != 1 || got.Work[0].Worker != nil {
		t.Fatalf("none %+v %v", got, err)
	}

	reply = `{"work":[{"item":{"id":"33333333-3333-4333-8333-333333333333","title":"Check","description":null,"source":null,"createdBy":"Ada","createdAt":"2026-12-13T12:00:00Z","stationId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","status":"inspecting","statusChangedAt":"2026-12-13T12:00:00Z","claim":null},"station":{"id":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Spec","artifact":"Spec page"},"instructions":{"guidelines":"Check it.","role":"inspector"},"currentArtifact":null,"feedback":[],"claim":null,"worker":null}]}`
	got, err = c.ListWork(context.Background(), "inspector", "", "11111111-1111-4111-8111-111111111111", "", nil)
	if err != nil || len(got.Work) != 1 || got.Work[0].Worker != nil {
		t.Fatalf("inspector %+v %v", got, err)
	}

	reply = entry(``)
	got, err = c.ListWork(context.Background(), "builder", "", "11111111-1111-4111-8111-111111111111", "", nil)
	if err != nil || len(got.Work) != 1 || got.Work[0].Worker != nil {
		t.Fatalf("omitted %+v %v", got, err)
	}
}

func TestClientListWorkAgent(t *testing.T) {
	var rawQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"work":[],"projects":[]}`)
	}))
	defer srv.Close()
	c := New(srv.URL)

	if _, err := c.ListWork(context.Background(), "inspector", "", "11111111-1111-4111-8111-111111111111", "", nil); err != nil {
		t.Fatal(err)
	}
	if rawQuery != "role=inspector&userId=11111111-1111-4111-8111-111111111111" {
		t.Fatalf("omitted %s", rawQuery)
	}

	name := "Fact checker"
	if _, err := c.ListWork(context.Background(), "inspector", "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", "11111111-1111-4111-8111-111111111111", "7a31aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", &name); err != nil {
		t.Fatal(err)
	}
	if rawQuery != "agent=Fact+checker&projectId=7a31aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa&role=inspector&stationId=aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa&userId=11111111-1111-4111-8111-111111111111" {
		t.Fatalf("named %s", rawQuery)
	}

	empty := ""
	if _, err := c.ListWork(context.Background(), "inspector", "", "11111111-1111-4111-8111-111111111111", "", &empty); err != nil {
		t.Fatal(err)
	}
	if rawQuery != "agent=&role=inspector&userId=11111111-1111-4111-8111-111111111111" {
		t.Fatalf("empty %s", rawQuery)
	}
}

func TestClientErrors(t *testing.T) {
	var status int
	var reply string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))
	defer srv.Close()
	c := New(srv.URL)
	cases := []struct {
		status int
		body   string
		code   string
		msg    string
	}{
		{http.StatusBadRequest, `{"error":{"code":"invalid_request","message":"role must be builder or inspector"}}`, "invalid_request", "role must be builder or inspector"},
		{http.StatusNotFound, `{"error":{"code":"not_found","message":"item not found"}}`, "not_found", "item not found"},
		{http.StatusInternalServerError, `{"error":{"code":"internal","message":"board request failed"}}`, "internal", "board request failed"},
		{http.StatusBadGateway, `nope`, "internal", "board request failed"},
	}
	for _, tc := range cases {
		status, reply = tc.status, tc.body
		for _, err := range []error{work(c), item(c), arts(c), one(c), msgs(c)} {
			var api *APIError
			if !errors.As(err, &api) || !IsStatus(err, tc.status) || api.Code != tc.code || !strings.Contains(err.Error(), tc.msg) {
				t.Fatalf("status %d err %v", tc.status, err)
			}
		}
	}
	status, reply = http.StatusOK, `not-json`
	for _, err := range []error{work(c), item(c), arts(c), one(c), msgs(c)} {
		if err == nil || IsStatus(err, http.StatusOK) || !strings.Contains(err.Error(), "decode") {
			t.Fatal(err)
		}
	}

	down := NewWithClient(srv.URL, &http.Client{Transport: errTrip{errors.New("connection refused")}})
	for _, err := range []error{work(down), item(down), arts(down), one(down), msgs(down)} {
		if err == nil || !strings.Contains(err.Error(), "connection refused") || strings.Contains(err.Error(), srv.URL) {
			t.Fatal(err)
		}
	}
	slow := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		time.Sleep(200 * time.Millisecond)
	}))
	defer slow.Close()
	timed := NewWithClient(slow.URL, &http.Client{Timeout: 20 * time.Millisecond})
	if err := item(timed); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

func TestClientClaimAndRelease(t *testing.T) {
	var method, path, rawQuery, raw, contentType string
	var status int
	var reply string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path, rawQuery, contentType = r.Method, r.URL.EscapedPath(), r.URL.RawQuery, r.Header.Get("Content-Type")
		raw = ""
		if r.Body != nil {
			buf, _ := io.ReadAll(r.Body)
			raw = string(buf)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))
	defer srv.Close()
	c := New(srv.URL)

	status = http.StatusOK
	reply = `{"claim":{"by":"Ada","role":"inspector","expiresAt":"2026-12-13T14:30:00Z"}}`
	got, err := c.ClaimWork(context.Background(), "a/b", "inspector", "user/ada", nil)
	if err != nil {
		t.Fatal(err)
	}
	var sent map[string]any
	if json.Unmarshal([]byte(raw), &sent) != nil || len(sent) != 2 || method != http.MethodPost || path != "/v1/work/a%2Fb/claim" || rawQuery != "" || contentType != "application/json" || sent["role"] != "inspector" || sent["userId"] != "user/ada" || got.By != "Ada" || got.Role != "inspector" || got.ExpiresAt != "2026-12-13T14:30:00Z" {
		t.Fatalf("%s %s %q type %q body %s claim %+v err %v", method, path, rawQuery, contentType, raw, got, err)
	}

	status = http.StatusNoContent
	reply = ""
	if err = c.ReleaseWork(context.Background(), "a/b", "user/ada"); err != nil || method != http.MethodDelete || path != "/v1/work/a%2Fb/claim" || rawQuery != "userId=user%2Fada" || raw != "" || contentType != "" {
		t.Fatalf("release %v %s %s %q type %q body %q", err, method, path, rawQuery, contentType, raw)
	}

	cases := []struct {
		status int
		body   string
		code   string
		msg    string
	}{
		{http.StatusBadRequest, `{"error":{"code":"invalid_request","message":"role must be builder or inspector"}}`, "invalid_request", "role must be builder or inspector"},
		{http.StatusNotFound, `{"error":{"code":"not_found","message":"item not found"}}`, "not_found", "item not found"},
		{http.StatusConflict, `{"error":{"code":"already_claimed","message":"item is claimed by someone else"}}`, "already_claimed", "item is claimed by someone else"},
		{http.StatusConflict, `{"error":{"code":"not_claimable","message":"item has no work for that role"}}`, "not_claimable", "item has no work for that role"},
		{http.StatusInternalServerError, `{"error":{"code":"internal","message":"board request failed"}}`, "internal", "board request failed"},
	}
	for _, tc := range cases {
		status, reply = tc.status, tc.body
		_, err = c.ClaimWork(context.Background(), "item-1", "builder", "11111111-1111-4111-8111-111111111111", nil)
		var api *APIError
		if !errors.As(err, &api) || api.Status != tc.status || api.Code != tc.code || api.Message != tc.msg {
			t.Fatalf("claim %d %v", tc.status, err)
		}
		err = c.ReleaseWork(context.Background(), "item-1", "11111111-1111-4111-8111-111111111111")
		if !errors.As(err, &api) || api.Status != tc.status || api.Code != tc.code || api.Message != tc.msg {
			t.Fatalf("release %d %v", tc.status, err)
		}
	}

	down := NewWithClient(srv.URL, &http.Client{Transport: errTrip{errors.New("connection refused")}})
	_, err = down.ClaimWork(context.Background(), "item-1", "builder", "user-ada", nil)
	if err == nil || !strings.Contains(err.Error(), "connection refused") || strings.Contains(err.Error(), srv.URL) {
		t.Fatal(err)
	}
	if err = down.ReleaseWork(context.Background(), "item-1", "user-ada"); err == nil || !strings.Contains(err.Error(), "connection refused") || strings.Contains(err.Error(), srv.URL) {
		t.Fatal(err)
	}
}

func TestClientClaimNamedAgent(t *testing.T) {
	var raw string
	var status int
	var reply string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw = ""
		if r.Body != nil {
			buf, _ := io.ReadAll(r.Body)
			raw = string(buf)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))
	defer srv.Close()
	c := New(srv.URL)

	status = http.StatusOK
	reply = `{"claim":{"by":"Ada","agent":{"id":"7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Proposal writer"},"role":"builder","expiresAt":"2026-12-13T14:30:00Z"}}`
	name := "Proposal writer"
	got, err := c.ClaimWork(context.Background(), "item-1", "builder", "user-ada", &name)
	if err != nil {
		t.Fatal(err)
	}
	var sent map[string]any
	if json.Unmarshal([]byte(raw), &sent) != nil || sent["agent"] != "Proposal writer" || got.Agent == nil || got.Agent.ID != "7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" || got.Agent.Name != "Proposal writer" {
		t.Fatalf("body %s claim %+v err %v", raw, got, err)
	}

	reply = `{"claim":{"by":"Ada","agent":null,"role":"builder","expiresAt":"2026-12-13T14:30:00Z"}}`
	got, err = c.ClaimWork(context.Background(), "item-1", "builder", "user-ada", nil)
	if err != nil || got.Agent != nil {
		t.Fatalf("%+v %v", got, err)
	}
	sent = nil
	if json.Unmarshal([]byte(raw), &sent) != nil || len(sent) != 2 {
		t.Fatalf("omitted agent body %s", raw)
	}

	status, reply = http.StatusBadRequest, `{"error":{"code":"invalid_request","message":"unknown agent"}}`
	unknown := "Old name"
	_, err = c.ClaimWork(context.Background(), "item-1", "builder", "user-ada", &unknown)
	var api *APIError
	if !errors.As(err, &api) || api.Status != http.StatusBadRequest || api.Code != "invalid_request" || api.Message != "unknown agent" {
		t.Fatalf("%v", err)
	}

	status = http.StatusOK
	reply = `{"work":[{"item":{"id":"9c1eaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","title":"Named","description":null,"source":null,"createdBy":"Ada","createdAt":"2026-12-13T12:00:00Z","stationId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","status":"in_progress","statusChangedAt":"2026-12-13T12:00:00Z","claim":{"by":"Ada","agent":{"id":"7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Proposal writer"},"role":"builder","expiresAt":"2026-12-13T14:30:00Z"}},"station":{"id":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Spec","artifact":"Spec page"},"instructions":{"guidelines":"Write it.","role":"builder"},"currentArtifact":null,"feedback":[],"claim":{"by":"Ada","agent":{"id":"7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Proposal writer"},"role":"builder","expiresAt":"2026-12-13T14:30:00Z"}}]}`
	listed, err := c.ListWork(context.Background(), "builder", "", "user-ada", "", nil)
	if err != nil || len(listed.Work) != 1 || listed.Work[0].Claim == nil || listed.Work[0].Claim.Agent == nil || listed.Work[0].Claim.Agent.Name != "Proposal writer" || listed.Work[0].Item.Claim == nil || listed.Work[0].Item.Claim.Agent == nil || listed.Work[0].Item.Claim.Agent.ID != "7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" {
		t.Fatalf("list work %+v %v", listed, err)
	}

	reply = `{"id":"9c1eaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","title":"Named","description":null,"source":null,"createdBy":"Ada","createdAt":"2026-12-13T12:00:00Z","stationId":null,"status":"in_progress","statusChangedAt":"2026-12-13T12:00:00Z","claim":{"by":"Ada","agent":{"id":"7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Proposal writer"},"role":"builder","expiresAt":"2026-12-13T14:30:00Z"}}`
	item, err := c.GetItem(context.Background(), "item")
	if err != nil || item.Claim == nil || item.Claim.Agent == nil || item.Claim.Agent.Name != "Proposal writer" {
		t.Fatalf("get item %+v %v", item, err)
	}

	reply = `{"items":[{"id":"9c1eaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","title":"Named","description":null,"source":null,"createdBy":"Ada","createdAt":"2026-12-13T12:00:00Z","stationId":null,"status":"in_progress","statusChangedAt":"2026-12-13T12:00:00Z","claim":{"by":"Ada","agent":{"id":"7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Proposal writer"},"role":"builder","expiresAt":"2026-12-13T14:30:00Z"}},{"id":"8b2daaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","title":"Plain","description":null,"source":null,"createdBy":"Ada","createdAt":"2026-12-13T12:00:00Z","stationId":null,"status":"in_progress","statusChangedAt":"2026-12-13T12:00:00Z","claim":{"by":"Ada","agent":null,"role":"builder","expiresAt":"2026-12-13T14:30:00Z"}}]}`
	items, err := c.ListItems(context.Background(), "", "")
	if err != nil || len(items) != 2 || items[0].Claim == nil || items[0].Claim.Agent == nil || items[0].Claim.Agent.Name != "Proposal writer" || items[1].Claim == nil || items[1].Claim.Agent != nil {
		t.Fatalf("list items %+v %v", items, err)
	}
}

func TestClientSubmitAndInspect(t *testing.T) {
	var method, path, raw, contentType string
	var status int
	var reply string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path, contentType = r.Method, r.URL.EscapedPath(), r.Header.Get("Content-Type")
		raw = ""
		if r.Body != nil {
			buf, _ := io.ReadAll(r.Body)
			raw = string(buf)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))
	defer srv.Close()
	c := New(srv.URL)

	status = http.StatusCreated
	reply = `{"version":1,"stationId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","type":"text","status":"current","content":"hello","note":null,"createdBy":"Ada","createdAt":"2026-12-13T12:00:00.123456Z","inspections":null}`
	got, err := c.SubmitArtifact(context.Background(), "a/b", NewArtifact{UserID: "user/ada", Content: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	if method != http.MethodPost || path != "/v1/items/a%2Fb/artifacts" || contentType != "application/json" || raw != `{"userId":"user/ada","content":"hello"}` {
		t.Fatalf("%s %s type %q body %s", method, path, contentType, raw)
	}
	if got.Version != 1 || got.Content != "hello" || got.CreatedAt != "2026-12-13T12:00:00.123456Z" || got.Inspections == nil || len(got.Inspections) != 0 || got.Agent != nil {
		t.Fatalf("%+v", got)
	}

	typ := "text"
	note := "Second draft."
	reply = `{"version":2,"stationId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","type":"text","status":"current","content":"hello","note":"Second draft.","createdBy":"Ada","createdAt":"2026-12-13T12:00:00.123456Z","inspections":[{"by":"Ada","userId":"user/ada","kind":"human","verdict":"pass","findings":null,"summary":null,"at":"2026-12-13T12:00:00.123456Z"}]}`
	got, err = c.SubmitArtifact(context.Background(), "a/b", NewArtifact{UserID: "user/ada", Content: "hello", Type: &typ, Note: &note})
	if err != nil {
		t.Fatal(err)
	}
	if raw != `{"userId":"user/ada","content":"hello","type":"text","note":"Second draft."}` {
		t.Fatal(raw)
	}
	if got.Note == nil || *got.Note != note || len(got.Inspections) != 1 || got.Inspections[0].Findings == nil || len(got.Inspections[0].Findings) != 0 || got.Agent != nil || got.Inspections[0].Agent != nil {
		t.Fatalf("%+v", got)
	}

	agent := "Proposal writer"
	status = http.StatusCreated
	reply = `{"version":3,"stationId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","type":"text","status":"current","content":"# Draft","note":null,"createdBy":"Ada","createdAt":"2026-12-13T12:00:00.123456Z","inspections":[],"agent":{"id":"7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Proposal writer"}}`
	got, err = c.SubmitArtifact(context.Background(), "a/b", NewArtifact{UserID: "user/ada", Content: "# Draft", Agent: &agent})
	if err != nil {
		t.Fatal(err)
	}
	if raw != `{"userId":"user/ada","content":"# Draft","agent":"Proposal writer"}` {
		t.Fatal(raw)
	}
	if got.Agent == nil || got.Agent.ID != "7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" || got.Agent.Name != "Proposal writer" {
		t.Fatalf("%+v", got.Agent)
	}

	status = http.StatusOK
	reply = `{"version":2,"stationId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","type":"text","status":"current","content":"hello","note":null,"createdBy":"Ada","createdAt":"2026-12-13T12:00:00.123456Z","inspections":[{"by":"Ada","userId":"user/ada","kind":"human","verdict":"pass","findings":null,"summary":null,"at":"2026-12-13T12:00:00.123456Z"}]}`
	got, err = c.RecordInspection(context.Background(), "a/b", 2, NewInspection{UserID: "user/ada", Kind: "human", Verdict: "pass"})
	if err != nil {
		t.Fatal(err)
	}
	if method != http.MethodPost || path != "/v1/items/a%2Fb/artifacts/2/inspection" || contentType != "application/json" || raw != `{"userId":"user/ada","kind":"human","verdict":"pass"}` {
		t.Fatalf("%s %s type %q body %s", method, path, contentType, raw)
	}
	if got.Version != 2 || len(got.Inspections) != 1 || got.Inspections[0].Findings == nil || got.Agent != nil || got.Inspections[0].Agent != nil {
		t.Fatalf("%+v", got)
	}

	checker := "Size checker"
	reply = `{"version":2,"stationId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","type":"text","status":"current","content":"hello","note":null,"createdBy":"Ada","createdAt":"2026-12-13T12:00:00.123456Z","agent":{"id":"7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Proposal writer"},"inspections":[{"by":"Ada","userId":"user/ada","kind":"agent","verdict":"pass","findings":[],"summary":null,"at":"2026-12-13T12:00:00.123456Z","agent":{"id":"51d0aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Size checker"}}]}`
	got, err = c.RecordInspection(context.Background(), "a/b", 2, NewInspection{UserID: "user/ada", Kind: "agent", Verdict: "pass", Agent: &checker})
	if err != nil {
		t.Fatal(err)
	}
	if raw != `{"userId":"user/ada","kind":"agent","verdict":"pass","agent":"Size checker"}` {
		t.Fatal(raw)
	}
	if got.Agent == nil || got.Agent.Name != "Proposal writer" || len(got.Inspections) != 1 || got.Inspections[0].Agent == nil || got.Inspections[0].Agent.ID != "51d0aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" || got.Inspections[0].Agent.Name != "Size checker" {
		t.Fatalf("%+v", got)
	}

	findings := []FindingInput{{Text: "The limit is not stated.", Severity: "major"}}
	summary := "The draft leaves the limit out."
	empty := []FindingInput{}
	reply = `{"version":3,"stationId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","type":"text","status":"current","content":"hello","note":null,"createdBy":"Ada","createdAt":"2026-12-13T12:00:00.123456Z","inspections":[]}`
	got, err = c.RecordInspection(context.Background(), "a/b", 3, NewInspection{
		UserID: "user/ada", Kind: "agent", Verdict: "findings", Findings: &findings, Summary: &summary,
	})
	if err != nil {
		t.Fatal(err)
	}
	wantBody := `{"userId":"user/ada","kind":"agent","verdict":"findings","findings":[{"text":"The limit is not stated.","severity":"major"}],"summary":"The draft leaves the limit out."}`
	if path != "/v1/items/a%2Fb/artifacts/3/inspection" || raw != wantBody || got.Inspections == nil {
		t.Fatalf("%s body %s art %+v", path, raw, got)
	}
	got, err = c.RecordInspection(context.Background(), "item-1", 1, NewInspection{
		UserID: "11111111-1111-4111-8111-111111111111", Kind: "agent", Verdict: "findings", Findings: &empty,
	})
	if err != nil || path != "/v1/items/item-1/artifacts/1/inspection" || !strings.Contains(raw, `"findings":[]`) || strings.Contains(raw, `"summary"`) || got.Inspections == nil {
		t.Fatalf("%v %s %s %+v", err, path, raw, got)
	}

	cases := []struct {
		status int
		body   string
		code   string
		msg    string
	}{
		{http.StatusBadRequest, `{"error":{"code":"invalid_request","message":"content is required"}}`, "invalid_request", "content is required"},
		{http.StatusNotFound, `{"error":{"code":"not_found","message":"item not found"}}`, "not_found", "item not found"},
		{http.StatusNotFound, `{"error":{"code":"not_found","message":"artifact not found"}}`, "not_found", "artifact not found"},
		{http.StatusConflict, `{"error":{"code":"not_accepting_artifact","message":"item is not accepting an artifact"}}`, "not_accepting_artifact", "item is not accepting an artifact"},
		{http.StatusConflict, `{"error":{"code":"already_claimed","message":"item is claimed by someone else"}}`, "already_claimed", "item is claimed by someone else"},
		{http.StatusConflict, `{"error":{"code":"not_inspectable","message":"item is not open for inspection"}}`, "not_inspectable", "item is not open for inspection"},
		{http.StatusInternalServerError, `{"error":{"code":"internal","message":"board request failed"}}`, "internal", "board request failed"},
	}
	for _, tc := range cases {
		status, reply = tc.status, tc.body
		_, err = c.SubmitArtifact(context.Background(), "item-1", NewArtifact{UserID: "user-ada", Content: "hello"})
		var api *APIError
		if !errors.As(err, &api) || api.Status != tc.status || api.Code != tc.code || api.Message != tc.msg {
			t.Fatalf("submit %d %v", tc.status, err)
		}
		_, err = c.RecordInspection(context.Background(), "item-1", 1, NewInspection{UserID: "user-ada", Kind: "human", Verdict: "pass"})
		if !errors.As(err, &api) || api.Status != tc.status || api.Code != tc.code || api.Message != tc.msg {
			t.Fatalf("inspect %d %v", tc.status, err)
		}
	}

	down := NewWithClient(srv.URL, &http.Client{Transport: errTrip{errors.New("connection refused")}})
	_, err = down.SubmitArtifact(context.Background(), "item-1", NewArtifact{UserID: "user-ada", Content: "hello"})
	if err == nil || !strings.Contains(err.Error(), "connection refused") || strings.Contains(err.Error(), srv.URL) {
		t.Fatal(err)
	}
	_, err = down.RecordInspection(context.Background(), "item-1", 1, NewInspection{UserID: "user-ada", Kind: "agent", Verdict: "pass"})
	if err == nil || !strings.Contains(err.Error(), "connection refused") || strings.Contains(err.Error(), srv.URL) {
		t.Fatal(err)
	}
}

func TestClientCreateMessage(t *testing.T) {
	var method, path, raw, contentType string
	var status int
	var reply string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path, contentType = r.Method, r.URL.EscapedPath(), r.Header.Get("Content-Type")
		buf, _ := io.ReadAll(r.Body)
		raw = string(buf)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))
	defer srv.Close()
	c := New(srv.URL)

	const id = "88888888-8888-4888-8888-888888888888"
	status = http.StatusCreated
	reply = `{"id":"` + id + `","stationId":null,"kind":"comment","role":"builder","author":"Ada","body":"Per IP or per account?","replyTo":null,"resolved":false,"createdAt":"2026-12-13T12:00:00.123456Z"}`
	got, err := c.CreateMessage(context.Background(), "a/b", NewMessage{UserID: "user/ada", Role: "builder", Kind: "comment", Body: "Per IP or per account?"})
	if err != nil {
		t.Fatal(err)
	}
	if method != http.MethodPost || path != "/v1/items/a%2Fb/messages" || contentType != "application/json" || raw != `{"kind":"comment","role":"builder","createdBy":"user/ada","body":"Per IP or per account?"}` {
		t.Fatalf("%s %s type %q body %s", method, path, contentType, raw)
	}
	if got.ID != id || got.StationID != nil || got.Kind != "comment" || got.Role != "builder" || got.Author != "Ada" || got.Body != "Per IP or per account?" || got.ReplyTo != nil || got.Resolved || got.CreatedAt != "2026-12-13T12:00:00.123456Z" {
		t.Fatalf("%+v", got)
	}

	replyTo := "66666666-6666-4666-8666-666666666666"
	reply = `{"id":"` + id + `","stationId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","kind":"answer","role":"inspector","author":"Ada","body":"Per account.","replyTo":"` + replyTo + `","resolved":false,"createdAt":"2026-12-13T12:00:00.123456Z"}`
	got, err = c.CreateMessage(context.Background(), "a/b", NewMessage{UserID: "user/ada", Role: "inspector", Kind: "answer", Body: "Per account.", ReplyTo: &replyTo})
	if err != nil {
		t.Fatal(err)
	}
	if path != "/v1/items/a%2Fb/messages" || raw != `{"kind":"answer","role":"inspector","createdBy":"user/ada","body":"Per account.","replyTo":"`+replyTo+`"}` || got.ReplyTo == nil || *got.ReplyTo != replyTo || got.Kind != "answer" || got.Role != "inspector" || got.StationID == nil || *got.StationID != "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" {
		t.Fatalf("%s %+v", raw, got)
	}

	for _, tc := range []struct {
		status int
		body   string
		code   string
		msg    string
	}{
		{http.StatusBadRequest, `{"error":{"code":"invalid_request","message":"body is required"}}`, "invalid_request", "body is required"},
		{http.StatusNotFound, `{"error":{"code":"not_found","message":"item not found"}}`, "not_found", "item not found"},
	} {
		status, reply = tc.status, tc.body
		_, err = c.CreateMessage(context.Background(), "item-1", NewMessage{UserID: "user-ada", Role: "builder", Kind: "comment", Body: "Hi"})
		var api *APIError
		if !errors.As(err, &api) || api.Status != tc.status || api.Code != tc.code || api.Message != tc.msg {
			t.Fatalf("%d %v", tc.status, err)
		}
	}
}

func TestClientReviewItem(t *testing.T) {
	var method, path, raw, contentType string
	var status int
	var reply string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path, contentType = r.Method, r.URL.EscapedPath(), r.Header.Get("Content-Type")
		buf, _ := io.ReadAll(r.Body)
		raw = string(buf)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))
	defer srv.Close()
	c := New(srv.URL)

	const id = "33333333-3333-4333-8333-333333333333"
	station := "4f1c4f1c-4f1c-4f1c-8f1c-4f1c4f1c4f1c"
	status = http.StatusOK
	reply = `{"id":"` + id + `","title":"Rate limit","description":null,"source":null,"createdBy":"Ada","createdAt":"2026-12-13T12:00:00.123456Z","stationId":null,"status":"done","statusChangedAt":"2026-12-13T12:00:00.123456Z","claim":null}`
	got, err := c.ReviewItem(context.Background(), "a/b", ReviewDecision{UserID: "user/ada", Decision: "approve"})
	if err != nil {
		t.Fatal(err)
	}
	if method != http.MethodPost || path != "/v1/items/a%2Fb/review" || contentType != "application/json" || raw != `{"userId":"user/ada","decision":"approve"}` {
		t.Fatalf("%s %s type %q body %s", method, path, contentType, raw)
	}
	if got.ID != id || got.Title != "Rate limit" || got.CreatedBy != "Ada" || got.Status != "done" || got.StationID != nil || got.Claim != nil || got.Description != nil || got.Source != nil || got.CreatedAt != "2026-12-13T12:00:00.123456Z" || got.StatusChangedAt != "2026-12-13T12:00:00.123456Z" {
		t.Fatalf("%+v", got)
	}

	comment := "Cover the retry case"
	reply = `{"id":"` + id + `","title":"Rate limit","createdBy":"Ada","createdAt":"2026-12-13T12:00:00.123456Z","stationId":"` + station + `","status":"in_progress","statusChangedAt":"2026-12-13T12:00:00.123456Z"}`
	got, err = c.ReviewItem(context.Background(), "a/b", ReviewDecision{UserID: "user/ada", Decision: "send_back", Comment: &comment, TargetStationID: &station})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"userId":"user/ada","decision":"send_back","comment":"Cover the retry case","targetStationId":"` + station + `"}`
	if method != http.MethodPost || path != "/v1/items/a%2Fb/review" || contentType != "application/json" || raw != want || got.Status != "in_progress" || got.StationID == nil || *got.StationID != station {
		t.Fatalf("%s %s type %q body %s item %+v", method, path, contentType, raw, got)
	}

	for _, tc := range []struct {
		status int
		body   string
		code   string
		msg    string
	}{
		{http.StatusConflict, `{"error":{"code":"not_reviewable","message":"item is not awaiting review"}}`, "not_reviewable", "item is not awaiting review"},
		{http.StatusNotFound, `{"error":{"code":"not_found","message":"item not found"}}`, "not_found", "item not found"},
	} {
		status, reply = tc.status, tc.body
		_, err = c.ReviewItem(context.Background(), id, ReviewDecision{UserID: "user/ada", Decision: "approve"})
		var api *APIError
		if !errors.As(err, &api) || api.Status != tc.status || api.Code != tc.code || api.Message != tc.msg {
			t.Fatalf("%d %v", tc.status, err)
		}
	}
}

func TestClientBodyLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"`+strings.Repeat("x", maxBody)+`"}`)
	}))
	defer srv.Close()
	_, err := New(srv.URL).GetItem(context.Background(), "item")
	if err == nil || !strings.Contains(err.Error(), "decode") {
		t.Fatal(err)
	}
}

func TestClientCreateAndListItems(t *testing.T) {
	var method, path, rawQuery, raw, contentType string
	var status int
	var reply string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path, rawQuery, contentType = r.Method, r.URL.EscapedPath(), r.URL.RawQuery, r.Header.Get("Content-Type")
		raw = ""
		if r.Body != nil {
			buf, _ := io.ReadAll(r.Body)
			raw = string(buf)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))
	defer srv.Close()
	c := New(srv.URL)

	const id = "33333333-3333-4333-8333-333333333333"
	const station = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	status = http.StatusCreated
	reply = `{"id":"` + id + `","title":"Add search","description":null,"source":null,"createdBy":"Ada Lovelace","createdAt":"2026-12-13T12:00:00.123456Z","stationId":null,"status":"in_progress","statusChangedAt":"2026-12-13T12:00:00.123456Z","claim":null,"revision":1}`
	got, err := c.CreateItem(context.Background(), NewItem{UserID: "user/ada", Title: "Add search"})
	if err != nil {
		t.Fatal(err)
	}
	if method != http.MethodPost || path != "/v1/items" || rawQuery != "" || contentType != "application/json" || raw != `{"title":"Add search","userId":"user/ada"}` {
		t.Fatalf("%s %s %q type %q body %s", method, path, rawQuery, contentType, raw)
	}
	if got.ID != id || got.Title != "Add search" || got.StationID != nil || got.Status != "in_progress" || got.CreatedAt != "2026-12-13T12:00:00.123456Z" || got.CreatedBy != "Ada Lovelace" {
		t.Fatalf("%+v", got)
	}

	desc := "Search items by title."
	source := "https://example.com/notes/search"
	upper := strings.ToUpper(station)
	reply = `{"id":"` + id + `","title":"Spec for search","description":"Search items by title.","source":"https://example.com/notes/search","createdBy":"Ada Lovelace","createdAt":"2026-12-13T12:00:00.123456Z","stationId":"` + station + `","status":"in_progress","statusChangedAt":"2026-12-13T12:00:00.123456Z","claim":null}`
	got, err = c.CreateItem(context.Background(), NewItem{UserID: "user/ada", Title: "Spec for search", Description: &desc, Source: &source, StationID: &upper})
	if err != nil {
		t.Fatal(err)
	}
	wantBody := `{"title":"Spec for search","description":"Search items by title.","source":"https://example.com/notes/search","userId":"user/ada","stationId":"` + upper + `"}`
	if method != http.MethodPost || path != "/v1/items" || raw != wantBody || got.StationID == nil || *got.StationID != station || got.Description == nil || *got.Description != desc || got.Source == nil || *got.Source != source {
		t.Fatalf("%s body %s item %+v", path, raw, got)
	}

	status = http.StatusOK
	reply = `{"items":[` +
		`{"id":"44444444-4444-4444-8444-444444444444","title":"B","description":null,"source":null,"createdBy":"Ada Lovelace","createdAt":"2026-12-13T12:01:00Z","stationId":"` + station + `","status":"in_progress","statusChangedAt":"2026-12-13T12:01:00Z","claim":null},` +
		`{"id":"` + id + `","title":"A","description":null,"source":null,"createdBy":"Ada Lovelace","createdAt":"2026-12-13T12:00:00Z","stationId":null,"status":"in_progress","statusChangedAt":"2026-12-13T12:00:00Z","claim":null}` +
		`]}`
	listed, err := c.ListItems(context.Background(), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if method != http.MethodGet || path != "/v1/items" || rawQuery != "" || raw != "" || contentType != "" || len(listed) != 2 || listed[0].Title != "B" || listed[0].StationID == nil || *listed[0].StationID != station || listed[1].Title != "A" || listed[1].StationID != nil {
		t.Fatalf("%s %s %q type %q body %q %+v", method, path, rawQuery, contentType, raw, listed)
	}
	listed, err = c.ListItems(context.Background(), "inbox", "")
	if err != nil || len(listed) != 2 || method != http.MethodGet || path != "/v1/items" || rawQuery != "stationId=inbox" || raw != "" {
		t.Fatalf("%v %s %q body %q %+v", err, path, rawQuery, raw, listed)
	}
	listed, err = c.ListItems(context.Background(), "s 1", "")
	if err != nil || len(listed) != 2 || rawQuery != "stationId=s+1" {
		t.Fatalf("%v %q %+v", err, rawQuery, listed)
	}
	listed, err = c.ListItems(context.Background(), "inbox", "none")
	if err != nil || rawQuery != "projectId=none&stationId=inbox" {
		t.Fatalf("%v %q %+v", err, rawQuery, listed)
	}
	listed, err = c.ListItems(context.Background(), "", "7a31aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa")
	if err != nil || rawQuery != "projectId=7a31aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" {
		t.Fatalf("%v %q %+v", err, rawQuery, listed)
	}
	for _, body := range []string{`{"items":null}`, `{}`, ``} {
		reply = body
		listed, err = c.ListItems(context.Background(), "", "")
		if err != nil || listed == nil || len(listed) != 0 {
			t.Fatalf("%q %#v %v", body, listed, err)
		}
	}

	for _, tc := range []struct {
		status int
		body   string
		code   string
		msg    string
	}{
		{http.StatusBadRequest, `{"error":{"code":"invalid_request","message":"stationId must be a station on the line"}}`, "invalid_request", "stationId must be a station on the line"},
		{http.StatusInternalServerError, `{"error":{"code":"internal","message":"board request failed"}}`, "internal", "board request failed"},
	} {
		status, reply = tc.status, tc.body
		_, err = c.CreateItem(context.Background(), NewItem{UserID: "user/ada", Title: "A"})
		var api *APIError
		if !errors.As(err, &api) || api.Status != tc.status || api.Code != tc.code || api.Message != tc.msg {
			t.Fatalf("create %d %v", tc.status, err)
		}
		_, err = c.ListItems(context.Background(), "inbox", "")
		if !errors.As(err, &api) || api.Status != tc.status || api.Code != tc.code || api.Message != tc.msg {
			t.Fatalf("list %d %v", tc.status, err)
		}
	}

	down := NewWithClient(srv.URL, &http.Client{Transport: errTrip{errors.New("connection refused")}})
	_, err = down.CreateItem(context.Background(), NewItem{UserID: "user/ada", Title: "A"})
	if err == nil || !strings.Contains(err.Error(), "connection refused") || strings.Contains(err.Error(), srv.URL) {
		t.Fatal(err)
	}
	_, err = down.ListItems(context.Background(), "", "")
	if err == nil || !strings.Contains(err.Error(), "connection refused") || strings.Contains(err.Error(), srv.URL) {
		t.Fatal(err)
	}
}

func TestClientCreateItemProjectAndListProjects(t *testing.T) {
	var method, path, rawQuery, raw string
	var status int
	var reply string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path, rawQuery = r.Method, r.URL.EscapedPath(), r.URL.RawQuery
		raw = ""
		if r.Body != nil {
			buf, _ := io.ReadAll(r.Body)
			raw = string(buf)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))
	defer srv.Close()
	c := New(srv.URL)

	const project = "7a31aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	projectID := project
	status = http.StatusCreated
	reply = `{"id":"33333333-3333-4333-8333-333333333333","title":"Pan the map","description":null,"source":null,"createdBy":"Ada Lovelace","createdAt":"2026-12-13T12:00:00.123456Z","stationId":null,"status":"in_progress","statusChangedAt":"2026-12-13T12:00:00.123456Z","claim":null,"project":{"id":"` + project + `","name":"Goblinery"}}`
	got, err := c.CreateItem(context.Background(), NewItem{UserID: "user/ada", Title: "Pan the map", ProjectID: &projectID})
	if err != nil {
		t.Fatal(err)
	}
	if method != http.MethodPost || path != "/v1/items" || raw != `{"title":"Pan the map","userId":"user/ada","projectId":"`+project+`"}` {
		t.Fatalf("%s %s body %s", method, path, raw)
	}
	if got.Project == nil || got.Project.ID != project || got.Project.Name != "Goblinery" {
		t.Fatalf("%+v", got)
	}

	status = http.StatusOK
	reply = `{"projects":[{"id":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Assemble","description":null,"lineId":null,"createdAt":"2026-12-13T12:00:00Z"},{"id":"` + project + `","name":"Goblinery","description":"Printable maps","lineId":"90aaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","createdAt":"2026-12-13T12:00:00Z"}]}`
	projects, err := c.ListProjects(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if method != http.MethodGet || path != "/v1/projects" || rawQuery != "" || raw != "" {
		t.Fatalf("%s %s %q body %q", method, path, rawQuery, raw)
	}
	if len(projects) != 2 || projects[0].Name != "Assemble" || projects[0].Description != nil || projects[0].LineID != nil || projects[1].Name != "Goblinery" || projects[1].Description == nil || *projects[1].Description != "Printable maps" || projects[1].LineID == nil || *projects[1].LineID != "90aaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" {
		t.Fatalf("%+v", projects)
	}
	for _, body := range []string{`{"projects":null}`, `{}`, ``} {
		reply = body
		projects, err = c.ListProjects(context.Background())
		if err != nil || projects == nil || len(projects) != 0 {
			t.Fatalf("%q %#v %v", body, projects, err)
		}
	}

	status, reply = http.StatusBadRequest, `{"error":{"code":"invalid_request","message":"projectId must name a stored project"}}`
	missing := "00000000-0000-4000-8000-000000000099"
	_, err = c.CreateItem(context.Background(), NewItem{UserID: "user/ada", Title: "A", ProjectID: &missing})
	var api *APIError
	if !errors.As(err, &api) || api.Status != http.StatusBadRequest || api.Message != "projectId must name a stored project" {
		t.Fatalf("%v", err)
	}

	down := NewWithClient(srv.URL, &http.Client{Transport: errTrip{errors.New("connection refused")}})
	_, err = down.ListProjects(context.Background())
	if err == nil || !strings.Contains(err.Error(), "connection refused") || strings.Contains(err.Error(), srv.URL) {
		t.Fatal(err)
	}
}

func TestClientCreateAndUpdateProject(t *testing.T) {
	var method, path, raw string
	var status int
	var reply string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.EscapedPath()
		raw = ""
		if r.Body != nil {
			buf, _ := io.ReadAll(r.Body)
			raw = string(buf)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))
	defer srv.Close()
	c := New(srv.URL)

	const project = "b2c4aaaa-aaaa-4aaa-8aaa-000000000001"
	status = http.StatusCreated
	reply = `{"id":"` + project + `","name":"Groundwork","description":"Go building blocks","lineId":null,"createdAt":"2026-12-13T12:00:00Z"}`
	desc := "Go building blocks"
	got, err := c.CreateProject(context.Background(), NewProject{Name: "Groundwork", Description: &desc})
	if err != nil {
		t.Fatal(err)
	}
	if method != http.MethodPost || path != "/v1/projects" || raw != `{"name":"Groundwork","description":"Go building blocks"}` {
		t.Fatalf("%s %s body %s", method, path, raw)
	}
	if got.ID != project || got.Name != "Groundwork" || got.Description == nil || *got.Description != desc || got.LineID != nil {
		t.Fatalf("%+v", got)
	}

	status = http.StatusCreated
	reply = `{"id":"` + project + `","name":"G","description":null,"lineId":null,"createdAt":"2026-12-13T12:00:00Z"}`
	got, err = c.CreateProject(context.Background(), NewProject{Name: "G"})
	if err != nil || method != http.MethodPost || raw != `{"name":"G"}` || got.Description != nil || got.LineID != nil {
		t.Fatalf("%v %s %+v", err, raw, got)
	}

	line := "90aaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	reply = `{"id":"` + project + `","name":"Lined","description":null,"lineId":"` + line + `","createdAt":"2026-12-13T12:00:00Z"}`
	got, err = c.CreateProject(context.Background(), NewProject{Name: "Lined", LineID: &line, SetLineID: true})
	if err != nil || raw != `{"name":"Lined","lineId":"`+line+`"}` || got.LineID == nil || *got.LineID != line {
		t.Fatalf("line %v %s %+v", err, raw, got)
	}

	reply = `{"id":"` + project + `","name":"NullLine","description":null,"lineId":null,"createdAt":"2026-12-13T12:00:00Z"}`
	got, err = c.CreateProject(context.Background(), NewProject{Name: "NullLine", SetLineID: true})
	if err != nil || raw != `{"name":"NullLine","lineId":null}` || got.LineID != nil {
		t.Fatalf("null line %v %s %+v", err, raw, got)
	}

	status = http.StatusOK
	reply = `{"id":"` + project + `","name":"Groundwork","description":"Go libraries","lineId":null,"createdAt":"2026-12-13T12:00:00Z"}`
	next := "Go libraries"
	got, err = c.UpdateProject(context.Background(), project, ProjectPatch{Description: &next, SetDescription: true})
	if err != nil {
		t.Fatal(err)
	}
	if method != http.MethodPatch || path != "/v1/projects/"+project || raw != `{"description":"Go libraries"}` {
		t.Fatalf("%s %s body %s", method, path, raw)
	}
	if got.Description == nil || *got.Description != next {
		t.Fatalf("%+v", got)
	}

	reply = `{"id":"` + project + `","name":"Groundwork","description":null,"lineId":null,"createdAt":"2026-12-13T12:00:00Z"}`
	got, err = c.UpdateProject(context.Background(), project, ProjectPatch{SetDescription: true})
	if err != nil || raw != `{"description":null}` || got.Description != nil {
		t.Fatalf("%v %s %+v", err, raw, got)
	}

	name := "Other"
	reply = `{"id":"` + project + `","name":"Other","description":null,"lineId":null,"createdAt":"2026-12-13T12:00:00Z"}`
	got, err = c.UpdateProject(context.Background(), project, ProjectPatch{Name: &name})
	if err != nil || raw != `{"name":"Other"}` || got.Name != "Other" {
		t.Fatalf("%v %s %+v", err, raw, got)
	}

	line = "90aaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	reply = `{"id":"` + project + `","name":"Other","description":null,"lineId":"` + line + `","createdAt":"2026-12-13T12:00:00Z"}`
	got, err = c.UpdateProject(context.Background(), project, ProjectPatch{LineID: &line, SetLineID: true})
	if err != nil || raw != `{"lineId":"`+line+`"}` || got.LineID == nil || *got.LineID != line {
		t.Fatalf("update line %v %s %+v", err, raw, got)
	}

	reply = `{"id":"` + project + `","name":"Other","description":null,"lineId":null,"createdAt":"2026-12-13T12:00:00Z"}`
	got, err = c.UpdateProject(context.Background(), project, ProjectPatch{SetLineID: true})
	if err != nil || raw != `{"lineId":null}` || got.LineID != nil {
		t.Fatalf("clear line %v %s %+v", err, raw, got)
	}

	status, reply = http.StatusConflict, `{"error":{"code":"name_taken","message":"name taken"}}`
	_, err = c.CreateProject(context.Background(), NewProject{Name: "Groundwork"})
	var api *APIError
	if !errors.As(err, &api) || api.Status != http.StatusConflict || api.Code != "name_taken" {
		t.Fatalf("%v", err)
	}

	status, reply = http.StatusNotFound, `{"error":{"code":"not_found","message":"project not found"}}`
	_, err = c.UpdateProject(context.Background(), "abc", ProjectPatch{Name: &name})
	if !errors.As(err, &api) || api.Status != http.StatusNotFound {
		t.Fatalf("%v", err)
	}
}

func TestClientProjectRulesStateAndPut(t *testing.T) {
	var method, path, raw, userHeader string
	var status int
	var reply string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.EscapedPath()
		userHeader = r.Header.Get("X-User-Id")
		raw = ""
		if r.Body != nil {
			buf, _ := io.ReadAll(r.Body)
			raw = string(buf)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))
	defer srv.Close()
	c := New(srv.URL)

	const project = "7a31aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	status = http.StatusOK
	reply = `{"rules":"Keep maps printable.","revision":3}`
	got, err := c.GetProjectRulesState(context.Background(), project)
	if err != nil || method != http.MethodGet || path != "/v1/projects/"+project+"/rules" || got.Rules != "Keep maps printable." || got.Revision != 3 {
		t.Fatalf("%s %s %+v %v", method, path, got, err)
	}

	reply = `{"rules":"Keep maps printable on A4.","revision":4}`
	got, err = c.PutProjectRules(context.Background(), project, ProjectRulesWrite{
		UserID: "11111111-1111-4111-8111-111111111111", Rules: "Keep maps printable on A4.", Revision: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	if method != http.MethodPut || path != "/v1/projects/"+project+"/rules" || userHeader != "11111111-1111-4111-8111-111111111111" {
		t.Fatalf("%s %s user %q", method, path, userHeader)
	}
	if raw != `{"rules":"Keep maps printable on A4.","revision":3}` || got.Rules != "Keep maps printable on A4." || got.Revision != 4 {
		t.Fatalf("body %s got %+v", raw, got)
	}

	status, reply = http.StatusConflict, `{"error":{"code":"stale_revision","message":"rules revision is stale"}}`
	_, err = c.PutProjectRules(context.Background(), project, ProjectRulesWrite{UserID: "u", Rules: "Other", Revision: 3})
	var api *APIError
	if !errors.As(err, &api) || api.Status != http.StatusConflict || api.Code != "stale_revision" {
		t.Fatalf("%v", err)
	}
}

func TestClientGetItemEditAndPatchItemProject(t *testing.T) {
	var method, path, raw string
	var status int
	var reply string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.EscapedPath()
		raw = ""
		if r.Body != nil {
			buf, _ := io.ReadAll(r.Body)
			raw = string(buf)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))
	defer srv.Close()
	c := New(srv.URL)

	const itemID = "c1d2aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	const project = "7a31aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	status = http.StatusOK
	reply = `{"id":"` + itemID + `","title":"Pan the map","description":"D","source":null,"createdBy":"Ada","createdAt":"2026-12-13T12:00:00.123456Z","stationId":null,"status":"in_progress","statusChangedAt":"2026-12-13T12:00:00Z","claim":null,"project":null,"revision":3}`
	got, err := c.GetItemEdit(context.Background(), itemID)
	if err != nil || method != http.MethodGet || path != "/v1/items/"+itemID || got.Revision != 3 || got.Title != "Pan the map" || got.Project != nil {
		t.Fatalf("%s %s %+v %v", method, path, got, err)
	}

	projectID := project
	reply = `{"id":"` + itemID + `","title":"Pan the map","description":"D","source":null,"createdBy":"Ada","createdAt":"2026-12-13T12:00:00.123456Z","stationId":null,"status":"in_progress","statusChangedAt":"2026-12-13T12:00:00Z","claim":null,"project":{"id":"` + project + `","name":"Goblinery"},"revision":3}`
	updated, err := c.PatchItemProject(context.Background(), itemID, ItemProjectPatch{UserID: "user/ada", Revision: 3, ProjectID: &projectID})
	if err != nil || method != http.MethodPatch || path != "/v1/items/"+itemID || raw != `{"userId":"user/ada","revision":3,"projectId":"`+project+`"}` {
		t.Fatalf("%s %s body %s %v", method, path, raw, err)
	}
	if updated.Project == nil || updated.Project.ID != project || updated.Title != "Pan the map" {
		t.Fatalf("%+v", updated)
	}

	reply = `{"id":"` + itemID + `","title":"Pan the map","description":"D","source":null,"createdBy":"Ada","createdAt":"2026-12-13T12:00:00.123456Z","stationId":null,"status":"in_progress","statusChangedAt":"2026-12-13T12:00:00Z","claim":null,"project":null,"revision":3}`
	updated, err = c.PatchItemProject(context.Background(), "a/b", ItemProjectPatch{UserID: "user/ada", Revision: 3})
	if err != nil || path != "/v1/items/a%2Fb" || raw != `{"userId":"user/ada","revision":3,"projectId":null}` || updated.Project != nil {
		t.Fatalf("%s body %s %+v %v", path, raw, updated, err)
	}

	status, reply = http.StatusConflict, `{"error":{"code":"stale_revision","message":"item was changed by someone else"}}`
	_, err = c.PatchItemProject(context.Background(), itemID, ItemProjectPatch{UserID: "user/ada", Revision: 1, ProjectID: &projectID})
	var api *APIError
	if !errors.As(err, &api) || api.Status != http.StatusConflict || api.Code != "stale_revision" {
		t.Fatalf("%v", err)
	}
}

func work(c *Client) error {
	_, err := c.ListWork(context.Background(), "builder", "", "11111111-1111-4111-8111-111111111111", "", nil)
	return err
}

func item(c *Client) error {
	_, err := c.GetItem(context.Background(), "item")
	return err
}

func arts(c *Client) error {
	_, err := c.ListArtifacts(context.Background(), "item")
	return err
}

func one(c *Client) error {
	_, err := c.GetArtifact(context.Background(), "a/b", 1, "s 1")
	return err
}

func msgs(c *Client) error {
	_, err := c.ListMessages(context.Background(), "item")
	return err
}

type errTrip struct{ err error }

func (e errTrip) RoundTrip(*http.Request) (*http.Response, error) { return nil, e.err }
