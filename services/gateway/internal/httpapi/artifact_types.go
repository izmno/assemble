package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/Izmno/assemble/services/gateway/internal/artifacts" // pragma: allowlist secret
)

type artifactTypeAPI interface {
	List(ctx context.Context) ([]artifacts.Type, error)
	Create(ctx context.Context, userID string, body []byte) (artifacts.Type, error)
	Get(ctx context.Context, id string) (artifacts.Type, error)
	AddTypeVersion(ctx context.Context, userID, id string, body []byte) (artifacts.Type, error)
	GetTypeVersion(ctx context.Context, id string, version int) (artifacts.Type, error)
	CreateArtifact(ctx context.Context, userID string, body []byte) (artifacts.Version, error)
	CreatePDFArtifact(ctx context.Context, userID string, body []byte) (artifacts.Version, error)
	AddArtifactVersion(ctx context.Context, userID, artifactID string, body []byte) (artifacts.Version, error)
	AddPDFVersion(ctx context.Context, userID, artifactID string, body []byte) (artifacts.Version, error)
	GetArtifact(ctx context.Context, artifactID string) (artifacts.Version, error)
	ListArtifactVersions(ctx context.Context, artifactID string) ([]artifacts.Version, error)
	GetArtifactVersion(ctx context.Context, artifactID string, version int) (artifacts.Version, error)
	GetArtifactVersionRaw(ctx context.Context, artifactID string, version int) ([]byte, error)
	GetArtifactVersionRawDocument(ctx context.Context, artifactID string, version int) ([]byte, string, error)
	GetArtifactVersionRendered(ctx context.Context, artifactID string, version int) ([]byte, error)
	GetArtifactVersionText(ctx context.Context, artifactID string, version int) ([]byte, error)
}

const defaultMaxArtifactBytes int64 = 10485760

// WithArtifacts sets the client used to list, add, and read artifact types
// and Markdown artifacts. A nil client leaves the routes answering 503.
func (h *Server) WithArtifacts(api artifactTypeAPI) *Server {
	h.artifacts = api
	return h
}

// WithArtifactLimit sets the global artifact size limit in bytes.
// A value below 1 keeps the default of 10 MiB.
func (h *Server) WithArtifactLimit(n int64) *Server {
	if n < 1 {
		n = defaultMaxArtifactBytes
	}
	h.artifactLimit = n
	return h
}

func (h *Server) maxArtifactBytes() int64 {
	if h.artifactLimit < 1 {
		return defaultMaxArtifactBytes
	}
	return h.artifactLimit
}

func (h *Server) artifactBodyLimit() int64 {
	return 2*h.maxArtifactBytes() + 4096
}

// ListArtifactTypes implements ServerInterface.
func (h *Server) ListArtifactTypes(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.currentUser(w, r); !ok {
		return
	}
	if h.artifacts == nil {
		h.writeArtifactsError(w, errors.New("artifacts client is not configured"))
		return
	}
	rows, err := h.artifacts.List(r.Context())
	if err != nil {
		h.writeArtifactsError(w, err)
		return
	}
	out := make([]ArtifactType, 0, len(rows))
	for _, row := range rows {
		converted, convErr := toArtifactType(row)
		if convErr != nil {
			h.writeArtifactsError(w, convErr)
			return
		}
		out = append(out, converted)
	}
	writeJSON(w, http.StatusOK, ArtifactTypeList{Types: out})
}

// CreateArtifactType implements ServerInterface.
// Checks run in order: 401, 403, then 400.
func (h *Server) CreateArtifactType(w http.ResponseWriter, r *http.Request, _ CreateArtifactTypeParams) {
	user, ok := h.currentUser(w, r)
	if !ok {
		return
	}
	if h.csrfRejected(r) {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil || !validCreateArtifactType(body) {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if h.artifacts == nil {
		h.writeArtifactsError(w, errors.New("artifacts client is not configured"))
		return
	}
	// user.ID is the session or API-key user. The public X-User-Id header is not forwarded.
	created, err := h.artifacts.Create(r.Context(), user.ID, body)
	if err != nil {
		h.writeArtifactsError(w, err)
		return
	}
	converted, convErr := toArtifactType(created)
	if convErr != nil {
		h.writeArtifactsError(w, convErr)
		return
	}
	writeJSON(w, http.StatusCreated, converted)
}

// GetArtifactType implements ServerInterface.
func (h *Server) GetArtifactType(w http.ResponseWriter, r *http.Request, typeID string) {
	if _, ok := h.currentUser(w, r); !ok {
		return
	}
	if h.artifacts == nil {
		h.writeArtifactsError(w, errors.New("artifacts client is not configured"))
		return
	}
	row, err := h.artifacts.Get(r.Context(), typeID)
	if err != nil {
		h.writeArtifactsError(w, err)
		return
	}
	converted, convErr := toArtifactType(row)
	if convErr != nil {
		h.writeArtifactsError(w, convErr)
		return
	}
	writeJSON(w, http.StatusOK, converted)
}

// AddArtifactTypeVersion implements ServerInterface.
// Checks run in order: 401, 403, then 400.
func (h *Server) AddArtifactTypeVersion(w http.ResponseWriter, r *http.Request, typeID string, _ AddArtifactTypeVersionParams) {
	user, ok := h.currentUser(w, r)
	if !ok {
		return
	}
	if h.csrfRejected(r) {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil || !validAddArtifactTypeVersion(body) {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if h.artifacts == nil {
		h.writeArtifactsError(w, errors.New("artifacts client is not configured"))
		return
	}
	// user.ID is the session or API-key user. The public X-User-Id header is not forwarded.
	created, err := h.artifacts.AddTypeVersion(r.Context(), user.ID, typeID, body)
	if err != nil {
		h.writeArtifactsError(w, err)
		return
	}
	converted, convErr := toArtifactType(created)
	if convErr != nil {
		h.writeArtifactsError(w, convErr)
		return
	}
	writeJSON(w, http.StatusCreated, converted)
}

// GetArtifactTypeVersion implements ServerInterface.
func (h *Server) GetArtifactTypeVersion(w http.ResponseWriter, r *http.Request, typeID string, version int) {
	if _, ok := h.currentUser(w, r); !ok {
		return
	}
	if h.artifacts == nil {
		h.writeArtifactsError(w, errors.New("artifacts client is not configured"))
		return
	}
	row, err := h.artifacts.GetTypeVersion(r.Context(), typeID, version)
	if err != nil {
		h.writeArtifactsError(w, err)
		return
	}
	converted, convErr := toArtifactType(row)
	if convErr != nil {
		h.writeArtifactsError(w, convErr)
		return
	}
	writeJSON(w, http.StatusOK, converted)
}

// validCreateArtifactType reports whether body is a JSON object whose keys
// are only name, kind, and maxBytes. The bytes are forwarded unchanged.
func validCreateArtifactType(body []byte) bool {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	var fields map[string]json.RawMessage
	if err := dec.Decode(&fields); err != nil || dec.More() || fields == nil {
		return false
	}
	for key := range fields {
		if key != "name" && key != "kind" && key != "maxBytes" {
			return false
		}
	}
	return true
}

// validAddArtifactTypeVersion reports whether body is a JSON object whose keys
// are only baseVersion and maxBytes. The bytes are forwarded unchanged.
func validAddArtifactTypeVersion(body []byte) bool {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	var fields map[string]json.RawMessage
	if err := dec.Decode(&fields); err != nil || dec.More() || fields == nil {
		return false
	}
	for key := range fields {
		if key != "baseVersion" && key != "maxBytes" {
			return false
		}
	}
	return true
}

func artifactTypeVersionRejected(r *http.Request) bool {
	if r == nil {
		return false
	}
	rest, ok := strings.CutPrefix(r.URL.Path, "/api/artifact-types/")
	if !ok {
		return false
	}
	id, tail, found := strings.Cut(rest, "/")
	return found && id != "" && strings.HasPrefix(tail, "versions/")
}

func toArtifactType(row artifacts.Type) (ArtifactType, error) {
	id, err := uuid.Parse(row.ID)
	if err != nil {
		return ArtifactType{}, err
	}
	return ArtifactType{
		Id:        id,
		Name:      row.Name,
		Kind:      ArtifactTypeKind(row.Kind),
		Version:   row.Version,
		MediaType: ArtifactTypeMediaType(row.MediaType),
		MaxBytes:  row.MaxBytes,
		CreatedBy: row.CreatedBy,
		CreatedAt: row.CreatedAt.UTC(),
	}, nil
}

func (h *Server) writeArtifactsError(w http.ResponseWriter, err error) {
	var api *artifacts.APIError
	if errors.As(err, &api) {
		switch api.Status {
		case http.StatusBadRequest, http.StatusNotFound, http.StatusConflict:
			code := api.Code
			if code == "" {
				code = "invalid_request"
				if api.Status == http.StatusNotFound {
					code = "not_found"
				}
				if api.Status == http.StatusConflict {
					code = "name_taken"
				}
			}
			msg := api.Message
			if msg == "" {
				msg = "invalid request"
				if api.Status == http.StatusNotFound {
					msg = "type not found"
				}
				if api.Status == http.StatusConflict {
					msg = "conflict"
				}
			}
			writeError(w, api.Status, code, msg)
			return
		}
	}
	h.log.Error("artifacts", "err", err)
	writeError(w, http.StatusServiceUnavailable, "unavailable", "artifacts service is unavailable")
}
