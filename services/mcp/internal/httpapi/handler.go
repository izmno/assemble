package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Izmno/assemble/services/mcp/internal/accounts"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/auth"        // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/board"       // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/config"      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/connections" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/stations"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/tools"       // pragma: allowlist secret
)

const (
	// maxBody limits a request body. The SDK answers 413 above it.
	maxBody      = 1 << 20 // 1 MiB
	metadataRoot = "/.well-known/oauth-protected-resource"
	// apiKeyPrefix is the case-sensitive start of an Assemble API key.
	apiKeyPrefix = "asm_"
)

// Option configures the MCP handler.
type Option func(*handler)

// WithConnections records one connection per authenticated request.
func WithConnections(svc *connections.Service) Option {
	return func(h *handler) { h.conns = svc }
}

// WithBoard supplies the board client for the work tools.
// A nil client leaves those tools unavailable.
func WithBoard(c *board.Client) Option {
	return func(h *handler) {
		if c != nil {
			h.board = c
		}
	}
}

// WithStations supplies the stations client for list_lines.
// A nil client leaves that tool unavailable.
func WithStations(c *stations.Client) Option {
	return func(h *handler) {
		if c != nil {
			h.stations = c
		}
	}
}

// New builds the MCP HTTP handler.
// cfg supplies origins, the OAuth resource, and the issuer. An empty issuer
// leaves /mcp unconfigured (503) while /readyz stays up. users may be nil
// in that case. allowed origins are cfg.PublicURL plus cfg.AllowedOrigins.
// Comparison uses the lowercased scheme://host[:port], so a public URL with
// a path still matches its origin. A nil ready func is treated as ready.
// A nil log uses slog.Default. opts configure optional behavior.
// The MCP protocol is the official Go SDK, one stateless handler per
// process, so any replica serves any request.
func New(cfg config.Config, users *accounts.Client, ready func() bool, log *slog.Logger, opts ...Option) (http.Handler, error) {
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
	srv, err := tools.NewServer(tools.Deps{Board: h.board, Stations: h.stations}, log)
	if err != nil {
		return nil, err
	}
	if h.conns != nil {
		srv.AddReceivingMiddleware(h.record)
	}
	h.sdk = mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{
		Stateless:           true,
		Logger:              log,
		MaxRequestBodyBytes: maxBody,
	})
	mux := http.NewServeMux()
	mux.HandleFunc("/", h.serve)
	return wrap(log, mux), nil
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
	board    tools.Board
	stations tools.Stations
	sdk      http.Handler
}

type principal struct {
	user   accounts.User
	client connections.Client
}

type principalKey struct{}
type observeKey struct{}

// observeSlot carries a connection-record failure out of SDK middleware
// so the HTTP handler can answer with the same status it used before the
// protocol moved to the SDK.
type observeSlot struct {
	err error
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

// mcp checks origin, method, and sign-in, then the SDK serves the protocol.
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
	ctx := context.WithValue(r.Context(), principalKey{}, p)
	ctx = tools.WithUser(ctx, tools.User{ID: p.user.ID, Email: p.user.Email, DisplayName: p.user.DisplayName})
	var slot *observeSlot
	if h.conns != nil {
		slot = &observeSlot{}
		ctx = context.WithValue(ctx, observeKey{}, slot)
	}
	h.sdk.ServeHTTP(&gateWriter{ResponseWriter: w, slot: slot}, r.WithContext(ctx))
	h.replaceRecordError(w, slot)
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

// record runs inside the SDK, before the method handler. A failure is
// stashed so mcp can replace the SDK response with the HTTP status the
// connection store used to return.
func (h *handler) record(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		p, ok := ctx.Value(principalKey{}).(principal)
		if !ok || h.conns == nil {
			return next(ctx, method, req)
		}
		name, version := clientIdentity(req)
		p.client.Name = name
		p.client.Version = version
		err := h.conns.Observe(ctx, p.user.ID, p.client)
		if err != nil {
			if slot, ok := ctx.Value(observeKey{}).(*observeSlot); ok {
				slot.err = err
			}
			return nil, err
		}
		return next(ctx, method, req)
	}
}

// clientIdentity reads the name and version the client reported.
// A 2026-07-28 request carries them in _meta. An older initialize request
// carries them on params.clientInfo. Stateless mode builds a fresh session
// for every request and, for older versions, that session does not keep
// the name from a previous initialize, so a later request may return empty
// strings. Observe keeps the name already stored for that client.
func clientIdentity(req mcp.Request) (string, string) {
	if !mcp.HasParams(req) {
		return sessionIdentity(req)
	}
	params := req.GetParams()
	if p, ok := params.(*mcp.InitializeParams); ok && p != nil && p.ClientInfo != nil {
		return p.ClientInfo.Name, p.ClientInfo.Version
	}
	if name, version, ok := identityFromMeta(params.GetMeta()); ok {
		return name, version
	}
	return sessionIdentity(req)
}

func sessionIdentity(req mcp.Request) (string, string) {
	ss, ok := req.GetSession().(*mcp.ServerSession)
	if !ok || ss == nil {
		return "", ""
	}
	p := ss.InitializeParams()
	if p == nil || p.ClientInfo == nil {
		return "", ""
	}
	return p.ClientInfo.Name, p.ClientInfo.Version
}

func identityFromMeta(meta mcp.Meta) (string, string, bool) {
	if meta == nil {
		return "", "", false
	}
	raw, ok := meta[mcp.MetaKeyClientInfo]
	if !ok || raw == nil {
		return "", "", false
	}
	switch info := raw.(type) {
	case map[string]any:
		name, _ := info["name"].(string)
		version, _ := info["version"].(string)
		if name == "" && version == "" {
			return "", "", false
		}
		return name, version, true
	case *mcp.Implementation:
		if info.Name == "" && info.Version == "" {
			return "", "", false
		}
		return info.Name, info.Version, true
	default:
		return "", "", false
	}
}

// replaceRecordError writes the connection-store failure when the SDK
// would otherwise have answered the call. Headers the SDK set are dropped
// because WriteHeader has not been sent yet.
func (h *handler) replaceRecordError(w http.ResponseWriter, slot *observeSlot) {
	if slot == nil || slot.err == nil {
		return
	}
	for k := range w.Header() {
		w.Header().Del(k)
	}
	if errors.Is(slot.err, connections.ErrEnded) {
		h.unauthorized(w, true)
		return
	}
	h.log.Error("connection record", "err", slot.err)
	writeError(w, http.StatusServiceUnavailable, "unavailable", "temporarily unavailable")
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

// gateWriter drops the SDK's response when a connection record failed.
// On success it passes writes through, including flushes.
type gateWriter struct {
	http.ResponseWriter
	slot *observeSlot
}

func (g *gateWriter) blocked() bool {
	return g.slot != nil && g.slot.err != nil
}

func (g *gateWriter) WriteHeader(code int) {
	if g.blocked() {
		return
	}
	g.ResponseWriter.WriteHeader(code)
}

func (g *gateWriter) Write(b []byte) (int, error) {
	if g.blocked() {
		return len(b), nil
	}
	return g.ResponseWriter.Write(b)
}

func (g *gateWriter) Flush() {
	if g.blocked() {
		return
	}
	_ = http.NewResponseController(g.ResponseWriter).Flush()
}
