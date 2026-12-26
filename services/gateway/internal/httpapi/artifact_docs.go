package httpapi

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/Izmno/assemble/services/gateway/internal/artifacts" // pragma: allowlist secret
)

const (
	rawMarkdownType  = "text/markdown; charset=utf-8"
	renderedHTMLType = "text/html; charset=utf-8"
	plainTextType    = "text/plain; charset=utf-8"
	renderedCSP      = "sandbox; default-src 'none'; img-src data:; style-src 'unsafe-inline'; font-src data:; form-action 'none'; base-uri 'none'; frame-ancestors 'self'"
)

// CreateArtifact implements ServerInterface.
// Checks run in order: 401, 403, 413 for the raw body, 400, then 413 for content.
func (h *Server) CreateArtifact(w http.ResponseWriter, r *http.Request, _ CreateArtifactParams) {
	user, ok := h.currentUser(w, r)
	if !ok {
		return
	}
	if h.csrfRejected(r) {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, h.artifactBodyLimit()))
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", tooLargeMessage(h.maxArtifactBytes()))
			return
		}
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	content, forwarded, err := parseCreateArtifact(body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if int64(len(content)) > h.maxArtifactBytes() {
		writeError(w, http.StatusRequestEntityTooLarge, "too_large", tooLargeMessage(h.maxArtifactBytes()))
		return
	}
	if h.artifacts == nil {
		h.writeArtifactDocError(w, errors.New("artifacts client is not configured"))
		return
	}
	created, err := h.artifacts.CreateArtifact(r.Context(), user.ID, forwarded)
	if err != nil {
		h.writeArtifactDocError(w, err)
		return
	}
	converted, convErr := toArtifactVersion(created)
	if convErr != nil {
		h.writeArtifactDocError(w, convErr)
		return
	}
	writeJSON(w, http.StatusCreated, converted)
}

// GetArtifactVersion implements ServerInterface.
func (h *Server) GetArtifactVersion(w http.ResponseWriter, r *http.Request, artifactID string, version int) {
	if _, ok := h.currentUser(w, r); !ok {
		return
	}
	if h.artifacts == nil {
		h.writeArtifactDocError(w, errors.New("artifacts client is not configured"))
		return
	}
	facts, err := h.artifacts.GetArtifactVersion(r.Context(), artifactID, version)
	if err != nil {
		h.writeArtifactDocError(w, err)
		return
	}
	converted, convErr := toArtifactVersion(facts)
	if convErr != nil {
		h.writeArtifactDocError(w, convErr)
		return
	}
	writeJSON(w, http.StatusOK, converted)
}

// GetArtifactVersionRaw implements ServerInterface.
func (h *Server) GetArtifactVersionRaw(w http.ResponseWriter, r *http.Request, artifactID string, version int) {
	if _, ok := h.currentUser(w, r); !ok {
		return
	}
	if h.artifacts == nil {
		h.writeArtifactDocError(w, errors.New("artifacts client is not configured"))
		return
	}
	raw, err := h.artifacts.GetArtifactVersionRaw(r.Context(), artifactID, version)
	if err != nil {
		h.writeArtifactDocError(w, err)
		return
	}
	w.Header().Set("Content-Type", rawMarkdownType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Disposition", "inline")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

// GetArtifactVersionRendered implements ServerInterface.
func (h *Server) GetArtifactVersionRendered(w http.ResponseWriter, r *http.Request, artifactID string, version int) {
	if _, ok := h.currentUser(w, r); !ok {
		return
	}
	if h.artifacts == nil {
		h.writeArtifactDocError(w, errors.New("artifacts client is not configured"))
		return
	}
	page, err := h.artifacts.GetArtifactVersionRendered(r.Context(), artifactID, version)
	if err != nil {
		h.writeArtifactDocError(w, err)
		return
	}
	w.Header().Set("Content-Type", renderedHTMLType)
	w.Header().Set("Content-Security-Policy", renderedCSP)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(page)
}

// GetArtifactVersionText implements ServerInterface.
func (h *Server) GetArtifactVersionText(w http.ResponseWriter, r *http.Request, artifactID string, version int) {
	if _, ok := h.currentUser(w, r); !ok {
		return
	}
	if h.artifacts == nil {
		h.writeArtifactDocError(w, errors.New("artifacts client is not configured"))
		return
	}
	text, err := h.artifacts.GetArtifactVersionText(r.Context(), artifactID, version)
	if err != nil {
		h.writeArtifactDocError(w, err)
		return
	}
	w.Header().Set("Content-Type", plainTextType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(text)
}

func artifactDocRejected(r *http.Request) bool {
	if r == nil {
		return false
	}
	return strings.HasPrefix(r.URL.Path, "/api/artifacts/")
}

func tooLargeMessage(limit int64) string {
	return fmt.Sprintf("limit %d bytes", limit)
}

func toArtifactVersion(v artifacts.Version) (ArtifactVersion, error) {
	id, err := uuid.Parse(v.ID)
	if err != nil {
		return ArtifactVersion{}, err
	}
	typeID, err := uuid.Parse(v.TypeID)
	if err != nil {
		return ArtifactVersion{}, err
	}
	return ArtifactVersion{
		Id:          id,
		Version:     v.Version,
		TypeId:      typeID,
		TypeVersion: v.TypeVersion,
		MediaType:   ArtifactVersionMediaType(v.MediaType),
		SizeBytes:   v.SizeBytes,
		Sha256:      v.SHA256,
		CreatedBy:   v.CreatedBy,
		CreatedAt:   v.CreatedAt.UTC(),
	}, nil
}

func (h *Server) writeArtifactDocError(w http.ResponseWriter, err error) {
	var api *artifacts.APIError
	if errors.As(err, &api) {
		switch api.Status {
		case http.StatusBadRequest, http.StatusNotFound, http.StatusRequestEntityTooLarge:
			writePassedArtifactError(w, api)
			return
		case http.StatusServiceUnavailable:
			if api.Code == "storage_unavailable" {
				writePassedArtifactError(w, api)
				return
			}
		}
	}
	h.log.Error("artifacts", "err", err)
	writeError(w, http.StatusServiceUnavailable, "unavailable", "artifacts service is unavailable")
}

func writePassedArtifactError(w http.ResponseWriter, api *artifacts.APIError) {
	code := api.Code
	if code == "" {
		code = "invalid_request"
		if api.Status == http.StatusNotFound {
			code = "not_found"
		}
		if api.Status == http.StatusRequestEntityTooLarge {
			code = "too_large"
		}
	}
	msg := api.Message
	if msg == "" {
		msg = "invalid request"
		if api.Status == http.StatusNotFound {
			msg = "not found"
		}
		if api.Status == http.StatusRequestEntityTooLarge {
			msg = "too large"
		}
	}
	writeError(w, api.Status, code, msg)
}
