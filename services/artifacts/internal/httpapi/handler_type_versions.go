package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"strconv"

	"github.com/google/uuid"

	"github.com/Izmno/assemble/services/artifacts/internal/types" // pragma: allowlist secret
)

// AddArtifactTypeVersion implements ServerInterface.
func (h *Server) AddArtifactTypeVersion(w http.ResponseWriter, r *http.Request, typeID string, params AddArtifactTypeVersionParams) {
	caller, ok := types.ValidCaller(params.XUserId)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if h.types == nil {
		h.log.Error("add type version", "err", "types are not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, h.limits.MaxTypeBytes))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	baseVersion, maxBytes, err := decodeAddTypeVersion(body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if maxBytes != nil && *maxBytes > h.limits.MaxArtifactBytes {
		writeError(w, http.StatusBadRequest, "limit_above_global", "limit above global")
		return
	}
	if parsed, err := uuid.Parse(typeID); err == nil && parsed.String() == types.BuiltinPDFID {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	created, err := h.types.AddVersion(r.Context(), types.AddVersion{
		TypeID:      typeID,
		BaseVersion: baseVersion,
		MaxBytes:    maxBytes,
		Caller:      caller,
	})
	if err != nil {
		h.writeTypeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toArtifactType(created))
}

// GetArtifactTypeVersion implements ServerInterface.
func (h *Server) GetArtifactTypeVersion(w http.ResponseWriter, r *http.Request, typeID string, version string) {
	if h.types == nil {
		h.log.Error("get type version", "err", "types are not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	n, ok := parseTypeVersion(version)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	row, err := h.types.GetVersion(r.Context(), typeID, n)
	if err != nil {
		h.writeTypeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toArtifactType(row))
}

type rawAddTypeVersion struct {
	BaseVersion json.RawMessage `json:"baseVersion"`
	MaxBytes    json.RawMessage `json:"maxBytes"`
}

func decodeAddTypeVersion(body []byte) (*int, *int64, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, nil, errors.New("expected object")
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	var raw rawAddTypeVersion
	if err := dec.Decode(&raw); err != nil {
		return nil, nil, err
	}
	if dec.More() {
		return nil, nil, errors.New("trailing json")
	}
	baseRaw, err := jsonOptionalPositiveInt32(raw.BaseVersion)
	if err != nil {
		return nil, nil, err
	}
	maxBytes, err := jsonOptionalPositiveInt32(raw.MaxBytes)
	if err != nil {
		return nil, nil, err
	}
	var baseVersion *int
	if baseRaw != nil {
		v := int(*baseRaw)
		baseVersion = &v
	}
	return baseVersion, maxBytes, nil
}

func jsonOptionalPositiveInt32(raw json.RawMessage) (*int64, error) {
	n, err := jsonMaxBytes(raw)
	if err != nil {
		return nil, err
	}
	if n == nil {
		return nil, nil
	}
	if *n < 1 || *n > math.MaxInt32 {
		return nil, errors.New("expected integer")
	}
	return n, nil
}

// parseTypeVersion reports whether raw is decimal digits only. The number
// may be outside [1, MaxInt32]; the caller maps that to not found.
func parseTypeVersion(raw string) (int, bool) {
	if raw == "" {
		return 0, false
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] < '0' || raw[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || n > math.MaxInt32 {
		return math.MaxInt32 + 1, true
	}
	return int(n), true
}
