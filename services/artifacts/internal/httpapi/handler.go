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
	"regexp"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Izmno/assemble/services/artifacts/internal/cache"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/artifacts/internal/docs"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/artifacts/internal/pdftext" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/artifacts/internal/types"   // pragma: allowlist secret
)

// Bucket is the object store checked by /readyz and used for artifact bytes.
type Bucket interface {
	Ping(ctx context.Context) error
	Put(ctx context.Context, key string, body []byte) error
	Get(ctx context.Context, key string) ([]byte, error)
	Delete(ctx context.Context, key string) error
}

// Limits are the byte caps used when a type is added and when pages are kept.
type Limits struct {
	MaxArtifactBytes    int64
	MaxTypeBytes        int64
	RenderCacheBytes    int64
	PDFTextTimeout      time.Duration
	PDFMaxUnpackedBytes int64
}

// Server serves the artifacts API.
type Server struct {
	db     *sql.DB
	bucket Bucket
	types  *types.Service
	docs   *docs.Service
	pages  cache.Cache
	limits Limits
	ready  func() bool
	log    *slog.Logger
}

// New builds the handler. ready reports whether the process should take
// traffic; a nil ready func is treated as ready. db and bucket are checked
// by /readyz.
func New(db *sql.DB, bucket Bucket, typeStore types.Store, versions docs.Store, limits Limits, ready func() bool, log *slog.Logger) *Server {
	if log == nil {
		log = slog.Default()
	}
	if limits.MaxArtifactBytes < 1 {
		limits.MaxArtifactBytes = 10485760
	}
	if limits.MaxTypeBytes < 1 {
		limits.MaxTypeBytes = 1048576
	}
	if limits.PDFTextTimeout <= 0 {
		limits.PDFTextTimeout = pdftext.DefaultTimeout
	}
	if limits.PDFMaxUnpackedBytes <= 0 {
		limits.PDFMaxUnpackedBytes = pdftext.DefaultMaxUnpacked
	}
	var svc *types.Service
	if typeStore != nil {
		svc = types.New(typeStore, limits.MaxArtifactBytes)
	}
	var artifacts *docs.Service
	if versions != nil && bucket != nil && svc != nil {
		artifacts = docs.New(versions, bucket, svc, limits.MaxArtifactBytes)
	}
	return &Server{db: db, bucket: bucket, types: svc, docs: artifacts, pages: cache.NewLRU(limits.RenderCacheBytes), limits: limits, ready: ready, log: log}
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
		writeNotReady(w)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if h.db == nil || h.db.PingContext(ctx) != nil {
		writeNotReady(w)
		return
	}
	if h.bucket == nil || h.bucket.Ping(ctx) != nil {
		writeNotReady(w)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "ok\n")
}

// CreateArtifactType implements ServerInterface.
func (h *Server) CreateArtifactType(w http.ResponseWriter, r *http.Request, params CreateArtifactTypeParams) {
	caller, ok := types.ValidCaller(params.XUserId)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if h.types == nil {
		h.log.Error("create type", "err", "types are not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, h.limits.MaxTypeBytes))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	in, rawMax, err := decodeCreateType(body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if err := types.CheckName(in.Name); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if in.Kind == types.KindPDF {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if in.Kind != types.KindMarkdown {
		writeError(w, http.StatusBadRequest, "unsupported_kind", "unsupported kind")
		return
	}
	maxBytes, err := jsonMaxBytes(rawMax)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	in.MaxBytes = maxBytes
	in.Caller = caller
	created, err := h.types.Create(r.Context(), in)
	if err != nil {
		h.writeTypeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toArtifactType(created))
}

// ListArtifactTypes implements ServerInterface.
func (h *Server) ListArtifactTypes(w http.ResponseWriter, r *http.Request) {
	if h.types == nil {
		h.log.Error("list types", "err", "types are not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	rows, err := h.types.List(r.Context())
	if err != nil {
		h.log.Error("list types", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	out := make([]ArtifactType, 0, len(rows))
	for _, row := range rows {
		out = append(out, toArtifactType(row))
	}
	writeJSON(w, http.StatusOK, ArtifactTypeList{Types: out})
}

// GetArtifactType implements ServerInterface.
func (h *Server) GetArtifactType(w http.ResponseWriter, r *http.Request, typeID string) {
	if h.types == nil {
		h.log.Error("get type", "err", "types are not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	row, err := h.types.Get(r.Context(), typeID)
	if err != nil {
		h.writeTypeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toArtifactType(row))
}

func (h *Server) writeTypeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, types.ErrInvalid):
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
	case errors.Is(err, types.ErrUnsupportedKind):
		writeError(w, http.StatusBadRequest, "unsupported_kind", "unsupported kind")
	case errors.Is(err, types.ErrLimitAboveGlobal):
		writeError(w, http.StatusBadRequest, "limit_above_global", "limit above global")
	case errors.Is(err, types.ErrNameTaken):
		writeError(w, http.StatusConflict, "name_taken", "a type with this name already exists")
	case errors.Is(err, types.ErrReadOnly):
		writeError(w, http.StatusConflict, "type_read_only", "type read only")
	case errors.Is(err, types.ErrVersionConflict):
		writeError(w, http.StatusConflict, "version_conflict", "version conflict")
	case errors.Is(err, types.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "type not found")
	default:
		h.log.Error("type", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
	}
}

func toArtifactType(t types.Type) ArtifactType {
	id, err := uuid.Parse(t.ID)
	if err != nil {
		id = uuid.Nil
	}
	var maxBytes *int
	if t.MaxBytes != nil {
		v := int(*t.MaxBytes)
		maxBytes = &v
	}
	return ArtifactType{
		Id:        id,
		Name:      t.Name,
		Kind:      ArtifactTypeKind(t.Kind),
		Version:   t.Version,
		MediaType: ArtifactTypeMediaType(t.MediaType),
		MaxBytes:  maxBytes,
		CreatedBy: t.CreatedBy,
		CreatedAt: t.CreatedAt.UTC(),
	}
}

type rawCreateType struct {
	Name     json.RawMessage `json:"name"`
	Kind     json.RawMessage `json:"kind"`
	MaxBytes json.RawMessage `json:"maxBytes"`
}

func decodeCreateType(body []byte) (types.Create, json.RawMessage, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return types.Create{}, nil, errors.New("expected object")
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	var raw rawCreateType
	if err := dec.Decode(&raw); err != nil {
		return types.Create{}, nil, err
	}
	if dec.More() {
		return types.Create{}, nil, errors.New("trailing json")
	}
	name, err := jsonString(raw.Name)
	if err != nil {
		return types.Create{}, nil, err
	}
	kind, err := jsonString(raw.Kind)
	if err != nil {
		return types.Create{}, nil, err
	}
	return types.Create{Name: name, Kind: kind}, raw.MaxBytes, nil
}

func jsonString(raw json.RawMessage) (string, error) {
	if len(raw) == 0 || raw[0] != '"' {
		return "", errors.New("expected string")
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", err
	}
	return s, nil
}

// integerToken matches a JSON number that is a base-10 integer without an
// exponent or a fractional part.
var integerToken = regexp.MustCompile(`^-?(0|[1-9][0-9]*)$`)

func jsonMaxBytes(raw json.RawMessage) (*int64, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil, nil
	}
	if raw[0] != '-' && (raw[0] < '0' || raw[0] > '9') {
		return nil, errors.New("expected integer")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var n json.Number
	if err := dec.Decode(&n); err != nil {
		return nil, err
	}
	if !integerToken.MatchString(n.String()) {
		return nil, errors.New("expected integer")
	}
	v, err := strconv.ParseInt(n.String(), 10, 64)
	if err != nil {
		return nil, err
	}
	return &v, nil
}

func writeNotReady(w http.ResponseWriter) {
	w.WriteHeader(http.StatusServiceUnavailable)
	_, _ = io.WriteString(w, "not ready\n")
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
