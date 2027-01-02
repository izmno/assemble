package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Izmno/assemble/services/mcp/internal/board" // pragma: allowlist secret
)

const (
	userID           = "11111111-1111-4111-8111-111111111111"
	stationID        = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	unknownStation   = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	itemAtStation    = "33333333-3333-4333-8333-333333333333"
	itemInbox        = "44444444-4444-4444-8444-444444444444"
	projectGoblinery = "7a31aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	projectOther     = "7a32aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	unknownProject   = "00000000-0000-4000-8000-000000000099"
	when             = "2026-12-13T12:00:00.123456Z"
)

func TestToolOrder(t *testing.T) {
	cs := connectBoard(t, &fakeBoard{}, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"})
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]struct{ readOnly, destructive, idempotent bool }{
		"create_item":       {readOnly: false, destructive: false, idempotent: false},
		"create_project":    {readOnly: false, destructive: false, idempotent: false},
		"get_artifact":      {readOnly: true, destructive: false, idempotent: true},
		"get_item":          {readOnly: true, destructive: false, idempotent: true},
		"get_project":       {readOnly: true, destructive: false, idempotent: true},
		"list_items":        {readOnly: true, destructive: false, idempotent: true},
		"list_lines":        {readOnly: true, destructive: false, idempotent: true},
		"list_projects":     {readOnly: true, destructive: false, idempotent: true},
		"list_work":         {readOnly: true, destructive: false, idempotent: true},
		"claim_work":        {readOnly: false, destructive: false, idempotent: false},
		"release_work":      {readOnly: false, destructive: true, idempotent: true},
		"submit_artifact":   {readOnly: false, destructive: false, idempotent: false},
		"submit_inspection": {readOnly: false, destructive: false, idempotent: false},
		"post_message":      {readOnly: false, destructive: false, idempotent: false},
		"review_item":       {readOnly: false, destructive: false, idempotent: false},
		"set_item_project":  {readOnly: false, destructive: true, idempotent: true},
		"update_project":    {readOnly: false, destructive: true, idempotent: true},
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
		if tool.Name == "whoami" {
			continue
		}
		hints, ok := want[tool.Name]
		if !ok {
			t.Fatalf("unexpected tool %s", tool.Name)
		}
		a := tool.Annotations
		if a == nil || a.ReadOnlyHint != hints.readOnly || a.DestructiveHint == nil || *a.DestructiveHint != hints.destructive || a.IdempotentHint != hints.idempotent || a.OpenWorldHint == nil || *a.OpenWorldHint {
			t.Fatalf("%s annotations %+v", tool.Name, a)
		}
	}
	// The SDK lists tools by name. whoami is registered after all.
	if strings.Join(names, ",") != "claim_work,create_item,create_project,get_artifact,get_item,get_project,list_items,list_lines,list_projects,list_work,post_message,release_work,review_item,set_item_project,submit_artifact,submit_inspection,update_project,whoami" {
		t.Fatal(names)
	}
}

func TestListWork(t *testing.T) {
	fake := &fakeBoard{entries: map[string][]board.WorkEntry{
		"builder":   {builderEntry()},
		"inspector": {inspectorEntry()},
	}}
	cs := connectBoard(t, fake, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"})
	for _, tc := range []struct {
		role, station string
	}{
		{role: "builder", station: stationID},
		{role: "builder"},
		{role: "inspector", station: stationID},
		{role: "inspector"},
	} {
		t.Run(tc.role+"/"+tc.station, func(t *testing.T) {
			args := map[string]any{"role": tc.role}
			if tc.station != "" {
				args["stationId"] = tc.station
			}
			res := callTool(t, cs, "list_work", args)
			body := structured(t, res)
			work, _ := body["work"].([]any)
			if len(work) != 1 {
				t.Fatalf("%s", mustJSON(body))
			}
			raw := mustJSON(body)
			if strings.Contains(raw, `"itemId"`) || strings.Contains(raw, `"work":null`) || strings.Contains(raw, `"feedback":null`) || strings.Contains(raw, `"projects":null`) {
				t.Fatal(raw)
			}
			if !strings.Contains(raw, `"project":null`) || !strings.Contains(raw, `"projects":[]`) {
				t.Fatal(raw)
			}
			if !strings.Contains(raw, when) {
				t.Fatal(raw)
			}
		})
	}
	if len(fake.work) != 4 {
		t.Fatalf("calls %+v", fake.work)
	}
	for i, want := range []workCall{
		{role: "builder", stationID: stationID, userID: userID},
		{role: "builder", userID: userID},
		{role: "inspector", stationID: stationID, userID: userID},
		{role: "inspector", userID: userID},
	} {
		if fake.work[i] != want {
			t.Fatalf("call %d %+v", i, fake.work[i])
		}
	}
	raw := mustJSON(structured(t, callTool(t, cs, "list_work", map[string]any{"role": "builder", "stationId": stationID})))
	for _, want := range []string{
		`"title":"Rate limit"`,
		`"content":"# spec"`,
		`"guidelines":"Write it."`,
		`"role":"builder"`,
		`"findings":[]`,
		`"author":"Grace"`,
		`"createdAt":"` + when + `"`,
	} {
		if !strings.Contains(raw, want) {
			t.Fatalf("missing %s in %s", want, raw)
		}
	}
	if strings.Contains(raw, `"createdBy":"22222222-2222-4222-8222-222222222222"`) {
		t.Fatal(raw)
	}

	fake.entries = nil
	res := callTool(t, cs, "list_work", map[string]any{"role": "builder", "stationId": unknownStation})
	body := structured(t, res)
	work, ok := body["work"].([]any)
	projects, pok := body["projects"].([]any)
	if !ok || len(work) != 0 || !pok || len(projects) != 0 || fake.work[len(fake.work)-1].stationID != unknownStation {
		t.Fatalf("%s calls %+v", mustJSON(body), fake.work)
	}
}

func TestListWorkHandlerRejectsRole(t *testing.T) {
	h := listWorkHandler(Deps{})
	ctx := WithUser(context.Background(), User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"})
	for _, role := range []string{"human", "Builder", ""} {
		_, _, err := h(ctx, nil, listWorkInput{Role: role})
		if err == nil || err.Error() != "invalid_request: role must be builder or inspector" {
			t.Fatalf("%q %v", role, err)
		}
	}
}

func TestListWorkErrors(t *testing.T) {
	user := User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"}
	cs := connectBoard(t, &fakeBoard{}, user)
	for _, args := range []any{map[string]any{}, map[string]any{"stationId": stationID}} {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "list_work", Arguments: args})
		if err != nil || res == nil || !res.IsError || !strings.Contains(toolText(res), "role") {
			t.Fatalf("%v %+v", err, res)
		}
	}
	for _, role := range []string{"human", "Builder"} {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "list_work", Arguments: map[string]any{"role": role}})
		if err != nil || res == nil || !res.IsError {
			t.Fatalf("%s protocol %v %+v", role, err, res)
		}
		// The input schema rejects these before the handler. The handler checks again.
		text := toolText(res)
		if !strings.Contains(text, role) || !strings.Contains(text, "builder") || !strings.Contains(text, "inspector") {
			t.Fatalf("%s text %q", role, text)
		}
	}

	bad := &fakeBoard{err: &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "stationId must be a station id"}}
	cs = connectBoard(t, bad, user)
	assertToolText(t, callToolOK(t, cs, "list_work", map[string]any{"role": "builder", "stationId": "inbox"}), "invalid_request: stationId must be a station id")

	bad.err = &board.APIError{Status: http.StatusInternalServerError, Code: "internal", Message: "board request failed"}
	assertToolText(t, callToolOK(t, cs, "list_work", map[string]any{"role": "inspector"}), "unavailable: board request failed")

	bad.err = errors.New("connection refused")
	assertToolText(t, callToolOK(t, cs, "list_work", map[string]any{"role": "builder"}), "unavailable: connection refused")

	bad.err = context.DeadlineExceeded
	assertToolText(t, callToolOK(t, cs, "list_work", map[string]any{"role": "builder"}), "unavailable: board request timed out")

	cs = connectBoard(t, nil, user)
	assertToolText(t, callToolOK(t, cs, "list_work", map[string]any{"role": "builder"}), "unavailable: board is not configured")

	cs = connectBoard(t, &fakeBoard{}, User{})
	assertToolText(t, callToolOK(t, cs, "list_work", map[string]any{"role": "builder"}), "unavailable: no signed-in user")
}

func TestGetItem(t *testing.T) {
	station := stationID
	desc := "Limit requests."
	note := "keep"
	fake := &fakeBoard{items: map[string]board.Item{
		itemAtStation: {
			ID: itemAtStation, Title: "Rate limit", Description: &desc, CreatedBy: "Ada", CreatedAt: when,
			StationID: &station, Status: "in_progress", StatusChangedAt: when,
		},
		itemInbox: {
			ID: itemInbox, Title: "Question", CreatedBy: "Ada", CreatedAt: when,
			Status: "in_progress", StatusChangedAt: when,
		},
	}, artifacts: map[string][]board.ArtifactSummary{
		itemAtStation: {
			{Version: 2, StationID: unknownStation, Type: "text", Status: "current", CreatedBy: "Ada", CreatedAt: "2026-12-13T12:02:00Z"},
			{Version: 1, StationID: stationID, Type: "text", Status: "superseded", Note: &note, CreatedBy: "Grace", CreatedAt: when},
		},
	}, messages: map[string][]board.Message{
		itemAtStation: {{
			ID: "66666666-6666-4666-8666-666666666666", StationID: &station, Kind: "comment", Role: "human",
			Author: "Ada", Body: "hello", CreatedAt: when,
		}},
		itemInbox: {{
			ID: "77777777-7777-4777-8777-777777777777", Kind: "question", Role: "human",
			Author: "Ada", Body: "where does this go?", CreatedAt: when,
		}},
	}}
	cs := connectBoard(t, fake, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"})

	raw := mustJSON(structured(t, callTool(t, cs, "get_item", map[string]any{"itemId": itemAtStation})))
	for _, want := range []string{
		`"stationId":"` + stationID + `"`,
		`"version":2`,
		`"version":1`,
		`"note":"keep"`,
		`"body":"hello"`,
		`"content"`,
	} {
		if want == `"content"` {
			if strings.Contains(raw, `"content"`) {
				t.Fatal(raw)
			}
			continue
		}
		if !strings.Contains(raw, want) {
			t.Fatalf("missing %s in %s", want, raw)
		}
	}
	if strings.Contains(raw, `"itemId"`) || strings.Contains(raw, `"artifacts":null`) || strings.Contains(raw, `"messages":null`) {
		t.Fatal(raw)
	}
	if !strings.Contains(raw, `"project":null`) || !strings.Contains(raw, `"rules":""`) {
		t.Fatal(raw)
	}
	if fake.order[0] != "item" || fake.order[1] != "artifacts" || fake.order[2] != "messages" {
		t.Fatal(fake.order)
	}
	if len(fake.rulesGets) != 0 {
		t.Fatalf("rulesGets %v", fake.rulesGets)
	}

	raw = mustJSON(structured(t, callTool(t, cs, "get_item", map[string]any{"itemId": itemInbox})))
	if !strings.Contains(raw, `"stationId":null`) || !strings.Contains(raw, `"title":"Question"`) || !strings.Contains(raw, `"artifacts":[]`) || !strings.Contains(raw, `"where does this go?"`) || !strings.Contains(raw, `"project":null`) || !strings.Contains(raw, `"rules":""`) {
		t.Fatal(raw)
	}

	fake.items = map[string]board.Item{}
	fake.artifacts = nil
	fake.messages = nil
	before := len(fake.order)
	res := callToolOK(t, cs, "get_item", map[string]any{"itemId": "55555555-5555-4555-8555-555555555555"})
	assertToolText(t, res, "not_found: item not found")
	if len(fake.order) != before+1 || fake.order[before] != "item" {
		t.Fatalf("order %v", fake.order)
	}
}

func TestGetItemErrors(t *testing.T) {
	user := User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"}
	cs := connectBoard(t, &fakeBoard{}, user)
	for _, args := range []any{map[string]any{}, map[string]any{"itemId": ""}} {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_item", Arguments: args})
		if err != nil || res == nil || !res.IsError || !strings.Contains(toolText(res), "itemId") {
			t.Fatalf("%v text %q", err, toolText(res))
		}
	}
	assertToolText(t, callToolOK(t, cs, "get_item", map[string]any{"itemId": " "}), "invalid_request: itemId is required")

	bad := &fakeBoard{err: &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "invalid request"}, errOn: "item"}
	cs = connectBoard(t, bad, user)
	assertToolText(t, callToolOK(t, cs, "get_item", map[string]any{"itemId": itemAtStation}), "invalid_request: invalid request")

	bad.err = &board.APIError{Status: http.StatusInternalServerError, Code: "internal", Message: "board request failed"}
	bad.errOn = "artifacts"
	bad.items = map[string]board.Item{itemAtStation: {ID: itemAtStation, Title: "Rate limit", CreatedBy: "Ada", CreatedAt: when, Status: "in_progress", StatusChangedAt: when}}
	assertToolText(t, callToolOK(t, cs, "get_item", map[string]any{"itemId": itemAtStation}), "unavailable: board request failed")
	if len(bad.order) == 0 || bad.order[len(bad.order)-1] != "artifacts" {
		t.Fatal(bad.order)
	}

	bad.err = errors.New("connection refused")
	bad.errOn = "messages"
	bad.artifacts = map[string][]board.ArtifactSummary{itemAtStation: {}}
	assertToolText(t, callToolOK(t, cs, "get_item", map[string]any{"itemId": itemAtStation}), "unavailable: connection refused")

	bad.err = fmtDecode()
	bad.errOn = "item"
	assertToolText(t, callToolOK(t, cs, "get_item", map[string]any{"itemId": itemAtStation}), "unavailable: decode board response: bad json")

	cs = connectBoard(t, nil, user)
	assertToolText(t, callToolOK(t, cs, "get_item", map[string]any{"itemId": itemAtStation}), "unavailable: board is not configured")
}

func fmtDecode() error {
	return errors.New("decode board response: bad json")
}

func TestGetArtifact(t *testing.T) {
	s1 := stationID
	s2 := unknownStation
	note := "keep"
	fake := &fakeBoard{
		items: map[string]board.Item{
			itemAtStation: stationItem(itemAtStation, s1),
			itemInbox:     {ID: itemInbox, Title: "Question", CreatedBy: "Ada Lovelace", CreatedAt: when, Status: "in_progress", StatusChangedAt: when},
		},
		artifacts: map[string][]board.ArtifactSummary{
			itemAtStation: {
				{Version: 2, StationID: s1, Type: "text", Status: "current", CreatedBy: "Ada Lovelace", CreatedAt: when},
				{Version: 1, StationID: s1, Type: "text", Status: "superseded", Note: &note, CreatedBy: "Ada Lovelace", CreatedAt: when},
			},
		},
		versions: map[string][]board.Artifact{
			itemAtStation: {
				storedVersion(1, s1, "superseded", "version one text", &note),
				storedVersion(2, s1, "current", "version two text", nil),
			},
		},
	}
	cs := connectBoard(t, fake, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada Lovelace"})

	raw := mustJSON(structured(t, callTool(t, cs, "get_artifact", map[string]any{"itemId": itemAtStation, "stationId": s1, "version": 1})))
	for _, want := range []string{`"version":1`, `"status":"superseded"`, `"content":"version one text"`, `"by":"Grace Hopper"`, `"findings":[]`} {
		if !strings.Contains(raw, want) {
			t.Fatalf("missing %s in %s", want, raw)
		}
	}
	if strings.Contains(raw, "stationName") || strings.Contains(raw, "version two text") || strings.Join(fake.order, ",") != "artifact" || fake.reads[0] != (artifactCall{itemAtStation, 1, s1}) {
		t.Fatal(raw, fake.order, fake.reads)
	}

	fake.order, fake.reads = nil, nil
	raw = mustJSON(structured(t, callTool(t, cs, "get_artifact", map[string]any{"itemId": itemAtStation, "stationId": s1})))
	if !strings.Contains(raw, `"version":2`) || strings.Contains(raw, "version one text") || strings.Join(fake.order, ",") != "artifacts,artifact" || fake.reads[0].version != 2 {
		t.Fatal(raw, fake.order, fake.reads)
	}

	fake.order, fake.reads = nil, nil
	raw = mustJSON(structured(t, callTool(t, cs, "get_artifact", map[string]any{"itemId": itemAtStation, "stationId": strings.ToUpper(s1)})))
	if !strings.Contains(raw, `"version":2`) || strings.Contains(raw, "version one text") || fake.reads[0] != (artifactCall{itemAtStation, 2, s1}) {
		t.Fatal(raw, fake.order, fake.reads)
	}

	fake.order, fake.reads = nil, nil
	res := callToolOK(t, cs, "get_artifact", map[string]any{"itemId": itemAtStation, "stationId": s2})
	if toolText(res) != "not_found: no artifact version" || strings.Join(fake.order, ",") != "artifacts" || len(fake.reads) != 0 {
		t.Fatal(toolText(res), fake.order, fake.reads)
	}

	fake.order, fake.reads = nil, nil
	fake.items[itemAtStation] = stationItem(itemAtStation, s2)
	fake.artifacts[itemAtStation] = []board.ArtifactSummary{
		{Version: 1, StationID: s1, Type: "text", Status: "current", CreatedBy: "Ada Lovelace", CreatedAt: when},
		{Version: 1, StationID: s2, Type: "text", Status: "current", CreatedBy: "Ada Lovelace", CreatedAt: when},
	}
	fake.versions[itemAtStation] = []board.Artifact{
		storedVersion(1, s1, "current", "at s1", nil),
		storedVersion(1, s2, "current", "at s2", nil),
	}
	raw = mustJSON(structured(t, callTool(t, cs, "get_artifact", map[string]any{"itemId": itemAtStation})))
	if !strings.Contains(raw, `"stationId":"`+s2+`"`) || !strings.Contains(raw, `"content":"at s2"`) || strings.Join(fake.order, ",") != "item,artifacts,artifact" || fake.reads[0].stationID != s2 {
		t.Fatal(raw, fake.order, fake.reads)
	}

	fake.order, fake.reads = nil, nil
	res = callToolOK(t, cs, "get_artifact", map[string]any{"itemId": itemInbox})
	if toolText(res) != "not_found: the item has no station yet" || strings.Join(fake.order, ",") != "item" || len(fake.reads) != 0 {
		t.Fatal(toolText(res), fake.order, fake.reads)
	}

	fake.order, fake.reads = nil, nil
	fake.items[itemAtStation] = stationItem(itemAtStation, s1)
	res = callToolOK(t, cs, "get_artifact", map[string]any{"itemId": itemAtStation, "stationId": s1, "version": 3})
	if !strings.HasPrefix(toolText(res), "not_found") || fake.reads[0] != (artifactCall{itemAtStation, 3, s1}) {
		t.Fatal(toolText(res), fake.reads)
	}

	res = callToolOK(t, cs, "get_artifact", map[string]any{"itemId": "55555555-5555-4555-8555-555555555555", "stationId": s1, "version": 1})
	if !strings.HasPrefix(toolText(res), "not_found") {
		t.Fatal(toolText(res))
	}
}

func TestGetArtifactInvalidRequest(t *testing.T) {
	fake := &fakeBoard{items: map[string]board.Item{itemAtStation: stationItem(itemAtStation, stationID)}}
	h := getArtifactHandler(Deps{Board: fake})
	ctx := context.Background()
	_, _, err := h(ctx, nil, getArtifactInput{ItemID: ""})
	if err == nil || err.Error() != "invalid_request: itemId is required" || len(fake.order) != 0 || len(fake.reads) != 0 {
		t.Fatal(err, fake.order, fake.reads)
	}
	_, _, err = h(ctx, nil, getArtifactInput{ItemID: itemAtStation, Version: new(int)})
	if err == nil || err.Error() != "invalid_request: version must be at least 1" || len(fake.order) != 0 || len(fake.reads) != 0 {
		t.Fatal(err, fake.order, fake.reads)
	}

	cs := connectBoard(t, fake, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada Lovelace"})
	for _, tc := range []struct {
		args map[string]any
		text string
	}{
		{map[string]any{"itemId": ""}, "itemId"},
		{map[string]any{"itemId": itemAtStation, "version": 0}, "version"},
	} {
		res := callToolOK(t, cs, "get_artifact", tc.args)
		if !res.IsError || !strings.Contains(toolText(res), tc.text) || len(fake.order) != 0 || len(fake.reads) != 0 {
			t.Fatalf("%#v %q order %v reads %v", tc.args, toolText(res), fake.order, fake.reads)
		}
	}
	assertToolText(t, callToolOK(t, cs, "get_artifact", map[string]any{"itemId": " "}), "invalid_request: itemId is required")
	if len(fake.order) != 0 || len(fake.reads) != 0 {
		t.Fatal(fake.order, fake.reads)
	}
}

func stationItem(id, station string) board.Item {
	item := board.Item{
		ID: id, Title: "Rate limit", CreatedBy: "Ada Lovelace", CreatedAt: when,
		Status: "in_progress", StatusChangedAt: when,
	}
	if station != "" {
		item.StationID = &station
	}
	return item
}

func storedVersion(version int, station, status, content string, note *string) board.Artifact {
	return board.Artifact{
		Version: version, StationID: station, Type: "text", Status: status,
		Content: content, Note: note, CreatedBy: "Ada Lovelace", CreatedAt: when,
		Inspections: []board.Inspection{{
			By: "Grace Hopper", UserID: userID, Kind: "human", Verdict: "pass", At: when,
		}},
	}
}

func TestClaimWork(t *testing.T) {
	fake := &fakeBoard{}
	cs := connectBoard(t, fake, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"})
	for _, role := range []string{"builder", "inspector"} {
		body := structured(t, callTool(t, cs, "claim_work", map[string]any{"itemId": itemAtStation, "role": role}))
		claim, _ := body["claim"].(map[string]any)
		if len(body) != 1 || len(claim) != 4 || claim["by"] != "Ada" || claim["agent"] != nil || claim["role"] != role || claim["expiresAt"] != "2026-12-13T14:30:00Z" {
			t.Fatalf("%s", mustJSON(body))
		}
	}
	if len(fake.claims) != 2 || fake.claims[0] != (claimCall{itemID: itemAtStation, role: "builder", userID: userID}) || fake.claims[1] != (claimCall{itemID: itemAtStation, role: "inspector", userID: userID}) {
		t.Fatalf("%+v", fake.claims)
	}
}

func TestClaimWorkValidation(t *testing.T) {
	user := User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"}
	fake := &fakeBoard{}
	cs := connectBoard(t, fake, user)
	for _, args := range []any{
		map[string]any{},
		map[string]any{"role": "builder"},
		map[string]any{"itemId": ""},
		map[string]any{"itemId": "", "role": "builder"},
		map[string]any{"itemId": itemAtStation},
		map[string]any{"itemId": itemAtStation, "role": "human"},
		map[string]any{"itemId": itemAtStation, "role": "Builder"},
	} {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "claim_work", Arguments: args})
		if err != nil || res == nil || !res.IsError || len(res.Content) != 1 {
			t.Fatalf("%#v protocol %v text %q", args, err, toolText(res))
		}
	}
	assertToolText(t, callToolOK(t, cs, "claim_work", map[string]any{"itemId": " ", "role": "builder"}), "invalid_request: itemId is required")
	if len(fake.claims) != 0 {
		t.Fatalf("board calls %+v", fake.claims)
	}

	h := claimWorkHandler(Deps{Board: fake})
	ctx := WithUser(context.Background(), user)
	for _, role := range []string{"human", "Builder", ""} {
		_, _, err := h(ctx, nil, claimWorkInput{ItemID: itemAtStation, Role: role})
		if err == nil || err.Error() != "invalid_request: role must be builder or inspector" {
			t.Fatalf("%q %v", role, err)
		}
	}
	if len(fake.claims) != 0 {
		t.Fatalf("board calls %+v", fake.claims)
	}
}

func TestClaimWorkErrors(t *testing.T) {
	user := User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"}
	fake := &fakeBoard{}
	cs := connectBoard(t, fake, user)
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&board.APIError{Status: http.StatusConflict, Code: "already_claimed", Message: "held by Grace"}, "already_claimed: held by Grace"},
		{&board.APIError{Status: http.StatusConflict, Code: "already_claimed"}, "already_claimed: item is claimed by someone else"},
		{&board.APIError{Status: http.StatusConflict, Code: "not_claimable", Message: "item has no work for that role"}, "not_claimable: item has no work for that role"},
		{&board.APIError{Status: http.StatusConflict, Code: "not_claimable"}, "not_claimable: item has no work for that role"},
		{&board.APIError{Status: http.StatusConflict, Code: "no_stations", Message: "the line has no stations"}, "no_stations: the line has no stations"},
		{&board.APIError{Status: http.StatusConflict, Code: "no_stations"}, "no_stations: the line has no stations"},
		{&board.APIError{Status: http.StatusConflict, Code: "conflict", Message: "nope"}, "unavailable: nope"},
		{&board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "item not found"}, "not_found: item not found"},
		{&board.APIError{Status: http.StatusNotFound, Code: "not_found"}, "not_found: item not found"},
		{&board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "unknown user"}, "invalid_request: unknown user"},
		{&board.APIError{Status: http.StatusInternalServerError, Code: "internal", Message: "board request failed"}, "unavailable: board request failed"},
		{errors.New("connection refused"), "unavailable: connection refused"},
		{context.DeadlineExceeded, "unavailable: board request timed out"},
		{fmtDecode(), "unavailable: decode board response: bad json"},
	} {
		fake.err = tc.err
		res := callToolOK(t, cs, "claim_work", map[string]any{"itemId": itemAtStation, "role": "builder"})
		assertToolText(t, res, tc.want)
		if len(res.Content) != 1 {
			t.Fatalf("content %d", len(res.Content))
		}
	}
	if len(fake.claims) != 14 {
		t.Fatalf("calls %d", len(fake.claims))
	}

	cs = connectBoard(t, nil, user)
	assertToolText(t, callToolOK(t, cs, "claim_work", map[string]any{"itemId": itemAtStation, "role": "inspector"}), "unavailable: board is not configured")

	cs = connectBoard(t, &fakeBoard{}, User{})
	assertToolText(t, callToolOK(t, cs, "claim_work", map[string]any{"itemId": itemAtStation, "role": "builder"}), "unavailable: no signed-in user")
}

func TestReleaseWork(t *testing.T) {
	fake := &fakeBoard{}
	cs := connectBoard(t, fake, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"})
	body := structured(t, callTool(t, cs, "release_work", map[string]any{"itemId": itemAtStation}))
	if len(body) != 1 || body["released"] != true {
		t.Fatalf("%s", mustJSON(body))
	}
	if len(fake.releases) != 1 || fake.releases[0] != (releaseCall{itemID: itemAtStation, userID: userID}) {
		t.Fatalf("%+v", fake.releases)
	}
}

func TestReleaseWorkValidation(t *testing.T) {
	fake := &fakeBoard{}
	cs := connectBoard(t, fake, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"})
	for _, args := range []any{map[string]any{}, map[string]any{"itemId": ""}} {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "release_work", Arguments: args})
		if err != nil || res == nil || !res.IsError || len(res.Content) != 1 {
			t.Fatalf("%#v protocol %v text %q", args, err, toolText(res))
		}
	}
	assertToolText(t, callToolOK(t, cs, "release_work", map[string]any{"itemId": " "}), "invalid_request: itemId is required")
	if len(fake.releases) != 0 {
		t.Fatalf("board calls %+v", fake.releases)
	}
}

func TestReleaseWorkErrors(t *testing.T) {
	user := User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"}
	fake := &fakeBoard{}
	cs := connectBoard(t, fake, user)
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&board.APIError{Status: http.StatusConflict, Code: "already_claimed", Message: "item is claimed by someone else"}, "already_claimed: item is claimed by someone else"},
		{&board.APIError{Status: http.StatusConflict, Code: "already_claimed"}, "already_claimed: item is claimed by someone else"},
		{&board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "item not found"}, "not_found: item not found"},
		{&board.APIError{Status: http.StatusInternalServerError, Code: "internal", Message: "board request failed"}, "unavailable: board request failed"},
	} {
		fake.err = tc.err
		assertToolText(t, callToolOK(t, cs, "release_work", map[string]any{"itemId": itemAtStation}), tc.want)
	}
	if len(fake.releases) != 4 {
		t.Fatalf("calls %d", len(fake.releases))
	}

	cs = connectBoard(t, nil, user)
	assertToolText(t, callToolOK(t, cs, "release_work", map[string]any{"itemId": itemAtStation}), "unavailable: board is not configured")

	before := len(fake.releases)
	cs = connectBoard(t, fake, User{})
	assertToolText(t, callToolOK(t, cs, "release_work", map[string]any{"itemId": itemAtStation}), "unavailable: no signed-in user")
	if len(fake.releases) != before {
		t.Fatalf("board calls %+v", fake.releases)
	}
}

func TestSubmitArtifact(t *testing.T) {
	fake := &fakeBoard{}
	cs := connectBoard(t, fake, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"})
	content := "The rate limit is 100 requests a minute."
	note := "Second draft."
	for _, args := range []map[string]any{
		{"itemId": itemAtStation, "content": content},
		{"itemId": itemAtStation, "content": content, "type": "text"},
		{"itemId": itemAtStation, "content": content, "note": note},
	} {
		raw := mustJSON(structured(t, callTool(t, cs, "submit_artifact", args)))
		if !strings.Contains(raw, `"content":"`+content+`"`) || !strings.Contains(raw, `"inspections":[]`) || strings.Contains(raw, `"inspections":null`) || strings.Contains(raw, `"findings":null`) {
			t.Fatalf("%s", raw)
		}
	}
	if len(fake.submits) != 3 {
		t.Fatalf("%+v", fake.submits)
	}
	if fake.submits[0].itemID != itemAtStation || fake.submits[0].in.UserID != userID || fake.submits[0].in.Content != content || fake.submits[0].in.Type != nil || fake.submits[0].in.Note != nil {
		t.Fatalf("%+v", fake.submits[0])
	}
	if fake.submits[1].in.UserID != userID || fake.submits[1].in.Type == nil || *fake.submits[1].in.Type != "text" || fake.submits[1].in.Note != nil {
		t.Fatalf("%+v", fake.submits[1].in)
	}
	if fake.submits[2].in.UserID != userID || fake.submits[2].in.Type != nil || fake.submits[2].in.Note == nil || *fake.submits[2].in.Note != note {
		t.Fatalf("%+v", fake.submits[2].in)
	}
}

func TestSubmitArtifactValidation(t *testing.T) {
	user := User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"}
	fake := &fakeBoard{}
	cs := connectBoard(t, fake, user)
	for _, args := range []any{
		map[string]any{},
		map[string]any{"content": "hello"},
		map[string]any{"itemId": ""},
		map[string]any{"itemId": "", "content": "hello"},
		map[string]any{"itemId": itemAtStation},
	} {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "submit_artifact", Arguments: args})
		if err != nil || res == nil || !res.IsError || len(res.Content) != 1 {
			t.Fatalf("%#v protocol %v text %q", args, err, toolText(res))
		}
	}
	assertToolText(t, callToolOK(t, cs, "submit_artifact", map[string]any{"itemId": " ", "content": "hello"}), "invalid_request: itemId is required")
	assertToolText(t, callToolOK(t, cs, "submit_artifact", map[string]any{"itemId": itemAtStation, "content": "hello", "type": "link"}), "invalid_request: type must be text")
	assertToolText(t, callToolOK(t, cs, "submit_artifact", map[string]any{"itemId": itemAtStation, "content": "hello", "type": ""}), "invalid_request: type must be text")
	if len(fake.submits) != 0 {
		t.Fatalf("board calls %+v", fake.submits)
	}

	h := submitArtifactHandler(Deps{Board: fake})
	ctx := WithUser(context.Background(), user)
	link := "link"
	blank := ""
	for _, typ := range []*string{&link, &blank} {
		_, _, err := h(ctx, nil, submitArtifactInput{ItemID: itemAtStation, Content: "hello", Type: typ})
		if err == nil || err.Error() != "invalid_request: type must be text" {
			t.Fatalf("%q %v", *typ, err)
		}
	}
	if len(fake.submits) != 0 {
		t.Fatalf("board calls %+v", fake.submits)
	}
}

func TestSubmitArtifactErrors(t *testing.T) {
	user := User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"}
	fake := &fakeBoard{}
	cs := connectBoard(t, fake, user)
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&board.APIError{Status: http.StatusConflict, Code: "not_accepting_artifact", Message: "item is in the Inbox"}, "not_accepting_artifact: item is in the Inbox"},
		{&board.APIError{Status: http.StatusConflict, Code: "not_accepting_artifact"}, "not_accepting_artifact: item is not accepting an artifact"},
		{&board.APIError{Status: http.StatusConflict, Code: "already_claimed", Message: "held by Grace"}, "already_claimed: held by Grace"},
		{&board.APIError{Status: http.StatusConflict, Code: "already_claimed"}, "already_claimed: item is claimed by someone else"},
		{&board.APIError{Status: http.StatusConflict, Code: "not_inspectable", Message: "item is not open for inspection"}, "not_inspectable: item is not open for inspection"},
		{&board.APIError{Status: http.StatusConflict, Code: "no_stations", Message: "the line has no stations"}, "no_stations: the line has no stations"},
		{&board.APIError{Status: http.StatusConflict, Code: "no_stations"}, "no_stations: the line has no stations"},
		{&board.APIError{Status: http.StatusConflict, Code: "conflict", Message: "nope"}, "unavailable: nope"},
		{&board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "item not found"}, "not_found: item not found"},
		{&board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "content is required"}, "invalid_request: content is required"},
		{&board.APIError{Status: http.StatusInternalServerError, Code: "internal", Message: "board request failed"}, "unavailable: board request failed"},
		{errors.New("connection refused"), "unavailable: connection refused"},
		{context.DeadlineExceeded, "unavailable: board request timed out"},
		{fmtDecode(), "unavailable: decode board response: bad json"},
	} {
		fake.err = tc.err
		res := callToolOK(t, cs, "submit_artifact", map[string]any{"itemId": itemAtStation, "content": "hello"})
		assertToolText(t, res, tc.want)
		if len(res.Content) != 1 {
			t.Fatalf("content %d", len(res.Content))
		}
	}
	if len(fake.submits) != 14 {
		t.Fatalf("calls %d", len(fake.submits))
	}

	cs = connectBoard(t, nil, user)
	assertToolText(t, callToolOK(t, cs, "submit_artifact", map[string]any{"itemId": itemAtStation, "content": "hello"}), "unavailable: board is not configured")

	before := len(fake.submits)
	cs = connectBoard(t, fake, User{})
	assertToolText(t, callToolOK(t, cs, "submit_artifact", map[string]any{"itemId": itemAtStation, "content": "hello"}), "unavailable: no signed-in user")
	if len(fake.submits) != before {
		t.Fatalf("board calls %+v", fake.submits)
	}
}

func TestSubmitInspection(t *testing.T) {
	summary := "The draft leaves the limit out."
	fake := &fakeBoard{}
	cs := connectBoard(t, fake, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"})

	raw := mustJSON(structured(t, callTool(t, cs, "submit_inspection", map[string]any{
		"itemId": itemAtStation, "version": 1, "kind": "human", "verdict": "pass",
	})))
	if !strings.Contains(raw, `"kind":"human"`) || !strings.Contains(raw, `"verdict":"pass"`) || !strings.Contains(raw, `"findings":[]`) || strings.Contains(raw, `"findings":null`) || strings.Contains(raw, `"inspections":null`) {
		t.Fatal(raw)
	}

	raw = mustJSON(structured(t, callTool(t, cs, "submit_inspection", map[string]any{
		"itemId": itemAtStation, "version": 2, "kind": "agent", "verdict": "findings",
		"findings": []any{map[string]any{"text": "The limit is not stated.", "severity": "major"}},
		"summary":  summary,
	})))
	for _, want := range []string{`"kind":"agent"`, `"verdict":"findings"`, `"text":"The limit is not stated."`, `"severity":"major"`, `"summary":"` + summary + `"`, `"findings":[`} {
		if !strings.Contains(raw, want) || strings.Contains(raw, `"findings":null`) {
			t.Fatalf("missing %s in %s", want, raw)
		}
	}

	fake.reply = board.Artifact{
		Version: 2, StationID: stationID, Type: "text", Status: "current",
		Content: "The rate limit is 100 requests a minute.", CreatedBy: "Ada", CreatedAt: when,
		Inspections: []board.Inspection{
			{By: "Ada", UserID: userID, Kind: "human", Verdict: "pass", At: when},
			{By: "Grace", UserID: "22222222-2222-4222-8222-222222222222", Kind: "agent", Verdict: "findings", Findings: []board.Finding{{Text: "The limit is not stated.", Severity: "minor"}}, At: when},
		},
	}
	raw = mustJSON(structured(t, callTool(t, cs, "submit_inspection", map[string]any{
		"itemId": itemAtStation, "version": 2, "kind": "agent", "verdict": "pass",
	})))
	if !strings.Contains(raw, `"by":"Ada"`) || !strings.Contains(raw, `"by":"Grace"`) || !strings.Contains(raw, `"findings":[]`) || strings.Contains(raw, `"findings":null`) {
		t.Fatal(raw)
	}

	if len(fake.inspections) != 3 {
		t.Fatalf("%d", len(fake.inspections))
	}
	if fake.inspections[0].itemID != itemAtStation || fake.inspections[0].version != 1 || fake.inspections[0].in.UserID != userID || fake.inspections[0].in.Kind != "human" || fake.inspections[0].in.Verdict != "pass" || fake.inspections[0].in.Findings != nil || fake.inspections[0].in.Summary != nil {
		t.Fatalf("%+v", fake.inspections[0])
	}
	second := fake.inspections[1]
	if second.version != 2 || second.in.UserID != userID || second.in.Kind != "agent" || second.in.Verdict != "findings" || second.in.Findings == nil || len(*second.in.Findings) != 1 || (*second.in.Findings)[0].Text != "The limit is not stated." || (*second.in.Findings)[0].Severity != "major" || second.in.Summary == nil || *second.in.Summary != summary {
		t.Fatalf("%+v", second.in)
	}
	if fake.inspections[2].in.Kind != "agent" || fake.inspections[2].in.UserID != userID {
		t.Fatalf("%+v", fake.inspections[2].in)
	}
}

func TestSubmitInspectionValidation(t *testing.T) {
	user := User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"}
	fake := &fakeBoard{}
	cs := connectBoard(t, fake, user)
	for _, args := range []any{
		map[string]any{},
		map[string]any{"version": 1, "kind": "human", "verdict": "pass"},
		map[string]any{"itemId": "", "version": 1, "kind": "human", "verdict": "pass"},
		map[string]any{"itemId": itemAtStation, "kind": "human", "verdict": "pass"},
		map[string]any{"itemId": itemAtStation, "version": 0, "kind": "human", "verdict": "pass"},
		map[string]any{"itemId": itemAtStation, "version": 1, "verdict": "pass"},
		map[string]any{"itemId": itemAtStation, "version": 1, "kind": "robot", "verdict": "pass"},
		map[string]any{"itemId": itemAtStation, "version": 1, "kind": "human"},
		map[string]any{"itemId": itemAtStation, "version": 1, "kind": "human", "verdict": "maybe"},
	} {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "submit_inspection", Arguments: args})
		if err != nil || res == nil || !res.IsError || len(res.Content) != 1 {
			t.Fatalf("%#v protocol %v text %q", args, err, toolText(res))
		}
	}
	assertToolText(t, callToolOK(t, cs, "submit_inspection", map[string]any{"itemId": " ", "version": 1, "kind": "agent", "verdict": "pass"}), "invalid_request: itemId is required")
	if len(fake.inspections) != 0 {
		t.Fatalf("board calls %+v", fake.inspections)
	}

	h := submitInspectionHandler(Deps{Board: fake})
	ctx := WithUser(context.Background(), user)
	for _, tc := range []struct {
		in   submitInspectionInput
		want string
	}{
		{submitInspectionInput{ItemID: " ", Version: 1, Kind: "human", Verdict: "pass"}, "invalid_request: itemId is required"},
		{submitInspectionInput{ItemID: itemAtStation, Version: 0, Kind: "human", Verdict: "pass"}, "invalid_request: version must be at least 1"},
		{submitInspectionInput{ItemID: itemAtStation, Version: 1, Kind: "", Verdict: "pass"}, "invalid_request: kind must be human or agent"},
		{submitInspectionInput{ItemID: itemAtStation, Version: 1, Kind: "robot", Verdict: "pass"}, "invalid_request: kind must be human or agent"},
		{submitInspectionInput{ItemID: itemAtStation, Version: 1, Kind: "human", Verdict: ""}, "invalid_request: verdict must be pass or findings"},
		{submitInspectionInput{ItemID: itemAtStation, Version: 1, Kind: "agent", Verdict: "maybe"}, "invalid_request: verdict must be pass or findings"},
	} {
		_, _, err := h(ctx, nil, tc.in)
		if err == nil || err.Error() != tc.want {
			t.Fatalf("%+v %v", tc.in, err)
		}
	}
	if len(fake.inspections) != 0 {
		t.Fatalf("board calls %+v", fake.inspections)
	}
}

func TestSubmitInspectionErrors(t *testing.T) {
	user := User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"}
	fake := &fakeBoard{}
	cs := connectBoard(t, fake, user)
	args := map[string]any{"itemId": itemAtStation, "version": 1, "kind": "agent", "verdict": "pass"}
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&board.APIError{Status: http.StatusConflict, Code: "not_inspectable", Message: "item is not open for inspection"}, "not_inspectable: item is not open for inspection"},
		{&board.APIError{Status: http.StatusConflict, Code: "not_inspectable"}, "not_inspectable: item is not open for inspection"},
		{&board.APIError{Status: http.StatusConflict, Code: "already_claimed", Message: "held by Grace"}, "already_claimed: held by Grace"},
		{&board.APIError{Status: http.StatusConflict, Code: "already_claimed"}, "already_claimed: item is claimed by someone else"},
		{&board.APIError{Status: http.StatusConflict, Code: "not_accepting_artifact", Message: "item is not accepting an artifact"}, "not_accepting_artifact: item is not accepting an artifact"},
		{&board.APIError{Status: http.StatusConflict, Code: "conflict", Message: "nope"}, "unavailable: nope"},
		{&board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "item not found"}, "not_found: item not found"},
		{&board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "artifact not found"}, "not_found: artifact not found"},
		{&board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "findings are required"}, "invalid_request: findings are required"},
		{&board.APIError{Status: http.StatusInternalServerError, Code: "internal", Message: "board request failed"}, "unavailable: board request failed"},
		{errors.New("connection refused"), "unavailable: connection refused"},
		{context.DeadlineExceeded, "unavailable: board request timed out"},
	} {
		fake.err = tc.err
		assertToolText(t, callToolOK(t, cs, "submit_inspection", args), tc.want)
	}
	if len(fake.inspections) != 12 {
		t.Fatalf("calls %d", len(fake.inspections))
	}

	cs = connectBoard(t, nil, user)
	assertToolText(t, callToolOK(t, cs, "submit_inspection", args), "unavailable: board is not configured")

	before := len(fake.inspections)
	cs = connectBoard(t, fake, User{})
	assertToolText(t, callToolOK(t, cs, "submit_inspection", args), "unavailable: no signed-in user")
	if len(fake.inspections) != before {
		t.Fatalf("board calls %+v", fake.inspections)
	}
}

func TestPostMessage(t *testing.T) {
	fake := &fakeBoard{items: map[string]board.Item{
		itemAtStation: {ID: itemAtStation, Title: "Rate limit", CreatedBy: "Ada", CreatedAt: when, Status: "in_progress", StatusChangedAt: when},
	}}
	cs := connectBoard(t, fake, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"})
	questionID := "66666666-6666-4666-8666-666666666666"
	bodies := map[string]string{
		"comment":  "The limit applies per account.",
		"question": "Per IP or per account?",
		"answer":   "Per account.",
	}
	for _, args := range []map[string]any{
		{"itemId": itemAtStation, "kind": "comment", "body": bodies["comment"]},
		{"itemId": itemAtStation, "kind": "question", "body": bodies["question"]},
		{"itemId": itemAtStation, "kind": "answer", "body": bodies["answer"], "replyTo": questionID},
	} {
		raw := mustJSON(structured(t, callTool(t, cs, "post_message", args)))
		kind := args["kind"].(string)
		for _, want := range []string{`"id":"88888888-8888-4888-8888-888888888888"`, `"role":"builder"`, `"kind":"` + kind + `"`, `"author":"Ada"`, `"resolved":false`} {
			if !strings.Contains(raw, want) {
				t.Fatalf("missing %s in %s", want, raw)
			}
		}
	}
	if len(fake.posts) != 3 {
		t.Fatalf("%d", len(fake.posts))
	}
	for i, kind := range []string{"comment", "question", "answer"} {
		got := fake.posts[i]
		if got.itemID != itemAtStation || got.in.UserID != userID || got.in.Kind != kind || got.in.Body != bodies[kind] || got.in.Role != "builder" {
			t.Fatalf("%d %+v", i, got.in)
		}
		if kind == "answer" {
			if got.in.ReplyTo == nil || *got.in.ReplyTo != questionID {
				t.Fatalf("replyTo %+v", got.in.ReplyTo)
			}
			continue
		}
		if got.in.ReplyTo != nil {
			t.Fatalf("%s replyTo set", kind)
		}
	}
}

func TestPostMessageRole(t *testing.T) {
	user := User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"}
	item := board.Item{ID: itemAtStation, Title: "Rate limit", CreatedBy: "Ada", CreatedAt: when, Status: "in_progress", StatusChangedAt: when}
	fake := &fakeBoard{items: map[string]board.Item{itemAtStation: item}}
	cs := connectBoard(t, fake, user)
	args := map[string]any{"itemId": itemAtStation, "kind": "comment", "body": "Noted."}
	for _, tc := range []struct {
		claim *board.Claim
		want  string
	}{
		{&board.Claim{By: "  Ada  ", Role: "inspector"}, "inspector"},
		{&board.Claim{By: "Ada", Role: "builder"}, "builder"},
		{&board.Claim{By: "Grace", Role: "inspector"}, "builder"},
		{&board.Claim{By: "", Role: "inspector"}, "builder"},
		{&board.Claim{By: "Ada", Role: "human"}, "builder"},
		{nil, "builder"},
	} {
		item.Claim = tc.claim
		fake.items[itemAtStation] = item
		callTool(t, cs, "post_message", args)
		if got := fake.posts[len(fake.posts)-1].in.Role; got != tc.want {
			t.Fatalf("%+v role %s", tc.claim, got)
		}
	}
	before := len(fake.posts)
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "post_message",
		Arguments: map[string]any{"itemId": itemAtStation, "kind": "comment", "body": "Noted.", "role": "inspector"},
	})
	if err != nil || res == nil || !res.IsError || len(fake.posts) != before {
		t.Fatalf("err %v text %q posts %d", err, toolText(res), len(fake.posts))
	}
}

func TestPostMessageAs(t *testing.T) {
	user := User{ID: userID, Email: "ada@example.com", DisplayName: "Ada Lovelace"}
	item := board.Item{
		ID: itemAtStation, Title: "Rate limit", CreatedBy: "Ada Lovelace", CreatedAt: when,
		Status: "in_progress", StatusChangedAt: when,
	}
	fake := &fakeBoard{items: map[string]board.Item{itemAtStation: item}}
	cs := connectBoard(t, fake, user)
	args := map[string]any{"itemId": itemAtStation, "kind": "comment", "body": "hi"}

	raw := mustJSON(structured(t, callTool(t, cs, "post_message", args)))
	if !strings.Contains(raw, `"role":"builder"`) || fake.posts[0].in.Role != "builder" || fake.posts[0].in.UserID != user.ID {
		t.Fatalf("default %s %+v", raw, fake.posts[0].in)
	}

	agent := map[string]any{"itemId": itemAtStation, "kind": "comment", "body": "hi", "as": "agent"}
	callTool(t, cs, "post_message", agent)
	if fake.posts[1].in.Role != "builder" || fake.posts[1].in.UserID != user.ID {
		t.Fatalf("agent %+v", fake.posts[1].in)
	}

	person := map[string]any{"itemId": itemAtStation, "kind": "comment", "body": "hi", "as": "person"}
	raw = mustJSON(structured(t, callTool(t, cs, "post_message", person)))
	if !strings.Contains(raw, `"role":"human"`) || fake.posts[2].in.Role != "human" || fake.posts[2].in.UserID != user.ID {
		t.Fatalf("person %s %+v", raw, fake.posts[2].in)
	}

	item.Claim = &board.Claim{By: "Ada Lovelace", Role: "inspector"}
	fake.items[itemAtStation] = item
	callTool(t, cs, "post_message", person)
	if fake.posts[3].in.Role != "human" || fake.posts[3].in.UserID != user.ID {
		t.Fatalf("person over claim %+v", fake.posts[3].in)
	}
	callTool(t, cs, "post_message", agent)
	if fake.posts[4].in.Role != "inspector" || fake.posts[4].in.UserID != user.ID {
		t.Fatalf("agent over claim %+v", fake.posts[4].in)
	}
	callTool(t, cs, "post_message", args)
	if fake.posts[5].in.Role != "inspector" {
		t.Fatalf("omitted over claim %+v", fake.posts[5].in)
	}
}

func TestPostMessageAsInvalid(t *testing.T) {
	user := User{ID: userID, Email: "ada@example.com", DisplayName: "Ada Lovelace"}
	fake := &fakeBoard{items: map[string]board.Item{
		itemAtStation: {ID: itemAtStation, Title: "Rate limit"},
	}}
	ctx := WithUser(context.Background(), user)
	_, _, err := postMessageHandler(Deps{Board: fake})(ctx, nil, postMessageInput{
		ItemID: itemAtStation, Kind: "comment", Body: "hi", As: "inspector",
	})
	if err == nil || !strings.HasPrefix(err.Error(), "invalid_request") || err.Error() != "invalid_request: as must be agent or person" {
		t.Fatal(err)
	}
	if len(fake.posts) != 0 || len(fake.order) != 0 {
		t.Fatalf("posts %d order %v", len(fake.posts), fake.order)
	}

	cs := connectBoard(t, fake, user)
	res := callToolOK(t, cs, "post_message", map[string]any{
		"itemId": itemAtStation, "kind": "comment", "body": "hi", "as": "inspector",
	})
	if !strings.HasPrefix(toolText(res), "invalid_request") || len(fake.posts) != 0 || len(fake.order) != 0 {
		t.Fatalf("text %q posts %d order %v", toolText(res), len(fake.posts), fake.order)
	}
}

func TestPostMessageAsSchema(t *testing.T) {
	cs := connectBoard(t, &fakeBoard{}, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada Lovelace"})
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var tool *mcp.Tool
	for _, item := range res.Tools {
		if item.Name == "post_message" {
			tool = item
			break
		}
	}
	if tool == nil {
		t.Fatal("post_message missing")
	}
	if !strings.Contains(tool.Description, "as person") || !strings.Contains(tool.Description, "agent") {
		t.Fatal(tool.Description)
	}
	schema, ok := tool.InputSchema.(map[string]any)
	if !ok {
		t.Fatalf("%T", tool.InputSchema)
	}
	for _, name := range schema["required"].([]any) {
		if name == "as" {
			t.Fatal("as is required")
		}
	}
	props := schema["properties"].(map[string]any)
	as := props["as"].(map[string]any)
	got := map[string]bool{}
	for _, v := range as["enum"].([]any) {
		got[v.(string)] = true
	}
	if len(got) != 2 || !got["agent"] || !got["person"] {
		t.Fatalf("%#v", as["enum"])
	}
}

func TestPostMessageValidation(t *testing.T) {
	user := User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"}
	fake := &fakeBoard{}
	reply := "66666666-6666-4666-8666-666666666666"
	blank := " "
	ctx := WithUser(context.Background(), user)
	for _, tc := range []struct {
		ctx   context.Context
		board Board
		in    postMessageInput
		want  string
	}{
		{ctx, fake, postMessageInput{ItemID: " ", Kind: "comment", Body: "Hi"}, "invalid_request: itemId is required"},
		{ctx, fake, postMessageInput{ItemID: itemAtStation, Kind: "human", Body: "Hi"}, "invalid_request: kind must be comment, question, or answer"},
		{ctx, fake, postMessageInput{ItemID: itemAtStation, Kind: "comment", Body: "  "}, "invalid_request: body is required"},
		{ctx, fake, postMessageInput{ItemID: itemAtStation, Kind: "answer", Body: "Hi"}, "invalid_request: replyTo is required for an answer"},
		{ctx, fake, postMessageInput{ItemID: itemAtStation, Kind: "answer", Body: "Hi", ReplyTo: &blank}, "invalid_request: replyTo is required for an answer"},
		{ctx, fake, postMessageInput{ItemID: itemAtStation, Kind: "comment", Body: "Hi", ReplyTo: &reply}, "invalid_request: replyTo is only allowed on an answer"},
		{ctx, fake, postMessageInput{ItemID: itemAtStation, Kind: "question", Body: "Hi", ReplyTo: &reply}, "invalid_request: replyTo is only allowed on an answer"},
		{context.Background(), fake, postMessageInput{ItemID: itemAtStation, Kind: "comment", Body: "Hi"}, "unavailable: no signed-in user"},
		{ctx, nil, postMessageInput{ItemID: itemAtStation, Kind: "comment", Body: "Hi"}, "unavailable: board is not configured"},
	} {
		_, _, err := postMessageHandler(Deps{Board: tc.board})(tc.ctx, nil, tc.in)
		if err == nil || err.Error() != tc.want {
			t.Fatalf("%+v %v", tc.in, err)
		}
	}
	if len(fake.posts) != 0 || len(fake.order) != 0 {
		t.Fatalf("posts %d order %v", len(fake.posts), fake.order)
	}
}

func TestPostMessageErrors(t *testing.T) {
	user := User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"}
	fake := &fakeBoard{items: map[string]board.Item{
		itemAtStation: {ID: itemAtStation, Title: "Rate limit"},
	}}
	cs := connectBoard(t, fake, user)
	for _, tc := range []struct {
		item string
		err  error
		want string
		call bool
	}{
		{itemInbox, nil, "not_found: item not found", false},
		{itemAtStation, &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "body is too long"}, "invalid_request: body is too long", true},
		{itemAtStation, &board.APIError{Status: http.StatusInternalServerError, Code: "internal", Message: "board request failed"}, "unavailable: board request failed", true},
		{itemAtStation, context.DeadlineExceeded, "unavailable: board request timed out", true},
	} {
		fake.err = tc.err
		before := len(fake.posts)
		assertToolText(t, callToolOK(t, cs, "post_message", map[string]any{"itemId": tc.item, "kind": "comment", "body": "Hi"}), tc.want)
		if got := len(fake.posts) - before; (got == 1) != tc.call {
			t.Fatalf("%s calls %d", tc.want, got)
		}
	}
}

func TestReviewItem(t *testing.T) {
	changes := "Cover the retry case"
	target := "4f1c4f1c-4f1c-4f1c-8f1c-4f1c4f1c4f1c"
	next := stationID
	fake := &fakeBoard{}
	cs := connectBoard(t, fake, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"})
	for _, tc := range []struct {
		decision string
		comment  *string
		target   *string
		status   string
		station  *string
	}{
		{"approve", nil, nil, "done", nil},
		{"request_changes", &changes, nil, "changes_requested", &next},
		{"send_back", &changes, &target, "in_progress", &target},
	} {
		fake.reviewed = board.Item{
			ID: itemAtStation, Title: "Rate limit", CreatedBy: "Ada", CreatedAt: when,
			Status: tc.status, StatusChangedAt: when, StationID: tc.station,
		}
		args := map[string]any{"itemId": itemAtStation, "decision": tc.decision}
		if tc.comment != nil {
			args["comment"] = *tc.comment
		}
		if tc.target != nil {
			args["targetStationId"] = *tc.target
		}
		item, ok := structured(t, callTool(t, cs, "review_item", args))["item"].(map[string]any)
		if !ok || item["id"] != fake.reviewed.ID || item["status"] != fake.reviewed.Status {
			t.Fatalf("%s %#v", tc.decision, item)
		}
		if (tc.station == nil && item["stationId"] != nil) || (tc.station != nil && item["stationId"] != *tc.station) {
			t.Fatalf("%s station %v", tc.decision, item["stationId"])
		}
		got := fake.reviews[len(fake.reviews)-1]
		if got.itemID != itemAtStation || got.in.UserID != userID || got.in.Decision != tc.decision || !ptrEq(got.in.Comment, tc.comment) || !ptrEq(got.in.TargetStationID, tc.target) {
			t.Fatalf("%s %+v", tc.decision, got.in)
		}
	}
}

func TestReviewItemValidation(t *testing.T) {
	user := User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"}
	fake := &fakeBoard{}
	ctx := WithUser(context.Background(), user)
	comment := "Cover the retry case"
	spaces := "  "
	target := "4f1c4f1c-4f1c-4f1c-8f1c-4f1c4f1c4f1c"
	for _, tc := range []struct {
		ctx   context.Context
		board Board
		in    reviewItemInput
		want  string
	}{
		{ctx, fake, reviewItemInput{ItemID: " ", Decision: "approve"}, "invalid_request: itemId is required"},
		{ctx, fake, reviewItemInput{ItemID: itemAtStation, Decision: "nope"}, "invalid_request: decision must be approve, request_changes, or send_back"},
		{ctx, fake, reviewItemInput{ItemID: itemAtStation, Decision: "request_changes"}, "invalid_request: comment is required"},
		{ctx, fake, reviewItemInput{ItemID: itemAtStation, Decision: "send_back", Comment: &spaces, TargetStationID: &target}, "invalid_request: comment is required"},
		{ctx, fake, reviewItemInput{ItemID: itemAtStation, Decision: "send_back", Comment: &comment}, "invalid_request: targetStationId is required for send_back"},
		{ctx, fake, reviewItemInput{ItemID: itemAtStation, Decision: "send_back", Comment: &comment, TargetStationID: &spaces}, "invalid_request: targetStationId is required for send_back"},
		{ctx, fake, reviewItemInput{ItemID: itemAtStation, Decision: "approve", TargetStationID: &target}, "invalid_request: targetStationId is only allowed with send_back"},
		{ctx, fake, reviewItemInput{ItemID: itemAtStation, Decision: "request_changes", Comment: &comment, TargetStationID: &target}, "invalid_request: targetStationId is only allowed with send_back"},
		{context.Background(), fake, reviewItemInput{ItemID: itemAtStation, Decision: "approve"}, "unavailable: no signed-in user"},
		{ctx, nil, reviewItemInput{ItemID: itemAtStation, Decision: "approve"}, "unavailable: board is not configured"},
	} {
		_, _, err := reviewItemHandler(Deps{Board: tc.board})(tc.ctx, nil, tc.in)
		if err == nil || err.Error() != tc.want {
			t.Fatalf("%+v %v", tc.in, err)
		}
	}
	cs := connectBoard(t, fake, user)
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "review_item",
		Arguments: map[string]any{"itemId": itemAtStation, "decision": "approve", "kind": "agent", "role": "inspector"},
	})
	if err != nil || res == nil || !res.IsError || len(fake.reviews) != 0 {
		t.Fatalf("err %v text %q calls %d", err, toolText(res), len(fake.reviews))
	}
}

func TestReviewItemErrors(t *testing.T) {
	fake := &fakeBoard{}
	cs := connectBoard(t, fake, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"})
	args := map[string]any{"itemId": itemAtStation, "decision": "approve"}
	cases := []struct {
		err  error
		want string
	}{
		{&board.APIError{Status: http.StatusConflict, Code: "not_reviewable", Message: "item is not awaiting review"}, "not_reviewable: item is not awaiting review"},
		{&board.APIError{Status: http.StatusConflict, Code: "open_questions", Message: "a question is unanswered"}, "open_questions: a question is unanswered"},
		{&board.APIError{Status: http.StatusConflict, Code: "inspection_blocking", Message: "a major finding blocks approval"}, "inspection_blocking: a major finding blocks approval"},
		{&board.APIError{Status: http.StatusConflict, Code: "send_back_not_allowed", Message: "that station is not allowed"}, "send_back_not_allowed: that station is not allowed"},
		{&board.APIError{Status: http.StatusConflict, Code: "conflict", Message: "nope"}, "unavailable: nope"},
		{&board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "comment is too long"}, "invalid_request: comment is too long"},
		{&board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "item not found"}, "not_found: item not found"},
		{&board.APIError{Status: http.StatusInternalServerError, Code: "internal", Message: "board request failed"}, "unavailable: board request failed"},
		{context.DeadlineExceeded, "unavailable: board request timed out"},
	}
	for _, tc := range cases {
		fake.err = tc.err
		assertToolText(t, callToolOK(t, cs, "review_item", args), tc.want)
	}
	if len(fake.reviews) != len(cases) {
		t.Fatalf("calls %d", len(fake.reviews))
	}
}

func ptrEq(got, want *string) bool {
	if got == nil || want == nil {
		return got == nil && want == nil
	}
	return *got == *want
}

func builderEntry() board.WorkEntry {
	station := stationID
	desc := "Limit requests."
	return board.WorkEntry{
		Item: board.WorkItem{Item: board.Item{
			ID: itemAtStation, Title: "Rate limit", Description: &desc, CreatedBy: "Ada", CreatedAt: when,
			StationID: &station, Status: "in_progress", StatusChangedAt: when,
			Claim: &board.Claim{By: "Ada", Role: "builder", ExpiresAt: "2026-12-13T14:30:00Z"},
		}},
		Station:      board.WorkStation{ID: stationID, Name: "Spec", Artifact: "Spec page"},
		Instructions: board.WorkInstructions{Guidelines: "Write it.", Role: "builder"},
		CurrentArtifact: &board.Artifact{
			Version: 1, StationID: stationID, Type: "text", Status: "current", Content: "# spec",
			CreatedBy: "Ada", CreatedAt: when,
			Inspections: []board.Inspection{{
				By: "Ada", UserID: userID, Kind: "human", Verdict: "pass", At: when,
			}},
		},
		Feedback: []board.Message{{
			ID: "66666666-6666-4666-8666-666666666666", StationID: &station, Kind: "comment", Role: "inspector",
			Author: "Grace", Body: "Tighten it.", CreatedAt: when,
		}},
		Claim: &board.Claim{By: "Ada", Role: "builder", ExpiresAt: "2026-12-13T14:30:00Z"},
	}
}

func inspectorEntry() board.WorkEntry {
	station := stationID
	return board.WorkEntry{
		Item: board.WorkItem{Item: board.Item{
			ID: itemAtStation, Title: "Rate limit", CreatedBy: "Ada", CreatedAt: when,
			StationID: &station, Status: "inspecting", StatusChangedAt: when,
		}},
		Station:      board.WorkStation{ID: stationID, Name: "Spec", Artifact: "Spec page"},
		Instructions: board.WorkInstructions{Guidelines: "Check it.", Role: "inspector"},
	}
}

func TestCreateItemInbox(t *testing.T) {
	fake := &fakeBoard{}
	user := User{ID: userID, Email: "ada@example.com", DisplayName: "Ada Lovelace"}
	cs := connectBoard(t, fake, user)
	raw := mustJSON(structured(t, callTool(t, cs, "create_item", map[string]any{"title": "Add search"})))
	for _, want := range []string{`"title":"Add search"`, `"stationId":null`, `"status":"in_progress"`, `"createdAt":"` + when + `"`, `"project":null`} {
		if !strings.Contains(raw, want) {
			t.Fatalf("missing %s in %s", want, raw)
		}
	}
	for _, absent := range []string{`"stationName"`, `"createdBy"`, `"statusChangedAt"`, `"description"`, `"claim"`} {
		if strings.Contains(raw, absent) {
			t.Fatalf("unexpected %s in %s", absent, raw)
		}
	}
	if len(fake.creates) != 1 || fake.creates[0].in.UserID != userID || fake.creates[0].in.Title != "Add search" || fake.creates[0].in.StationID != nil || fake.creates[0].in.Description != nil || fake.creates[0].in.Source != nil || fake.creates[0].in.ProjectID != nil {
		t.Fatalf("%+v", fake.creates)
	}

	desc := "Search items by title."
	source := "https://example.com/notes/search"
	callTool(t, cs, "create_item", map[string]any{"title": "  Add search  ", "description": desc, "source": source})
	got := fake.creates[1].in
	if len(fake.creates) != 2 || got.UserID != userID || got.Title != "Add search" || got.StationID != nil || got.Description == nil || *got.Description != desc || got.Source == nil || *got.Source != source {
		t.Fatalf("%+v", got)
	}
}

func TestCreateItemAtStation(t *testing.T) {
	fake := &fakeBoard{}
	cs := connectBoard(t, fake, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada Lovelace"})
	raw := mustJSON(structured(t, callTool(t, cs, "create_item", map[string]any{"title": "Spec for search", "stationId": stationID})))
	if !strings.Contains(raw, `"stationId":"`+stationID+`"`) || !strings.Contains(raw, `"status":"in_progress"`) || !strings.Contains(raw, `"title":"Spec for search"`) {
		t.Fatal(raw)
	}
	if len(fake.creates) != 1 || fake.creates[0].in.UserID != userID || fake.creates[0].in.StationID == nil || *fake.creates[0].in.StationID != stationID {
		t.Fatalf("%+v", fake.creates)
	}
}

func TestCreateItemStationNotOnLine(t *testing.T) {
	fake := &fakeBoard{err: &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "stationId must be a station on the line"}}
	cs := connectBoard(t, fake, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada Lovelace"})
	res := callToolOK(t, cs, "create_item", map[string]any{"title": "A", "stationId": unknownStation})
	if !res.IsError || !strings.HasPrefix(toolText(res), "invalid_request") || toolText(res) != "invalid_request: stationId must be a station on the line" {
		t.Fatal(toolText(res))
	}
	if len(fake.creates) != 1 || fake.creates[0].in.StationID == nil || *fake.creates[0].in.StationID != unknownStation {
		t.Fatalf("%+v", fake.creates)
	}
}

func TestCreateItemTitle(t *testing.T) {
	fake := &fakeBoard{}
	cs := connectBoard(t, fake, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada Lovelace"})
	for _, tc := range []struct{ title, want string }{
		{"  ", "invalid_request: title is required"},
		{"", "invalid_request: title is required"},
		{strings.Repeat("a", 201), "invalid_request: title must be at most 200 characters"},
		{strings.Repeat("é", 201), "invalid_request: title must be at most 200 characters"},
	} {
		assertToolText(t, callToolOK(t, cs, "create_item", map[string]any{"title": tc.title}), tc.want)
	}
	if len(fake.creates) != 0 {
		t.Fatalf("board calls %d", len(fake.creates))
	}
	title := strings.Repeat("b", 200)
	callTool(t, cs, "create_item", map[string]any{"title": "  " + title + "  "})
	if len(fake.creates) != 1 || fake.creates[0].in.Title != title {
		t.Fatalf("%+v", fake.creates)
	}
}

func TestCreateItemRejectsUserID(t *testing.T) {
	fake := &fakeBoard{}
	cs := connectBoard(t, fake, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada Lovelace"})
	for _, field := range []string{"userId", "user", "createdBy"} {
		assertToolText(t, callToolOK(t, cs, "create_item", map[string]any{"title": "A", field: "someone"}), "invalid_request: arguments are not valid")
	}
	assertToolText(t, callToolOK(t, cs, "create_item", map[string]any{"title": 1}), "invalid_request: arguments are not valid")
	if len(fake.creates) != 0 {
		t.Fatalf("board calls %d", len(fake.creates))
	}
}

func TestCreateItemErrors(t *testing.T) {
	user := User{ID: userID, Email: "ada@example.com", DisplayName: "Ada Lovelace"}
	fake := &fakeBoard{}
	cs := connectBoard(t, fake, user)
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "source must be an absolute http or https URL"}, "invalid_request: source must be an absolute http or https URL"},
		{&board.APIError{Status: http.StatusBadRequest, Code: "invalid_request"}, "invalid_request: invalid request"},
		{&board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "item not found"}, "not_found: item not found"},
		{&board.APIError{Status: http.StatusInternalServerError, Code: "internal", Message: "board request failed"}, "unavailable: board request failed"},
		{errors.New("connection refused"), "unavailable: connection refused"},
		{context.DeadlineExceeded, "unavailable: board request timed out"},
		{fmtDecode(), "unavailable: decode board response: bad json"},
	} {
		fake.err = tc.err
		assertToolText(t, callToolOK(t, cs, "create_item", map[string]any{"title": "A"}), tc.want)
	}
	if len(fake.creates) != 7 {
		t.Fatalf("calls %d", len(fake.creates))
	}

	cs = connectBoard(t, nil, user)
	assertToolText(t, callToolOK(t, cs, "create_item", map[string]any{"title": "A"}), "unavailable: board is not configured")

	cs = connectBoard(t, fake, User{})
	before := len(fake.creates)
	assertToolText(t, callToolOK(t, cs, "create_item", map[string]any{"title": "A"}), "unavailable: no signed-in user")
	if len(fake.creates) != before {
		t.Fatalf("board calls %d", len(fake.creates))
	}
}

func TestListItems(t *testing.T) {
	station := stationID
	a := board.ProjectedItem{Item: board.Item{ID: itemInbox, Title: "A", Status: "in_progress", StatusChangedAt: when, CreatedAt: when, CreatedBy: "Ada Lovelace"}}
	b := board.ProjectedItem{Item: board.Item{ID: itemAtStation, Title: "B", StationID: &station, Status: "in_progress", StatusChangedAt: when, CreatedAt: when, CreatedBy: "Ada Lovelace"}}
	fake := &fakeBoard{listed: []board.ProjectedItem{b, a}}
	cs := connectBoard(t, fake, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada Lovelace"})
	body := structured(t, callTool(t, cs, "list_items", map[string]any{}))
	items, _ := body["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("%s", mustJSON(body))
	}
	first := items[0].(map[string]any)
	second := items[1].(map[string]any)
	if first["title"] != "B" || first["stationId"] != stationID || first["statusChangedAt"] != when || first["project"] != nil || second["title"] != "A" || second["stationId"] != nil || second["project"] != nil {
		t.Fatalf("%s", mustJSON(body))
	}
	raw := mustJSON(body)
	for _, absent := range []string{`"createdAt"`, `"createdBy"`, `"stationName"`, `"description"`} {
		if strings.Contains(raw, absent) {
			t.Fatalf("unexpected %s in %s", absent, raw)
		}
	}
	if first["claim"] != nil || second["claim"] != nil {
		t.Fatalf("unclaimed items should have claim null: %s", raw)
	}
	if len(fake.lists) != 1 || fake.lists[0].stationID != "" || fake.lists[0].projectID != "" {
		t.Fatalf("%+v", fake.lists)
	}

	many := make([]board.ProjectedItem, 201)
	for i := range many {
		many[i] = board.ProjectedItem{Item: board.Item{ID: itemInbox, Title: "T", Status: "in_progress", StatusChangedAt: when}}
	}
	many[0].Title = "newest"
	many[199].Title = "last"
	many[200].Title = "dropped"
	fake.listed = many
	body = structured(t, callTool(t, cs, "list_items", map[string]any{}))
	items, _ = body["items"].([]any)
	if len(items) != 200 || items[0].(map[string]any)["title"] != "newest" || items[199].(map[string]any)["title"] != "last" {
		t.Fatalf("len %d %s", len(items), mustJSON(body))
	}
}

func TestListItemsFilter(t *testing.T) {
	station := stationID
	a := board.ProjectedItem{Item: board.Item{ID: itemInbox, Title: "A", Status: "in_progress", StatusChangedAt: when}}
	b := board.ProjectedItem{Item: board.Item{ID: itemAtStation, Title: "B", StationID: &station, Status: "in_progress", StatusChangedAt: when}}
	fake := &fakeBoard{listedBy: map[string][]board.ProjectedItem{
		"inbox":   {a},
		stationID: {b},
	}}
	cs := connectBoard(t, fake, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada Lovelace"})
	inbox := structured(t, callTool(t, cs, "list_items", map[string]any{"stationId": "inbox"}))
	inboxItems, _ := inbox["items"].([]any)
	if len(inboxItems) != 1 || inboxItems[0].(map[string]any)["title"] != "A" || inboxItems[0].(map[string]any)["stationId"] != nil {
		t.Fatalf("%s", mustJSON(inbox))
	}
	placed := structured(t, callTool(t, cs, "list_items", map[string]any{"stationId": stationID}))
	placedItems, _ := placed["items"].([]any)
	if len(placedItems) != 1 || placedItems[0].(map[string]any)["title"] != "B" || placedItems[0].(map[string]any)["stationId"] != stationID {
		t.Fatalf("%s", mustJSON(placed))
	}
	unknown := structured(t, callTool(t, cs, "list_items", map[string]any{"stationId": unknownStation}))
	unknownItems, ok := unknown["items"].([]any)
	if !ok || len(unknownItems) != 0 {
		t.Fatalf("%s", mustJSON(unknown))
	}
	if len(fake.lists) != 3 || fake.lists[0].stationID != "inbox" || fake.lists[1].stationID != stationID || fake.lists[2].stationID != unknownStation {
		t.Fatalf("%+v", fake.lists)
	}
	for _, call := range fake.lists {
		if call.projectID != "" {
			t.Fatalf("%+v", fake.lists)
		}
	}
}

func TestListItemsEitherSignIn(t *testing.T) {
	a := board.ProjectedItem{Item: board.Item{ID: itemInbox, Title: "A", Status: "in_progress", StatusChangedAt: when}}
	fake := &fakeBoard{listed: []board.ProjectedItem{a}}
	// OAuth and an API key both arrive as a signed-in user.
	for _, user := range []User{
		{ID: userID, Email: "ada@example.com", DisplayName: "Ada Lovelace"},
		{ID: "22222222-2222-4222-8222-222222222222", Email: "grace@example.com", DisplayName: "Grace Hopper"},
	} {
		cs := connectBoard(t, fake, user)
		body := structured(t, callTool(t, cs, "list_items", map[string]any{}))
		items, _ := body["items"].([]any)
		if len(items) != 1 || items[0].(map[string]any)["title"] != "A" {
			t.Fatalf("%s %s", user.ID, mustJSON(body))
		}
		raw := mustJSON(structured(t, callTool(t, cs, "create_item", map[string]any{"title": "Add search"})))
		if !strings.Contains(raw, `"stationId":null`) || !strings.Contains(raw, `"project":null`) || fake.creates[len(fake.creates)-1].in.UserID != user.ID {
			t.Fatalf("%s %s %+v", user.ID, raw, fake.creates)
		}
		projects := structured(t, callTool(t, cs, "list_projects", map[string]any{}))
		if _, ok := projects["projects"].([]any); !ok {
			t.Fatalf("%s %s", user.ID, mustJSON(projects))
		}
	}
}

func TestListItemsErrors(t *testing.T) {
	user := User{ID: userID, Email: "ada@example.com", DisplayName: "Ada Lovelace"}
	fake := &fakeBoard{}
	cs := connectBoard(t, fake, user)
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "stationId must be a station id or inbox"}, "invalid_request: stationId must be a station id or inbox"},
		{&board.APIError{Status: http.StatusBadRequest, Code: "invalid_request"}, "invalid_request: invalid request"},
		{&board.APIError{Status: http.StatusInternalServerError, Code: "internal", Message: "board request failed"}, "unavailable: board request failed"},
		{errors.New("connection refused"), "unavailable: connection refused"},
		{context.DeadlineExceeded, "unavailable: board request timed out"},
		{fmtDecode(), "unavailable: decode board response: bad json"},
	} {
		fake.err = tc.err
		assertToolText(t, callToolOK(t, cs, "list_items", map[string]any{"stationId": "not-a-uuid"}), tc.want)
	}
	if len(fake.lists) != 6 {
		t.Fatalf("calls %d", len(fake.lists))
	}

	cs = connectBoard(t, nil, user)
	assertToolText(t, callToolOK(t, cs, "list_items", map[string]any{}), "unavailable: board is not configured")

	cs = connectBoard(t, fake, User{})
	before := len(fake.lists)
	assertToolText(t, callToolOK(t, cs, "list_items", map[string]any{}), "unavailable: no signed-in user")
	if len(fake.lists) != before {
		t.Fatalf("board calls %d", len(fake.lists))
	}
}

func TestListProjects(t *testing.T) {
	desc := "Printable maps"
	fake := &fakeBoard{projects: []board.Project{
		{ID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", Name: "Assemble"},
		{ID: projectGoblinery, Name: "Goblinery", Description: &desc},
	}}
	cs := connectBoard(t, fake, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada Lovelace"})
	body := structured(t, callTool(t, cs, "list_projects", map[string]any{}))
	projects, _ := body["projects"].([]any)
	if len(projects) != 2 {
		t.Fatalf("%s", mustJSON(body))
	}
	first := projects[0].(map[string]any)
	second := projects[1].(map[string]any)
	if first["name"] != "Assemble" || first["description"] != nil || second["name"] != "Goblinery" || second["description"] != desc || second["id"] != projectGoblinery {
		t.Fatalf("%s", mustJSON(body))
	}
	raw := mustJSON(body)
	if strings.Contains(raw, `"createdAt"`) || strings.Contains(raw, `"projects":null`) {
		t.Fatal(raw)
	}
	if fake.projectGets != 1 {
		t.Fatalf("calls %d", fake.projectGets)
	}

	fake.projects = nil
	body = structured(t, callTool(t, cs, "list_projects", map[string]any{}))
	projects, ok := body["projects"].([]any)
	if !ok || len(projects) != 0 {
		t.Fatalf("%s", mustJSON(body))
	}

	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "list_projects", Arguments: map[string]any{"extra": 1}})
	if err != nil || res == nil || !res.IsError {
		t.Fatalf("extra field %+v %v", res, err)
	}

	listed, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var found *mcp.Tool
	var create *mcp.Tool
	for _, tool := range listed.Tools {
		if tool.Name == "list_projects" {
			found = tool
		}
		if tool.Name == "create_item" {
			create = tool
		}
	}
	if found == nil || found.Annotations == nil || !found.Annotations.ReadOnlyHint || found.Annotations.DestructiveHint == nil || *found.Annotations.DestructiveHint || !found.Annotations.IdempotentHint || found.Annotations.OpenWorldHint == nil || *found.Annotations.OpenWorldHint {
		t.Fatalf("annotations %+v", found)
	}
	if create == nil || !strings.Contains(create.Description, "list_projects") || !strings.Contains(create.Description, "A new item should belong to a project.") {
		t.Fatalf("create_item description %q", create.Description)
	}
}

func TestListProjectsErrors(t *testing.T) {
	user := User{ID: userID, Email: "ada@example.com", DisplayName: "Ada Lovelace"}
	fake := &fakeBoard{}
	cs := connectBoard(t, fake, user)
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&board.APIError{Status: http.StatusInternalServerError, Code: "internal", Message: "board request failed"}, "unavailable: board request failed"},
		{errors.New("connection refused"), "unavailable: connection refused"},
		{context.DeadlineExceeded, "unavailable: board request timed out"},
	} {
		fake.err = tc.err
		assertToolText(t, callToolOK(t, cs, "list_projects", map[string]any{}), tc.want)
	}
	if fake.projectGets != 3 {
		t.Fatalf("calls %d", fake.projectGets)
	}

	cs = connectBoard(t, nil, user)
	assertToolText(t, callToolOK(t, cs, "list_projects", map[string]any{}), "unavailable: board is not configured")

	cs = connectBoard(t, fake, User{})
	before := fake.projectGets
	assertToolText(t, callToolOK(t, cs, "list_projects", map[string]any{}), "unavailable: no signed-in user")
	if fake.projectGets != before {
		t.Fatalf("board calls %d", fake.projectGets)
	}
}

func TestCreateItemProject(t *testing.T) {
	fake := &fakeBoard{projects: []board.Project{{ID: projectGoblinery, Name: "Goblinery"}}}
	cs := connectBoard(t, fake, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada Lovelace"})
	body := structured(t, callTool(t, cs, "create_item", map[string]any{"title": "Pan the map", "projectId": projectGoblinery}))
	item, _ := body["item"].(map[string]any)
	project, _ := item["project"].(map[string]any)
	if item["title"] != "Pan the map" || project["id"] != projectGoblinery || project["name"] != "Goblinery" {
		t.Fatalf("%s", mustJSON(body))
	}
	if len(fake.creates) != 1 || fake.creates[0].in.ProjectID == nil || *fake.creates[0].in.ProjectID != projectGoblinery {
		t.Fatalf("%+v", fake.creates)
	}

	for _, id := range []string{"", "bad", unknownProject} {
		assertToolText(t, callToolOK(t, cs, "create_item", map[string]any{"title": "Pan", "projectId": id}), "invalid_request: projectId must name a stored project")
	}
	if len(fake.creates) != 2 {
		t.Fatalf("board calls %d", len(fake.creates))
	}
	if fake.creates[1].in.ProjectID == nil || *fake.creates[1].in.ProjectID != unknownProject {
		t.Fatalf("%+v", fake.creates)
	}
}

func TestListItemsProject(t *testing.T) {
	p1 := &board.ProjectRef{ID: projectGoblinery, Name: "Goblinery"}
	p2 := &board.ProjectRef{ID: projectOther, Name: "Assemble"}
	one := board.ProjectedItem{Item: board.Item{ID: itemInbox, Title: "P1", Status: "in_progress", StatusChangedAt: when}, Project: p1}
	two := board.ProjectedItem{Item: board.Item{ID: itemAtStation, Title: "P2", Status: "in_progress", StatusChangedAt: when}, Project: p2}
	none := board.ProjectedItem{Item: board.Item{ID: "55555555-5555-4555-8555-555555555555", Title: "None", Status: "in_progress", StatusChangedAt: when}}
	fake := &fakeBoard{listed: []board.ProjectedItem{one, two, none}}
	cs := connectBoard(t, fake, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada Lovelace"})

	body := structured(t, callTool(t, cs, "list_items", map[string]any{"projectId": projectGoblinery}))
	items, _ := body["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["title"] != "P1" {
		t.Fatalf("%s", mustJSON(body))
	}
	project, _ := items[0].(map[string]any)["project"].(map[string]any)
	if project["id"] != projectGoblinery || project["name"] != "Goblinery" {
		t.Fatalf("%s", mustJSON(body))
	}

	body = structured(t, callTool(t, cs, "list_items", map[string]any{"projectId": "none"}))
	items, _ = body["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["title"] != "None" || items[0].(map[string]any)["project"] != nil {
		t.Fatalf("%s", mustJSON(body))
	}

	fake.listedBy = map[string][]board.ProjectedItem{
		"inbox|" + projectGoblinery: {one},
	}
	body = structured(t, callTool(t, cs, "list_items", map[string]any{"stationId": "inbox", "projectId": projectGoblinery}))
	items, _ = body["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["title"] != "P1" {
		t.Fatalf("%s", mustJSON(body))
	}
	last := fake.lists[len(fake.lists)-1]
	if last.stationID != "inbox" || last.projectID != projectGoblinery {
		t.Fatalf("%+v", last)
	}

	body = structured(t, callTool(t, cs, "list_items", map[string]any{"projectId": unknownProject}))
	items, ok := body["items"].([]any)
	if !ok || len(items) != 0 {
		t.Fatalf("%s", mustJSON(body))
	}

	before := len(fake.lists)
	for _, id := range []string{"bad", "NONE", "not-a-uuid"} {
		assertToolText(t, callToolOK(t, cs, "list_items", map[string]any{"projectId": id}), "invalid_request: projectId must be a project id or none")
	}
	if len(fake.lists) != before {
		t.Fatalf("board calls %d", len(fake.lists))
	}
}

type workCall struct {
	role, stationID, userID, projectID string
	agent                              *string
}

type claimCall struct {
	itemID, role, userID string
	agent                *string
}

type releaseCall struct {
	itemID, userID string
}

type submitCall struct {
	itemID string
	in     board.NewArtifact
}

type inspectCall struct {
	itemID  string
	version int
	in      board.NewInspection
}

type messageCall struct {
	itemID string
	in     board.NewMessage
}

type reviewCall struct {
	itemID string
	in     board.ReviewDecision
}

type artifactCall struct {
	itemID    string
	version   int
	stationID string
}

type createCall struct {
	in board.NewItem
}

type listCall struct {
	stationID string
	projectID string
}

type projectCreateCall struct {
	in board.NewProject
}

type projectUpdateCall struct {
	projectID string
	in        board.ProjectPatch
}

type itemPatchCall struct {
	itemID string
	in     board.ItemProjectPatch
}

type rulesPutCall struct {
	projectID string
	in        board.ProjectRulesWrite
}

type fakeBoard struct {
	mu               sync.Mutex
	entries          map[string][]board.WorkEntry
	items            map[string]board.Item
	itemProjects     map[string]*board.ProjectRef
	projectRules     map[string]string
	projectRevisions map[string]int
	rulesGets        []string
	rulesPuts        []rulesPutCall
	artifacts        map[string][]board.ArtifactSummary
	messages         map[string][]board.Message
	err              error
	errOn            string
	work             []workCall
	order            []string
	claims           []claimCall
	releases         []releaseCall
	submits          []submitCall
	inspections      []inspectCall
	posts            []messageCall
	reviews          []reviewCall
	reviewed         board.Item
	reply            board.Artifact
	versions         map[string][]board.Artifact
	reads            []artifactCall
	creates          []createCall
	lists            []listCall
	created          board.ProjectedItem
	listed           []board.ProjectedItem
	listedBy         map[string][]board.ProjectedItem
	projects         []board.Project
	projectGets      int
	projectCreates   []projectCreateCall
	projectUpdates   []projectUpdateCall
	lines            []string
	stationsDown     bool
	workRules        map[string]string
	nextProject      int
	itemRevisions    map[string]int
	itemPatches      []itemPatchCall
	itemEditGets     int
	beforePatch      func()
}

func (f *fakeBoard) ListWork(_ context.Context, role, stationID, userID, projectID string, agent *string) (board.ListedWork, error) {
	f.work = append(f.work, workCall{role: role, stationID: stationID, userID: userID, projectID: projectID, agent: agent})
	if f.err != nil && (f.errOn == "" || f.errOn == "work") {
		return board.ListedWork{}, f.err
	}
	if stationID == unknownStation || projectID == unknownProject {
		return board.ListedWork{Work: []board.WorkEntry{}, Projects: []board.WorkProject{}}, nil
	}
	work := filterWork(f.entries[role], projectID)
	return board.ListedWork{Work: work, Projects: workProjects(work, f.workRules)}, nil
}

func filterWork(entries []board.WorkEntry, projectID string) []board.WorkEntry {
	if projectID == "" {
		return entries
	}
	out := make([]board.WorkEntry, 0, len(entries))
	for _, entry := range entries {
		switch {
		case projectID == "none" && entry.Item.Project == nil:
			out = append(out, entry)
		case entry.Item.Project != nil && entry.Item.Project.ID == projectID:
			out = append(out, entry)
		}
	}
	return out
}

func workProjects(entries []board.WorkEntry, rules map[string]string) []board.WorkProject {
	seen := map[string]board.WorkProject{}
	out := make([]board.WorkProject, 0)
	for _, entry := range entries {
		if entry.Item.Project == nil || entry.Item.Project.ID == "" {
			continue
		}
		id := entry.Item.Project.ID
		if _, ok := seen[id]; ok {
			continue
		}
		project := board.WorkProject{ID: id, Name: entry.Item.Project.Name, Rules: rules[id]}
		seen[id] = project
		out = append(out, project)
	}
	return out
}

func (f *fakeBoard) CreateItem(_ context.Context, in board.NewItem) (board.ProjectedItem, error) {
	f.creates = append(f.creates, createCall{in: in})
	if f.err != nil && (f.errOn == "" || f.errOn == "create") {
		return board.ProjectedItem{}, f.err
	}
	if f.created.ID != "" {
		return f.created, nil
	}
	item := board.ProjectedItem{Item: board.Item{
		ID: itemInbox, Title: in.Title, Description: in.Description, Source: in.Source,
		CreatedBy: "Ada Lovelace", CreatedAt: when, StationID: in.StationID,
		Status: "in_progress", StatusChangedAt: when,
	}}
	if in.ProjectID != nil {
		for _, project := range f.projects {
			if project.ID == *in.ProjectID {
				item.Project = &board.ProjectRef{ID: project.ID, Name: project.Name}
				return item, nil
			}
		}
		return board.ProjectedItem{}, &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "projectId must name a stored project"}
	}
	return item, nil
}

func (f *fakeBoard) ListItems(_ context.Context, stationID, projectID string) ([]board.ProjectedItem, error) {
	f.lists = append(f.lists, listCall{stationID: stationID, projectID: projectID})
	if f.err != nil && (f.errOn == "" || f.errOn == "list") {
		return nil, f.err
	}
	if stationID == unknownStation {
		return nil, nil
	}
	if f.listedBy != nil {
		if projectID != "" {
			if items, ok := f.listedBy[stationID+"|"+projectID]; ok {
				return items, nil
			}
			if stationID == "" {
				return f.listedBy[projectID], nil
			}
		}
		return f.listedBy[stationID], nil
	}
	if projectID == "" {
		return f.listed, nil
	}
	var out []board.ProjectedItem
	for _, item := range f.listed {
		switch {
		case projectID == "none" && item.Project == nil:
			out = append(out, item)
		case item.Project != nil && item.Project.ID == projectID:
			out = append(out, item)
		}
	}
	return out, nil
}

func (f *fakeBoard) ListProjects(_ context.Context) ([]board.Project, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.projectGets++
	if f.err != nil && (f.errOn == "" || f.errOn == "projects") {
		return nil, f.err
	}
	out := make([]board.Project, len(f.projects))
	copy(out, f.projects)
	return out, nil
}

func (f *fakeBoard) CreateProject(_ context.Context, in board.NewProject) (board.Project, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.projectCreates = append(f.projectCreates, projectCreateCall{in: in})
	if f.err != nil && (f.errOn == "" || f.errOn == "projectCreate") {
		return board.Project{}, f.err
	}
	line, err := f.resolveLine(in.LineID, in.SetLineID)
	if err != nil {
		return board.Project{}, err
	}
	if len(f.projects) >= 100 {
		return board.Project{}, &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "invalid request"}
	}
	for _, project := range f.projects {
		if strings.EqualFold(project.Name, in.Name) {
			return board.Project{}, &board.APIError{Status: http.StatusConflict, Code: "name_taken", Message: "name taken"}
		}
	}
	f.nextProject++
	created := board.Project{
		ID:          fmt.Sprintf("b2c4aaaa-aaaa-4aaa-8aaa-%012d", f.nextProject),
		Name:        in.Name,
		Description: in.Description,
		LineID:      line,
	}
	if created.Description != nil && *created.Description == "" {
		created.Description = nil
	}
	f.projects = append(f.projects, created)
	return created, nil
}

func (f *fakeBoard) UpdateProject(_ context.Context, projectID string, in board.ProjectPatch) (board.Project, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.projectUpdates = append(f.projectUpdates, projectUpdateCall{projectID: projectID, in: in})
	if f.err != nil && (f.errOn == "" || f.errOn == "projectUpdate") {
		return board.Project{}, f.err
	}
	idx := -1
	for i, project := range f.projects {
		if project.ID == projectID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return board.Project{}, &board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "project not found"}
	}
	line, err := f.resolveLine(in.LineID, in.SetLineID)
	if err != nil {
		return board.Project{}, err
	}
	updated := f.projects[idx]
	if in.SetLineID {
		updated.LineID = line
	}
	if in.Name != nil {
		for i, project := range f.projects {
			if i != idx && strings.EqualFold(project.Name, *in.Name) {
				return board.Project{}, &board.APIError{Status: http.StatusConflict, Code: "name_taken", Message: "name taken"}
			}
		}
		updated.Name = *in.Name
	}
	if in.SetDescription {
		updated.Description = in.Description
		if updated.Description != nil && *updated.Description == "" {
			updated.Description = nil
		}
	}
	f.projects[idx] = updated
	if f.itemProjects != nil {
		for itemID, ref := range f.itemProjects {
			if ref != nil && ref.ID == projectID {
				f.itemProjects[itemID] = &board.ProjectRef{ID: ref.ID, Name: updated.Name}
			}
		}
	}
	return updated, nil
}

func (f *fakeBoard) resolveLine(lineID *string, supplied bool) (*string, error) {
	if !supplied || lineID == nil {
		return nil, nil
	}
	if f.stationsDown {
		return nil, &board.APIError{Status: http.StatusInternalServerError, Code: "internal", Message: "internal error"}
	}
	if *lineID == "" {
		return nil, &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "invalid request"}
	}
	for _, id := range f.lines {
		if strings.EqualFold(id, *lineID) {
			found := id
			return &found, nil
		}
	}
	return nil, &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "invalid request"}
}

func (f *fakeBoard) GetItem(_ context.Context, itemID string) (board.ProjectedItem, error) {
	f.order = append(f.order, "item")
	if f.err != nil && f.errOn == "item" {
		return board.ProjectedItem{}, f.err
	}
	item, ok := f.items[itemID]
	if !ok {
		return board.ProjectedItem{}, &board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "item not found"}
	}
	return board.ProjectedItem{Item: item, Project: f.itemProjects[itemID]}, nil
}

func (f *fakeBoard) GetItemEdit(_ context.Context, itemID string) (board.ItemEdit, error) {
	f.itemEditGets++
	if f.err != nil && (f.errOn == "" || f.errOn == "itemEdit") {
		return board.ItemEdit{}, f.err
	}
	item, ok := f.items[itemID]
	if !ok {
		return board.ItemEdit{}, &board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "item not found"}
	}
	revision := 1
	if f.itemRevisions != nil {
		if n, ok := f.itemRevisions[itemID]; ok {
			revision = n
		}
	}
	return board.ItemEdit{ProjectedItem: board.ProjectedItem{Item: item, Project: cloneProject(f.itemProjects[itemID])}, Revision: revision}, nil
}

func (f *fakeBoard) PatchItemProject(_ context.Context, itemID string, in board.ItemProjectPatch) (board.ProjectedItem, error) {
	f.itemPatches = append(f.itemPatches, itemPatchCall{itemID: itemID, in: in})
	if f.beforePatch != nil {
		f.beforePatch()
	}
	if f.err != nil && (f.errOn == "" || f.errOn == "itemPatch") {
		return board.ProjectedItem{}, f.err
	}
	item, ok := f.items[itemID]
	if !ok {
		return board.ProjectedItem{}, &board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "item not found"}
	}
	revision := 1
	if f.itemRevisions != nil {
		if n, ok := f.itemRevisions[itemID]; ok {
			revision = n
		}
	}
	if in.Revision != revision {
		return board.ProjectedItem{}, &board.APIError{Status: http.StatusConflict, Code: "stale_revision", Message: "item was changed by someone else"}
	}
	if in.ProjectID != nil {
		found := false
		for _, project := range f.projects {
			if project.ID == *in.ProjectID {
				if f.itemProjects == nil {
					f.itemProjects = map[string]*board.ProjectRef{}
				}
				f.itemProjects[itemID] = &board.ProjectRef{ID: project.ID, Name: project.Name}
				found = true
				break
			}
		}
		if !found {
			return board.ProjectedItem{}, &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "projectId must name a stored project"}
		}
	} else if f.itemProjects != nil {
		f.itemProjects[itemID] = nil
	}
	return board.ProjectedItem{Item: item, Project: cloneProject(f.itemProjects[itemID])}, nil
}

func cloneProject(project *board.ProjectRef) *board.ProjectRef {
	if project == nil {
		return nil
	}
	copied := *project
	return &copied
}

func (f *fakeBoard) GetProjectRules(_ context.Context, projectID string) (string, error) {
	f.order = append(f.order, "rules")
	f.rulesGets = append(f.rulesGets, projectID)
	if f.err != nil && f.errOn == "rules" {
		return "", f.err
	}
	if f.projectRules == nil {
		return "", nil
	}
	return f.projectRules[projectID], nil
}

func (f *fakeBoard) GetProjectRulesState(_ context.Context, projectID string) (board.ProjectRules, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.order = append(f.order, "rules")
	f.rulesGets = append(f.rulesGets, projectID)
	if f.err != nil && (f.errOn == "" || f.errOn == "rules") {
		return board.ProjectRules{}, f.err
	}
	if !f.hasProject(projectID) {
		return board.ProjectRules{}, &board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "project not found"}
	}
	return f.rulesState(projectID), nil
}

func (f *fakeBoard) PutProjectRules(_ context.Context, projectID string, in board.ProjectRulesWrite) (board.ProjectRules, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rulesPuts = append(f.rulesPuts, rulesPutCall{projectID: projectID, in: in})
	if f.err != nil && (f.errOn == "" || f.errOn == "rulesPut") {
		return board.ProjectRules{}, f.err
	}
	if !f.hasProject(projectID) {
		return board.ProjectRules{}, &board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "project not found"}
	}
	current := f.rulesState(projectID)
	if in.Revision != current.Revision {
		return board.ProjectRules{}, &board.APIError{Status: http.StatusConflict, Code: "stale_revision", Message: "rules revision is stale"}
	}
	if in.Rules == current.Rules {
		return current, nil
	}
	if f.projectRules == nil {
		f.projectRules = map[string]string{}
	}
	if f.projectRevisions == nil {
		f.projectRevisions = map[string]int{}
	}
	f.projectRules[projectID] = in.Rules
	f.projectRevisions[projectID] = current.Revision + 1
	return board.ProjectRules{Rules: in.Rules, Revision: current.Revision + 1}, nil
}

func (f *fakeBoard) hasProject(projectID string) bool {
	for _, project := range f.projects {
		if project.ID == projectID {
			return true
		}
	}
	return false
}

func (f *fakeBoard) rulesState(projectID string) board.ProjectRules {
	rules := ""
	if f.projectRules != nil {
		rules = f.projectRules[projectID]
	}
	revision := 0
	if f.projectRevisions != nil {
		revision = f.projectRevisions[projectID]
	} else if rules != "" {
		revision = 1
	}
	return board.ProjectRules{Rules: rules, Revision: revision}
}

func (f *fakeBoard) GetArtifact(_ context.Context, itemID string, version int, stationID string) (board.Artifact, error) {
	f.order = append(f.order, "artifact")
	f.reads = append(f.reads, artifactCall{itemID, version, stationID})
	if f.err != nil && f.errOn == "artifact" {
		return board.Artifact{}, f.err
	}
	for _, art := range f.versions[itemID] {
		if art.Version == version && art.StationID == stationID {
			return art, nil
		}
	}
	return board.Artifact{}, &board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "artifact not found"}
}

func (f *fakeBoard) ListArtifacts(_ context.Context, itemID string) ([]board.ArtifactSummary, error) {
	f.order = append(f.order, "artifacts")
	if f.err != nil && f.errOn == "artifacts" {
		return nil, f.err
	}
	return f.artifacts[itemID], nil
}

func (f *fakeBoard) ListMessages(_ context.Context, itemID string) ([]board.Message, error) {
	f.order = append(f.order, "messages")
	if f.err != nil && f.errOn == "messages" {
		return nil, f.err
	}
	return f.messages[itemID], nil
}

func (f *fakeBoard) ClaimWork(_ context.Context, itemID, role, userID string, agent *string) (board.Claim, error) {
	f.claims = append(f.claims, claimCall{itemID: itemID, role: role, userID: userID, agent: agent})
	if f.err != nil && (f.errOn == "" || f.errOn == "claim") {
		return board.Claim{}, f.err
	}
	claim := board.Claim{By: "Ada", Role: role, ExpiresAt: "2026-12-13T14:30:00Z"}
	if agent != nil && strings.TrimSpace(*agent) != "" {
		claim.Agent = &board.ClaimAgent{ID: "7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", Name: strings.TrimSpace(*agent)}
	}
	return claim, nil
}

func (f *fakeBoard) ReleaseWork(_ context.Context, itemID, userID string) error {
	f.releases = append(f.releases, releaseCall{itemID: itemID, userID: userID})
	if f.err != nil && (f.errOn == "" || f.errOn == "release") {
		return f.err
	}
	return nil
}

func (f *fakeBoard) SubmitArtifact(_ context.Context, itemID string, in board.NewArtifact) (board.Artifact, error) {
	f.submits = append(f.submits, submitCall{itemID: itemID, in: in})
	if f.err != nil && (f.errOn == "" || f.errOn == "submit") {
		return board.Artifact{}, f.err
	}
	if f.reply.Version != 0 {
		return f.reply, nil
	}
	typ := "text"
	if in.Type != nil {
		typ = *in.Type
	}
	return board.Artifact{
		Version: 1, StationID: stationID, Type: typ, Status: "current",
		Content: in.Content, Note: in.Note, CreatedBy: "Ada", CreatedAt: when,
		Agent: namedBoardAgent(in.Agent),
	}, nil
}

func (f *fakeBoard) CreateMessage(_ context.Context, itemID string, in board.NewMessage) (board.Message, error) {
	f.posts = append(f.posts, messageCall{itemID: itemID, in: in})
	if f.err != nil && (f.errOn == "" || f.errOn == "message") {
		return board.Message{}, f.err
	}
	return board.Message{
		ID: "88888888-8888-4888-8888-888888888888", Kind: in.Kind, Role: in.Role,
		Author: "Ada", Body: in.Body, ReplyTo: in.ReplyTo, CreatedAt: when,
	}, nil
}

func (f *fakeBoard) RecordInspection(_ context.Context, itemID string, version int, in board.NewInspection) (board.Artifact, error) {
	f.inspections = append(f.inspections, inspectCall{itemID: itemID, version: version, in: in})
	if f.err != nil && (f.errOn == "" || f.errOn == "inspect") {
		return board.Artifact{}, f.err
	}
	if f.reply.Version != 0 {
		return f.reply, nil
	}
	var findings []board.Finding
	if in.Findings != nil {
		for _, finding := range *in.Findings {
			findings = append(findings, board.Finding(finding))
		}
	}
	return board.Artifact{
		Version: version, StationID: stationID, Type: "text", Status: "current",
		Content: "The rate limit is 100 requests a minute.", Note: nil, CreatedBy: "Ada", CreatedAt: when,
		Inspections: []board.Inspection{{
			By: "Ada", UserID: in.UserID, Kind: in.Kind, Verdict: in.Verdict,
			Findings: findings, Summary: in.Summary, At: when, Agent: namedBoardAgent(in.Agent),
		}},
	}, nil
}

func namedBoardAgent(agent *string) *board.ClaimAgent {
	if agent == nil {
		return nil
	}
	name := strings.TrimSpace(*agent)
	if name == "" {
		return nil
	}
	id := "7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	switch strings.ToLower(name) {
	case "proposal writer":
		name = "Proposal writer"
	case "size checker":
		id = "51d0aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
		name = "Size checker"
	}
	return &board.ClaimAgent{ID: id, Name: name}
}

func (f *fakeBoard) ReviewItem(_ context.Context, itemID string, in board.ReviewDecision) (board.Item, error) {
	f.reviews = append(f.reviews, reviewCall{itemID: itemID, in: in})
	if f.err != nil && (f.errOn == "" || f.errOn == "review") {
		return board.Item{}, f.err
	}
	if f.reviewed.ID != "" {
		return f.reviewed, nil
	}
	station := stationID
	item := board.Item{
		ID: itemID, Title: "Rate limit", CreatedBy: "Ada", CreatedAt: when,
		Status: "in_progress", StatusChangedAt: when, StationID: &station,
	}
	switch in.Decision {
	case "approve":
		item.Status = "done"
		item.StationID = nil
	case "request_changes":
		item.Status = "changes_requested"
	case "send_back":
		item.StationID = in.TargetStationID
	}
	return item, nil
}

func connectBoard(t *testing.T, b Board, user User) *mcp.ClientSession {
	t.Helper()
	ctx := WithUser(context.Background(), user)
	srv, err := newServer(all(Deps{Board: b}), "test", nil, true)
	if err != nil {
		t.Fatal(err)
	}
	st, ct := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "v0"}, nil).Connect(context.Background(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cs.Close()
		_ = ss.Wait()
	})
	return cs
}

func callTool(t *testing.T, cs *mcp.ClientSession, name string, args any) *mcp.CallToolResult {
	t.Helper()
	res := callToolOK(t, cs, name, args)
	if res.IsError {
		t.Fatalf("%s %s", name, toolText(res))
	}
	return res
}

func callToolOK(t *testing.T, cs *mcp.ClientSession, name string, args any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s protocol error %v", name, err)
	}
	return res
}

func assertToolText(t *testing.T, res *mcp.CallToolResult, want string) {
	t.Helper()
	if res == nil || !res.IsError || toolText(res) != want {
		t.Fatalf("got %q want %q isError %v", toolText(res), want, res != nil && res.IsError)
	}
}

func toolText(res *mcp.CallToolResult) string {
	if res == nil || len(res.Content) == 0 {
		return ""
	}
	text, _ := res.Content[0].(*mcp.TextContent)
	if text == nil {
		return ""
	}
	return text.Text
}

func structured(t *testing.T, res *mcp.CallToolResult) map[string]any {
	t.Helper()
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("%s %v", raw, err)
	}
	return body
}

func mustJSON(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return err.Error()
	}
	return string(raw)
}
