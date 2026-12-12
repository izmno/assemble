package tools

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// def declares one tool. Its .go file builds one with a literal and
// returns def.tool() from a function that all calls:
//
//	//go:embed get_station.md
//	var getStationDoc string
//
//	//go:embed get_station.examples.json
//	var getStationExamples []byte
//
//	func getStation(d Deps) Tool {
//		return def[getStationInput, getStationOutput]{
//			name:        "get_station",
//			description: getStationDoc,
//			examples:    getStationExamples,
//			hints:       hints{readOnly: yes, destructive: no, idempotent: yes, openWorld: no},
//			handler:     ...,
//		}.tool()
//	}
//
// The input and output schemas are inferred from In and Out. Parameter
// descriptions come from `jsonschema` struct tags. A field without
// omitempty is required.
type def[In, Out any] struct {
	name        string
	description string // the contents of <name>.md
	examples    []byte // the contents of <name>.examples.json
	hints       hints
	handler     mcp.ToolHandlerFor[In, Out]
	// schema, when set, adjusts the inferred schemas for what tags cannot
	// express: enums, ranges, formats. out is nil when Out is any.
	schema func(in, out *jsonschema.Schema)
}

// Tool is a tool definition with its types erased, so that tools with
// different inputs fit in one list.
type Tool struct {
	name        string
	description string
	examples    []byte
	hints       hints
	schema      func(in, out *jsonschema.Schema)
	infer       func() (in, out *jsonschema.Schema, err error)
	add         func(*mcp.Server, *mcp.Tool)
}

func (d def[In, Out]) tool() Tool {
	return Tool{
		name:        d.name,
		description: d.description,
		examples:    d.examples,
		hints:       d.hints,
		schema:      d.schema,
		infer: func() (*jsonschema.Schema, *jsonschema.Schema, error) {
			in, err := jsonschema.For[In](nil)
			if err != nil {
				return nil, nil, fmt.Errorf("input schema: %w", err)
			}
			if reflect.TypeFor[Out]() == reflect.TypeFor[any]() {
				return in, nil, nil
			}
			out, err := jsonschema.For[Out](nil)
			if err != nil {
				return nil, nil, fmt.Errorf("output schema: %w", err)
			}
			return in, out, nil
		},
		add: func(s *mcp.Server, t *mcp.Tool) { mcp.AddTool(s, t, d.handler) },
	}
}

// definition builds what tools/list returns for t. It checks that the
// examples parse and validate against the input schema.
func (t Tool) definition() (*mcp.Tool, error) {
	in, out, err := t.infer()
	if err != nil {
		return nil, err
	}
	if t.schema != nil {
		t.schema(in, out)
	}
	examples, err := parseExamples(t.examples)
	if err != nil {
		return nil, err
	}
	resolved, err := in.Resolve(&jsonschema.ResolveOptions{ValidateDefaults: true})
	if err != nil {
		return nil, fmt.Errorf("input schema: %w", err)
	}
	in.Examples = make([]any, 0, len(examples))
	for _, ex := range examples {
		var v any
		if err := json.Unmarshal(ex.Input, &v); err != nil {
			return nil, fmt.Errorf("example %q: %w", ex.Title, err)
		}
		if err := resolved.Validate(v); err != nil {
			return nil, fmt.Errorf("example %q does not match the input schema: %w", ex.Title, err)
		}
		in.Examples = append(in.Examples, v)
	}
	def := &mcp.Tool{
		Name:        t.name,
		Description: render(t.description, examples),
		InputSchema: in,
		Annotations: t.hints.annotations(),
	}
	if out != nil {
		def.OutputSchema = out
	}
	return def, nil
}

// example is one entry of <name>.examples.json.
type example struct {
	// Title says what the call achieves, as a sentence fragment.
	Title string `json:"title"`
	// Input is the tool's arguments.
	Input json.RawMessage `json:"input"`
	// Note optionally explains a choice in the input.
	Note string `json:"note,omitempty"`
}

func parseExamples(raw []byte) ([]example, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var list []example
	if err := dec.Decode(&list); err != nil {
		return nil, fmt.Errorf("examples: %w", err)
	}
	for i, ex := range list {
		if strings.TrimSpace(ex.Title) == "" {
			return nil, fmt.Errorf("examples: entry %d has no title", i)
		}
		if len(ex.Input) == 0 || ex.Input[0] != '{' {
			return nil, fmt.Errorf("examples: %q: input must be a JSON object", ex.Title)
		}
	}
	return list, nil
}

// render appends the examples to the description. Every client shows the
// description to the model; not every client shows schema examples.
func render(description string, examples []example) string {
	var b strings.Builder
	b.WriteString(strings.TrimSpace(description))
	if len(examples) == 0 {
		return b.String()
	}
	b.WriteString("\n\n## Examples\n")
	for _, ex := range examples {
		var input bytes.Buffer
		if err := json.Compact(&input, ex.Input); err != nil {
			input.Write(ex.Input)
		}
		fmt.Fprintf(&b, "\n%s:\n\n```json\n%s\n```\n", strings.TrimSuffix(strings.TrimSpace(ex.Title), "."), input.String())
		if note := strings.TrimSpace(ex.Note); note != "" {
			fmt.Fprintf(&b, "\n%s\n", note)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// hint is one annotation a tool must state. The zero value means the
// definition forgot it, which tools_test.go rejects.
type hint uint8

const (
	unset hint = iota
	yes
	no
)

// hints are the four MCP tool annotations. Every tool states all four,
// and they must agree with the side effects its description states.
type hints struct {
	readOnly    hint // it changes nothing
	destructive hint // it can delete or overwrite (meaningful when not read-only)
	idempotent  hint // repeating a call with the same input changes nothing more
	openWorld   hint // it reaches systems outside Assemble
}

func (h hints) missing() error {
	var errs []error
	for _, f := range []struct {
		name string
		v    hint
	}{
		{"readOnly", h.readOnly},
		{"destructive", h.destructive},
		{"idempotent", h.idempotent},
		{"openWorld", h.openWorld},
	} {
		if f.v == unset {
			errs = append(errs, fmt.Errorf("hint %s is not set", f.name))
		}
	}
	return errors.Join(errs...)
}

func (h hints) annotations() *mcp.ToolAnnotations {
	destructive := h.destructive == yes
	openWorld := h.openWorld == yes
	return &mcp.ToolAnnotations{
		ReadOnlyHint:    h.readOnly == yes,
		DestructiveHint: &destructive,
		IdempotentHint:  h.idempotent == yes,
		OpenWorldHint:   &openWorld,
	}
}
