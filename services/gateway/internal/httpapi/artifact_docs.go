package httpapi

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/Izmno/assemble/services/gateway/internal/artifacts" // pragma: allowlist secret
)

const (
	rawMarkdownType  = "text/markdown; charset=utf-8"
	rawPDFType       = "application/pdf"
	renderedHTMLType = "text/html; charset=utf-8"
	plainTextType    = "text/plain; charset=utf-8"
	renderedCSP      = "sandbox; default-src 'none'; img-src data:; style-src 'unsafe-inline'; font-src data:; form-action 'none'; base-uri 'none'; frame-ancestors 'self'"
	pdfRawCSP        = "frame-ancestors 'self'"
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
	if isPDFUpload(r) {
		h.createPDFArtifact(w, r, user.ID)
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

func isPDFUpload(r *http.Request) bool {
	if r == nil {
		return false
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && media == rawPDFType
}

// readPDFUpload reads a raw PDF body and enforces the deployment size
// limit while reading so an oversized body cannot fill memory.
func (h *Server) readPDFUpload(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, h.maxArtifactBytes()))
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", tooLargeMessage(h.maxArtifactBytes()))
			return nil, false
		}
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return nil, false
	}
	return body, true
}

func (h *Server) createPDFArtifact(w http.ResponseWriter, r *http.Request, userID string) {
	body, ok := h.readPDFUpload(w, r)
	if !ok {
		return
	}
	if h.artifacts == nil {
		h.writeArtifactDocError(w, errors.New("artifacts client is not configured"))
		return
	}
	created, err := h.artifacts.CreatePDFArtifact(r.Context(), userID, body)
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

func (h *Server) addPDFVersion(w http.ResponseWriter, r *http.Request, userID, artifactID string) {
	body, ok := h.readPDFUpload(w, r)
	if !ok {
		return
	}
	if h.artifacts == nil {
		h.writeArtifactDocError(w, errors.New("artifacts client is not configured"))
		return
	}
	created, err := h.artifacts.AddPDFVersion(r.Context(), userID, artifactID, body)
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
func (h *Server) GetArtifactVersionRaw(w http.ResponseWriter, r *http.Request, artifactID string, version int, _ GetArtifactVersionRawParams) {
	if _, ok := h.currentUser(w, r); !ok {
		return
	}
	download, ok := rawDownload(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if h.artifacts == nil {
		h.writeArtifactDocError(w, errors.New("artifacts client is not configured"))
		return
	}
	raw, upstreamType, err := h.artifacts.GetArtifactVersionRawDocument(r.Context(), artifactID, version)
	if err != nil {
		h.writeArtifactDocError(w, err)
		return
	}
	contentType, ext, pdf, known := rawKind(upstreamType)
	if !known {
		h.writeArtifactDocError(w, errors.New("artifacts raw content type is not a stored document kind"))
		return
	}
	disposition := "inline"
	if download {
		disposition = fmt.Sprintf(`attachment; filename="artifact-%s-v%d.%s"`, artifactID, version, ext)
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Disposition", disposition)
	if pdf {
		w.Header().Set("Content-Security-Policy", pdfRawCSP)
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func rawDownload(r *http.Request) (bool, bool) {
	if r == nil {
		return false, true
	}
	values, present := r.URL.Query()["download"]
	if !present {
		return false, true
	}
	if len(values) != 1 {
		return false, false
	}
	switch values[0] {
	case "true":
		return true, true
	case "false":
		return false, true
	default:
		return false, false
	}
}

func rawKind(contentType string) (served, ext string, pdf bool, ok bool) {
	media := strings.ToLower(strings.TrimSpace(contentType))
	if i := strings.IndexByte(media, ';'); i >= 0 {
		media = strings.TrimSpace(media[:i])
	}
	switch media {
	case "", "text/markdown":
		return rawMarkdownType, "md", false, true
	case "text/html":
		return plainTextType, "html", false, true
	case "application/pdf":
		return rawPDFType, "pdf", true, true
	default:
		return "", "", false, false
	}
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
		case http.StatusBadRequest, http.StatusNotFound, http.StatusRequestEntityTooLarge, http.StatusUnprocessableEntity:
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
