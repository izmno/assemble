package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Izmno/assemble/services/mcp/internal/accounts"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/auth"        // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/config"      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/connections" // pragma: allowlist secret
)

const (
	protocolVersion = "2026-07-28"
	maxBody         = 1 << 20 // 1 MiB
	metadataRoot    = "/.well-known/oauth-protected-resource"
	// apiKeyPrefix is the case-sensitive start of an Assemble API key.
	apiKeyPrefix = "asm_"
)

// Option configures the MCP handler.
type Option func(*handler)

// WithConnections records one connection per authenticated request.
func WithConnections(svc *connections.Service) Option {
	return func(h *handler) { h.conns = svc }
}

// New builds the MCP HTTP handler.
// cfg supplies origins, the OAuth resource, and the issuer. An empty issuer
// leaves /mcp unconfigured (503) while /readyz stays up. users may be nil
// in that case. allowed origins are cfg.PublicURL plus cfg.AllowedOrigins.
// Comparison uses the lowercased scheme://host[:port], so a public URL with
// a path still matches its origin. A nil ready func is treated as ready.
// A nil log uses slog.Default. opts configure optional behavior.
func New(cfg config.Config, users *accounts.Client, ready func() bool, log *slog.Logger, opts ...Option) http.Handler {
	if log == nil {
		log = slog.Default()
	}
	var verifier *auth.Verifier
	if cfg.OIDC.Issuer != "" {
		verifier = auth.NewVerifier(cfg.OIDC.Issuer, cfg.AcceptedAudiences())
	}
	h := &handler{
		allowed:  origins(cfg),
		ready:    ready,
		log:      log,
		issuer:   cfg.OIDC.Issuer,
		resource: cfg.ResourceURL(),
		metaPath: cfg.MetadataPath(),
		metaURL:  cfg.MetadataURL(),
		verifier: verifier,
		users:    users,
	}
	for _, opt := range opts {
		opt(h)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", h.serve)
	return wrap(log, mux)
}

type handler struct {
	allowed  []string
	ready    func() bool
	log      *slog.Logger
	issuer   string
	resource string
	metaPath string
	metaURL  string
	verifier *auth.Verifier
	users    *accounts.Client
	conns    *connections.Service
}

func origins(cfg config.Config) []string {
	raw := make([]string, 0, 1+len(cfg.AllowedOrigins))
	if cfg.PublicURL != "" {
		raw = append(raw, cfg.PublicURL)
	}
	raw = append(raw, cfg.AllowedOrigins...)
	norm := make([]string, 0, len(raw))
	for _, item := range raw {
		if origin, ok := normalizeOrigin(item); ok {
			norm = append(norm, origin)
		}
	}
	return norm
}

func wrap(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		defer func() {
			if v := recover(); v != nil {
				log.Error("panic", "err", v)
				writeError(sw, http.StatusInternalServerError, "internal", "internal error")
			}
			level := slog.LevelInfo
			if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" {
				level = slog.LevelDebug
			}
			log.Log(r.Context(), level, "request",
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
		if h.isMetadata(r.URL.Path) {
			h.metadata(w, r)
			return
		}
		writeError(w, http.StatusNotFound, "not_found", "not found")
	}
}

func (h *handler) isMetadata(path string) bool {
	return path == metadataRoot || path == h.metaPath
}

func (h *handler) metadata(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		return
	}
	if h.issuer == "" {
		writeError(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Resource             string   `json:"resource"`
		AuthorizationServers []string `json:"authorization_servers"`
	}{
		Resource:             h.resource,
		AuthorizationServers: []string{h.issuer},
	})
}

// mcp checks origin, method, sign-in, then one JSON-RPC object.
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
	p, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	h.rpc(w, r, p)
}

type principal struct {
	user   accounts.User
	client connections.Client
}

func (h *handler) authenticate(w http.ResponseWriter, r *http.Request) (principal, bool) {
	if h.verifier == nil {
		writeError(w, http.StatusServiceUnavailable, "auth_not_configured", "MCP sign-in is not configured")
		return principal{}, false
	}
	token, _, ok := auth.BearerToken(r)
	if !ok {
		h.unauthorized(w, false)
		return principal{}, false
	}
	if strings.HasPrefix(token, apiKeyPrefix) {
		return h.authenticateKey(w, r, token)
	}
	tok, err := h.verifier.Verify(r.Context(), token)
	if err != nil {
		if errors.Is(err, auth.ErrUnavailable) {
			writeError(w, http.StatusServiceUnavailable, "unavailable", "temporarily unavailable")
			return principal{}, false
		}
		h.unauthorized(w, true)
		return principal{}, false
	}
	user, err := h.lookup(r.Context(), tok.Issuer, tok.Subject)
	if errors.Is(err, accounts.ErrNoAccount) {
		writeError(w, http.StatusForbidden, "account_required", "no Assemble account for this sign-in; sign in to the dashboard first")
		return principal{}, false
	}
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "temporarily unavailable")
		return principal{}, false
	}
	return principal{user: user, client: connections.Client{Key: connections.OAuthClient(tok.ClientID), IssuedAt: tok.IssuedAt}}, true
}

// authenticateKey checks an Assemble API key. A rejected key is the same
// 401 as a rejected JWT. Any other failure, including no accounts client,
// is 503 unavailable.
func (h *handler) authenticateKey(w http.ResponseWriter, r *http.Request, key string) (principal, bool) {
	if h.users == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "temporarily unavailable")
		return principal{}, false
	}
	user, err := h.users.VerifyKey(r.Context(), key)
	if errors.Is(err, accounts.ErrInvalidKey) {
		h.unauthorized(w, true)
		return principal{}, false
	}
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "temporarily unavailable")
		return principal{}, false
	}
	return principal{user: user, client: connections.Client{Key: connections.APIKeyClient(user.KeyID)}}, true
}

func (h *handler) lookup(ctx context.Context, issuer, subject string) (accounts.User, error) {
	if h.users == nil {
		return accounts.User{}, errors.New("accounts client is not configured")
	}
	return h.users.Lookup(ctx, issuer, subject)
}

func (h *handler) unauthorized(w http.ResponseWriter, invalid bool) {
	meta := `resource_metadata="` + h.metaURL + `"`
	if invalid {
		w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token", `+meta)
	} else {
		w.Header().Set("WWW-Authenticate", "Bearer "+meta)
	}
	writeError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
}

func (h *handler) rpc(w http.ResponseWriter, r *http.Request, p principal) {
	if r.Header.Get("MCP-Protocol-Version") != protocolVersion {
		writeError(w, http.StatusBadRequest, "unsupported_protocol_version", "supported protocol version: "+protocolVersion)
		return
	}
	req, ok := readRPC(w, r)
	if !ok {
		return
	}
	if !h.record(w, r, p, req.Params) {
		return
	}
	switch req.Method {
	case "server/discover":
		writeResult(w, req.ID, map[string]any{"name": "assemble", "version": "0.2.0", "protocolVersion": protocolVersion, "capabilities": map[string]any{"tools": map[string]any{}}})
	case "tools/list":
		writeResult(w, req.ID, map[string]any{"tools": []any{whoamiTool}})
	case "tools/call":
		h.callTool(w, req.ID, req.Params, p.user)
	default:
		writeRPCError(w, req.ID, -32601, "method not found")
	}
}

func (h *handler) record(w http.ResponseWriter, r *http.Request, p principal, params json.RawMessage) bool {
	if h.conns == nil {
		return true
	}
	p.client.Name, p.client.Version = clientInfo(params)
	err := h.conns.Observe(r.Context(), p.user.ID, p.client)
	if err == nil {
		return true
	}
	if errors.Is(err, connections.ErrEnded) {
		h.unauthorized(w, true)
		return false
	}
	h.log.Error("connection record", "err", err)
	writeError(w, http.StatusServiceUnavailable, "unavailable", "temporarily unavailable")
	return false
}

func clientInfo(params json.RawMessage) (name, version string) {
	var envelope struct {
		Meta map[string]json.RawMessage `json:"_meta"`
	}
	if json.Unmarshal(params, &envelope) != nil {
		return "", ""
	}
	raw := envelope.Meta["io.modelcontextprotocol/clientInfo"]
	if len(bytes.TrimSpace(raw)) == 0 || raw[0] != '{' {
		return "", ""
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil {
		return "", ""
	}
	return jsonString(obj["name"]), jsonString(obj["version"])
}

func jsonString(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '"' {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return s
}

var whoamiTool = map[string]any{
	"name":        "whoami",
	"description": "Show the signed-in Assemble user.",
	"inputSchema": map[string]any{
		"type":                 "object",
		"properties":           map[string]any{},
		"additionalProperties": false,
	},
	"outputSchema": map[string]any{
		"type": "object",
		"properties": map[string]any{
			"id":          map[string]any{"type": "string"},
			"email":       map[string]any{"type": "string"},
			"displayName": map[string]any{"type": "string"},
		},
		"required":             []string{"id", "email", "displayName"},
		"additionalProperties": false,
	},
}

func (h *handler) callTool(w http.ResponseWriter, id, params json.RawMessage, user accounts.User) {
	params = bytes.TrimSpace(params)
	var p struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if len(params) == 0 || params[0] != '{' || json.Unmarshal(params, &p) != nil || p.Name != "whoami" || !emptyArguments(p.Arguments) {
		writeRPCError(w, id, -32602, "invalid params")
		return
	}
	body := whoamiBody{ID: user.ID, Email: user.Email, DisplayName: user.DisplayName}
	text, err := json.Marshal(body)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	writeResult(w, id, map[string]any{
		"content":           []any{map[string]any{"type": "text", "text": string(text)}},
		"structuredContent": body,
	})
}

type whoamiBody struct {
	ID          string `json:"id"`
	Email       string `json:"email"`
	DisplayName string `json:"displayName"`
}

func emptyArguments(raw json.RawMessage) bool {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return true
	}
	if raw[0] != '{' {
		return false
	}
	var m map[string]json.RawMessage
	return json.Unmarshal(raw, &m) == nil && len(m) == 0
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
	Params  json.RawMessage `json:"params"`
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
