package stations_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Izmno/assemble/services/board/internal/stations" // pragma: allowlist secret
)

func TestLineSortsAndRejects(t *testing.T) {
	var mode string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/stations" || r.Method != http.MethodGet || r.URL.Query().Get("lineId") != "" {
			http.NotFound(w, r)
			return
		}
		switch mode {
		case "bad":
			_, _ = io.WriteString(w, `{`)
		case "status":
			w.WriteHeader(http.StatusBadGateway)
			_, _ = io.WriteString(w, `{"error":{"code":"internal","message":"down"}}`)
		default:
			_, _ = io.WriteString(w, `{"stations":[{"id":"b","position":2,"name":"Build"},{"id":"a","position":1},{"id":"c","position":2}]}`)
		}
	}))
	t.Cleanup(srv.Close)
	c := stations.New(srv.URL + "/")
	ids, err := c.Line(context.Background())
	if err != nil || len(ids) != 3 || ids[0] != "a" || ids[1] != "b" || ids[2] != "c" {
		t.Fatalf("%v %v", err, ids)
	}
	mode = "status"
	if _, err = stations.NewWithClient(srv.URL, nil).Line(context.Background()); err == nil || !strings.Contains(err.Error(), "502") {
		t.Fatal(err)
	}
	mode = "bad"
	if _, err = c.Line(context.Background()); err == nil || !strings.Contains(err.Error(), "decode") {
		t.Fatal(err)
	}
}

func TestSendBack(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.EscapedPath()
		switch {
		case strings.HasSuffix(r.URL.EscapedPath(), "/missing/config"):
			http.NotFound(w, r)
		case strings.Contains(r.URL.EscapedPath(), "/down/"):
			w.WriteHeader(http.StatusInternalServerError)
		case strings.Contains(r.URL.EscapedPath(), "/bad/"):
			_, _ = io.WriteString(w, `{`)
		default:
			_, _ = io.WriteString(w, `{"sendBack":"previous_only","guidelines":"keep","inspector":{"enabled":true,"blocksApproval":true}}`)
		}
	}))
	t.Cleanup(srv.Close)
	c := stations.New(srv.URL + "/")
	rule, err := c.SendBack(context.Background(), "a/b")
	if err != nil || rule != "previous_only" || got != "/v1/stations/a%2Fb/config" {
		t.Fatalf("%v %s path %s", err, rule, got)
	}
	if _, err = c.SendBack(context.Background(), "missing"); !errors.Is(err, stations.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err = c.SendBack(context.Background(), "down"); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatal(err)
	}
	if _, err = c.SendBack(context.Background(), "bad"); err == nil || !strings.Contains(err.Error(), "decode") {
		t.Fatal(err)
	}
	insp, err := c.Inspector(context.Background(), "a/b")
	if err != nil || !insp.Enabled || !insp.BlocksApproval {
		t.Fatalf("%v %+v", err, insp)
	}
	if _, err = c.Inspector(context.Background(), "missing"); !errors.Is(err, stations.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err = c.Inspector(context.Background(), "down"); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatal(err)
	}
	if _, err = c.Inspector(context.Background(), "bad"); err == nil || !strings.Contains(err.Error(), "decode") {
		t.Fatal(err)
	}
}

func TestAgentsListsAndRejects(t *testing.T) {
	var mode string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/agents" || r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		switch mode {
		case "bad":
			_, _ = io.WriteString(w, `{`)
		case "status":
			w.WriteHeader(http.StatusBadGateway)
		case "empty":
			_, _ = io.WriteString(w, `{"agents":[]}`)
		default:
			_, _ = io.WriteString(w, `{"agents":[{"id":"7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Proposal writer"}]}`)
		}
	}))
	t.Cleanup(srv.Close)
	c := stations.New(srv.URL + "/")
	got, err := c.Agents(context.Background())
	if err != nil || len(got) != 1 || got[0].ID != "7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" || got[0].Name != "Proposal writer" {
		t.Fatalf("%v %+v", err, got)
	}
	mode = "empty"
	got, err = c.Agents(context.Background())
	if err != nil || len(got) != 0 {
		t.Fatalf("empty %v %+v", err, got)
	}
	mode = "status"
	if _, err = c.Agents(context.Background()); err == nil || !strings.Contains(err.Error(), "502") {
		t.Fatal(err)
	}
	mode = "bad"
	if _, err = c.Agents(context.Background()); err == nil || !strings.Contains(err.Error(), "decode") {
		t.Fatal(err)
	}
}

func TestLinesListsIDs(t *testing.T) {
	var mode string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/lines" || r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		switch mode {
		case "bad":
			_, _ = io.WriteString(w, `{`)
		case "status":
			w.WriteHeader(http.StatusBadGateway)
		default:
			_, _ = io.WriteString(w, `{"lines":[{"id":"6f1c2a90-4b8e-4d31-9c7a-1e5d8f0a2b46","name":"Main line"},{"id":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Other"}]}`)
		}
	}))
	t.Cleanup(srv.Close)
	c := stations.New(srv.URL + "/")
	ids, err := c.Lines(context.Background())
	if err != nil || len(ids) != 2 || ids[0] != "6f1c2a90-4b8e-4d31-9c7a-1e5d8f0a2b46" || ids[1] != "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" {
		t.Fatalf("%v %v", err, ids)
	}
	mode = "status"
	if _, err = c.Lines(context.Background()); err == nil || !strings.Contains(err.Error(), "502") {
		t.Fatal(err)
	}
	mode = "bad"
	if _, err = c.Lines(context.Background()); err == nil || !strings.Contains(err.Error(), "decode") {
		t.Fatal(err)
	}
}

func TestStationsAndConfig(t *testing.T) {
	var mode string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if mode == "bad" {
			_, _ = io.WriteString(w, `{`)
			return
		}
		if mode == "down" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/config") {
			if strings.Contains(r.URL.Path, "/missing/") {
				http.NotFound(w, r)
				return
			}
			_, _ = io.WriteString(w, `{"guidelines":"Be clear","sendBack":"none","builder":{"instructions":"Write"},"inspector":{"enabled":true,"blocksApproval":false,"instructions":"Check"}}`)
			return
		}
		_, _ = io.WriteString(w, `{"stations":[{"id":"b","position":2,"name":"Build","artifact":"Code"},{"id":"a","position":1,"name":"Spec","artifact":"Page"}]}`)
	}))
	t.Cleanup(srv.Close)
	c := stations.New(srv.URL)
	list, err := c.Stations(context.Background())
	if err != nil || len(list) != 2 || list[0].ID != "a" || list[0].Name != "Spec" || list[0].Artifact != "Page" || list[1].Name != "Build" || list[1].Artifact != "Code" {
		t.Fatalf("%v %+v", err, list)
	}
	cfg, err := c.Config(context.Background(), "a/b")
	if err != nil || cfg.Guidelines != "Be clear" || cfg.BuilderInstructions != "Write" || cfg.InspectorInstructions != "Check" || !cfg.InspectorEnabled {
		t.Fatalf("%v %+v", err, cfg)
	}
	if _, err = c.Config(context.Background(), "missing"); !errors.Is(err, stations.ErrNotFound) {
		t.Fatal(err)
	}
	mode = "down"
	if _, err = c.Stations(context.Background()); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatal(err)
	}
	if _, err = c.Config(context.Background(), "a"); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatal(err)
	}
	mode = "bad"
	if _, err = c.Stations(context.Background()); err == nil || !strings.Contains(err.Error(), "decode") {
		t.Fatal(err)
	}
	if _, err = c.Config(context.Background(), "a"); err == nil || !strings.Contains(err.Error(), "decode") {
		t.Fatal(err)
	}
}

func TestStationsWorker(t *testing.T) {
	const writer = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1"
	var mode string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/stations" || r.Method != http.MethodGet || r.URL.Query().Get("lineId") != "all" {
			http.NotFound(w, r)
			return
		}
		switch mode {
		case "null":
			_, _ = io.WriteString(w, `{"stations":[{"id":"a","position":1,"name":"Spec","artifact":"Page","worker":null}]}`)
		case "omitted":
			_, _ = io.WriteString(w, `{"stations":[{"id":"a","position":1,"name":"Spec","artifact":"Page"}]}`)
		default:
			_, _ = io.WriteString(w, `{"stations":[{"id":"b","position":2,"name":"Build","artifact":"Code","worker":null},{"id":"a","position":1,"name":"Spec","artifact":"Page","worker":{"id":"`+writer+`","name":"Proposal writer"}}]}`)
		}
	}))
	t.Cleanup(srv.Close)
	c := stations.New(srv.URL)
	list, err := c.Stations(context.Background())
	if err != nil || len(list) != 2 || list[0].ID != "a" || list[0].Worker == nil || list[0].Worker.ID != writer || list[0].Worker.Name != "Proposal writer" || list[1].Worker != nil {
		t.Fatalf("assigned %v %+v", err, list)
	}
	mode = "null"
	list, err = c.Stations(context.Background())
	if err != nil || len(list) != 1 || list[0].Worker != nil {
		t.Fatalf("null %v %+v", err, list)
	}
	mode = "omitted"
	list, err = c.Stations(context.Background())
	if err != nil || len(list) != 1 || list[0].Worker != nil {
		t.Fatalf("omitted %v %+v", err, list)
	}
}

func TestStationsReadsEveryLine(t *testing.T) {
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/stations" || r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		gotQuery = r.URL.Query().Get("lineId")
		_, _ = io.WriteString(w, `{"stations":[
			{"id":"build","lineId":"ground","position":1,"name":"Build","artifact":"Code"},
			{"id":"spec","lineId":"main","position":1,"name":"Spec","artifact":"Page"},
			{"id":"release","lineId":"ground","position":2,"name":"Release","artifact":"Ship"},
			{"id":"proposal","lineId":"main","position":2,"name":"Change proposal","artifact":"Note"}
		]}`)
	}))
	t.Cleanup(srv.Close)
	list, err := stations.New(srv.URL).Stations(context.Background())
	if err != nil || gotQuery != "all" || len(list) != 4 {
		t.Fatalf("%v query %q %+v", err, gotQuery, list)
	}
	if list[0].ID != "build" || list[1].ID != "release" || list[2].ID != "spec" || list[3].ID != "proposal" {
		t.Fatalf("order %+v", list)
	}
	if list[0].LineID != "ground" || list[2].LineID != "main" || list[1].Position != 2 {
		t.Fatalf("line %+v", list)
	}
}
