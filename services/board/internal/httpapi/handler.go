package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Izmno/assemble/pkg/item"                      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items" // pragma: allowlist secret
)

// Server serves the board API.
type Server struct {
	items itemAPI
	db    *sql.DB
	ready func() bool
	log   *slog.Logger
}

type itemAPI interface {
	Create(ctx context.Context, userID string, in item.Input) (items.Item, error)
	List(ctx context.Context, filter items.Filter) ([]items.Item, error)
}

// New builds the handler. ready reports whether the process should take
// traffic; a nil ready func is treated as ready. db is pinged by /readyz.
func New(items itemAPI, db *sql.DB, ready func() bool, log *slog.Logger) *Server {
	if log == nil {
		log = slog.Default()
	}
	return &Server{items: items, db: db, ready: ready, log: log}
}

// Router is the HTTP handler, including logging and panic recovery.
func Router(h *Server) http.Handler {
	r := chi.NewRouter()
	r.Use(h.recover, h.logRequest)
	r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "not found")
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
	})
	return HandlerWithOptions(h, ChiServerOptions{BaseRouter: r, ErrorHandlerFunc: paramError})
}

// Healthz implements ServerInterface.
func (h *Server) Healthz(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "ok\n")
}

// Readyz implements ServerInterface.
func (h *Server) Readyz(w http.ResponseWriter, r *http.Request) {
	if h.ready != nil && !h.ready() {
		http.Error(w, "not ready\n", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if h.db == nil || h.db.PingContext(ctx) != nil {
		http.Error(w, "not ready\n", http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "ok\n")
}

// ListItems implements ServerInterface.
func (h *Server) ListItems(w http.ResponseWriter, r *http.Request, params ListItemsParams) {
	if len(r.URL.Query()["stationId"]) > 1 {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	filter, err := items.ParseFilter(params.StationId)
	if err != nil {
		h.writeItemError(w, err)
		return
	}
	list, err := h.items.List(r.Context(), filter)
	if err != nil {
		h.log.Error("list items", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	writeJSON(w, http.StatusOK, ItemList{Items: toItems(list)})
}

// CreateItem implements ServerInterface.
func (h *Server) CreateItem(w http.ResponseWriter, r *http.Request) {
	var body CreateItemRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	created, err := h.items.Create(r.Context(), body.UserId, item.Input{
		Title:       body.Title,
		Description: body.Description,
		Source:      body.Source,
	})
	if err != nil {
		h.writeItemError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toItem(created))
}

func (h *Server) writeItemError(w http.ResponseWriter, err error) {
	var invalid *item.Invalid
	if errors.As(err, &invalid) {
		message := "invalid request"
		if invalid != nil && invalid.Message != "" {
			message = invalid.Message
		}
		writeError(w, http.StatusBadRequest, "invalid_request", message)
		return
	}
	if errors.Is(err, items.ErrNotFound) {
		writeError(w, http.StatusBadRequest, "invalid_request", "unknown user")
		return
	}
	h.log.Error("create item", "err", err)
	writeError(w, http.StatusInternalServerError, "internal", "internal error")
}

func toItems(list []items.Item) []Item {
	out := make([]Item, 0, len(list))
	for _, it := range list {
		out = append(out, toItem(it))
	}
	return out
}

func toItem(it items.Item) Item {
	return Item{
		Id:              it.ID,
		Title:           it.Title,
		Description:     it.Description,
		Source:          it.Source,
		CreatedBy:       it.CreatedBy,
		CreatedAt:       it.CreatedAt,
		StationId:       it.StationID,
		Status:          ItemStatus(it.Status),
		StatusChangedAt: it.StatusChangedAt,
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("write json", "err", err)
	}
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, ErrorResponse{Error: ErrorBody{Code: code, Message: message}})
}

func paramError(w http.ResponseWriter, _ *http.Request, _ error) {
	writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
}

func (h *Server) recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				h.log.Error("panic", "err", v)
				writeError(w, http.StatusInternalServerError, "internal", "internal error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (h *Server) logRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		level := slog.LevelInfo
		if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" {
			level = slog.LevelDebug
		}
		h.log.Log(r.Context(), level, "request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", sw.status,
			"duration", time.Since(start).String(),
		)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (w *statusWriter) WriteHeader(code int) {
	if w.wrote {
		return
	}
	w.status = code
	w.wrote = true
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if !w.wrote {
		w.wrote = true
	}
	return w.ResponseWriter.Write(b)
}

var _ ServerInterface = (*Server)(nil)
