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
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Izmno/assemble/services/stations/internal/agents" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/stations/internal/line"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/stations/internal/lines"  // pragma: allowlist secret
)

// Server serves the stations API.
type Server struct {
	line   lineAPI
	agents agentsAPI
	lines  linesAPI
	db     *sql.DB
	ready  func() bool
	log    *slog.Logger
}

type lineAPI interface {
	List(ctx context.Context) ([]line.Station, error)
	ListLine(ctx context.Context, lineID string) ([]line.Station, error)
	ListAll(ctx context.Context, order []string) ([]line.Station, error)
	Add(ctx context.Context, in line.Create) (line.Station, error)
	Update(ctx context.Context, id string, in line.UpdateStation) (line.Station, error)
	Remove(ctx context.Context, id string) error
	Config(ctx context.Context, id string) (line.Config, error)
	SaveConfig(ctx context.Context, id string, in line.ConfigUpdate) (line.Config, error)
	History(ctx context.Context, id string) ([]line.Revision, error)
	ConfigAt(ctx context.Context, id string, revision int) (line.Config, error)
}

type agentsAPI interface {
	Create(ctx context.Context, name, instructions string) (agents.Agent, error)
	List(ctx context.Context) ([]agents.Agent, error)
	Update(ctx context.Context, id string, in agents.Patch) (agents.Agent, error)
}

type linesAPI interface {
	Create(ctx context.Context, name string) (lines.Line, error)
	CreateFrom(ctx context.Context, name, sourceID string) (lines.Line, error)
	List(ctx context.Context) ([]lines.Line, error)
	Update(ctx context.Context, id string, in lines.Patch) (lines.Line, error)
}

// New builds the handler. ready reports whether the process should take
// traffic; a nil ready func is treated as ready. db is pinged by /readyz.
func New(stations lineAPI, named agentsAPI, namedLines linesAPI, db *sql.DB, ready func() bool, log *slog.Logger) *Server {
	if log == nil {
		log = slog.Default()
	}
	return &Server{line: stations, agents: named, lines: namedLines, db: db, ready: ready, log: log}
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

// ListStations implements ServerInterface.
func (h *Server) ListStations(w http.ResponseWriter, r *http.Request, params ListStationsParams) {
	rows, err := h.listStations(r, params.LineId)
	if err != nil {
		if errors.Is(err, lines.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "line not found")
			return
		}
		h.writeLineError(w, err)
		return
	}
	out := make([]Station, 0, len(rows))
	for _, row := range rows {
		out = append(out, toStation(row))
	}
	writeJSON(w, http.StatusOK, StationList{Stations: out})
}

func (h *Server) listStations(r *http.Request, lineID *string) ([]line.Station, error) {
	if lineID == nil {
		return h.line.List(r.Context())
	}
	if *lineID == line.AllLines {
		order, err := h.lineOrder(r.Context())
		if err != nil {
			return nil, err
		}
		return h.line.ListAll(r.Context(), order)
	}
	ok, err := h.lineExists(r.Context(), *lineID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, lines.ErrNotFound
	}
	return h.line.ListLine(r.Context(), *lineID)
}

// CreateStation implements ServerInterface.
func (h *Server) CreateStation(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	in, err := decodeCreate(body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if in.LineID != nil {
		ok, err := h.lineExists(r.Context(), *in.LineID)
		if err != nil {
			h.writeLineError(w, err)
			return
		}
		if !ok {
			writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
			return
		}
	}
	created, err := h.line.Add(r.Context(), in)
	if err != nil {
		h.writeLineError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toStation(created))
}

// UpdateStation implements ServerInterface.
func (h *Server) UpdateStation(w http.ResponseWriter, r *http.Request, stationID string, params UpdateStationParams) {
	body, err := readBody(w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	in, err := decodeUpdate(body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	savedBy, ok := callerID(headerUserID(r, params.XUserId))
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	in.SavedBy = savedBy
	updated, err := h.line.Update(r.Context(), stationID, in)
	if err != nil {
		h.writeLineError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toStation(updated))
}

// DeleteStation implements ServerInterface.
func (h *Server) DeleteStation(w http.ResponseWriter, r *http.Request, stationID string) {
	if err := h.line.Remove(r.Context(), stationID); err != nil {
		h.writeLineError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GetStationConfig implements ServerInterface.
func (h *Server) GetStationConfig(w http.ResponseWriter, r *http.Request, stationID string) {
	cfg, err := h.line.Config(r.Context(), stationID)
	if err != nil {
		h.writeLineError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toConfig(cfg))
}

// UpdateStationConfig implements ServerInterface.
func (h *Server) UpdateStationConfig(w http.ResponseWriter, r *http.Request, stationID string, params UpdateStationConfigParams) {
	body, err := readBody(w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	in, err := decodeConfigUpdate(body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	savedBy, ok := callerID(params.XUserId)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	in.SavedBy = savedBy
	saved, err := h.line.SaveConfig(r.Context(), stationID, in)
	if err != nil {
		h.writeLineError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toConfig(saved))
}

// ListStationConfigRevisions implements ServerInterface.
func (h *Server) ListStationConfigRevisions(w http.ResponseWriter, r *http.Request, stationID string) {
	rows, err := h.line.History(r.Context(), stationID)
	if err != nil {
		h.writeLineError(w, err)
		return
	}
	out := make([]ConfigRevision, 0, len(rows))
	for _, row := range rows {
		changed := row.Changed
		if changed == nil {
			changed = []string{}
		}
		out = append(out, ConfigRevision{
			Revision: row.Number,
			SavedBy:  row.SavedBy,
			SavedAt:  row.SavedAt.UTC(),
			Changed:  changed,
		})
	}
	writeJSON(w, http.StatusOK, ConfigRevisionList{Revisions: out})
}

// GetStationConfigRevision implements ServerInterface.
func (h *Server) GetStationConfigRevision(w http.ResponseWriter, r *http.Request, stationID string, revision Revision) {
	cfg, err := h.line.ConfigAt(r.Context(), stationID, revision)
	if err != nil {
		h.writeLineError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toConfig(cfg))
}

// headerUserID prefers the generated X-User-Id value and falls back to the
// raw header so a caller id is never dropped.
func headerUserID(r *http.Request, raw *string) *string {
	if raw != nil {
		return raw
	}
	if r == nil {
		return nil
	}
	v := r.Header.Get("X-User-Id")
	if v == "" {
		return nil
	}
	return &v
}

// callerID trims X-User-Id. A missing or blank header is unknown.
// The bool is false when the trimmed value is longer than line.MaxSavedBy.
func callerID(raw *string) (*string, bool) {
	if raw == nil {
		return nil, true
	}
	v := strings.TrimSpace(*raw)
	if v == "" {
		return nil, true
	}
	if utf8.RuneCountInString(v) > line.MaxSavedBy {
		return nil, false
	}
	return &v, true
}

func (h *Server) writeLineError(w http.ResponseWriter, err error) {
	var invalid *line.Invalid
	switch {
	case errors.As(err, &invalid):
		writeError(w, http.StatusBadRequest, "invalid_request", invalid.Error())
	case errors.Is(err, line.ErrNameTaken):
		writeError(w, http.StatusConflict, "name_taken", "a station with this name already exists")
	case errors.Is(err, line.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "station not found")
	case errors.Is(err, line.ErrRevisionNotFound):
		writeError(w, http.StatusNotFound, "not_found", "revision not found")
	case errors.Is(err, line.ErrRevisionConflict):
		writeError(w, http.StatusConflict, "revision_conflict", "the configuration was changed")
	default:
		h.log.Error("request failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
	}
}

func toConfig(cfg line.Config) StationConfig {
	return StationConfig{
		Guidelines: cfg.Guidelines,
		Builder:    BuilderConfig{Instructions: cfg.Builder.Instructions},
		Inspector: InspectorConfig{
			Enabled:        cfg.Inspector.Enabled,
			Instructions:   cfg.Inspector.Instructions,
			BlocksApproval: cfg.Inspector.BlocksApproval,
		},
		SendBack:  SendBack(cfg.SendBack),
		Revision:  cfg.Revision,
		UpdatedAt: cfg.UpdatedAt,
	}
}

func readBody(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	return io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
}

func (h *Server) lineOrder(ctx context.Context) ([]string, error) {
	if h.lines == nil {
		return nil, errors.New("lines are not configured")
	}
	rows, err := h.lines.List(ctx)
	if err != nil {
		return nil, err
	}
	order := make([]string, 0, len(rows))
	for _, row := range rows {
		order = append(order, row.ID)
	}
	return order, nil
}

func (h *Server) lineExists(ctx context.Context, id string) (bool, error) {
	order, err := h.lineOrder(ctx)
	if err != nil {
		return false, err
	}
	for _, lineID := range order {
		if lineID == id {
			return true, nil
		}
	}
	return false, nil
}

func toStation(s line.Station) Station {
	out := Station{
		Id:        s.ID,
		LineId:    s.LineID,
		Name:      s.Name,
		Artifact:  s.Artifact,
		Position:  s.Position,
		WipLimit:  s.WipLimit,
		CreatedAt: s.CreatedAt,
	}
	if s.Worker != nil {
		id, err := uuid.Parse(s.Worker.ID)
		if err != nil {
			id = uuid.Nil
		}
		out.Worker = &WorkerRef{Id: id, Name: s.Worker.Name}
	}
	return out
}

// integerToken matches a JSON number that is a base-10 integer without an
// exponent or a fractional part. Leading zeros are rejected by the pattern.
var integerToken = regexp.MustCompile(`^-?(0|[1-9][0-9]*)$`)

type rawStationFields struct {
	Name     json.RawMessage `json:"name"`
	Artifact json.RawMessage `json:"artifact"`
	Position json.RawMessage `json:"position"`
	WipLimit json.RawMessage `json:"wipLimit"`
	WorkerID json.RawMessage `json:"workerId"`
}

type rawCreateFields struct {
	Name     json.RawMessage `json:"name"`
	Artifact json.RawMessage `json:"artifact"`
	Position json.RawMessage `json:"position"`
	WipLimit json.RawMessage `json:"wipLimit"`
	LineID   json.RawMessage `json:"lineId"`
}

func decodeCreate(body []byte) (line.Create, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	var raw rawCreateFields
	if err := dec.Decode(&raw); err != nil {
		return line.Create{}, err
	}
	if dec.More() {
		return line.Create{}, errors.New("trailing json")
	}
	name, err := jsonString(raw.Name)
	if err != nil {
		return line.Create{}, err
	}
	artifact, err := jsonString(raw.Artifact)
	if err != nil {
		return line.Create{}, err
	}
	position, err := jsonPosition(raw.Position)
	if err != nil {
		return line.Create{}, err
	}
	wip, err := jsonWipLimit(raw.WipLimit)
	if err != nil {
		return line.Create{}, err
	}
	lineID, err := jsonLineID(raw.LineID)
	if err != nil {
		return line.Create{}, err
	}
	return line.Create{Name: name, Artifact: artifact, Position: position, WipLimit: wip.Value, LineID: lineID}, nil
}

// jsonLineID parses a create lineId. Omitted or null means the first line.
func jsonLineID(raw json.RawMessage) (*string, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil, nil
	}
	id, err := jsonString(raw)
	if err != nil {
		return nil, err
	}
	return &id, nil
}

func decodeUpdate(body []byte) (line.UpdateStation, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return line.UpdateStation{}, errors.New("expected object")
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	var raw rawStationFields
	if err := dec.Decode(&raw); err != nil {
		return line.UpdateStation{}, err
	}
	if dec.More() {
		return line.UpdateStation{}, errors.New("trailing json")
	}
	name, err := optionalString(raw.Name)
	if err != nil {
		return line.UpdateStation{}, err
	}
	artifact, err := optionalString(raw.Artifact)
	if err != nil {
		return line.UpdateStation{}, err
	}
	position, err := jsonPosition(raw.Position)
	if err != nil {
		return line.UpdateStation{}, err
	}
	wip, err := jsonWipLimit(raw.WipLimit)
	if err != nil {
		return line.UpdateStation{}, err
	}
	workerID, hasWorker, err := jsonWorkerID(raw.WorkerID)
	if err != nil {
		return line.UpdateStation{}, err
	}
	return line.UpdateStation{Name: name, Artifact: artifact, Position: position, WipLimit: wip, WorkerID: workerID, HasWorkerID: hasWorker}, nil
}

// jsonWorkerID parses a workerId token. An omitted field is unset. JSON null
// is set with a nil value, which clears the worker. Any other non-string
// token, an empty string, or a malformed UUID is rejected.
func jsonWorkerID(raw json.RawMessage) (*string, bool, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return nil, false, nil
	}
	if bytes.Equal(raw, []byte("null")) {
		return nil, true, nil
	}
	id, err := jsonString(raw)
	if err != nil {
		return nil, false, err
	}
	if id == "" {
		return nil, false, errors.New("expected worker id")
	}
	if _, err := uuid.Parse(id); err != nil || len(id) != 36 {
		return nil, false, errors.New("expected worker id")
	}
	return &id, true, nil
}

// jsonWipLimit parses a wipLimit token. An omitted field is unset. JSON null
// is set with a nil value, which clears the limit on edit and stores no
// limit on create. Any other non-integer token is rejected.
func jsonWipLimit(raw json.RawMessage) (line.OptionalInt, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return line.OptionalInt{}, nil
	}
	if bytes.Equal(raw, []byte("null")) {
		return line.OptionalInt{Set: true}, nil
	}
	n, err := jsonPosition(raw)
	if err != nil {
		return line.OptionalInt{}, err
	}
	return line.OptionalInt{Set: true, Value: n}, nil
}

func optionalString(raw json.RawMessage) (*string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	s, err := jsonString(raw)
	if err != nil {
		return nil, err
	}
	return &s, nil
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

func jsonPosition(raw json.RawMessage) (*int, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	// A JSON string unmarshals into json.Number because that type is a string.
	// Only a JSON number token is an integer position.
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
	v, err := strconv.Atoi(n.String())
	if err != nil {
		return nil, err
	}
	return &v, nil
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
