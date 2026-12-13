package httpapi

import (
	"net/http"

	"github.com/Izmno/assemble/services/gateway/internal/accounts" // pragma: allowlist secret
)

// ListApiKeys implements ServerInterface.
//
//nolint:revive // name matches generated operationId listApiKeys
func (h *Server) ListApiKeys(w http.ResponseWriter, r *http.Request) {
	if h.rejectKey(w, r) {
		return
	}
	user, ok := h.currentUser(w, r)
	if !ok {
		return
	}
	keys, err := h.users.ListAPIKeys(r.Context(), user.ID)
	if err != nil {
		h.writeAccountError(w, err)
		return
	}
	out := make([]ApiKey, 0, len(keys))
	for _, key := range keys {
		out = append(out, toAPIKey(key))
	}
	writeJSON(w, http.StatusOK, ApiKeyList{ApiKeys: out})
}

// CreateApiKey implements ServerInterface.
//
//nolint:revive // name matches generated operationId createApiKey
func (h *Server) CreateApiKey(w http.ResponseWriter, r *http.Request, _ CreateApiKeyParams) {
	if h.rejectKey(w, r) {
		return
	}
	if h.csrfRejected(r) {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return
	}
	user, ok := h.currentUser(w, r)
	if !ok {
		return
	}
	var body CreateApiKeyRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	created, err := h.users.CreateAPIKey(r.Context(), user.ID, body.Name)
	if err != nil {
		h.writeAccountError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, toCreatedAPIKey(created))
}

// DeleteApiKey implements ServerInterface.
//
//nolint:revive // name matches generated operationId deleteApiKey
func (h *Server) DeleteApiKey(w http.ResponseWriter, r *http.Request, keyID string, _ DeleteApiKeyParams) {
	if h.rejectKey(w, r) {
		return
	}
	if h.csrfRejected(r) {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return
	}
	user, ok := h.currentUser(w, r)
	if !ok {
		return
	}
	if err := h.users.DeleteAPIKey(r.Context(), user.ID, keyID); err != nil {
		h.writeAccountError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func toAPIKey(key accounts.APIKey) ApiKey {
	return ApiKey{
		Id:         key.ID,
		Name:       key.Name,
		Prefix:     key.Prefix,
		CreatedAt:  key.CreatedAt,
		ExpiresAt:  key.ExpiresAt,
		LastUsedAt: key.LastUsedAt,
	}
}

func toCreatedAPIKey(key accounts.CreatedAPIKey) CreatedApiKey {
	return CreatedApiKey{
		Id:         key.ID,
		Name:       key.Name,
		Prefix:     key.Prefix,
		CreatedAt:  key.CreatedAt,
		ExpiresAt:  key.ExpiresAt,
		LastUsedAt: key.LastUsedAt,
		Secret:     key.Secret,
	}
}
