package tools

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/Izmno/assemble/services/mcp/internal/board" // pragma: allowlist secret
)

// Board is the read-only board API list_work and get_item call.
// A nil Board makes those tools report that the board is unavailable.
type Board interface {
	// ListWork returns items waiting for role, oldest status change first.
	// An empty stationID lists every station. userID is the signed-in user.
	ListWork(ctx context.Context, role, stationID, userID string) ([]board.WorkEntry, error)
	// GetItem returns one item.
	GetItem(ctx context.Context, itemID string) (board.Item, error)
	// ListArtifacts returns every version of itemID, newest first, without content.
	ListArtifacts(ctx context.Context, itemID string) ([]board.ArtifactSummary, error)
	// ListMessages returns the current station's conversation, oldest first.
	// An item in the Inbox yields the Inbox conversation.
	ListMessages(ctx context.Context, itemID string) ([]board.Message, error)
}

var errBoardUnconfigured = errors.New("unavailable: board is not configured")

func boardFailure(err error) error {
	var api *board.APIError
	if errors.As(err, &api) {
		switch api.Status {
		case http.StatusBadRequest:
			return fmt.Errorf("invalid_request: %s", textOr(api.Message, "invalid request"))
		case http.StatusNotFound:
			return fmt.Errorf("not_found: %s", textOr(api.Message, "not found"))
		default:
			return fmt.Errorf("unavailable: %s", textOr(api.Message, "board request failed"))
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("unavailable: board request timed out")
	}
	return fmt.Errorf("unavailable: %w", err)
}

func textOr(message, fallback string) string {
	if message == "" {
		return fallback
	}
	return message
}

func normalizeWork(list []board.WorkEntry) []board.WorkEntry {
	if list == nil {
		return []board.WorkEntry{}
	}
	for i := range list {
		list[i].Feedback = nonempty(list[i].Feedback)
		normalizeArtifact(list[i].CurrentArtifact)
	}
	return list
}

func normalizeArtifact(art *board.Artifact) {
	if art == nil {
		return
	}
	art.Inspections = nonempty(art.Inspections)
	for i := range art.Inspections {
		art.Inspections[i].Findings = nonempty(art.Inspections[i].Findings)
	}
}

func nonempty[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}

// concreteArrays publishes slices as arrays. A missing list is [], not null.
func concreteArrays(s *jsonschema.Schema) {
	if s == nil {
		return
	}
	if s.Type == "" && len(s.Types) == 2 && slices.Contains(s.Types, "null") && slices.Contains(s.Types, "array") {
		s.Type = "array"
		s.Types = nil
	}
	for _, p := range s.Properties {
		concreteArrays(p)
	}
	concreteArrays(s.Items)
	concreteArrays(s.AdditionalProperties)
}
