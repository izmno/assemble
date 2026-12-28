package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/Izmno/assemble/services/stations/internal/lines" // pragma: allowlist secret
)

// CreateLine implements ServerInterface.
func (h *Server) CreateLine(w http.ResponseWriter, r *http.Request) {
	if h.lines == nil {
		h.log.Error("create line", "err", "lines are not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	name, copyFrom, err := decodeCreateLine(body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	var created lines.Line
	if copyFrom != nil {
		created, err = h.lines.CreateFrom(r.Context(), name, *copyFrom)
	} else {
		created, err = h.lines.Create(r.Context(), name)
	}
	if err != nil {
		h.writeLinesError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toLine(created))
}

// ListLines implements ServerInterface.
func (h *Server) ListLines(w http.ResponseWriter, r *http.Request) {
	if h.lines == nil {
		h.log.Error("list lines", "err", "lines are not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	rows, err := h.lines.List(r.Context())
	if err != nil {
		h.log.Error("list lines", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	out := make([]Line, 0, len(rows))
	for _, row := range rows {
		out = append(out, toLine(row))
	}
	writeJSON(w, http.StatusOK, LineList{Lines: out})
}

// UpdateLine implements ServerInterface.
func (h *Server) UpdateLine(w http.ResponseWriter, r *http.Request, lineID string) {
	if h.lines == nil {
		h.log.Error("update line", "err", "lines are not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	body, err := readBody(w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	in, err := decodeUpdateLine(body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	updated, err := h.lines.Update(r.Context(), lineID, in)
	if err != nil {
		h.writeLinesError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toLine(updated))
}

func (h *Server) writeLinesError(w http.ResponseWriter, err error) {
	var invalid *lines.Invalid
	switch {
	case errors.As(err, &invalid):
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
	case errors.Is(err, lines.ErrNameTaken):
		writeError(w, http.StatusConflict, "name_taken", "a line with this name already exists")
	case errors.Is(err, lines.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "line not found")
	default:
		h.log.Error("line", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
	}
}

func toLine(rec lines.Line) Line {
	return Line{
		Id:        rec.ID,
		Name:      rec.Name,
		CreatedAt: rec.CreatedAt.UTC(),
	}
}

type rawLineFields struct {
	Name json.RawMessage `json:"name"`
}

type rawCreateLineFields struct {
	Name     json.RawMessage `json:"name"`
	CopyFrom json.RawMessage `json:"copyFrom"`
}

func decodeCreateLine(body []byte) (string, *string, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	var raw rawCreateLineFields
	if err := dec.Decode(&raw); err != nil {
		return "", nil, err
	}
	if dec.More() {
		return "", nil, errors.New("trailing json")
	}
	name, err := jsonString(raw.Name)
	if err != nil {
		return "", nil, err
	}
	copyFrom, err := jsonCopyFrom(raw.CopyFrom)
	if err != nil {
		return "", nil, err
	}
	return name, copyFrom, nil
}

// jsonCopyFrom parses copyFrom. Omitted or null means the new line is empty.
// Any other non-string token is rejected.
func jsonCopyFrom(raw json.RawMessage) (*string, error) {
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

func decodeUpdateLine(body []byte) (lines.Patch, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return lines.Patch{}, errors.New("expected object")
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	var raw rawLineFields
	if err := dec.Decode(&raw); err != nil {
		return lines.Patch{}, err
	}
	if dec.More() {
		return lines.Patch{}, errors.New("trailing json")
	}
	if len(bytes.TrimSpace(raw.Name)) == 0 {
		return lines.Patch{}, nil
	}
	name, err := jsonString(raw.Name)
	if err != nil {
		return lines.Patch{}, err
	}
	return lines.Patch{HasName: true, Name: &name}, nil
}
