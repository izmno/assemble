package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var update = flag.Bool("update", false, "rewrite testdata/tools_list.golden.json")

// maxDescription is the budget for one rendered description, examples
// included, in characters. Every description is sent in every tools/list.
// create_item is allowed a longer published description.
const (
	maxDescription           = 2000
	maxCreateItemDescription = 2500
)

func descriptionLimit(name string) int {
	if name == "create_item" {
		return maxCreateItemDescription
	}
	return maxDescription
}

var toolName = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)+$`)

// TestConformance checks the documentation of every tool in all.
func TestConformance(t *testing.T) {
	if err := conformance(all(Deps{}), os.DirFS(".")); err != nil {
		t.Fatal(err)
	}
}

// TestGolden records the tools/list result a client receives.
func TestGolden(t *testing.T) {
	got := listTools(t, all(Deps{}), true)
	path := filepath.Join("testdata", "tools_list.golden.json")
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("tools/list changed; review it and run go test ./services/mcp/... -update\n--- got\n%s", got)
	}
}

func TestNewServer(t *testing.T) {
	if _, err := NewServer(Deps{}, nil); err != nil {
		t.Fatal(err)
	}
}

// TestVersion covers MCP-VER-01 through MCP-VER-04 and every version row
// of the spec matrix: set, trimmed, unset, empty, and whitespace.
func TestVersion(t *testing.T) {
	fallback := buildVersion(t)
	cases := []struct {
		name  string
		unset bool
		value string
		want  string
	}{
		{name: "release", value: "v0.1.5", want: "v0.1.5"},
		{name: "main sha", value: "main-dff6f48adcb3", want: "main-dff6f48adcb3"},
		{name: "dev", value: "dev", want: "dev"},
		{name: "trimmed", value: " dev ", want: "dev"},
		{name: "unset", unset: true, want: fallback},
		{name: "empty", value: "", want: fallback},
		{name: "whitespace", value: "   ", want: fallback},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.unset {
				unsetAssembleVersion(t)
			} else {
				t.Setenv("ASSEMBLE_VERSION", tc.value)
			}
			if got := version(); got != tc.want {
				t.Fatalf("version() = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestServerInfo covers MCP-VER-05: a connecting client always sees the
// server name assemble, and the version chosen from ASSEMBLE_VERSION.
func TestServerInfo(t *testing.T) {
	fallback := buildVersion(t)
	cases := []struct {
		name  string
		unset bool
		value string
		want  string
	}{
		{name: "release", value: "v0.1.5", want: "v0.1.5"},
		{name: "trimmed", value: " dev ", want: "dev"},
		{name: "unset", unset: true, want: fallback},
		{name: "blank", value: "   ", want: fallback},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.unset {
				unsetAssembleVersion(t)
			} else {
				t.Setenv("ASSEMBLE_VERSION", tc.value)
			}
			cs := connectServer(t)
			info := cs.InitializeResult().ServerInfo
			if info == nil || info.Name != "assemble" || info.Version != tc.want {
				t.Fatalf("serverInfo = %+v, want name assemble version %q", info, tc.want)
			}
		})
	}
}

// TestGoldenAssembleVersion covers MCP-VER-06: every tool name, description,
// schema, and annotation stays the golden result when ASSEMBLE_VERSION is set.
// The golden file's _meta.serverInfo.version is the fixture value "test".
func TestGoldenAssembleVersion(t *testing.T) {
	t.Setenv("ASSEMBLE_VERSION", "v0.1.5")
	cs := connectServer(t)
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Tools == nil {
		res.Tools = []*mcp.Tool{}
	}
	got, err := json.Marshal(res.Tools)
	if err != nil {
		t.Fatal(err)
	}
	wantRaw, err := os.ReadFile(filepath.Join("testdata", "tools_list.golden.json"))
	if err != nil {
		t.Fatal(err)
	}
	var want struct {
		Tools json.RawMessage `json:"tools"`
	}
	if err := json.Unmarshal(wantRaw, &want); err != nil {
		t.Fatal(err)
	}
	var gotTools, wantTools any
	if err := json.Unmarshal(got, &gotTools); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(want.Tools, &wantTools); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotTools, wantTools) {
		t.Fatalf("tools/list tools changed with ASSEMBLE_VERSION set")
	}
}

func buildVersion(t *testing.T) string {
	t.Helper()
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "(devel)"
}

func unsetAssembleVersion(t *testing.T) {
	t.Helper()
	t.Setenv("ASSEMBLE_VERSION", "placeholder")
	if err := os.Unsetenv("ASSEMBLE_VERSION"); err != nil {
		t.Fatal(err)
	}
}

func connectServer(t *testing.T) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	srv, err := NewServer(Deps{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	st, ct := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "v0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cs.Close()
		_ = ss.Wait()
	})
	return cs
}

// conformance returns every rule a tool in list breaks. dir holds the
// package's .md and .examples.json files.
func conformance(list []Tool, dir fs.FS) error {
	var errs []error
	fail := func(name, format string, args ...any) {
		errs = append(errs, fmt.Errorf("%s: "+format, append([]any{name}, args...)...))
	}
	names := map[string]bool{}
	for _, tool := range list {
		name := tool.name
		if !toolName.MatchString(name) {
			fail(name, "name must be snake_case verb_noun")
		}
		if names[name] {
			fail(name, "registered twice")
		}
		names[name] = true
		for file, embedded := range map[string][]byte{
			name + ".md":            []byte(tool.description),
			name + ".examples.json": tool.examples,
		} {
			raw, err := fs.ReadFile(dir, file)
			switch {
			case err != nil:
				fail(name, "missing %s", file)
			case !bytes.Equal(raw, embedded):
				fail(name, "does not embed %s", file)
			}
		}
		if strings.TrimSpace(tool.description) == "" {
			fail(name, "description is empty")
		}
		if err := tool.hints.missing(); err != nil {
			fail(name, "%v", err)
		}
		def, err := tool.definition()
		if err != nil {
			fail(name, "%v", err)
			continue
		}
		if in, _ := def.InputSchema.(*jsonschema.Schema); in == nil || len(in.Examples) == 0 {
			fail(name, "has no examples")
		}
		if n := utf8.RuneCountInString(def.Description); n > descriptionLimit(name) {
			fail(name, "description is %d characters, over the budget of %d", n, descriptionLimit(name))
		}
		for _, s := range []struct {
			kind   string
			schema any
		}{{"input", def.InputSchema}, {"output", def.OutputSchema}} {
			schema, _ := s.schema.(*jsonschema.Schema)
			for _, path := range undescribed(schema, s.kind) {
				fail(name, "property %s has no description", path)
			}
		}
	}
	entries, err := fs.ReadDir(dir, ".")
	if err != nil {
		return err
	}
	for _, e := range entries {
		base, ok := strings.CutSuffix(e.Name(), ".examples.json")
		if !ok {
			base, ok = strings.CutSuffix(e.Name(), ".md")
		}
		if ok && !names[base] {
			errs = append(errs, fmt.Errorf("%s: no registered tool %s", e.Name(), base))
		}
	}
	return errors.Join(errs...)
}

// undescribed lists the properties under s, at any depth, that have no
// description.
func undescribed(s *jsonschema.Schema, path string) []string {
	if s == nil {
		return nil
	}
	var out []string
	keys := make([]string, 0, len(s.Properties))
	for k := range s.Properties {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		p := s.Properties[k]
		if strings.TrimSpace(p.Description) == "" {
			out = append(out, path+"."+k)
		}
		out = append(out, undescribed(p, path+"."+k)...)
	}
	out = append(out, undescribed(s.Items, path+"[]")...)
	out = append(out, undescribed(s.AdditionalProperties, path+"{}")...)
	return out
}

// listTools serves list through an in-memory SDK client and returns the
// tools/list result as indented JSON.
func listTools(t *testing.T, list []Tool, withWhoami bool) []byte {
	t.Helper()
	cs := connect(t, list, withWhoami)
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Tools == nil {
		res.Tools = []*mcp.Tool{}
	}
	out, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return append(out, '\n')
}

func connect(t *testing.T, list []Tool, withWhoami bool) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	srv, err := newServer(list, "test", nil, withWhoami)
	if err != nil {
		t.Fatal(err)
	}
	st, ct := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "v0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cs.Close()
		_ = ss.Wait()
	})
	return cs
}
