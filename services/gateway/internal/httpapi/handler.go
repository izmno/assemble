package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Izmno/assemble/services/gateway/internal/accounts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/auth"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/stations" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/webui"    // pragma: allowlist secret
)

const loginFailed = "/?error=login_failed"

// Server serves the public API and the OIDC browser flow.
type Server struct {
	oidc          oidcFlow
	users         accountAPI
	stations      stationAPI
	items         itemAPI
	projects      projectAPI
	sessions      sessionAPI
	artifacts     artifactTypeAPI
	artifactLimit int64
	events        *EventHub
	eventsOnce    sync.Once
	cookies       auth.Cookies
	ready         func() bool
	now           func() time.Time
	log           *slog.Logger
}

type oidcFlow interface {
	Begin() (string, auth.Txn, error)
	Complete(ctx context.Context, code string, txn auth.Txn) (auth.Identity, error)
}

type accountAPI interface {
	CreateSession(ctx context.Context, in accounts.Identity) (accounts.User, accounts.Session, error)
	Session(ctx context.Context, id string) (accounts.User, error)
	DeleteSession(ctx context.Context, id string) error
	UpdateDisplayName(ctx context.Context, userID, name string) (accounts.User, error)
	Users(ctx context.Context, ids []string) ([]accounts.User, error)
	VerifyAPIKey(ctx context.Context, key string) (accounts.VerifiedKey, error)
	ListAPIKeys(ctx context.Context, userID string) ([]accounts.APIKey, error)
	CreateAPIKey(ctx context.Context, userID, name string) (accounts.CreatedAPIKey, error)
	DeleteAPIKey(ctx context.Context, userID, keyID string) error
	Ready(ctx context.Context) error
}

type stationAPI interface {
	List(ctx context.Context) ([]stations.Station, error)
	ListLine(ctx context.Context, lineID string) ([]stations.Station, error)
	Create(ctx context.Context, body []byte) (stations.Station, error)
	Update(ctx context.Context, id, userID string, body []byte) (stations.Station, error)
	Delete(ctx context.Context, id string) error
	GetConfig(ctx context.Context, id string) (json.RawMessage, error)
	History(ctx context.Context, id string) (json.RawMessage, error)
	ConfigAt(ctx context.Context, id string, revision int) (json.RawMessage, error)
	PutConfig(ctx context.Context, id, userID string, body []byte) (json.RawMessage, error)
	ListAgents(ctx context.Context) ([]stations.Agent, error)
	CreateAgent(ctx context.Context, body []byte) (stations.Agent, error)
	UpdateAgent(ctx context.Context, id, userID string, body []byte) (stations.Agent, error)
	ListLines(ctx context.Context) ([]stations.Line, error)
	CreateLine(ctx context.Context, body []byte) (stations.Line, error)
	UpdateLine(ctx context.Context, id string, body []byte) (stations.Line, error)
	Ready(ctx context.Context) error
}

type userContextKey struct{}

// New builds the handler. ready reports whether the process should take
// traffic; a nil func is treated as ready.
func New(oidc oidcFlow, users accountAPI, line stationAPI, items itemAPI, cookies auth.Cookies, ready func() bool, log *slog.Logger) *Server {
	if log == nil {
		log = slog.Default()
	}
	s := &Server{oidc: oidc, users: users, stations: line, items: items, cookies: cookies, ready: ready, now: time.Now, log: log}
	if p, ok := items.(projectAPI); ok {
		s.projects = p
	}
	return s
}

// Router is the HTTP handler, including logging and panic recovery.
func Router(h *Server) http.Handler {
	r := chi.NewRouter()
	r.Use(h.recover, h.logRequest, h.requireSession)
	r.Get("/healthz", h.Health)
	r.Get("/readyz", h.Ready)
	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		if webui.Serve(w, r) {
			return
		}
		writeError(w, http.StatusNotFound, "not_found", "not found")
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
	})
	return HandlerWithOptions(h, ChiServerOptions{
		BaseRouter: r,
		// Repeated query keys are rejected by the generated binder before the
		// handler. Send those line requests through the handler so
		// authentication still runs before the parameter checks.
		ErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			if lineSendBacksRejected(r, err) {
				h.ListLineSendBacks(w, r, ListLineSendBacksParams{})
				return
			}
			if lineSummaryRejected(r, err) {
				h.GetLineSummary(w, r, GetLineSummaryParams{})
				return
			}
			if workQueryRejected(r, err) {
				h.ListWork(w, r, ListWorkParams{})
				return
			}
			if artifactDocRejected(r) || artifactTypeVersionRejected(r) || projectRulesHistoryRevisionRejected(r) {
				if _, ok := h.currentUser(w, r); !ok {
					return
				}
			}
			paramError(w, r, err)
		},
	})
}

// Health is the liveness probe. It is not part of the public API spec.
func (h *Server) Health(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "ok\n")
}

// Ready is the readiness probe. It fails while the process is draining and
// when accounts, stations, or the board cannot be reached.
func (h *Server) Ready(w http.ResponseWriter, r *http.Request) {
	if h.ready != nil && !h.ready() {
		http.Error(w, "not ready\n", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := h.users.Ready(ctx); err != nil {
		http.Error(w, "not ready\n", http.StatusServiceUnavailable)
		return
	}
	if h.stations == nil || h.stations.Ready(ctx) != nil {
		http.Error(w, "not ready\n", http.StatusServiceUnavailable)
		return
	}
	if h.items == nil || h.items.Ready(ctx) != nil {
		http.Error(w, "not ready\n", http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "ok\n")
}

// Login implements ServerInterface.
func (h *Server) Login(w http.ResponseWriter, r *http.Request, params LoginParams) {
	redirect := "/"
	if params.Redirect != nil {
		redirect = auth.SafeRedirect(*params.Redirect)
	}
	loc, txn, err := h.oidc.Begin()
	if err != nil {
		h.log.Error("login", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "login is unavailable")
		return
	}
	txn.Redirect = redirect
	if err := h.cookies.SetTxn(w, txn); err != nil {
		h.log.Error("login cookie", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "login is unavailable")
		return
	}
	http.Redirect(w, r, loc, http.StatusFound)
}

// Callback implements ServerInterface.
func (h *Server) Callback(w http.ResponseWriter, r *http.Request, params CallbackParams) {
	fail := func() {
		h.cookies.ClearTxn(w)
		http.Redirect(w, r, loginFailed, http.StatusFound)
	}
	if params.Error != nil && *params.Error != "" {
		h.log.Warn("oidc error", "error", *params.Error)
		fail()
		return
	}
	txn, err := h.cookies.Txn(r)
	if err != nil {
		h.log.Warn("login callback", "err", err)
		fail()
		return
	}
	state := ""
	if params.State != nil {
		state = *params.State
	}
	if !auth.Same(state, txn.State) {
		h.log.Warn("login callback state mismatch")
		fail()
		return
	}
	code := ""
	if params.Code != nil {
		code = *params.Code
	}
	id, err := h.oidc.Complete(r.Context(), code, txn)
	if err != nil {
		h.log.Warn("login callback", "err", err)
		fail()
		return
	}
	user, sess, err := h.users.CreateSession(r.Context(), accounts.Identity{
		Issuer:      id.Issuer,
		Subject:     id.Subject,
		Email:       id.Email,
		DisplayName: id.DisplayName,
		AvatarURL:   id.AvatarURL,
	})
	if err != nil {
		h.log.Error("create session", "err", err)
		fail()
		return
	}
	h.cookies.ClearTxn(w)
	h.cookies.SetSession(w, sess.ID, sess.ExpiresAt)
	h.log.Info("login", "user", user.ID)
	dest := txn.Redirect
	if dest == "" {
		dest = "/"
	}
	http.Redirect(w, r, dest, http.StatusFound)
}

// Logout implements ServerInterface.
func (h *Server) Logout(w http.ResponseWriter, r *http.Request, params LogoutParams) {
	if !params.XRequestedWith.Valid() {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return
	}
	if id := h.cookies.SessionID(r); id != "" {
		if err := h.users.DeleteSession(r.Context(), id); err != nil {
			h.log.Error("logout", "err", err)
			writeError(w, http.StatusInternalServerError, "internal", "internal error")
			return
		}
	}
	h.cookies.ClearSession(w)
	w.WriteHeader(http.StatusNoContent)
}

// GetMe implements ServerInterface.
func (h *Server) GetMe(w http.ResponseWriter, r *http.Request) {
	user, ok := h.currentUser(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, toUser(user))
}

// GetVersion implements ServerInterface.
func (h *Server) GetVersion(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.currentUser(w, r); !ok {
		return
	}
	writeJSON(w, http.StatusOK, VersionResponse{Version: assembleVersion()})
}

// assembleVersion is ASSEMBLE_VERSION with surrounding whitespace removed.
// An unset or blank value falls back to the main module version from the
// Go build information, or "(devel)" when that is empty.
func assembleVersion() string {
	if v := strings.TrimSpace(os.Getenv("ASSEMBLE_VERSION")); v != "" {
		return v
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "(devel)"
}

// UpdateMe implements ServerInterface.
func (h *Server) UpdateMe(w http.ResponseWriter, r *http.Request, _ UpdateMeParams) {
	if h.csrfRejected(r) {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return
	}
	user, ok := h.currentUser(w, r)
	if !ok {
		return
	}
	var body UpdateMeRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	updated, err := h.users.UpdateDisplayName(r.Context(), user.ID, body.DisplayName)
	if err != nil {
		h.writeAccountError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toUser(updated))
}

// ListStations implements ServerInterface.
func (h *Server) ListStations(w http.ResponseWriter, r *http.Request, params ListStationsParams) {
	if _, ok := userFrom(r.Context()); !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "authentication required")
		return
	}
	lineID := ""
	if params.LineId != nil {
		lineID = *params.LineId
	}
	rows, err := h.stations.ListLine(r.Context(), lineID)
	if err != nil {
		h.writeStationError(w, err)
		return
	}
	out := make([]Station, 0, len(rows))
	for _, row := range rows {
		out = append(out, toStation(row))
	}
	writeJSON(w, http.StatusOK, StationList{Stations: out})
}

// CreateStation implements ServerInterface.
func (h *Server) CreateStation(w http.ResponseWriter, r *http.Request, _ CreateStationParams) {
	if _, ok := userFrom(r.Context()); !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "authentication required")
		return
	}
	if h.csrfRejected(r) {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	created, err := h.stations.Create(r.Context(), body)
	if err != nil {
		h.writeStationError(w, err)
		return
	}
	h.publishStation(created.ID)
	writeJSON(w, http.StatusCreated, toStation(created))
}

// GetStationConfig implements ServerInterface.
func (h *Server) GetStationConfig(w http.ResponseWriter, r *http.Request, stationID string) {
	if _, ok := h.currentUser(w, r); !ok {
		return
	}
	raw, err := h.stations.GetConfig(r.Context(), stationID)
	if err != nil {
		h.writeStationError(w, err)
		return
	}
	writeRawJSON(w, http.StatusOK, raw)
}

// UpdateStationConfig implements ServerInterface.
// The CSRF header is checked before the session, matching PATCH /api/me.
func (h *Server) UpdateStationConfig(w http.ResponseWriter, r *http.Request, stationID string, _ UpdateStationConfigParams) {
	if h.csrfRejected(r) {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return
	}
	user, ok := h.currentUser(w, r)
	if !ok {
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	// user.ID is the session user. The public X-User-Id header is not forwarded.
	raw, err := h.stations.PutConfig(r.Context(), stationID, user.ID, body)
	if err != nil {
		h.writeStationError(w, err)
		return
	}
	h.publishStation(stationID)
	h.publishStationsSharingWorker(r.Context(), stationID)
	writeRawJSON(w, http.StatusOK, raw)
}

func (h *Server) requireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !sessionBeforeHeader(r) {
			next.ServeHTTP(w, r)
			return
		}
		// Session is checked before the generated router looks at
		// X-Requested-With, so a missing session is 401 even when that
		// header is absent. A signed-in request with a bad header is still
		// 403 from the router. Configuration routes keep their own order.
		user, ok := h.currentUser(w, r)
		if !ok {
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userContextKey{}, user)))
	})
}

// sessionBeforeHeader reports whether the session is resolved before the
// CSRF header. That is the line collection, the station collection, the
// agent collection, the project collection, PATCH of one line, PATCH of
// one project, PUT of one project's rules, PATCH of one agent, and PATCH
// or DELETE of one station, not station configuration.
func sessionBeforeHeader(r *http.Request) bool {
	if r.URL.Path == "/api/lines" || r.URL.Path == "/api/stations" || r.URL.Path == "/api/agents" || r.URL.Path == "/api/projects" {
		return true
	}
	if r.Method == http.MethodPatch {
		if id, ok := strings.CutPrefix(r.URL.Path, "/api/lines/"); ok {
			return id != "" && !strings.Contains(id, "/")
		}
	}
	if r.Method == http.MethodPatch {
		if id, ok := strings.CutPrefix(r.URL.Path, "/api/agents/"); ok {
			return id != "" && !strings.Contains(id, "/")
		}
	}
	if r.Method == http.MethodPatch {
		if id, ok := strings.CutPrefix(r.URL.Path, "/api/projects/"); ok {
			return id != "" && !strings.Contains(id, "/")
		}
	}
	if r.Method == http.MethodPut {
		if rest, ok := strings.CutPrefix(r.URL.Path, "/api/projects/"); ok {
			id, tail, found := strings.Cut(rest, "/")
			return found && id != "" && tail == "rules"
		}
	}
	if r.Method != http.MethodPatch && r.Method != http.MethodDelete {
		return false
	}
	id, ok := strings.CutPrefix(r.URL.Path, "/api/stations/")
	return ok && id != "" && !strings.Contains(id, "/")
}

func userFrom(ctx context.Context) (accounts.User, bool) {
	user, ok := ctx.Value(userContextKey{}).(accounts.User)
	return user, ok
}

func (h *Server) currentUser(w http.ResponseWriter, r *http.Request) (accounts.User, bool) {
	if token, ok := bearerToken(r); ok {
		return h.keyUser(w, r, token)
	}
	id := h.cookies.SessionID(r)
	if id == "" {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "authentication required")
		return accounts.User{}, false
	}
	user, err := h.users.Session(r.Context(), id)
	if err != nil {
		if accounts.IsStatus(err, http.StatusUnauthorized) {
			h.cookies.ClearSession(w)
			writeError(w, http.StatusUnauthorized, "unauthenticated", "authentication required")
			return accounts.User{}, false
		}
		h.writeAccountError(w, err)
		return accounts.User{}, false
	}
	return user, true
}

func (h *Server) writeAccountError(w http.ResponseWriter, err error) {
	var api *accounts.APIError
	if errors.As(err, &api) {
		switch api.Status {
		case http.StatusBadRequest:
			writeError(w, http.StatusBadRequest, "invalid_request", api.Message)
			return
		case http.StatusNotFound:
			writeError(w, http.StatusNotFound, "not_found", api.Message)
			return
		case http.StatusUnauthorized:
			writeError(w, http.StatusUnauthorized, "unauthenticated", "authentication required")
			return
		case http.StatusConflict:
			if api.Code == "limit_reached" {
				msg := api.Message
				if msg == "" {
					msg = "active API key limit reached"
				}
				writeError(w, http.StatusConflict, "limit_reached", msg)
				return
			}
		}
	}
	h.log.Error("accounts", "err", err)
	writeError(w, http.StatusInternalServerError, "internal", "internal error")
}

func (h *Server) writeStationError(w http.ResponseWriter, err error) {
	var api *stations.APIError
	if errors.As(err, &api) {
		switch api.Status {
		case http.StatusBadRequest:
			msg := api.Message
			if msg == "" {
				msg = "invalid request"
			}
			writeError(w, http.StatusBadRequest, "invalid_request", msg)
			return
		case http.StatusNotFound:
			writeError(w, http.StatusNotFound, "not_found", stationMessage(api.Message, "not found"))
			return
		case http.StatusConflict:
			code := api.Code
			if code != "name_taken" && code != "revision_conflict" {
				code = "name_taken"
			}
			writeError(w, http.StatusConflict, code, stationMessage(api.Message, "conflict"))
			return
		case http.StatusUnauthorized:
			writeError(w, http.StatusUnauthorized, "unauthenticated", "authentication required")
			return
		}
	}
	h.log.Error("stations", "err", err)
	writeError(w, http.StatusInternalServerError, "internal", "internal error")
}

func stationMessage(message, fallback string) string {
	if message == "" {
		return fallback
	}
	return message
}

func toStation(s stations.Station) Station {
	lineID := s.LineID
	out := Station{
		Id:        s.ID,
		LineId:    &lineID,
		Name:      s.Name,
		Artifact:  s.Artifact,
		Position:  s.Position,
		WipLimit:  s.WipLimit,
		CreatedAt: s.CreatedAt,
	}
	if s.Worker != nil {
		out.Worker = &WorkerRef{Id: s.Worker.ID, Name: s.Worker.Name}
	}
	return out
}

func toAgent(a stations.Agent) Agent {
	return Agent{
		Id:           a.ID,
		Name:         a.Name,
		Instructions: a.Instructions,
		Revision:     a.Revision,
		UpdatedAt:    a.UpdatedAt,
	}
}

func toUser(u accounts.User) User {
	return User{
		Id:          u.ID,
		Email:       u.Email,
		DisplayName: u.DisplayName,
		AvatarUrl:   u.AvatarURL,
		CreatedAt:   u.CreatedAt,
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

func writeRawJSON(w http.ResponseWriter, status int, raw []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if len(raw) == 0 || raw[len(raw)-1] != '\n' {
		raw = append(append([]byte{}, raw...), '\n')
	}
	if _, err := w.Write(raw); err != nil {
		slog.Error("write json", "err", err)
	}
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

func paramError(w http.ResponseWriter, r *http.Request, err error) {
	if r != nil && r.URL.Path == "/api/stations" && r.Method == http.MethodPost {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return
	}
	if csrfHeaderError(err) {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return
	}
	writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
}

func csrfHeaderError(err error) bool {
	var missing *RequiredHeaderError
	if errors.As(err, &missing) && missing.ParamName == "X-Requested-With" {
		return true
	}
	var invalid *InvalidParamFormatError
	if errors.As(err, &invalid) && invalid.ParamName == "X-Requested-With" {
		return true
	}
	var tooMany *TooManyValuesForParamError
	if errors.As(err, &tooMany) && tooMany.ParamName == "X-Requested-With" {
		return true
	}
	return false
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
		info := &requestInfo{}
		r = r.WithContext(context.WithValue(r.Context(), requestInfoKey{}, info))
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		level := slog.LevelInfo
		if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" || strings.HasPrefix(r.URL.Path, "/assets/") {
			level = slog.LevelDebug
		}
		attrs := []any{
			"method", r.Method,
			"path", r.URL.Path,
			"status", sw.status,
			"duration", time.Since(start).String(),
		}
		if info.keyID != "" {
			attrs = append(attrs, "key", info.keyID)
		}
		h.log.Log(r.Context(), level, "request", attrs...)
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

// Unwrap lets http.ResponseController reach the writer under the logger.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

var _ ServerInterface = (*Server)(nil)
