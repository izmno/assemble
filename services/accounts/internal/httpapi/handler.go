package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Izmno/assemble/services/accounts/internal/apikeys"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/accounts/internal/identity" // pragma: allowlist secret
)

// Server serves the accounts API.
type Server struct {
	users identityAPI
	keys  apiKeyAPI
	db    *sql.DB
	ready func() bool
	log   *slog.Logger
}

type identityAPI interface {
	Login(ctx context.Context, in identity.Identity) (identity.User, identity.Session, error)
	Authenticate(ctx context.Context, sessionID string) (identity.User, identity.Session, error)
	Logout(ctx context.Context, sessionID string) error
	UpdateDisplayName(ctx context.Context, userID, name string) (identity.User, error)
	Users(ctx context.Context, ids []string) ([]identity.User, error)
	Lookup(ctx context.Context, issuer, subject string) (identity.User, error)
}

type apiKeyAPI interface {
	Create(ctx context.Context, userID, name string) (apikeys.Created, error)
	List(ctx context.Context, userID string) ([]apikeys.Key, error)
	Delete(ctx context.Context, userID, keyID string) error
	Verify(ctx context.Context, secret string) (apikeys.Key, error)
}

// New builds the handler. ready reports whether the process should take
// traffic; a nil ready func is treated as ready. db is pinged by /readyz.
func New(users identityAPI, keys apiKeyAPI, db *sql.DB, ready func() bool, log *slog.Logger) *Server {
	if log == nil {
		log = slog.Default()
	}
	return &Server{users: users, keys: keys, db: db, ready: ready, log: log}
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

// CreateSession implements ServerInterface.
func (h *Server) CreateSession(w http.ResponseWriter, r *http.Request) {
	var body CreateSessionRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	display := ""
	if body.DisplayName != nil {
		display = *body.DisplayName
	}
	user, sess, err := h.users.Login(r.Context(), identity.Identity{
		Issuer:      body.Issuer,
		Subject:     body.Subject,
		Email:       body.Email,
		DisplayName: display,
		AvatarURL:   body.AvatarUrl,
	})
	if err != nil {
		h.writeIdentityError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, SessionResponse{
		Session: Session{Id: sess.ID, ExpiresAt: sess.ExpiresAt},
		User:    toUser(user),
	})
}

// GetSession implements ServerInterface.
func (h *Server) GetSession(w http.ResponseWriter, r *http.Request, id string) {
	user, sess, err := h.users.Authenticate(r.Context(), id)
	if err != nil {
		h.writeIdentityError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, SessionResponse{
		Session: Session{Id: sess.ID, ExpiresAt: sess.ExpiresAt},
		User:    toUser(user),
	})
}

// DeleteSession implements ServerInterface.
func (h *Server) DeleteSession(w http.ResponseWriter, r *http.Request, id string) {
	if err := h.users.Logout(r.Context(), id); err != nil {
		h.writeIdentityError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListUsers implements ServerInterface.
// Issuer or subject selects a read-only identity lookup. That mode calls the
// store only when issuer and subject each appear once and id is absent or empty.
func (h *Server) ListUsers(w http.ResponseWriter, r *http.Request, params ListUsersParams) {
	q := r.URL.Query()
	issuers, subjects := q["issuer"], q["subject"]
	if len(issuers) > 0 || len(subjects) > 0 {
		if len(issuers) != 1 || len(subjects) != 1 || !idsEmpty(q["id"]) {
			writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
			return
		}
		user, err := h.users.Lookup(r.Context(), issuers[0], subjects[0])
		if err != nil {
			h.writeIdentityError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, toUser(user))
		return
	}
	var ids []string
	if params.Id != nil {
		ids = *params.Id
	}
	users, err := h.users.Users(r.Context(), ids)
	if err != nil {
		h.writeIdentityError(w, err)
		return
	}
	out := make([]User, 0, len(users))
	for _, u := range users {
		out = append(out, toUser(u))
	}
	writeJSON(w, http.StatusOK, UserList{Users: out})
}

// idsEmpty reports whether every id value is blank. A missing id is empty.
func idsEmpty(ids []string) bool {
	for _, id := range ids {
		if id != "" {
			return false
		}
	}
	return true
}

// UpdateUser implements ServerInterface.
func (h *Server) UpdateUser(w http.ResponseWriter, r *http.Request, id string) {
	var body UpdateUserRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	user, err := h.users.UpdateDisplayName(r.Context(), id, body.DisplayName)
	if err != nil {
		h.writeIdentityError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toUser(user))
}

// CreateApiKey implements ServerInterface.
//
//nolint:revive // name matches generated operationId createApiKey
func (h *Server) CreateApiKey(w http.ResponseWriter, r *http.Request, userID ApiKeyUserID) {
	var body CreateApiKeyRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	created, err := h.keys.Create(r.Context(), userID, body.Name)
	if err != nil {
		h.writeKeyError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toCreated(created))
}

// ListApiKeys implements ServerInterface.
//
//nolint:revive // name matches generated operationId listApiKeys
func (h *Server) ListApiKeys(w http.ResponseWriter, r *http.Request, userID ApiKeyUserID) {
	keys, err := h.keys.List(r.Context(), userID)
	if err != nil {
		h.writeKeyError(w, err)
		return
	}
	items := make([]ApiKey, 0, len(keys))
	for _, k := range keys {
		items = append(items, toAPIKey(k))
	}
	writeJSON(w, http.StatusOK, ApiKeyList{Items: items})
}

// DeleteApiKey implements ServerInterface.
//
//nolint:revive // name matches generated operationId deleteApiKey
func (h *Server) DeleteApiKey(w http.ResponseWriter, r *http.Request, userID ApiKeyUserID, keyID ApiKeyID) {
	if err := h.keys.Delete(r.Context(), userID, keyID); err != nil {
		h.writeKeyError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// VerifyApiKey implements ServerInterface.
//
//nolint:revive // name matches generated operationId verifyApiKey
func (h *Server) VerifyApiKey(w http.ResponseWriter, r *http.Request) {
	var body VerifyApiKeyRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	key, err := h.keys.Verify(r.Context(), body.Key)
	if err != nil {
		h.writeKeyError(w, err)
		return
	}
	users, err := h.users.Users(r.Context(), []string{key.UserID})
	if err != nil {
		h.writeIdentityError(w, err)
		return
	}
	if len(users) != 1 {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "authentication required")
		return
	}
	writeJSON(w, http.StatusOK, VerifiedApiKey{
		ApiKey: struct {
			Id string `json:"id"`
		}{Id: key.ID},
		User: toUser(users[0]),
	})
}

func (h *Server) writeKeyError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, apikeys.ErrInvalid):
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
	case errors.Is(err, apikeys.ErrUnauthenticated):
		writeError(w, http.StatusUnauthorized, "unauthenticated", "authentication required")
	case errors.Is(err, apikeys.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "not found")
	case errors.Is(err, apikeys.ErrLimitReached):
		writeError(w, http.StatusConflict, "limit_reached", "active api key limit reached")
	default:
		h.log.Error("request failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
	}
}

func (h *Server) writeIdentityError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, identity.ErrInvalid):
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
	case errors.Is(err, identity.ErrUnauthenticated):
		writeError(w, http.StatusUnauthorized, "unauthenticated", "authentication required")
	case errors.Is(err, identity.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "not found")
	default:
		h.log.Error("request failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
	}
}

func toAPIKey(k apikeys.Key) ApiKey {
	return ApiKey{
		Id:         k.ID,
		Name:       k.Name,
		Prefix:     k.Prefix,
		CreatedAt:  k.CreatedAt,
		ExpiresAt:  k.ExpiresAt,
		LastUsedAt: k.LastUsedAt,
	}
}

func toCreated(c apikeys.Created) CreatedApiKey {
	return CreatedApiKey{
		Secret:     c.Secret,
		Id:         c.ID,
		Name:       c.Name,
		Prefix:     c.Prefix,
		CreatedAt:  c.CreatedAt,
		ExpiresAt:  c.ExpiresAt,
		LastUsedAt: c.LastUsedAt,
	}
}

func toUser(u identity.User) User {
	return User{
		Id:          u.ID,
		Email:       u.Email,
		DisplayName: u.DisplayName,
		AvatarUrl:   u.AvatarURL,
		CreatedAt:   u.CreatedAt,
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		return err
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return errors.New("expected object")
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if dec.More() {
		return errors.New("trailing json")
	}
	return nil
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
