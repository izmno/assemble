package httpapi

import (
	"net/http"

	"github.com/Izmno/assemble/services/artifacts/internal/cache"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/artifacts/internal/docs"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/artifacts/internal/pdftext" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/artifacts/internal/render"  // pragma: allowlist secret
)

const (
	renderedHTMLType   = "text/html; charset=utf-8"
	plainTextType      = "text/plain; charset=utf-8"
	renderedCSP        = "sandbox; default-src 'none'; img-src data:; style-src 'unsafe-inline'; font-src data:; form-action 'none'; base-uri 'none'; frame-ancestors 'self'"
	unreadablePDFCode  = "unreadable"
	unreadablePDFText  = "the text of this PDF cannot be read"
	cachedPDFTextMark  = 'T'
	cachedPDFErrorMark = 'U'
)

// GetArtifactVersionRendered implements ServerInterface.
func (h *Server) GetArtifactVersionRendered(w http.ResponseWriter, r *http.Request, artifactID string, version int) {
	if h.docs == nil {
		h.log.Error("get artifact rendered", "err", "artifacts are not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	facts, err := h.docs.Get(r.Context(), artifactID, version)
	if err != nil {
		h.writeDocError(w, err)
		return
	}
	if facts.MediaType == docs.MediaPDF {
		writeError(w, http.StatusBadRequest, "unsupported_kind", "unsupported kind")
		return
	}
	key := cache.Key{ArtifactID: facts.ID, Version: facts.Version, TypeVersion: facts.TypeVersion}
	if h.pages != nil {
		if page, ok := h.pages.Get(key); ok {
			writeRendered(w, page)
			return
		}
	}
	body, _, err := h.docs.Raw(r.Context(), artifactID, version)
	if err != nil {
		h.log.Error("render", "artifact", facts.ID, "version", facts.Version, "err", err)
		h.writeDocError(w, err)
		return
	}
	page, err := renderedPage(facts.MediaType, body)
	if err != nil {
		h.log.Error("render", "artifact", facts.ID, "version", facts.Version, "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	if h.pages != nil {
		h.pages.Put(key, page)
	}
	writeRendered(w, page)
}

// GetArtifactVersionText implements ServerInterface.
func (h *Server) GetArtifactVersionText(w http.ResponseWriter, r *http.Request, artifactID string, version int) {
	if h.docs == nil {
		h.log.Error("get artifact text", "err", "artifacts are not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	facts, err := h.docs.Get(r.Context(), artifactID, version)
	if err != nil {
		h.writeDocError(w, err)
		return
	}
	if facts.MediaType == docs.MediaPDF {
		h.writePDFText(w, r, facts)
		return
	}
	body, _, err := h.docs.Raw(r.Context(), artifactID, version)
	if err != nil {
		h.log.Error("render", "artifact", facts.ID, "version", facts.Version, "err", err)
		h.writeDocError(w, err)
		return
	}
	text, err := plainText(facts.MediaType, body)
	if err != nil {
		h.log.Error("render", "artifact", facts.ID, "version", facts.Version, "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	writePlainText(w, text)
}

func (h *Server) writePDFText(w http.ResponseWriter, r *http.Request, facts docs.VersionFacts) {
	key := cache.Key{ArtifactID: facts.ID, Version: facts.Version, TypeVersion: facts.TypeVersion, View: cache.ViewText}
	if h.pages != nil {
		if kept, ok := h.pages.Get(key); ok {
			writeCachedPDFText(w, kept)
			return
		}
	}
	body, _, err := h.docs.Raw(r.Context(), facts.ID, facts.Version)
	if err != nil {
		h.log.Error("render", "artifact", facts.ID, "version", facts.Version, "err", err)
		h.writeDocError(w, err)
		return
	}
	text, err := pdftext.Text(body, h.limits.PDFTextTimeout, h.limits.PDFMaxUnpackedBytes)
	if err != nil {
		kept := []byte{cachedPDFErrorMark}
		if h.pages != nil {
			h.pages.Put(key, kept)
		}
		writeError(w, http.StatusUnprocessableEntity, unreadablePDFCode, unreadablePDFText)
		return
	}
	kept := encodePDFText(text)
	if h.pages != nil {
		h.pages.Put(key, kept)
	}
	writePlainText(w, text)
}

func encodePDFText(text []byte) []byte {
	kept := make([]byte, 1+len(text))
	kept[0] = cachedPDFTextMark
	copy(kept[1:], text)
	return kept
}

func writeCachedPDFText(w http.ResponseWriter, kept []byte) {
	if len(kept) == 0 || kept[0] == cachedPDFErrorMark {
		writeError(w, http.StatusUnprocessableEntity, unreadablePDFCode, unreadablePDFText)
		return
	}
	writePlainText(w, kept[1:])
}

func writePlainText(w http.ResponseWriter, text []byte) {
	w.Header().Set("Content-Type", plainTextType)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(text)
}

func renderedPage(mediaType string, body []byte) ([]byte, error) {
	if mediaType == docs.MediaHTML {
		return body, nil
	}
	return render.Page(body)
}

func plainText(mediaType string, body []byte) ([]byte, error) {
	if mediaType == docs.MediaHTML {
		return render.HTMLText(body)
	}
	return render.Text(body)
}

func writeRendered(w http.ResponseWriter, page []byte) {
	w.Header().Set("Content-Type", renderedHTMLType)
	w.Header().Set("Content-Security-Policy", renderedCSP)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(page)
}
