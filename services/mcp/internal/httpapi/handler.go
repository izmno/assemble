package httpapi

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// maxBody limits a request body. The SDK answers 413 above it.
const maxBody = 1 << 20 // 1 MiB

// New builds the MCP HTTP handler. srv answers /mcp through one stateless
// SDK handler (ADR 0002): no sessions, so any replica serves any request.
// allowed lists origins that may send an Origin header. Comparison uses
// the lowercased scheme://host[:port], so a public URL with a path still
// matches its origin. A nil ready func is treated as ready. A nil log
// uses slog.Default.
func New(srv *mcp.Server, allowed []string, ready func() bool, log *slog.Logger) http.Handler {
	if log == nil {
		log = slog.Default()
	}
	norm := make([]string, 0, len(allowed))
	for _, raw := range allowed {
		if origin, ok := normalizeOrigin(raw); ok {
			norm = append(norm, origin)
		}
	}
	sdk := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{
		Stateless:           true,
		Logger:              log,
		MaxRequestBodyBytes: maxBody,
	})
	h := &handler{allowed: norm, ready: ready, log: log, sdk: sdk}
	mux := http.NewServeMux()
	mux.HandleFunc("/", h.serve)
	return h.wrap(mux)
}

type handler struct {
	allowed []string
	ready   func() bool
	log     *slog.Logger
	sdk     http.Handler
}

func (h *handler) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		defer func() {
			if v := recover(); v != nil {
				h.log.Error("panic", "err", v)
				writeError(sw, http.StatusInternalServerError, "internal", "internal error")
			}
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
		}()
		next.ServeHTTP(sw, r)
	})
}

func (h *handler) serve(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/healthz", "/readyz":
		if r.Method != http.MethodGet {
			writeError(w, http.StatusNotFound, "not_found", "not found")
			return
		}
		if r.URL.Path == "/readyz" && h.ready != nil && !h.ready() {
			writeText(w, http.StatusServiceUnavailable, "not ready\n")
			return
		}
		writeText(w, http.StatusOK, "ok\n")
	case "/mcp":
		h.mcp(w, r)
	default:
		writeError(w, http.StatusNotFound, "not_found", "not found")
	}
}

// mcp checks the origin, then hands the request to the SDK.
func (h *handler) mcp(w http.ResponseWriter, r *http.Request) {
	if !originAllowed(r.Header.Get("Origin"), h.allowed) {
		writeError(w, http.StatusForbidden, "forbidden", "origin is not allowed")
		return
	}
	h.sdk.ServeHTTP(w, r)
}

func originAllowed(raw string, allowed []string) bool {
	if raw == "" {
		return true
	}
	got, ok := normalizeOrigin(raw)
	if !ok {
		return false
	}
	for _, origin := range allowed {
		if got == origin {
			return true
		}
	}
	return false
}

func normalizeOrigin(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	return scheme + "://" + strings.ToLower(u.Host), true
}

type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeText(w http.ResponseWriter, status int, body string) {
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("write json", "err", err)
	}
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, struct {
		Error errorBody `json:"error"`
	}{Error: errorBody{Code: code, Message: message}})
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

// Unwrap lets http.ResponseController reach the underlying writer, so the
// SDK can flush event streams through this wrapper.
func (w *statusWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}
