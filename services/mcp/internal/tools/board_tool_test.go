package tools

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Izmno/assemble/services/mcp/internal/board" // pragma: allowlist secret
)

const (
	userID         = "11111111-1111-4111-8111-111111111111"
	stationID      = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	unknownStation = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	itemAtStation  = "33333333-3333-4333-8333-333333333333"
	itemInbox      = "44444444-4444-4444-8444-444444444444"
	when           = "2026-12-13T12:00:00.123456Z"
)

func TestToolOrder(t *testing.T) {
	cs := connectBoard(t, &fakeBoard{}, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"})
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]struct{ readOnly, destructive, idempotent bool }{
		"get_item":     {readOnly: true, destructive: false, idempotent: true},
		"list_work":    {readOnly: true, destructive: false, idempotent: true},
		"claim_work":   {readOnly: false, destructive: false, idempotent: false},
		"release_work": {readOnly: false, destructive: true, idempotent: true},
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
	if strings.Join(names, ",") != "claim_work,get_item,list_work,release_work,whoami" {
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
			if strings.Contains(raw, `"itemId"`) || strings.Contains(raw, `"work":null`) || strings.Contains(raw, `"feedback":null`) {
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
	if !ok || len(work) != 0 || fake.work[len(fake.work)-1].stationID != unknownStation {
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
	if fake.order[0] != "item" || fake.order[1] != "artifacts" || fake.order[2] != "messages" {
		t.Fatal(fake.order)
	}

	raw = mustJSON(structured(t, callTool(t, cs, "get_item", map[string]any{"itemId": itemInbox})))
	if !strings.Contains(raw, `"stationId":null`) || !strings.Contains(raw, `"title":"Question"`) || !strings.Contains(raw, `"artifacts":[]`) || !strings.Contains(raw, `"where does this go?"`) {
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

func TestClaimWork(t *testing.T) {
	fake := &fakeBoard{}
	cs := connectBoard(t, fake, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"})
	for _, role := range []string{"builder", "inspector"} {
		body := structured(t, callTool(t, cs, "claim_work", map[string]any{"itemId": itemAtStation, "role": role}))
		claim, _ := body["claim"].(map[string]any)
		if len(body) != 1 || len(claim) != 3 || claim["by"] != "Ada" || claim["role"] != role || claim["expiresAt"] != "2026-12-13T14:30:00Z" {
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
	if len(fake.claims) != 12 {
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

func builderEntry() board.WorkEntry {
	station := stationID
	desc := "Limit requests."
	return board.WorkEntry{
		Item: board.Item{
			ID: itemAtStation, Title: "Rate limit", Description: &desc, CreatedBy: "Ada", CreatedAt: when,
			StationID: &station, Status: "in_progress", StatusChangedAt: when,
			Claim: &board.Claim{By: "Ada", Role: "builder", ExpiresAt: "2026-12-13T14:30:00Z"},
		},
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
		Item: board.Item{
			ID: itemAtStation, Title: "Rate limit", CreatedBy: "Ada", CreatedAt: when,
			StationID: &station, Status: "inspecting", StatusChangedAt: when,
		},
		Station:      board.WorkStation{ID: stationID, Name: "Spec", Artifact: "Spec page"},
		Instructions: board.WorkInstructions{Guidelines: "Check it.", Role: "inspector"},
	}
}

type workCall struct {
	role, stationID, userID string
}

type claimCall struct {
	itemID, role, userID string
}

type releaseCall struct {
	itemID, userID string
}

type fakeBoard struct {
	entries   map[string][]board.WorkEntry
	items     map[string]board.Item
	artifacts map[string][]board.ArtifactSummary
	messages  map[string][]board.Message
	err       error
	errOn     string
	work      []workCall
	order     []string
	claims    []claimCall
	releases  []releaseCall
}

func (f *fakeBoard) ListWork(_ context.Context, role, stationID, userID string) ([]board.WorkEntry, error) {
	f.work = append(f.work, workCall{role: role, stationID: stationID, userID: userID})
	if f.err != nil && (f.errOn == "" || f.errOn == "work") {
		return nil, f.err
	}
	if stationID == unknownStation {
		return nil, nil
	}
	return f.entries[role], nil
}

func (f *fakeBoard) GetItem(_ context.Context, itemID string) (board.Item, error) {
	f.order = append(f.order, "item")
	if f.err != nil && f.errOn == "item" {
		return board.Item{}, f.err
	}
	item, ok := f.items[itemID]
	if !ok {
		return board.Item{}, &board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "item not found"}
	}
	return item, nil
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

func (f *fakeBoard) ClaimWork(_ context.Context, itemID, role, userID string) (board.Claim, error) {
	f.claims = append(f.claims, claimCall{itemID: itemID, role: role, userID: userID})
	if f.err != nil && (f.errOn == "" || f.errOn == "claim") {
		return board.Claim{}, f.err
	}
	return board.Claim{By: "Ada", Role: role, ExpiresAt: "2026-12-13T14:30:00Z"}, nil
}

func (f *fakeBoard) ReleaseWork(_ context.Context, itemID, userID string) error {
	f.releases = append(f.releases, releaseCall{itemID: itemID, userID: userID})
	if f.err != nil && (f.errOn == "" || f.errOn == "release") {
		return f.err
	}
	return nil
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
