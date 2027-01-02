package httpapi_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/Izmno/assemble/services/mcp/internal/board"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/config"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/httpapi" // pragma: allowlist secret
)

func TestListWorkSameForTokenAndKey(t *testing.T) {
	const station = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	const userID = "11111111-1111-4111-8111-111111111111"
	var mu sync.Mutex
	var hits []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		mu.Lock()
		hits = append(hits, r.URL.EscapedPath()+"?"+q.Encode())
		mu.Unlock()
		if r.Method != http.MethodGet || r.URL.Path != "/v1/work" || q.Get("role") != "builder" || q.Get("stationId") != station || q.Get("userId") != userID {
			http.Error(w, "bad work request", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"work":[{"item":{"id":"33333333-3333-4333-8333-333333333333","title":"Rate limit","description":null,"source":null,"createdBy":"Ada","createdAt":"2026-12-13T12:00:00Z","stationId":"`+station+`","status":"in_progress","statusChangedAt":"2026-12-13T12:00:00Z","claim":null},"station":{"id":"`+station+`","name":"Spec","artifact":"Spec page"},"instructions":{"guidelines":"Write it.","role":"builder"},"currentArtifact":null,"feedback":[],"claim":null}]}`)
	}))
	defer srv.Close()

	rg := newRig(t, nil)
	cfg := config.Config{PublicURL: "https://assemble.example.com/mcp"}
	cfg.OIDC.Issuer = rg.idp.URL
	h, err := httpapi.New(cfg, rg.users, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), httpapi.WithBoard(board.New(srv.URL)))
	if err != nil {
		t.Fatal(err)
	}
	body := rpcBody("tools/call", 1, map[string]any{
		"name":      "list_work",
		"arguments": map[string]any{"role": "builder", "stationId": station},
		"_meta":     protocolMeta("", ""),
	})
	tokenHdr := authHdr(rg.token(t))
	tokenHdr["Mcp-Method"] = "tools/call"
	tokenHdr["Mcp-Name"] = "list_work"
	keyHdr := authHdr(fakeAPIKey)
	keyHdr["Mcp-Method"] = "tools/call"
	keyHdr["Mcp-Name"] = "list_work"
	token := call(h, http.MethodPost, "/mcp", tokenHdr, body)
	key := call(h, http.MethodPost, "/mcp", keyHdr, body)
	if token.Code != http.StatusOK || key.Code != http.StatusOK || token.Body.String() != key.Body.String() {
		t.Fatalf("token %d %s\nkey %d %s", token.Code, token.Body.String(), key.Code, key.Body.String())
	}
	if !strings.Contains(token.Body.String(), `"title":"Rate limit"`) || strings.Contains(token.Body.String(), `"isError":true`) {
		t.Fatal(token.Body.String())
	}
	if len(hits) != 2 || hits[0] != hits[1] || !strings.Contains(hits[0], "role=builder") || !strings.Contains(hits[0], "userId="+userID) {
		t.Fatal(hits)
	}
}

func TestClaimWorkSameForTokenAndKey(t *testing.T) {
	const itemID = "33333333-3333-4333-8333-333333333333"
	const userID = "11111111-1111-4111-8111-111111111111"
	var mu sync.Mutex
	var hits []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf, _ := io.ReadAll(r.Body)
		mu.Lock()
		hits = append(hits, r.Method+" "+r.URL.EscapedPath()+" "+r.Header.Get("Content-Type")+" "+string(buf))
		mu.Unlock()
		if r.Method != http.MethodPost || r.URL.Path != "/v1/work/"+itemID+"/claim" || r.Header.Get("Content-Type") != "application/json" {
			http.Error(w, "bad claim request", http.StatusBadRequest)
			return
		}
		var body struct {
			Role   string `json:"role"`
			UserID string `json:"userId"`
		}
		if json.Unmarshal(buf, &body) != nil || body.Role != "builder" || body.UserID != userID {
			http.Error(w, "bad claim body", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"claim":{"by":"Ada","role":"builder","expiresAt":"2026-12-13T14:30:00Z"}}`)
	}))
	defer srv.Close()

	rg := newRig(t, nil)
	cfg := config.Config{PublicURL: "https://assemble.example.com/mcp"}
	cfg.OIDC.Issuer = rg.idp.URL
	h, err := httpapi.New(cfg, rg.users, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), httpapi.WithBoard(board.New(srv.URL)))
	if err != nil {
		t.Fatal(err)
	}
	body := rpcBody("tools/call", 1, map[string]any{
		"name":      "claim_work",
		"arguments": map[string]any{"itemId": itemID, "role": "builder"},
		"_meta":     protocolMeta("", ""),
	})
	tokenHdr := authHdr(rg.token(t))
	tokenHdr["Mcp-Method"] = "tools/call"
	tokenHdr["Mcp-Name"] = "claim_work"
	keyHdr := authHdr(fakeAPIKey)
	keyHdr["Mcp-Method"] = "tools/call"
	keyHdr["Mcp-Name"] = "claim_work"
	token := call(h, http.MethodPost, "/mcp", tokenHdr, body)
	key := call(h, http.MethodPost, "/mcp", keyHdr, body)
	if token.Code != http.StatusOK || key.Code != http.StatusOK || token.Body.String() != key.Body.String() {
		t.Fatalf("token %d %s\nkey %d %s", token.Code, token.Body.String(), key.Code, key.Body.String())
	}
	if !strings.Contains(token.Body.String(), `"expiresAt":"2026-12-13T14:30:00Z"`) || strings.Contains(token.Body.String(), `"isError":true`) {
		t.Fatal(token.Body.String())
	}
	want := "POST /v1/work/" + itemID + "/claim application/json {\"role\":\"builder\",\"userId\":\"" + userID + "\"}"
	if len(hits) != 2 || hits[0] != hits[1] || hits[0] != want {
		t.Fatalf("%v\nwant %s", hits, want)
	}
}

func TestSubmitInspectionSameForTokenAndKey(t *testing.T) {
	const itemID = "33333333-3333-4333-8333-333333333333"
	const userID = "11111111-1111-4111-8111-111111111111"
	var mu sync.Mutex
	var hits []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf, _ := io.ReadAll(r.Body)
		mu.Lock()
		hits = append(hits, r.Method+" "+r.URL.EscapedPath()+" "+r.Header.Get("Content-Type")+" "+string(buf))
		mu.Unlock()
		if r.Method != http.MethodPost || r.URL.Path != "/v1/items/"+itemID+"/artifacts/1/inspection" || r.Header.Get("Content-Type") != "application/json" {
			http.Error(w, "bad inspection request", http.StatusBadRequest)
			return
		}
		var body struct {
			UserID  string `json:"userId"`
			Kind    string `json:"kind"`
			Verdict string `json:"verdict"`
		}
		if json.Unmarshal(buf, &body) != nil || body.UserID != userID || body.Kind != "agent" || body.Verdict != "pass" {
			http.Error(w, "bad inspection body", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"version":1,"stationId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","type":"text","status":"current","content":"The rate limit is 100 requests a minute.","note":null,"createdBy":"Ada","createdAt":"2026-12-13T12:00:00Z","inspections":[{"by":"Ada","userId":"`+userID+`","kind":"agent","verdict":"pass","findings":[],"summary":null,"at":"2026-12-13T12:00:00Z"}]}`)
	}))
	defer srv.Close()

	rg := newRig(t, nil)
	cfg := config.Config{PublicURL: "https://assemble.example.com/mcp"}
	cfg.OIDC.Issuer = rg.idp.URL
	h, err := httpapi.New(cfg, rg.users, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), httpapi.WithBoard(board.New(srv.URL)))
	if err != nil {
		t.Fatal(err)
	}
	body := rpcBody("tools/call", 1, map[string]any{
		"name": "submit_inspection",
		"arguments": map[string]any{
			"itemId":  itemID,
			"version": 1,
			"kind":    "agent",
			"verdict": "pass",
		},
		"_meta": protocolMeta("", ""),
	})
	tokenHdr := authHdr(rg.token(t))
	tokenHdr["Mcp-Method"] = "tools/call"
	tokenHdr["Mcp-Name"] = "submit_inspection"
	keyHdr := authHdr(fakeAPIKey)
	keyHdr["Mcp-Method"] = "tools/call"
	keyHdr["Mcp-Name"] = "submit_inspection"
	token := call(h, http.MethodPost, "/mcp", tokenHdr, body)
	key := call(h, http.MethodPost, "/mcp", keyHdr, body)
	if token.Code != http.StatusOK || key.Code != http.StatusOK || token.Body.String() != key.Body.String() {
		t.Fatalf("token %d %s\nkey %d %s", token.Code, token.Body.String(), key.Code, key.Body.String())
	}
	if !strings.Contains(token.Body.String(), `"kind":"agent"`) || strings.Contains(token.Body.String(), `"isError":true`) {
		t.Fatal(token.Body.String())
	}
	want := "POST /v1/items/" + itemID + "/artifacts/1/inspection application/json {\"userId\":\"" + userID + "\",\"kind\":\"agent\",\"verdict\":\"pass\"}"
	if len(hits) != 2 || hits[0] != hits[1] || hits[0] != want {
		t.Fatalf("%v\nwant %s", hits, want)
	}
}

func TestPostMessageSameForTokenAndKey(t *testing.T) {
	const itemID = "33333333-3333-4333-8333-333333333333"
	const userID = "11111111-1111-4111-8111-111111111111"
	var mu sync.Mutex
	var gets int
	var posts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/items/"+itemID:
			mu.Lock()
			gets++
			mu.Unlock()
			_, _ = io.WriteString(w, `{"id":"`+itemID+`","title":"Rate limit","createdBy":"Ada","createdAt":"2026-12-13T12:00:00Z","stationId":null,"status":"in_progress","statusChangedAt":"2026-12-13T12:00:00Z","claim":null}`)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/items/"+itemID+"/messages" && r.Header.Get("Content-Type") == "application/json":
			mu.Lock()
			posts = append(posts, string(buf))
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":"88888888-8888-4888-8888-888888888888","stationId":null,"kind":"comment","role":"builder","author":"Ada","body":"Per IP or per account?","replyTo":null,"resolved":false,"createdAt":"2026-12-13T12:00:00Z"}`)
		default:
			http.Error(w, "bad message request", http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	rg := newRig(t, nil)
	cfg := config.Config{PublicURL: "https://assemble.example.com/mcp"}
	cfg.OIDC.Issuer = rg.idp.URL
	h, err := httpapi.New(cfg, rg.users, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), httpapi.WithBoard(board.New(srv.URL)))
	if err != nil {
		t.Fatal(err)
	}
	body := rpcBody("tools/call", 1, map[string]any{
		"name": "post_message",
		"arguments": map[string]any{
			"itemId": itemID,
			"kind":   "comment",
			"body":   "Per IP or per account?",
		},
		"_meta": protocolMeta("", ""),
	})
	tokenHdr := authHdr(rg.token(t))
	tokenHdr["Mcp-Method"] = "tools/call"
	tokenHdr["Mcp-Name"] = "post_message"
	keyHdr := authHdr(fakeAPIKey)
	keyHdr["Mcp-Method"] = "tools/call"
	keyHdr["Mcp-Name"] = "post_message"
	token := call(h, http.MethodPost, "/mcp", tokenHdr, body)
	key := call(h, http.MethodPost, "/mcp", keyHdr, body)
	if token.Code != http.StatusOK || key.Code != http.StatusOK || token.Body.String() != key.Body.String() {
		t.Fatalf("token %d %s\nkey %d %s", token.Code, token.Body.String(), key.Code, key.Body.String())
	}
	if strings.Contains(token.Body.String(), `"isError":true`) || !strings.Contains(token.Body.String(), `"role":"builder"`) {
		t.Fatal(token.Body.String())
	}
	want := `{"kind":"comment","role":"builder","createdBy":"` + userID + `","body":"Per IP or per account?"}`
	if gets != 2 || len(posts) != 2 || posts[0] != want || posts[1] != want {
		t.Fatalf("gets %d posts %v", gets, posts)
	}
}

func TestReviewItemSameForTokenAndKey(t *testing.T) {
	const itemID = "33333333-3333-4333-8333-333333333333"
	const userID = "11111111-1111-4111-8111-111111111111"
	var mu sync.Mutex
	var hits []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf, _ := io.ReadAll(r.Body)
		mu.Lock()
		hits = append(hits, r.Method+" "+r.URL.EscapedPath()+" "+string(buf))
		mu.Unlock()
		if r.Method != http.MethodPost || r.URL.Path != "/v1/items/"+itemID+"/review" || r.Header.Get("Content-Type") != "application/json" {
			http.Error(w, "bad review request", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"`+itemID+`","title":"Rate limit","description":null,"source":null,"createdBy":"Ada","createdAt":"2026-12-13T12:00:00Z","stationId":null,"status":"done","statusChangedAt":"2026-12-13T12:00:00Z","claim":null}`)
	}))
	defer srv.Close()

	rg := newRig(t, nil)
	cfg := config.Config{PublicURL: "https://assemble.example.com/mcp"}
	cfg.OIDC.Issuer = rg.idp.URL
	h, err := httpapi.New(cfg, rg.users, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), httpapi.WithBoard(board.New(srv.URL)))
	if err != nil {
		t.Fatal(err)
	}
	body := rpcBody("tools/call", 1, map[string]any{
		"name": "review_item",
		"arguments": map[string]any{
			"itemId": itemID, "decision": "approve", "comment": "Looks good",
		},
		"_meta": protocolMeta("", ""),
	})
	tokenHdr := authHdr(rg.token(t))
	tokenHdr["Mcp-Method"] = "tools/call"
	tokenHdr["Mcp-Name"] = "review_item"
	keyHdr := authHdr(fakeAPIKey)
	keyHdr["Mcp-Method"] = "tools/call"
	keyHdr["Mcp-Name"] = "review_item"
	token := call(h, http.MethodPost, "/mcp", tokenHdr, body)
	key := call(h, http.MethodPost, "/mcp", keyHdr, body)
	if token.Code != http.StatusOK || key.Code != http.StatusOK || token.Body.String() != key.Body.String() {
		t.Fatalf("token %d %s\nkey %d %s", token.Code, token.Body.String(), key.Code, key.Body.String())
	}
	if strings.Contains(token.Body.String(), `"isError":true`) || !strings.Contains(token.Body.String(), `"status":"done"`) {
		t.Fatal(token.Body.String())
	}
	want := `POST /v1/items/` + itemID + `/review {"userId":"` + userID + `","decision":"approve","comment":"Looks good"}`
	if len(hits) != 2 || hits[0] != hits[1] || hits[0] != want || strings.Contains(hits[0], "kind") {
		t.Fatalf("%v\nwant %s", hits, want)
	}
}

func TestListProjectsSameForTokenAndKey(t *testing.T) {
	var mu sync.Mutex
	var hits []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits = append(hits, r.Method+" "+r.URL.EscapedPath())
		mu.Unlock()
		if r.Method != http.MethodGet || r.URL.Path != "/v1/projects" {
			http.Error(w, "bad projects request", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"projects":[{"id":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Assemble","description":null,"createdAt":"2026-12-13T12:00:00Z"},{"id":"7a31aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Goblinery","description":"Printable maps","createdAt":"2026-12-13T12:00:00Z"}]}`)
	}))
	defer srv.Close()

	rg := newRig(t, nil)
	cfg := config.Config{PublicURL: "https://assemble.example.com/mcp"}
	cfg.OIDC.Issuer = rg.idp.URL
	h, err := httpapi.New(cfg, rg.users, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), httpapi.WithBoard(board.New(srv.URL)))
	if err != nil {
		t.Fatal(err)
	}
	body := rpcBody("tools/call", 1, map[string]any{
		"name":      "list_projects",
		"arguments": map[string]any{},
		"_meta":     protocolMeta("", ""),
	})
	tokenHdr := authHdr(rg.token(t))
	tokenHdr["Mcp-Method"] = "tools/call"
	tokenHdr["Mcp-Name"] = "list_projects"
	keyHdr := authHdr(fakeAPIKey)
	keyHdr["Mcp-Method"] = "tools/call"
	keyHdr["Mcp-Name"] = "list_projects"
	token := call(h, http.MethodPost, "/mcp", tokenHdr, body)
	key := call(h, http.MethodPost, "/mcp", keyHdr, body)
	if token.Code != http.StatusOK || key.Code != http.StatusOK || token.Body.String() != key.Body.String() {
		t.Fatalf("token %d %s\nkey %d %s", token.Code, token.Body.String(), key.Code, key.Body.String())
	}
	if strings.Contains(token.Body.String(), `"isError":true`) || !strings.Contains(token.Body.String(), `"name":"Assemble"`) || !strings.Contains(token.Body.String(), `"description":null`) || !strings.Contains(token.Body.String(), `"name":"Goblinery"`) {
		t.Fatal(token.Body.String())
	}
	if len(hits) != 2 || hits[0] != hits[1] || hits[0] != "GET /v1/projects" {
		t.Fatal(hits)
	}

	itemID := "33333333-3333-4333-8333-333333333333"
	itemSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/items/"+itemID:
			_, _ = io.WriteString(w, `{"id":"`+itemID+`","title":"Rate limit","description":null,"source":null,"createdBy":"Ada","createdAt":"2026-12-13T12:00:00Z","stationId":null,"status":"in_progress","statusChangedAt":"2026-12-13T12:00:00Z","claim":null,"project":{"id":"7a31aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Goblinery"}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/items/"+itemID+"/artifacts":
			_, _ = io.WriteString(w, `{"artifacts":[]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/items/"+itemID+"/messages":
			_, _ = io.WriteString(w, `{"messages":[]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/projects/7a31aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa/rules":
			_, _ = io.WriteString(w, `{"rules":"Keep maps printable.","revision":1}`)
		default:
			http.Error(w, "bad item request", http.StatusBadRequest)
		}
	}))
	defer itemSrv.Close()
	h, err = httpapi.New(cfg, rg.users, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), httpapi.WithBoard(board.New(itemSrv.URL)))
	if err != nil {
		t.Fatal(err)
	}
	itemBody := rpcBody("tools/call", 1, map[string]any{
		"name":      "get_item",
		"arguments": map[string]any{"itemId": itemID},
		"_meta":     protocolMeta("", ""),
	})
	itemHdr := authHdr(rg.token(t))
	itemHdr["Mcp-Method"] = "tools/call"
	itemHdr["Mcp-Name"] = "get_item"
	got := call(h, http.MethodPost, "/mcp", itemHdr, itemBody)
	if got.Code != http.StatusOK || strings.Contains(got.Body.String(), `"isError":true`) || !strings.Contains(got.Body.String(), `"title":"Rate limit"`) || !strings.Contains(got.Body.String(), `"project":{"id":"7a31aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Goblinery"}`) || !strings.Contains(got.Body.String(), `"rules":"Keep maps printable."`) {
		t.Fatal(got.Body.String())
	}
}

func TestCreateProjectRequiresSignIn(t *testing.T) {
	rg := newRig(t, nil)
	body := rpcBody("tools/call", 1, map[string]any{
		"name":      "create_project",
		"arguments": map[string]any{"name": "Groundwork"},
		"_meta":     protocolMeta("", ""),
	})
	rec := call(rg.h, http.MethodPost, "/mcp", map[string]string{
		"Content-Type":         "application/json",
		"Accept":               "application/json, text/event-stream",
		"MCP-Protocol-Version": "2026-07-28",
		"Mcp-Method":           "tools/call",
		"Mcp-Name":             "create_project",
	}, body)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	body = rpcBody("tools/call", 1, map[string]any{
		"name":      "update_project",
		"arguments": map[string]any{"projectId": "b2c4aaaa-aaaa-4aaa-8aaa-000000000001", "name": "Other"},
		"_meta":     protocolMeta("", ""),
	})
	rec = call(rg.h, http.MethodPost, "/mcp", map[string]string{
		"Content-Type":         "application/json",
		"Accept":               "application/json, text/event-stream",
		"MCP-Protocol-Version": "2026-07-28",
		"Mcp-Method":           "tools/call",
		"Mcp-Name":             "update_project",
	}, body)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("update %d %s", rec.Code, rec.Body.String())
	}
	body = rpcBody("tools/call", 1, map[string]any{
		"name":      "set_item_project",
		"arguments": map[string]any{"itemId": "c1d2aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", "projectId": "7a31aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"},
		"_meta":     protocolMeta("", ""),
	})
	rec = call(rg.h, http.MethodPost, "/mcp", map[string]string{
		"Content-Type":         "application/json",
		"Accept":               "application/json, text/event-stream",
		"MCP-Protocol-Version": "2026-07-28",
		"Mcp-Method":           "tools/call",
		"Mcp-Name":             "set_item_project",
	}, body)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("set_item_project %d %s", rec.Code, rec.Body.String())
	}
	body = rpcBody("tools/call", 1, map[string]any{
		"name":      "get_project",
		"arguments": map[string]any{"projectId": "b2c4aaaa-aaaa-4aaa-8aaa-000000000001"},
		"_meta":     protocolMeta("", ""),
	})
	rec = call(rg.h, http.MethodPost, "/mcp", map[string]string{
		"Content-Type":         "application/json",
		"Accept":               "application/json, text/event-stream",
		"MCP-Protocol-Version": "2026-07-28",
		"Mcp-Method":           "tools/call",
		"Mcp-Name":             "get_project",
	}, body)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("get_project %d %s", rec.Code, rec.Body.String())
	}
}

func TestNilBoardIsUnavailable(t *testing.T) {
	rg := newRig(t, nil)
	hdr := authHdr(rg.token(t))
	hdr["Mcp-Method"] = "tools/call"
	hdr["Mcp-Name"] = "list_work"
	body := rpcBody("tools/call", 1, map[string]any{
		"name":      "list_work",
		"arguments": map[string]any{"role": "inspector"},
		"_meta":     protocolMeta("", ""),
	})
	rec := call(rg.h, http.MethodPost, "/mcp", hdr, body)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"isError":true`) || !strings.Contains(rec.Body.String(), "unavailable: board is not configured") || strings.Contains(rec.Body.String(), `"code":-32603`) {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	hdr["Mcp-Name"] = "get_item"
	body = rpcBody("tools/call", 1, map[string]any{
		"name":      "get_item",
		"arguments": map[string]any{"itemId": "33333333-3333-4333-8333-333333333333"},
		"_meta":     protocolMeta("", ""),
	})
	rec = call(rg.h, http.MethodPost, "/mcp", hdr, body)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "unavailable: board is not configured") || strings.Contains(rec.Body.String(), `"code":-32603`) {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}
