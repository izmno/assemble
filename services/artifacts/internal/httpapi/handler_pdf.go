package httpapi

import (
	"bytes"
	"errors"
	"io"
	"mime"
	"net/http"
)

func isPDFRequest(r *http.Request) bool {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && media == rawPDFType
}

func (h *Server) createPDFArtifact(w http.ResponseWriter, r *http.Request, caller string) {
	body, ok := h.readPDFBody(w, r)
	if !ok {
		return
	}
	created, err := h.docs.CreatePDF(r.Context(), body, caller)
	if err != nil {
		h.writeDocError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toArtifactVersion(created))
}

func (h *Server) addPDFVersion(w http.ResponseWriter, r *http.Request, artifactID, caller string) {
	body, ok := h.readPDFBody(w, r)
	if !ok {
		return
	}
	created, err := h.docs.AppendPDF(r.Context(), artifactID, body, caller)
	if err != nil {
		h.writeDocError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toArtifactVersion(created))
}

// readPDFBody reads a raw PDF upload and enforces the size limit while
// reading so an oversized body cannot fill memory.
func (h *Server) readPDFBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, h.limits.MaxArtifactBytes))
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", tooLargeMessage(h.limits.MaxArtifactBytes))
			return nil, false
		}
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return nil, false
	}
	if !bytes.HasPrefix(body, []byte(pdfPrefix)) {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return nil, false
	}
	return body, true
}
