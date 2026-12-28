package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/Izmno/assemble/services/gateway/internal/board" // pragma: allowlist secret
)

// RecordInspection implements ServerInterface.
// The CSRF header is checked before the caller, then the body.
func (h *Server) RecordInspection(w http.ResponseWriter, r *http.Request, itemID string, version int, _ RecordInspectionParams) {
	if h.csrfRejected(r) {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return
	}
	user, ok := h.currentUser(w, r)
	if !ok {
		return
	}
	buf, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(buf))
	var body RecordInspectionRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	raw, err := kindRaw(buf)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	value := ""
	if body.Kind != nil {
		value = *body.Kind
	}
	_, keyed := bearerToken(r)
	kind, message := inspectionKind(raw, value, keyed)
	if message != "" {
		writeError(w, http.StatusBadRequest, "invalid_request", message)
		return
	}
	if !keyed && body.Agent != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "agent is not allowed for a browser session")
		return
	}
	recorded, err := h.items.RecordInspection(r.Context(), itemID, version, board.NewInspection{
		UserID:   user.ID,
		Kind:     kind,
		Verdict:  body.Verdict,
		Findings: findingInputs(body.Findings),
		Summary:  body.Summary,
		Agent:    body.Agent,
	})
	if err != nil {
		h.writeInspectionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toArtifact(recorded))
}

// inspectionKind defaults an omitted kind. Null and any other value are rejected.
func inspectionKind(raw json.RawMessage, value string, keyed bool) (string, string) {
	if len(bytes.TrimSpace(raw)) == 0 {
		if keyed {
			return "agent", ""
		}
		return "human", ""
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) || !allowedKind(value, keyed) {
		if keyed {
			return "", "kind must be human or agent"
		}
		return "", "kind must be human for a browser session"
	}
	return value, ""
}

func allowedKind(value string, keyed bool) bool {
	return value == "human" || (keyed && value == "agent")
}

func kindRaw(buf []byte) (json.RawMessage, error) {
	var probe struct {
		Kind json.RawMessage `json:"kind"`
	}
	if err := json.NewDecoder(bytes.NewReader(buf)).Decode(&probe); err != nil {
		return nil, err
	}
	return probe.Kind, nil
}

func findingInputs(in *[]Finding) *[]board.FindingInput {
	if in == nil {
		return nil
	}
	out := make([]board.FindingInput, len(*in))
	for i, finding := range *in {
		out[i] = board.FindingInput{Text: finding.Text, Severity: string(finding.Severity)}
	}
	return &out
}

func (h *Server) writeInspectionError(w http.ResponseWriter, err error) {
	var api *board.APIError
	if errors.As(err, &api) {
		switch api.Status {
		case http.StatusBadRequest:
			message := api.Message
			if message == "" {
				message = "invalid request"
			}
			writeError(w, http.StatusBadRequest, "invalid_request", message)
			return
		case http.StatusNotFound:
			message := "item not found"
			if api.Message == "item not found" || api.Message == "artifact not found" {
				message = api.Message
			}
			writeError(w, http.StatusNotFound, "not_found", message)
			return
		case http.StatusConflict:
			if api.Code == "not_inspectable" || api.Code == "already_claimed" {
				writeError(w, http.StatusConflict, api.Code, api.Message)
				return
			}
		}
	}
	h.log.Error("record inspection", "err", err)
	writeError(w, http.StatusInternalServerError, "internal", "internal error")
}
