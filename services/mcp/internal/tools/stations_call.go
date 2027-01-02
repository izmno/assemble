package tools

import (
	"context"
	"errors"
	"fmt"

	"github.com/Izmno/assemble/services/mcp/internal/stations" // pragma: allowlist secret
)

// Stations is the stations API list_lines calls.
// A nil Stations makes that tool report that stations is unavailable.
type Stations interface {
	// ListLines returns stored lines, first line first, then the others in
	// the order they were added.
	ListLines(ctx context.Context) ([]stations.Line, error)
}

var errStationsUnconfigured = errors.New("unavailable: stations is not configured")

// stationsFailure maps every stations read failure to unavailable.
// A missing source, an unreachable service, a timeout, and an error
// response all use that code.
func stationsFailure(err error) error {
	var api *stations.APIError
	if errors.As(err, &api) {
		return fmt.Errorf("unavailable: %s", textOr(api.Message, "stations request failed"))
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("unavailable: stations request timed out")
	}
	return fmt.Errorf("unavailable: %w", err)
}
