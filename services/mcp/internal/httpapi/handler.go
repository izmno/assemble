package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	protocolVersion = "2026-07-28"
	maxBody         = 1 << 20 // 1 MiB
)

// New builds the MCP HTTP handler.
// allowed lists origins that may send an Origin header. Comparison uses
// the lowercased scheme://host[:port], so a public URL with a path still
// matches its origin. A nil ready func is treated as ready. A nil log
// uses slog.Default.
func New(allowed []string, ready func() bool, log *slog.Logger) http.Handler {
	if log == nil {
		log = slog.Default()
	}
	norm := make([]string, 0, len(allowed))
	for _, raw := range allowed {
		if origin, ok := normalizeOrigin(raw); ok {
			norm = append(norm, origin)
		}
	}
	h := &handler{allowed: norm, ready: ready, log: log}
	mux := http.NewServeMux()
	mux.HandleFunc("/", h.serve)
	return h.wrap(mux)
}

type handler struct {
	allowed []string
	ready   func() bool
	log     *slog.Logger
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

// mcp checks origin, method, protocol version, then one JSON-RPC object.
func (h *handler) mcp(w http.ResponseWriter, r *http.Request) {
	if !originAllowed(r.Header.Get("Origin"), h.allowed) {
		writeError(w, http.StatusForbidden, "forbidden", "origin is not allowed")
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		return
	}
	if r.Header.Get("MCP-Protocol-Version") != protocolVersion {
		writeError(w, http.StatusBadRequest, "unsupported_protocol_version", "supported protocol version: "+protocolVersion)
		return
	}
	req, ok := readRPC(w, r)
	if !ok {
		return
	}
	switch req.Method {
	case "server/discover":
		writeResult(w, req.ID, map[string]any{"name": "assemble", "version": "0.2.0", "protocolVersion": protocolVersion, "capabilities": map[string]any{"tools": map[string]any{}}})
	case "tools/list":
		writeResult(w, req.ID, map[string]any{"tools": []any{}})
	default:
		writeRPCError(w, req.ID, -32601, "method not found")
	}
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

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	Method  string          `json:"method"`
	ID      json.RawMessage `json:"id"`
}

func readRPC(w http.ResponseWriter, r *http.Request) (rpcRequest, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	body, err := io.ReadAll(r.Body)
	if err != nil || !oneObject(body) {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return rpcRequest{}, false
	}
	var req rpcRequest
	if err := json.Unmarshal(body, &req); err != nil || req.JSONRPC != "2.0" || req.Method == "" || !validID(req.ID) {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return rpcRequest{}, false
	}
	return req, true
}

// oneObject reports whether body is a single JSON value. Trailing data is rejected.
func oneObject(body []byte) bool {
	dec := json.NewDecoder(bytes.NewReader(body))
	var first json.RawMessage
	if err := dec.Decode(&first); err != nil || len(first) == 0 || first[0] != '{' {
		return false
	}
	var extra json.RawMessage
	return errors.Is(dec.Decode(&extra), io.EOF)
}

func validID(raw json.RawMessage) bool {
	if len(bytes.TrimSpace(raw)) == 0 {
		return false
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return false
	}
	switch v.(type) {
	case string, float64:
		return true
	default:
		return false
	}
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func writeResult(w http.ResponseWriter, id json.RawMessage, result any) {
	writeJSON(w, http.StatusOK, rpcResponse{JSONRPC: "2.0", ID: id, Result: result})
}

func writeRPCError(w http.ResponseWriter, id json.RawMessage, code int, message string) {
	writeJSON(w, http.StatusOK, rpcResponse{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: code, Message: message}})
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
