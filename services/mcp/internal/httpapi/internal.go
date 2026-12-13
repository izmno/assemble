package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/Izmno/assemble/services/mcp/internal/connections" // pragma: allowlist secret
)

// NewInternal serves the in-process connection API.
// It is not mounted on the public listener.
func NewInternal(svc *connections.Service, log *slog.Logger) http.Handler {
	if log == nil {
		log = slog.Default()
	}
	h := &internalHandler{svc: svc}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/users/{userId}/connections", h.list)
	mux.HandleFunc("/v1/users/{userId}/connections/{connectionId}", h.end)
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "not found")
	})
	return wrap(log, mux)
}

type internalHandler struct {
	svc *connections.Service
}

type connectionView struct {
	ID             string `json:"id"`
	ClientName     string `json:"clientName"`
	ClientVersion  string `json:"clientVersion"`
	ConnectedAt    string `json:"connectedAt"`
	LastActivityAt string `json:"lastActivityAt"`
}

func (h *internalHandler) list(w http.ResponseWriter, r *http.Request) {
	if !validUUID(r.PathValue("userId")) {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		return
	}
	recs, err := h.svc.List(r.Context(), r.PathValue("userId"))
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "temporarily unavailable")
		return
	}
	out := make([]connectionView, 0, len(recs))
	for _, rec := range recs {
		out = append(out, connectionView{ID: rec.ID, ClientName: rec.ClientName, ClientVersion: rec.ClientVersion, ConnectedAt: stamp(rec.ConnectedAt), LastActivityAt: stamp(rec.LastActivityAt)})
	}
	writeJSON(w, http.StatusOK, struct {
		Connections []connectionView `json:"connections"`
	}{Connections: out})
}

func (h *internalHandler) end(w http.ResponseWriter, r *http.Request) {
	userID := r.PathValue("userId")
	id := r.PathValue("connectionId")
	if !validUUID(userID) || !validUUID(id) {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if r.Method != http.MethodDelete {
		w.Header().Set("Allow", http.MethodDelete)
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		return
	}
	err := h.svc.End(r.Context(), userID, id)
	if errors.Is(err, connections.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "connection not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "temporarily unavailable")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func validUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	_, err := uuid.Parse(s)
	return err == nil
}

func stamp(t time.Time) string {
	return t.UTC().Truncate(time.Second).Format(time.RFC3339)
}
