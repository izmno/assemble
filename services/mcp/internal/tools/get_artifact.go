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

//go:embed get_artifact.md
var getArtifactDoc string

//go:embed get_artifact.examples.json
var getArtifactExamples []byte

type getArtifactInput struct {
	ItemID    string `json:"itemId" jsonschema:"Item to read."`
	StationID string `json:"stationId,omitempty" jsonschema:"Station that holds the version. Omit it to use the item's current station."`
	Version   *int   `json:"version,omitempty" jsonschema:"Version number at the station, starting at 1. Omit it to read the current version."`
}

type getArtifactOutput struct {
	Artifact board.Artifact `json:"artifact" jsonschema:"The version, including its content and inspections, oldest first."`
}

func getArtifact(d Deps) Tool {
	return def[getArtifactInput, getArtifactOutput]{
		name:        "get_artifact",
		description: getArtifactDoc,
		examples:    getArtifactExamples,
		hints:       hints{readOnly: yes, destructive: no, idempotent: yes, openWorld: no},
		schema: func(in, out *jsonschema.Schema) {
			if id := in.Properties["itemId"]; id != nil {
				id.MinLength = jsonschema.Ptr(1)
			}
			if version := in.Properties["version"]; version != nil {
				version.Type = "integer"
				version.Types = nil
				version.Minimum = jsonschema.Ptr(1.0)
			}
			concreteArrays(out)
		},
		handler: getArtifactHandler(d),
	}.tool()
}

func getArtifactHandler(d Deps) mcp.ToolHandlerFor[getArtifactInput, getArtifactOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in getArtifactInput) (*mcp.CallToolResult, getArtifactOutput, error) {
		if err := validateGetArtifact(in); err != nil {
			return nil, getArtifactOutput{}, err
		}
		if d.Board == nil {
			return nil, getArtifactOutput{}, errBoardUnconfigured
		}
		stationID, version, err := resolveArtifact(ctx, d.Board, in)
		if err != nil {
			return nil, getArtifactOutput{}, err
		}
		art, err := d.Board.GetArtifact(ctx, in.ItemID, version, stationID)
		if err != nil {
			return nil, getArtifactOutput{}, boardFailure(err)
		}
		normalizeArtifact(&art)
		return nil, getArtifactOutput{Artifact: art}, nil
	}
}

func validateGetArtifact(in getArtifactInput) error {
	if strings.TrimSpace(in.ItemID) == "" {
		return errors.New("invalid_request: itemId is required")
	}
	if in.Version != nil && *in.Version < 1 {
		return errors.New("invalid_request: version must be at least 1")
	}
	return nil
}

// resolveArtifact chooses the station and version, then the caller reads that version.
// A named station and version needs no other board read. The current station comes from
// the item. The current version is the summary with status current at that station.
func resolveArtifact(ctx context.Context, b Board, in getArtifactInput) (string, int, error) {
	stationID := in.StationID
	if stationID == "" {
		item, err := b.GetItem(ctx, in.ItemID)
		if err != nil {
			return "", 0, boardFailure(err)
		}
		if item.StationID == nil || *item.StationID == "" {
			return "", 0, errors.New("not_found: the item has no station yet")
		}
		stationID = *item.StationID
	}
	if in.Version != nil {
		return stationID, *in.Version, nil
	}
	arts, err := b.ListArtifacts(ctx, in.ItemID)
	if err != nil {
		return "", 0, boardFailure(err)
	}
	for _, art := range arts {
		// Station ids compare case-insensitively. The board stores them in lowercase.
		if art.Status == "current" && strings.EqualFold(art.StationID, stationID) {
			return art.StationID, art.Version, nil
		}
	}
	return "", 0, errors.New("not_found: no artifact version")
}
