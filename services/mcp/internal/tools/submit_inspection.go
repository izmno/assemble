package tools

import (
	"context"
	_ "embed"
	"errors"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Izmno/assemble/services/mcp/internal/board" // pragma: allowlist secret
)

//go:embed submit_inspection.md
var submitInspectionDoc string

//go:embed submit_inspection.examples.json
var submitInspectionExamples []byte

type inspectionFinding struct {
	Text     string `json:"text" jsonschema:"What the inspection found."`
	Severity string `json:"severity" jsonschema:"minor or major."`
}

type submitInspectionInput struct {
	ItemID   string              `json:"itemId" jsonschema:"Item whose artifact is being inspected."`
	Version  int                 `json:"version" jsonschema:"Artifact version at the item's current station, starting at 1."`
	Kind     string              `json:"kind" jsonschema:"human when you act in the user's name, agent when you act in your own right. How the user signed in does not choose this."`
	Verdict  string              `json:"verdict" jsonschema:"pass, or findings when the inspection records problems."`
	Findings []inspectionFinding `json:"findings,omitempty" jsonschema:"Findings for a findings verdict. Each one is minor or major. Omit this on a pass that has none."`
	Summary  *string             `json:"summary,omitempty" jsonschema:"Optional summary of the inspection."`
	Agent    *string             `json:"agent,omitempty" jsonschema:"Optional agent name (kind must be agent)."`
}

type submitInspectionOutput struct {
	Artifact board.Artifact `json:"artifact" jsonschema:"The version and every active inspection of it, oldest first, one per inspector."`
}

func submitInspection(d Deps) Tool {
	return def[submitInspectionInput, submitInspectionOutput]{
		name:        "submit_inspection",
		description: submitInspectionDoc,
		examples:    submitInspectionExamples,
		hints:       hints{readOnly: no, destructive: no, idempotent: no, openWorld: no},
		schema: func(in, out *jsonschema.Schema) {
			if id := in.Properties["itemId"]; id != nil {
				id.MinLength = jsonschema.Ptr(1)
			}
			if version := in.Properties["version"]; version != nil {
				version.Minimum = jsonschema.Ptr(1.0)
			}
			if kind := in.Properties["kind"]; kind != nil {
				kind.Enum = []any{"human", "agent"}
			}
			if verdict := in.Properties["verdict"]; verdict != nil {
				verdict.Enum = []any{"pass", "findings"}
			}
			if findings := in.Properties["findings"]; findings != nil && findings.Items != nil {
				if sev := findings.Items.Properties["severity"]; sev != nil {
					sev.Enum = []any{"minor", "major"}
				}
			}
			concreteArrays(out)
		},
		handler: submitInspectionHandler(d),
	}.tool()
}

func submitInspectionHandler(d Deps) mcp.ToolHandlerFor[submitInspectionInput, submitInspectionOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in submitInspectionInput) (*mcp.CallToolResult, submitInspectionOutput, error) {
		if strings.TrimSpace(in.ItemID) == "" {
			return nil, submitInspectionOutput{}, errors.New("invalid_request: itemId is required")
		}
		if in.Version < 1 {
			return nil, submitInspectionOutput{}, errors.New("invalid_request: version must be at least 1")
		}
		if in.Kind != "human" && in.Kind != "agent" {
			return nil, submitInspectionOutput{}, errors.New("invalid_request: kind must be human or agent")
		}
		if in.Verdict != "pass" && in.Verdict != "findings" {
			return nil, submitInspectionOutput{}, errors.New("invalid_request: verdict must be pass or findings")
		}
		user, ok := currentUser(ctx)
		if !ok || user.ID == "" {
			return nil, submitInspectionOutput{}, errors.New("unavailable: no signed-in user")
		}
		if d.Board == nil {
			return nil, submitInspectionOutput{}, errBoardUnconfigured
		}
		art, err := d.Board.RecordInspection(ctx, in.ItemID, in.Version, board.NewInspection{
			UserID:   user.ID,
			Kind:     in.Kind,
			Verdict:  in.Verdict,
			Findings: findingInputs(in.Findings),
			Summary:  in.Summary,
			Agent:    in.Agent,
		})
		if err != nil {
			return nil, submitInspectionOutput{}, submitAgentFailure(err, in.Agent)
		}
		normalizeArtifact(&art)
		return nil, submitInspectionOutput{Artifact: art}, nil
	}
}

func findingInputs(in []inspectionFinding) *[]board.FindingInput {
	if in == nil {
		return nil
	}
	out := make([]board.FindingInput, len(in))
	for i, f := range in {
		out[i] = board.FindingInput{Text: f.Text, Severity: f.Severity}
	}
	return &out
}
