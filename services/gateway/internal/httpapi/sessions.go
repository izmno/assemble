package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/Izmno/assemble/services/gateway/internal/mcp" // pragma: allowlist secret
)

type sessionAPI interface {
	List(ctx context.Context, userID string) ([]mcp.Session, error)
	End(ctx context.Context, userID, sessionID string) error
}

// WithSessions sets the client used to list and end MCP sessions.
// A nil client leaves the routes unwired.
func (h *Server) WithSessions(api sessionAPI) *Server {
	h.sessions = api
	return h
}

// WithProjects sets the client used to list, create, and update projects
// and to read, replace, and list earlier texts of project rules. A nil
// client leaves the routes unwired.
func (h *Server) WithProjects(api projectAPI) *Server {
	h.projects = api
	return h
}

// WithEvents sets the hub that streams live events.
// A nil hub leaves the server to create one on the first stream.
func (h *Server) WithEvents(hub *EventHub) *Server {
	h.events = hub
	return h
}

// WithClock sets the clock used to decide active and idle.
// A nil now keeps the current clock.
func (h *Server) WithClock(now func() time.Time) *Server {
	if now != nil {
		h.now = now
	}
	return h
}

// ListMcpSessions implements ServerInterface.
func (h *Server) ListMcpSessions(w http.ResponseWriter, r *http.Request) {
	user, ok := h.currentUser(w, r)
	if !ok {
		return
	}
	if h.sessions == nil {
		writeJSON(w, http.StatusOK, McpSessionList{Sessions: []McpSession{}})
		return
	}
	list, err := h.sessions.List(r.Context(), user.ID)
	if err != nil {
		h.log.Error("mcp sessions", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	writeJSON(w, http.StatusOK, McpSessionList{Sessions: toMcpSessions(list, h.clock())})
}

// EndMcpSession implements ServerInterface.
// The CSRF header is checked before the caller.
func (h *Server) EndMcpSession(w http.ResponseWriter, r *http.Request, sessionID SessionId, _ EndMcpSessionParams) {
	if h.csrfRejected(r) {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return
	}
	user, ok := h.currentUser(w, r)
	if !ok {
		return
	}
	if h.sessions == nil {
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return
	}
	if err := h.sessions.End(r.Context(), user.ID, sessionID); err != nil {
		var api *mcp.APIError
		if errors.As(err, &api) && (api.Status == http.StatusBadRequest || api.Status == http.StatusNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "session not found")
			return
		}
		h.log.Error("mcp sessions", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Server) clock() time.Time {
	if h.now == nil {
		return time.Now()
	}
	return h.now()
}

func toMcpSessions(list []mcp.Session, now time.Time) []McpSession {
	out := make([]McpSession, 0, len(list))
	for _, s := range list {
		var version *string
		if s.ClientVersion != "" {
			v := s.ClientVersion
			version = &v
		}
		out = append(out, McpSession{
			Id:             s.ID,
			ClientName:     s.ClientName,
			ClientVersion:  version,
			ConnectedAt:    s.ConnectedAt,
			LastActivityAt: s.LastActivityAt,
			Status:         mcpSessionStatus(now, s),
		})
	}
	return out
}

func mcpSessionStatus(now time.Time, s mcp.Session) McpSessionStatus {
	at := s.LastActivityAt
	if at.IsZero() {
		at = s.ConnectedAt
	}
	if now.Sub(at) <= 5*time.Minute {
		return Active
	}
	return Idle
}
