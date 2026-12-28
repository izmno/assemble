package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/Izmno/assemble/services/artifacts/internal/docs"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/artifacts/internal/types" // pragma: allowlist secret
)

const (
	rawMarkdownType = "text/markdown; charset=utf-8"
	rawHTMLType     = "text/html; charset=utf-8"
	rawPDFType      = "application/pdf"
	pdfPrefix       = "%PDF-"
)

// CreateArtifact implements ServerInterface.
func (h *Server) CreateArtifact(w http.ResponseWriter, r *http.Request, params CreateArtifactParams) {
	caller, ok := types.ValidCaller(params.XUserId)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if h.docs == nil {
		h.log.Error("create artifact", "err", "artifacts are not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	if isPDFRequest(r) {
		h.createPDFArtifact(w, r, caller)
		return
	}
	limit := h.bodyLimit()
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", tooLargeMessage(h.limits.MaxArtifactBytes))
			return
		}
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	in, err := decodeCreateArtifact(body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	in.Caller = caller
	created, err := h.docs.Create(r.Context(), in)
	if err != nil {
		h.writeDocError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toArtifactVersion(created))
}

// GetArtifactVersion implements ServerInterface.
func (h *Server) GetArtifactVersion(w http.ResponseWriter, r *http.Request, artifactID string, version int) {
	if h.docs == nil {
		h.log.Error("get artifact", "err", "artifacts are not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	facts, err := h.docs.Get(r.Context(), artifactID, version)
	if err != nil {
		h.writeDocError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toArtifactVersion(facts))
}

// GetArtifactVersionRaw implements ServerInterface.
func (h *Server) GetArtifactVersionRaw(w http.ResponseWriter, r *http.Request, artifactID string, version int) {
	if h.docs == nil {
		h.log.Error("get artifact raw", "err", "artifacts are not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	body, facts, err := h.docs.Raw(r.Context(), artifactID, version)
	if err != nil {
		h.writeDocError(w, err)
		return
	}
	contentType := rawMarkdownType
	if facts.MediaType == docs.MediaHTML {
		contentType = rawHTMLType
	}
	if facts.MediaType == docs.MediaPDF {
		contentType = rawPDFType
	}
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func (h *Server) bodyLimit() int64 {
	return 2*h.limits.MaxArtifactBytes + 4096
}

func (h *Server) writeDocError(w http.ResponseWriter, err error) {
	var tooLarge docs.TooLargeError
	switch {
	case errors.As(err, &tooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "too_large", tooLargeMessage(tooLarge.Limit))
	case errors.Is(err, docs.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "not found")
	case errors.Is(err, docs.ErrUnsupportedKind):
		writeError(w, http.StatusBadRequest, "unsupported_kind", "unsupported kind")
	case errors.Is(err, docs.ErrInvalid):
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
	case errors.Is(err, docs.ErrStorage):
		h.log.Error("storage", "err", err)
		writeError(w, http.StatusServiceUnavailable, "storage_unavailable", "storage unavailable")
	default:
		h.log.Error("artifact", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
	}
}

func tooLargeMessage(limit int64) string {
	return fmt.Sprintf("limit %d bytes", limit)
}

func toArtifactVersion(v docs.VersionFacts) ArtifactVersion {
	id, err := uuid.Parse(v.ID)
	if err != nil {
		id = uuid.Nil
	}
	typeID, err := uuid.Parse(v.TypeID)
	if err != nil {
		typeID = uuid.Nil
	}
	return ArtifactVersion{
		Id:          id,
		Version:     v.Version,
		TypeId:      typeID,
		TypeVersion: v.TypeVersion,
		MediaType:   ArtifactVersionMediaType(v.MediaType),
		SizeBytes:   int(v.SizeBytes),
		Sha256:      v.SHA256,
		CreatedBy:   v.CreatedBy,
		CreatedAt:   v.CreatedAt.UTC(),
	}
}

type rawCreateArtifact struct {
	Content     json.RawMessage `json:"content"`
	TypeID      json.RawMessage `json:"typeId"`
	TypeVersion json.RawMessage `json:"typeVersion"`
}

func decodeCreateArtifact(body []byte) (docs.Create, error) {
	if !utf8.Valid(body) {
		return docs.Create{}, errors.New("invalid utf-8")
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return docs.Create{}, errors.New("expected object")
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	var raw rawCreateArtifact
	if err := dec.Decode(&raw); err != nil {
		return docs.Create{}, err
	}
	if dec.More() {
		return docs.Create{}, errors.New("trailing json")
	}
	content, err := jsonUTF8String(raw.Content)
	if err != nil {
		return docs.Create{}, err
	}
	if content == "" {
		return docs.Create{}, errors.New("empty content")
	}
	in := docs.Create{Content: []byte(content)}
	if len(raw.TypeVersion) > 0 && len(raw.TypeID) == 0 {
		return docs.Create{}, errors.New("typeVersion without typeId")
	}
	if len(raw.TypeID) > 0 {
		id, err := jsonString(raw.TypeID)
		if err != nil {
			return docs.Create{}, err
		}
		in.TypeID = &id
	}
	if len(raw.TypeVersion) > 0 {
		n, err := jsonPositiveInt(raw.TypeVersion)
		if err != nil {
			return docs.Create{}, err
		}
		in.TypeVersion = &n
	}
	return in, nil
}

func jsonPositiveInt(raw json.RawMessage) (int, error) {
	n, err := jsonMaxBytes(raw)
	if err != nil || n == nil || *n < 1 {
		return 0, errors.New("expected integer")
	}
	if *n > int64(^uint(0)>>1) {
		return 0, errors.New("expected integer")
	}
	return int(*n), nil
}

// jsonUTF8String decodes a JSON string and rejects invalid UTF-8 and
// unpaired UTF-16 surrogates. encoding/json would replace those with U+FFFD.
func jsonUTF8String(raw json.RawMessage) (string, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) < 2 || raw[0] != '"' {
		return "", errors.New("expected string")
	}
	var b strings.Builder
	i := 1
	for i < len(raw) {
		c := raw[i]
		if c == '"' {
			if i != len(raw)-1 {
				return "", errors.New("expected string")
			}
			return b.String(), nil
		}
		if c == '\\' {
			next, err := decodeEscape(raw, i, &b)
			if err != nil {
				return "", err
			}
			i = next
			continue
		}
		if c < 0x20 {
			return "", errors.New("invalid string")
		}
		r, size := utf8.DecodeRune(raw[i:])
		if r == utf8.RuneError && size == 1 {
			return "", errors.New("invalid utf-8")
		}
		b.WriteRune(r)
		i += size
	}
	return "", errors.New("expected string")
}

func decodeEscape(raw []byte, i int, b *strings.Builder) (int, error) {
	if i+1 >= len(raw) {
		return 0, errors.New("invalid escape")
	}
	switch raw[i+1] {
	case '"', '\\', '/':
		b.WriteByte(raw[i+1])
		return i + 2, nil
	case 'b':
		b.WriteByte('\b')
		return i + 2, nil
	case 'f':
		b.WriteByte('\f')
		return i + 2, nil
	case 'n':
		b.WriteByte('\n')
		return i + 2, nil
	case 'r':
		b.WriteByte('\r')
		return i + 2, nil
	case 't':
		b.WriteByte('\t')
		return i + 2, nil
	case 'u':
		return decodeUnicodeEscape(raw, i, b)
	default:
		return 0, errors.New("invalid escape")
	}
}

func decodeUnicodeEscape(raw []byte, i int, b *strings.Builder) (int, error) {
	r, next, err := readHex4(raw, i)
	if err != nil {
		return 0, err
	}
	if utf16.IsSurrogate(rune(r)) {
		if r < 0xDC00 && next+6 <= len(raw) && raw[next] == '\\' && raw[next+1] == 'u' {
			low, after, err := readHex4(raw, next)
			if err != nil {
				return 0, err
			}
			combined := utf16.DecodeRune(rune(r), rune(low))
			if combined == utf8.RuneError {
				return 0, errors.New("unpaired surrogate")
			}
			b.WriteRune(combined)
			return after, nil
		}
		return 0, errors.New("unpaired surrogate")
	}
	b.WriteRune(rune(r))
	return next, nil
}

func readHex4(raw []byte, i int) (uint16, int, error) {
	if i+6 > len(raw) || raw[i] != '\\' || raw[i+1] != 'u' {
		return 0, 0, errors.New("invalid escape")
	}
	v, err := strconv.ParseUint(string(raw[i+2:i+6]), 16, 16)
	if err != nil {
		return 0, 0, err
	}
	return uint16(v), i + 6, nil
}
