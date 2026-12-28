package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/Izmno/assemble/pkg/item"                        // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/board" // pragma: allowlist secret
)

type itemAPI interface {
	Create(ctx context.Context, in board.NewItem) (board.Item, error)
	List(ctx context.Context) ([]board.Item, error)
	ListPage(ctx context.Context, in board.ItemQuery) (board.ItemPage, error)
	ListDecisions(ctx context.Context, decision string, since time.Time, cursor *string) (board.DecisionPage, error)
	ListItemDecisions(ctx context.Context, itemID string, cursor *string) (board.DecisionPage, error)
	ListAtStation(ctx context.Context, stationID string) ([]board.Item, error)
	Ready(ctx context.Context) error
	SubmitArtifact(ctx context.Context, itemID string, in board.NewArtifact) (board.Artifact, error)
	GetItem(ctx context.Context, itemID string) (board.Item, error)
	ListArtifacts(ctx context.Context, itemID string) ([]board.ArtifactSummary, error)
	GetArtifact(ctx context.Context, itemID string, version int, stationID string) (board.Artifact, error)
	RecordInspection(ctx context.Context, itemID string, version int, in board.NewInspection) (board.Artifact, error)
	ListMessages(ctx context.Context, itemID string, stationID *string) ([]board.Message, error)
	CreateMessage(ctx context.Context, itemID string, in board.NewMessage) (board.Message, error)
	ReviewItem(ctx context.Context, itemID string, in board.ReviewDecision) (board.Item, error)
	ListWork(ctx context.Context, role, stationID, userID, projectID string, agent *string) (board.WorkList, error)
	ClaimWork(ctx context.Context, itemID, role, userID string, agent *string) (board.Claim, error)
	ReleaseWork(ctx context.Context, itemID, userID string) error
	RejectItem(ctx context.Context, itemID string, in board.ItemReject) (board.Item, error)
	ReopenItem(ctx context.Context, itemID, userID string) (board.Item, error)
	DeleteItem(ctx context.Context, itemID, userID string) error
	UpdateItem(ctx context.Context, itemID string, in board.ItemEdit) (board.Item, error)
	SetProperties(ctx context.Context, itemID string, in board.ItemProperties) (board.Item, error)
	ListItemRevisions(ctx context.Context, itemID string) ([]board.ItemRevision, error)
	CreateLink(ctx context.Context, itemID string, in board.NewLink) (board.Link, error)
	DeleteLink(ctx context.Context, itemID, linkType, targetID, userID string) error
	ClearFlag(ctx context.Context, itemID, flagID, userID string) error
}

// ListItems implements ServerInterface.
// The query is sent to the board as given, and the board checks it.
func (h *Server) ListItems(w http.ResponseWriter, r *http.Request, params ListItemsParams) {
	if _, ok := h.currentUser(w, r); !ok {
		return
	}
	if params.ProjectId != nil && !validProjectFilter(*params.ProjectId) {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	page, err := h.items.ListPage(r.Context(), board.ItemQuery{
		StationID: params.StationId,
		Q:         params.Q,
		Status:    params.Status,
		Limit:     params.Limit,
		Cursor:    params.Cursor,
		ProjectID: params.ProjectId,
	})
	if err != nil {
		h.writeBoardError(w, "list items", err)
		return
	}
	list := page.Items
	if len(list) > 200 {
		list = list[:200]
	}
	writeJSON(w, http.StatusOK, ItemList{Items: toItems(list), NextCursor: page.NextCursor})
}

// CreateItem implements ServerInterface.
// The CSRF header is checked before the session, then the body.
func (h *Server) CreateItem(w http.ResponseWriter, r *http.Request, _ CreateItemParams) {
	if h.csrfRejected(r) {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return
	}
	user, ok := h.currentUser(w, r)
	if !ok {
		return
	}
	var body CreateItemRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	norm, err := item.Normalize(item.Input{
		Title:       body.Title,
		Description: body.Description,
		Source:      body.Source,
	})
	if err != nil {
		var invalid *item.Invalid
		message := "invalid request"
		if errors.As(err, &invalid) && invalid.Message != "" {
			message = invalid.Message
		}
		writeError(w, http.StatusBadRequest, "invalid_request", message)
		return
	}
	created, err := h.items.Create(r.Context(), board.NewItem{
		UserID:      user.ID,
		Title:       norm.Title,
		Description: norm.Description,
		Source:      norm.Source,
		StationID:   body.StationId,
		ProjectID:   body.ProjectId,
	})
	if err != nil {
		h.writeBoardError(w, "create item", err)
		return
	}
	writeJSON(w, http.StatusCreated, toItem(created))
}

// RejectItem implements ServerInterface.
// The CSRF header is checked before the caller, then the body. The reason
// is forwarded as sent; the board trims and checks its length.
func (h *Server) RejectItem(w http.ResponseWriter, r *http.Request, itemID string, _ RejectItemParams) {
	if h.csrfRejected(r) {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return
	}
	user, ok := h.currentUser(w, r)
	if !ok {
		return
	}
	var body RejectItemRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	updated, err := h.items.RejectItem(r.Context(), itemID, board.ItemReject{
		UserID: user.ID,
		Reason: body.Reason,
	})
	if err != nil {
		h.writeItemDispositionError(w, "reject item", err)
		return
	}
	writeJSON(w, http.StatusOK, toItem(updated))
}

// ReopenItem implements ServerInterface.
// The CSRF header is checked before the caller. There is no request body.
func (h *Server) ReopenItem(w http.ResponseWriter, r *http.Request, itemID string, _ ReopenItemParams) {
	if h.csrfRejected(r) {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return
	}
	user, ok := h.currentUser(w, r)
	if !ok {
		return
	}
	updated, err := h.items.ReopenItem(r.Context(), itemID, user.ID)
	if err != nil {
		h.writeItemDispositionError(w, "reopen item", err)
		return
	}
	writeJSON(w, http.StatusOK, toItem(updated))
}

// DeleteItem implements ServerInterface.
// The CSRF header is checked before the caller. Success is 204.
func (h *Server) DeleteItem(w http.ResponseWriter, r *http.Request, itemID string, _ DeleteItemParams) {
	if h.csrfRejected(r) {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return
	}
	user, ok := h.currentUser(w, r)
	if !ok {
		return
	}
	if err := h.items.DeleteItem(r.Context(), itemID, user.ID); err != nil {
		h.writeItemDispositionError(w, "delete item", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// UpdateItem implements ServerInterface.
// The CSRF header is checked before the caller, then the body.
// The editor is the signed-in user.
func (h *Server) UpdateItem(w http.ResponseWriter, r *http.Request, itemID string, _ UpdateItemParams) {
	if h.csrfRejected(r) {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return
	}
	user, ok := h.currentUser(w, r)
	if !ok {
		return
	}
	edit, err := decodeItemEdit(w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", editErrorMessage(err))
		return
	}
	edit.UserID = user.ID
	updated, err := h.items.UpdateItem(r.Context(), itemID, edit)
	if err != nil {
		h.writeItemTextError(w, "edit item", err)
		return
	}
	writeJSON(w, http.StatusOK, toItem(updated))
}

// PutItemProperties implements ServerInterface.
// The CSRF header is checked before the caller, then the body.
// The signed-in user is sent to the board. Property values are not checked here.
func (h *Server) PutItemProperties(w http.ResponseWriter, r *http.Request, itemID string, _ PutItemPropertiesParams) {
	if h.csrfRejected(r) {
		writeError(w, http.StatusForbidden, "forbidden", "missing X-Requested-With header")
		return
	}
	user, ok := h.currentUser(w, r)
	if !ok {
		return
	}
	var body struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	updated, err := h.items.SetProperties(r.Context(), itemID, board.ItemProperties{
		UserID:     user.ID,
		Properties: body.Properties,
	})
	if err != nil {
		h.writeItemTextError(w, "set properties", err)
		return
	}
	writeJSON(w, http.StatusOK, toItem(updated))
}

func editErrorMessage(err error) string {
	var invalid *item.Invalid
	if !errors.As(err, &invalid) {
		return "invalid JSON body"
	}
	if invalid != nil && invalid.Message != "" {
		return invalid.Message
	}
	return "invalid request"
}

func (h *Server) writeItemTextError(w http.ResponseWriter, op string, err error) {
	var api *board.APIError
	if errors.As(err, &api) {
		switch api.Status {
		case http.StatusBadRequest:
			writeError(w, http.StatusBadRequest, dispositionCode(api.Code, "invalid_request"), dispositionMessage(api.Message, "invalid request"))
			return
		case http.StatusNotFound:
			writeError(w, http.StatusNotFound, dispositionCode(api.Code, "not_found"), dispositionMessage(api.Message, "item not found"))
			return
		case http.StatusConflict:
			if api.Code == "stale_revision" {
				writeError(w, http.StatusConflict, "stale_revision", dispositionMessage(api.Message, "item was changed by someone else"))
				return
			}
		}
	}
	h.log.Error(op, "err", err)
	writeError(w, http.StatusInternalServerError, "internal", "internal error")
}

// optionalText records whether a JSON key was present, including null.
type optionalText struct {
	set   bool
	value *string
}

func (o *optionalText) UnmarshalJSON(b []byte) error {
	o.set = true
	if string(b) == "null" {
		return nil
	}
	var value string
	if err := json.Unmarshal(b, &value); err != nil {
		return err
	}
	o.value = &value
	return nil
}

func decodeItemEdit(w http.ResponseWriter, r *http.Request) (board.ItemEdit, error) {
	var body struct {
		Revision    *int         `json:"revision"`
		Title       optionalText `json:"title"`
		Description optionalText `json:"description"`
		Source      optionalText `json:"source"`
		ProjectID   optionalText `json:"projectId"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		return board.ItemEdit{}, err
	}
	if body.Revision == nil || *body.Revision < 1 {
		return board.ItemEdit{}, &item.Invalid{Message: "revision is required"}
	}
	if body.Title.set && body.Title.value == nil {
		return board.ItemEdit{}, &item.Invalid{Message: "title is required"}
	}
	title := "item"
	if body.Title.set {
		title = *body.Title.value
	}
	var description, source *string
	if body.Description.set {
		description = body.Description.value
	}
	if body.Source.set {
		source = body.Source.value
	}
	norm, err := item.Normalize(item.Input{Title: title, Description: description, Source: source})
	if err != nil {
		return board.ItemEdit{}, err
	}
	out := board.ItemEdit{
		Revision:       *body.Revision,
		HasDescription: body.Description.set,
		HasSource:      body.Source.set,
	}
	if body.Title.set {
		kept := norm.Title
		out.Title = &kept
		out.HasTitle = true
	}
	if out.HasDescription {
		out.Description = norm.Description
	}
	if out.HasSource {
		out.Source = norm.Source
	}
	if body.ProjectID.set {
		out.HasProjectID = true
		out.ProjectID = body.ProjectID.value
	}
	return out, nil
}

func (h *Server) writeItemDispositionError(w http.ResponseWriter, op string, err error) {
	var api *board.APIError
	if errors.As(err, &api) {
		switch api.Status {
		case http.StatusBadRequest:
			writeError(w, http.StatusBadRequest, dispositionCode(api.Code, "invalid_request"), dispositionMessage(api.Message, "invalid request"))
			return
		case http.StatusNotFound:
			writeError(w, http.StatusNotFound, dispositionCode(api.Code, "not_found"), dispositionMessage(api.Message, "item not found"))
			return
		case http.StatusConflict:
			switch api.Code {
			case "already_rejected", "not_rejected", "has_history":
				writeError(w, http.StatusConflict, api.Code, api.Message)
				return
			}
		}
	}
	h.log.Error(op, "err", err)
	writeError(w, http.StatusInternalServerError, "internal", "internal error")
}

func dispositionCode(code, fallback string) string {
	if code == "" {
		return fallback
	}
	return code
}

func dispositionMessage(message, fallback string) string {
	if message == "" {
		return fallback
	}
	return message
}

func (h *Server) writeBoardError(w http.ResponseWriter, op string, err error) {
	var api *board.APIError
	if errors.As(err, &api) && api.Status == http.StatusBadRequest {
		message := api.Message
		if message == "" {
			message = "invalid request"
		}
		writeError(w, http.StatusBadRequest, "invalid_request", message)
		return
	}
	h.log.Error(op, "err", err)
	writeError(w, http.StatusInternalServerError, "internal", "internal error")
}

func toItems(list []board.Item) []Item {
	out := make([]Item, 0, len(list))
	for _, it := range list {
		out = append(out, toItem(it))
	}
	return out
}

func toItem(it board.Item) Item {
	status := ItemStatus(it.Status)
	changed := it.StatusChangedAt
	return Item{
		Id:              it.ID,
		Number:          numberPtr(it.Number),
		Title:           it.Title,
		Description:     it.Description,
		Source:          it.Source,
		CreatedBy:       it.CreatedBy,
		CreatedAt:       it.CreatedAt,
		StationId:       it.StationID,
		Status:          &status,
		StatusChangedAt: &changed,
		RejectedAt:      it.RejectedAt,
		Claim:           toClaimPtr(it.Claim),
		Revision:        revisionPtr(it.Revision),
		Properties:      itemProperties(it.Properties),
		Flags:           itemFlags(it.Flags),
		Project:         toItemProject(it.Project),
	}
}

func toItemProject(in *board.ItemProject) *ItemProject {
	if in == nil {
		return nil
	}
	return &ItemProject{Id: in.ID, Name: in.Name}
}

// validProjectFilter reports whether v is none or a canonical UUID.
func validProjectFilter(v string) bool {
	return v == "none" || canonicalUUID(v)
}

func canonicalUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if s[i] != '-' {
				return false
			}
			continue
		}
		if (s[i] < '0' || s[i] > '9') && (s[i] < 'a' || s[i] > 'f') && (s[i] < 'A' || s[i] > 'F') {
			return false
		}
	}
	return true
}

// itemFlags returns the board's flags, [] when there are none.
func itemFlags(in []board.ItemFlag) *[]ItemFlag {
	out := make([]ItemFlag, 0, len(in))
	for _, f := range in {
		out = append(out, ItemFlag{
			Id:           f.ID,
			Kind:         f.Kind,
			Message:      f.Message,
			SourceItemId: f.SourceItemID,
			Reason:       f.Reason,
			At:           f.At.UTC(),
		})
	}
	return &out
}

func numberPtr(n int64) *int64 {
	return &n
}

func itemProperties(in map[string]json.RawMessage) *map[string]any {
	out := make(map[string]any, len(in))
	for key, value := range in {
		out[key] = value
	}
	return &out
}

func revisionPtr(n int) *int {
	return &n
}

func toItemRevisions(list []board.ItemRevision) []ItemRevision {
	out := make([]ItemRevision, 0, len(list))
	for _, rev := range list {
		out = append(out, ItemRevision{
			Revision:    rev.Revision,
			Title:       rev.Title,
			Description: rev.Description,
			Source:      rev.Source,
			EditedBy:    rev.EditedBy,
			EditedAt:    rev.EditedAt,
		})
	}
	return out
}
