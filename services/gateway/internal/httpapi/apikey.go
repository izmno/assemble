package httpapi

import (
	"context"
	"net/http"
	"strings"

	"github.com/Izmno/assemble/services/gateway/internal/accounts" // pragma: allowlist secret
)

const maxAPIKeyBytes = 512

type requestInfoKey struct{}

// requestInfo is attached by logRequest. keyUser records the key id here
// for the request log. The API key itself is never stored.
type requestInfo struct {
	keyID string
}

func setRequestKey(ctx context.Context, id string) {
	info, _ := ctx.Value(requestInfoKey{}).(*requestInfo)
	if info == nil {
		return
	}
	info.keyID = id
}

// bearerToken reports the Bearer token. ok is true whenever the header uses
// the Bearer scheme, including when the token is blank.
func bearerToken(r *http.Request) (string, bool) {
	scheme, rest, found := strings.Cut(r.Header.Get("Authorization"), " ")
	if !found || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	return strings.TrimSpace(rest), true
}

// csrfRejected reports that a cookie caller is missing X-Requested-With: assemble.
// Key callers are exempt, and a wrong header value is ignored for them.
func (h *Server) csrfRejected(r *http.Request) bool {
	if _, ok := bearerToken(r); ok {
		return false
	}
	return r.Header.Get("X-Requested-With") != "assemble"
}

// keyUser authenticates a Bearer token. It never reads or writes the session cookie.
func (h *Server) keyUser(w http.ResponseWriter, r *http.Request, token string) (accounts.User, bool) {
	if token == "" || len(token) > maxAPIKeyBytes {
		invalidAPIKey(w)
		return accounts.User{}, false
	}
	verified, err := h.users.VerifyAPIKey(r.Context(), token)
	if err != nil {
		if accounts.IsStatus(err, http.StatusUnauthorized) || accounts.IsStatus(err, http.StatusBadRequest) {
			invalidAPIKey(w)
			return accounts.User{}, false
		}
		h.log.Error("api key verify", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return accounts.User{}, false
	}
	setRequestKey(r.Context(), verified.KeyID)
	return verified.User, true
}

// rejectKey refuses a key caller with 403 session_required and does not call
// accounts. It writes nothing and returns false when the request is not a key caller.
func (h *Server) rejectKey(w http.ResponseWriter, r *http.Request) bool {
	if _, ok := bearerToken(r); !ok {
		return false
	}
	writeError(w, http.StatusForbidden, "session_required", "this action requires a browser session")
	return true
}

func invalidAPIKey(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", "Bearer")
	writeError(w, http.StatusUnauthorized, "unauthenticated", "invalid API key")
}
