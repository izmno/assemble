package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Izmno/assemble/pkg/item"                          // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/artifacts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/changes"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/claims"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/decisions" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/flags"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/links"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/messages"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/projects"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/review"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/work"      // pragma: allowlist secret
)

// Server serves the board API.
type Server struct {
	items     itemAPI
	messages  messageAPI
	artifacts artifactAPI
	reviews   reviewAPI
	decisions decisionAPI
	work      workAPI
	claims    claimAPI
	changes   changeAPI
	links     linkAPI
	flags     flagAPI
	projects  projectAPI
	db        *sql.DB
	ready     func() bool
	log       *slog.Logger
}

type itemAPI interface {
	Create(ctx context.Context, userID string, in item.Input, stationID ...*string) (items.Item, error)
	CreateIn(ctx context.Context, userID string, in item.Input, stationID, projectID *string) (items.Item, error)
	Get(ctx context.Context, id string) (items.Item, error)
	Read(ctx context.Context, ref string) (items.Item, error)
	ListPage(ctx context.Context, stationID, q, status, limit, cursor, projectID *string) (items.Page, error)
	Edit(ctx context.Context, id string, in items.Edit) (items.Item, error)
	Revisions(ctx context.Context, id string) ([]items.Revision, error)
	Reject(ctx context.Context, id, userID, reason string) (items.Item, error)
	Reopen(ctx context.Context, id, userID string) (items.Item, error)
	Delete(ctx context.Context, id, userID string) error
	SetProperties(ctx context.Context, id, userID string, raw map[string]json.RawMessage) (items.Item, error)
	Properties(ctx context.Context, ids []string) (map[string]items.Properties, error)
}

type messageAPI interface {
	Create(ctx context.Context, itemID string, in messages.Input) (messages.Message, error)
	List(ctx context.Context, itemID string, stationID *string) ([]messages.Message, error)
}

type artifactAPI interface {
	Create(ctx context.Context, itemID string, in artifacts.Input) (artifacts.Artifact, error)
	List(ctx context.Context, itemID string) ([]artifacts.Artifact, error)
	Get(ctx context.Context, itemID, stationID string, version int) (artifacts.Artifact, error)
	Inspect(ctx context.Context, itemID string, version int, in artifacts.InspectionInput) (artifacts.Artifact, error)
}

type reviewAPI interface {
	Decide(ctx context.Context, itemID string, in review.Input) (items.Item, error)
}

type decisionAPI interface {
	List(ctx context.Context, query decisions.Query) (decisions.Page, error)
}

type workAPI interface {
	List(ctx context.Context, role, stationID, userID string, projectID *string, agent *string) (work.Listed, error)
}

type claimAPI interface {
	Claim(ctx context.Context, itemID, role, userID string, agent *string) (claims.Claim, error)
	Release(ctx context.Context, itemID, userID string) error
	Active(ctx context.Context, states []claims.State) (map[string]claims.Claim, error)
}

type changeAPI interface {
	List(ctx context.Context, after, limit *string) (changes.Page, error)
}

type linkAPI interface {
	Add(ctx context.Context, itemID string, in links.Input) (links.Link, error)
	Remove(ctx context.Context, itemID, typ, targetID, userID string) error
	For(ctx context.Context, itemID string) (links.Lists, error)
}

type flagAPI interface {
	ForItems(ctx context.Context, ids []string) (map[string][]flags.Flag, error)
	Clear(ctx context.Context, itemID, flagID, userID string) error
}

type projectAPI interface {
	Create(ctx context.Context, name string, description *string, lineID *string) (projects.Project, error)
	List(ctx context.Context) ([]projects.Project, error)
	Update(ctx context.Context, id string, in projects.Patch) (projects.Project, error)
	GetRules(ctx context.Context, id string) (projects.ProjectRules, error)
	PutRules(ctx context.Context, id, rules string, revision int, savedBy *string) (projects.ProjectRules, error)
	ListRulesHistory(ctx context.Context, id string) ([]projects.ProjectRulesRevision, error)
	GetRulesHistoryRevision(ctx context.Context, id string, revision int) (projects.ProjectRules, error)
}

// New builds the handler. ready reports whether the process should take
// traffic; a nil ready func is treated as ready. db is pinged by /readyz.
func New(items itemAPI, msgs messageAPI, artifacts artifactAPI, reviews reviewAPI, db *sql.DB, ready func() bool, log *slog.Logger) *Server {
	if log == nil {
		log = slog.Default()
	}
	return &Server{items: items, messages: msgs, artifacts: artifacts, reviews: reviews, db: db, ready: ready, log: log}
}

// WithDecisions sets the lister for recorded decisions. ListDecisions
// answers 500 when it was never called.
func (h *Server) WithDecisions(api decisionAPI) *Server {
	h.decisions = api
	return h
}

// WithWork sets the work list. ListWork answers 500 when it was never called.
func (h *Server) WithWork(api workAPI) *Server {
	h.work = api
	return h
}

// WithClaims sets the claim service. Claim routes answer 500 when it was never called.
// Item and work reads then report claim null.
func (h *Server) WithClaims(api claimAPI) *Server {
	h.claims = api
	return h
}

// WithChanges sets the change feed. ListChanges answers 500 when it was never called.
func (h *Server) WithChanges(api changeAPI) *Server {
	h.changes = api
	return h
}

// WithLinks sets the item link service. Link routes answer 500 when it was never called.
// A single-item read then omits links.
func (h *Server) WithLinks(api linkAPI) *Server {
	h.links = api
	return h
}

// WithFlags sets the item flag service. DeleteItemFlag answers 500 when it
// was never called. Item responses then report flags as [].
func (h *Server) WithFlags(api flagAPI) *Server {
	h.flags = api
	return h
}

// WithProjects sets the project service. Project routes answer 500 when it
// was never called.
func (h *Server) WithProjects(api projectAPI) *Server {
	h.projects = api
	return h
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

// ListItems implements ServerInterface.
func (h *Server) ListItems(w http.ResponseWriter, r *http.Request, params ListItemsParams) {
	q := r.URL.Query()
	if len(q["stationId"]) > 1 || len(q["q"]) > 1 || len(q["status"]) > 1 || len(q["limit"]) > 1 || len(q["cursor"]) > 1 || len(q["projectId"]) > 1 {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	page, err := h.items.ListPage(r.Context(), params.StationId, params.Q, params.Status, params.Limit, params.Cursor, params.ProjectId)
	if err != nil {
		var invalid *item.Invalid
		if !errors.As(err, &invalid) {
			h.log.Error("list items", "err", err)
			writeError(w, http.StatusInternalServerError, "internal", "internal error")
			return
		}
		h.writeItemError(w, err)
		return
	}
	owned, err := h.itemClaims(r.Context(), page.Items)
	if err != nil {
		h.log.Error("list items", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	out := toItems(page.Items, owned)
	refs := make([]*Item, len(out))
	for i := range out {
		refs[i] = &out[i]
	}
	if err := h.attachFlags(r.Context(), refs...); err != nil {
		h.log.Error("list items", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	writeJSON(w, http.StatusOK, ItemList{Items: out, NextCursor: page.Next})
}

// ListDecisions implements ServerInterface.
func (h *Server) ListDecisions(w http.ResponseWriter, r *http.Request, params ListDecisionsParams) {
	query := r.URL.Query()
	if len(query["itemId"]) > 1 || len(query["decision"]) > 1 || len(query["since"]) > 1 || len(query["cursor"]) > 1 {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if h.decisions == nil {
		h.log.Error("list decisions", "err", "decision list is not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	page, err := h.decisions.List(r.Context(), decisions.Query{
		ItemID:   params.ItemId,
		Decision: params.Decision,
		Since:    params.Since,
		Cursor:   params.Cursor,
	})
	if err != nil {
		h.writeDecisionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, DecisionList{
		Decisions:  toDecisionRecords(page.Decisions),
		NextCursor: page.Next,
	})
}

// ListChanges implements ServerInterface.
func (h *Server) ListChanges(w http.ResponseWriter, r *http.Request, params ListChangesParams) {
	if len(r.URL.Query()["after"]) > 1 || len(r.URL.Query()["limit"]) > 1 {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if h.changes == nil {
		h.log.Error("list changes", "err", "change feed is not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	page, err := h.changes.List(r.Context(), params.After, params.Limit)
	if err != nil {
		switch {
		case errors.Is(err, changes.ErrInvalid):
			writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		case errors.Is(err, changes.ErrCursorExpired):
			writeError(w, http.StatusGone, "cursor_expired", "cursor expired")
		default:
			h.log.Error("list changes", "err", err)
			writeError(w, http.StatusInternalServerError, "internal", "internal error")
		}
		return
	}
	writeJSON(w, http.StatusOK, ChangeList{Changes: toChanges(page.Changes), Next: page.Next})
}

func toChanges(in []changes.Entry) []Change {
	out := make([]Change, 0, len(in))
	for _, e := range in {
		out = append(out, Change{
			Seq: e.Seq, Kind: ChangeKind(e.Kind), ItemId: e.ItemID, StationId: e.StationID, At: e.At.UTC(),
		})
	}
	return out
}

// ListWork implements ServerInterface.
func (h *Server) ListWork(w http.ResponseWriter, r *http.Request, params ListWorkParams) {
	q := r.URL.Query()
	if len(q["role"]) > 1 || len(q["stationId"]) > 1 || len(q["userId"]) > 1 || len(q["projectId"]) > 1 || len(q["agent"]) > 1 {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if h.work == nil {
		h.log.Error("list work", "err", "work list is not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	listed, err := h.work.List(r.Context(), queryString(params.Role), queryString(params.StationId), queryString(params.UserId), params.ProjectId, params.Agent)
	if err != nil {
		var invalid *work.Invalid
		if errors.As(err, &invalid) && invalid != nil && invalid.Message != "" {
			writeError(w, http.StatusBadRequest, "invalid_request", invalid.Message)
			return
		}
		if errors.Is(err, artifacts.ErrStorageUnavailable) {
			writeError(w, http.StatusServiceUnavailable, "storage_unavailable", "artifact storage is unavailable")
			return
		}
		if errors.Is(err, work.ErrUnavailable) {
			writeError(w, http.StatusServiceUnavailable, "unavailable", "stations service is unavailable")
			return
		}
		h.log.Error("list work", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	if err := h.attachEntryProperties(r.Context(), listed.Work); err != nil {
		h.log.Error("list work", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	owned, err := h.workClaims(r.Context(), listed.Work)
	if err != nil {
		h.log.Error("list work", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	out := toWorkList(listed.Work, owned, listed.Projects)
	refs := make([]*Item, len(out.Work))
	for i := range out.Work {
		refs[i] = &out.Work[i].Item
	}
	if err := h.attachFlags(r.Context(), refs...); err != nil {
		h.log.Error("list work", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func queryString(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

func toWorkList(list []work.Entry, owned map[string]*Claim, projects []work.Project) WorkList {
	out := make([]WorkEntry, 0, len(list))
	for _, entry := range list {
		var current *Artifact
		if entry.Current != nil {
			art := toArtifact(*entry.Current)
			current = &art
		}
		claim := claimFor(owned, entry.Item.ID)
		out = append(out, WorkEntry{
			Item: toItem(entry.Item, claim), Station: WorkStation{Id: entry.Station.ID, Name: entry.Station.Name, Artifact: entry.Station.Artifact},
			Instructions: WorkInstructions{Guidelines: entry.Instructions.Guidelines, Role: entry.Instructions.Role}, CurrentArtifact: current, Feedback: toMessages(entry.Feedback), Claim: claim,
			Worker: toWorkerRef(entry.Worker),
		})
	}
	held := make([]WorkProject, 0, len(projects))
	for _, project := range projects {
		held = append(held, WorkProject{Id: project.ID, Name: project.Name, Rules: project.Rules})
	}
	return WorkList{Work: out, Projects: held}
}

func toWorkerRef(w *work.WorkerRef) *WorkerRef {
	if w == nil {
		return nil
	}
	return &WorkerRef{Id: w.ID, Name: w.Name}
}

// CreateItem implements ServerInterface.
func (h *Server) CreateItem(w http.ResponseWriter, r *http.Request) {
	var body CreateItemRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	created, err := h.items.CreateIn(r.Context(), body.UserId, item.Input{
		Title:       body.Title,
		Description: body.Description,
		Source:      body.Source,
	}, body.StationId, body.ProjectId)
	if err != nil {
		h.writeItemError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toItem(created, nil))
}

// GetItem implements ServerInterface.
func (h *Server) GetItem(w http.ResponseWriter, r *http.Request, itemID string) {
	got, err := h.items.Read(r.Context(), itemID)
	if err != nil {
		var invalid *item.Invalid
		switch {
		case errors.As(err, &invalid):
			h.writeItemError(w, err)
		case errors.Is(err, items.ErrItemNotFound):
			writeError(w, http.StatusNotFound, "not_found", "item not found")
		default:
			h.log.Error("get item", "err", err)
			writeError(w, http.StatusInternalServerError, "internal", "internal error")
		}
		return
	}
	claim, err := h.oneClaim(r.Context(), got)
	if err != nil {
		h.log.Error("get item", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	body := toItem(got, claim)
	if h.links != nil {
		lists, err := h.links.For(r.Context(), got.ID)
		if err != nil {
			h.log.Error("get item", "err", err)
			writeError(w, http.StatusInternalServerError, "internal", "internal error")
			return
		}
		body.Links = toLinks(lists)
	}
	if err := h.attachFlags(r.Context(), &body); err != nil {
		h.log.Error("get item", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	writeJSON(w, http.StatusOK, body)
}

// UpdateItem implements ServerInterface.
func (h *Server) UpdateItem(w http.ResponseWriter, r *http.Request, itemID string) {
	edit, err := decodeEdit(w, r)
	if err != nil {
		var invalid *item.Invalid
		if errors.As(err, &invalid) {
			h.writeItemError(w, err)
			return
		}
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	updated, err := h.items.Edit(r.Context(), itemID, edit)
	if err != nil {
		h.writeEditError(w, err)
		return
	}
	claim, err := h.oneClaim(r.Context(), updated)
	if err != nil {
		h.log.Error("edit item", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	h.writeFlagged(w, r, "edit item", toItem(updated, claim))
}

// RejectItem implements ServerInterface.
func (h *Server) RejectItem(w http.ResponseWriter, r *http.Request, itemID string) {
	var body RejectItemRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	got, err := h.items.Reject(r.Context(), itemID, body.UserId, body.Reason)
	if err != nil {
		h.writeDispositionError(w, err)
		return
	}
	h.writeItem(w, r, got)
}

// ReopenItem implements ServerInterface.
func (h *Server) ReopenItem(w http.ResponseWriter, r *http.Request, itemID string) {
	var body ReopenItemRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	got, err := h.items.Reopen(r.Context(), itemID, body.UserId)
	if err != nil {
		h.writeDispositionError(w, err)
		return
	}
	h.writeItem(w, r, got)
}

// DeleteItem implements ServerInterface.
func (h *Server) DeleteItem(w http.ResponseWriter, r *http.Request, itemID string, params DeleteItemParams) {
	if len(r.URL.Query()["userId"]) > 1 {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if err := h.items.Delete(r.Context(), itemID, queryString(params.UserId)); err != nil {
		h.writeDispositionError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Server) writeItem(w http.ResponseWriter, r *http.Request, got items.Item) {
	claim, err := h.oneClaim(r.Context(), got)
	if err != nil {
		h.log.Error("item", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	h.writeFlagged(w, r, "item", toItem(got, claim))
}

// writeFlagged attaches the item's flags and answers 200 with it.
func (h *Server) writeFlagged(w http.ResponseWriter, r *http.Request, op string, body Item) {
	if err := h.attachFlags(r.Context(), &body); err != nil {
		h.log.Error(op, "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	writeJSON(w, http.StatusOK, body)
}

func (h *Server) writeDispositionError(w http.ResponseWriter, err error) {
	var invalid *item.Invalid
	switch {
	case errors.As(err, &invalid):
		message := "invalid request"
		if invalid != nil && invalid.Message != "" {
			message = invalid.Message
		}
		writeError(w, http.StatusBadRequest, "invalid_request", message)
	case errors.Is(err, items.ErrNotFound):
		writeError(w, http.StatusBadRequest, "invalid_request", "unknown user")
	case errors.Is(err, items.ErrItemNotFound):
		writeError(w, http.StatusNotFound, "not_found", "item not found")
	case errors.Is(err, items.ErrAlreadyRejected):
		writeError(w, http.StatusConflict, "already_rejected", err.Error())
	case errors.Is(err, items.ErrNotRejected):
		writeError(w, http.StatusConflict, "not_rejected", err.Error())
	case errors.Is(err, items.ErrHasHistory):
		writeError(w, http.StatusConflict, "has_history", err.Error())
	default:
		h.log.Error("item disposition", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
	}
}

// ListItemRevisions implements ServerInterface.
func (h *Server) ListItemRevisions(w http.ResponseWriter, r *http.Request, itemID string) {
	list, err := h.items.Revisions(r.Context(), itemID)
	if err != nil {
		if errors.Is(err, items.ErrItemNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "item not found")
			return
		}
		h.log.Error("list revisions", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	writeJSON(w, http.StatusOK, ItemRevisionList{Revisions: toRevisions(list)})
}

// jsonField records whether a JSON key was present, including when its value is null.
type jsonField struct {
	set   bool
	value *string
}

func (f *jsonField) UnmarshalJSON(b []byte) error {
	f.set = true
	if string(b) == "null" {
		return nil
	}
	var value string
	if err := json.Unmarshal(b, &value); err != nil {
		return err
	}
	f.value = &value
	return nil
}

// jsonInt records whether a JSON key was present, including when its value is null.
type jsonInt struct {
	set   bool
	value *int
}

func (f *jsonInt) UnmarshalJSON(b []byte) error {
	f.set = true
	if string(b) == "null" {
		return nil
	}
	var value int
	if err := json.Unmarshal(b, &value); err != nil {
		return err
	}
	f.value = &value
	return nil
}

func decodeEdit(w http.ResponseWriter, r *http.Request) (items.Edit, error) {
	var body struct {
		UserID      *string   `json:"userId"`
		Revision    *int      `json:"revision"`
		Title       jsonField `json:"title"`
		Description jsonField `json:"description"`
		Source      jsonField `json:"source"`
		ProjectID   jsonField `json:"projectId"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		return items.Edit{}, err
	}
	if body.Title.set && body.Title.value == nil {
		return items.Edit{}, &item.Invalid{Message: "title is required"}
	}
	userID := ""
	if body.UserID != nil {
		userID = *body.UserID
	}
	revision := 0
	if body.Revision != nil {
		revision = *body.Revision
	}
	var title *string
	if body.Title.set {
		title = body.Title.value
	}
	return items.Edit{
		UserID: userID, Revision: revision, Title: title,
		Description: body.Description.value, HasDescription: body.Description.set,
		Source: body.Source.value, HasSource: body.Source.set,
		ProjectID: body.ProjectID.value, HasProject: body.ProjectID.set,
	}, nil
}

func (h *Server) writeEditError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, items.ErrItemNotFound):
		writeError(w, http.StatusNotFound, "not_found", "item not found")
	case errors.Is(err, items.ErrStaleRevision):
		writeError(w, http.StatusConflict, "stale_revision", "item was changed by someone else")
	default:
		var invalid *item.Invalid
		if errors.As(err, &invalid) || errors.Is(err, items.ErrNotFound) {
			h.writeItemError(w, err)
			return
		}
		h.log.Error("edit item", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
	}
}

func toRevisions(list []items.Revision) []ItemRevision {
	out := make([]ItemRevision, 0, len(list))
	for _, rev := range list {
		out = append(out, ItemRevision{
			Revision: rev.Revision, Title: rev.Title, Description: rev.Description,
			Source: rev.Source, EditedBy: rev.EditedBy, EditedAt: rev.EditedAt,
		})
	}
	return out
}

// ListMessages implements ServerInterface.
func (h *Server) ListMessages(w http.ResponseWriter, r *http.Request, itemID string, params ListMessagesParams) {
	if len(r.URL.Query()["stationId"]) > 1 {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	list, err := h.messages.List(r.Context(), itemID, params.StationId)
	if err != nil {
		h.writeMessageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, MessageList{Messages: toMessages(list)})
}

// CreateMessage implements ServerInterface.
func (h *Server) CreateMessage(w http.ResponseWriter, r *http.Request, itemID string) {
	var body CreateMessageRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	created, err := h.messages.Create(r.Context(), itemID, messages.Input{
		Kind:      string(body.Kind),
		Role:      string(body.Role),
		CreatedBy: body.CreatedBy,
		Body:      body.Body,
		ReplyTo:   body.ReplyTo,
	})
	if err != nil {
		h.writeMessageError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toMessage(created))
}

// CreateArtifact implements ServerInterface.
func (h *Server) CreateArtifact(w http.ResponseWriter, r *http.Request, itemID string) {
	var body struct {
		UserID          string  `json:"userId"`
		Content         *string `json:"content"`
		ArtifactID      *string `json:"artifactId"`
		ArtifactVersion *int    `json:"artifactVersion"`
		Type            *string `json:"type"`
		Note            *string `json:"note"`
		Agent           *string `json:"agent"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	in := artifacts.Input{
		UserID:          body.UserID,
		ArtifactID:      body.ArtifactID,
		ArtifactVersion: body.ArtifactVersion,
		Type:            body.Type,
		Note:            body.Note,
		Agent:           body.Agent,
	}
	if body.Content != nil {
		in.Content = *body.Content
		in.ContentSet = true
	}
	created, err := h.artifacts.Create(r.Context(), itemID, in)
	if err != nil {
		h.writeArtifactError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toCreatedArtifact(created))
}

// ListArtifacts implements ServerInterface.
func (h *Server) ListArtifacts(w http.ResponseWriter, r *http.Request, itemID string) {
	list, err := h.artifacts.List(r.Context(), itemID)
	if err != nil {
		h.writeArtifactError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ArtifactSummaryList{Artifacts: toArtifactSummaries(list)})
}

// GetArtifact implements ServerInterface.
func (h *Server) GetArtifact(w http.ResponseWriter, r *http.Request, itemID string, version int, params GetArtifactParams) {
	if len(r.URL.Query()["stationId"]) > 1 {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	got, err := h.artifacts.Get(r.Context(), itemID, params.StationId, version)
	if err != nil {
		h.writeArtifactError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toArtifact(got))
}

// RecordInspection implements ServerInterface.
func (h *Server) RecordInspection(w http.ResponseWriter, r *http.Request, itemID string, version int) {
	var body RecordInspectionRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	got, err := h.artifacts.Inspect(r.Context(), itemID, version, artifacts.InspectionInput{
		UserID:   body.UserId,
		Kind:     string(body.Kind),
		Verdict:  string(body.Verdict),
		Findings: requestFindings(body.Findings),
		Summary:  body.Summary,
		Agent:    body.Agent,
	})
	if err != nil {
		h.writeArtifactError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toArtifact(got))
}

// ReviewItem implements ServerInterface.
func (h *Server) ReviewItem(w http.ResponseWriter, r *http.Request, itemID string) {
	var body ReviewRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	decided, err := h.reviews.Decide(r.Context(), itemID, review.Input{
		UserID:          body.UserId,
		Decision:        string(body.Decision),
		Comment:         body.Comment,
		TargetStationID: body.TargetStationId,
	})
	if err != nil {
		h.writeReviewError(w, err)
		return
	}
	props, err := h.propertiesFor(r.Context(), []string{decided.ID})
	if err != nil {
		h.log.Error("review item", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	decided.Properties = props[decided.ID]
	claim, err := h.oneClaim(r.Context(), decided)
	if err != nil {
		h.log.Error("review item", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	h.writeFlagged(w, r, "review item", toItem(decided, claim))
}

func (h *Server) writeDecisionError(w http.ResponseWriter, err error) {
	var invalid *item.Invalid
	if errors.As(err, &invalid) {
		message := "invalid request"
		if invalid != nil && invalid.Message != "" {
			message = invalid.Message
		}
		writeError(w, http.StatusBadRequest, "invalid_request", message)
		return
	}
	h.log.Error("list decisions", "err", err)
	writeError(w, http.StatusInternalServerError, "internal", "internal error")
}

func toDecisionRecords(list []decisions.Decision) []DecisionRecord {
	out := make([]DecisionRecord, 0, len(list))
	for _, row := range list {
		out = append(out, DecisionRecord{
			ItemId:          row.ItemID,
			Decision:        DecisionRecordDecision(row.Decision),
			StationId:       row.StationID,
			TargetStationId: row.TargetStationID,
			ArtifactVersion: row.ArtifactVersion,
			Comment:         row.Comment,
			DecidedBy:       row.DecidedBy,
			At:              row.At,
		})
	}
	return out
}

func (h *Server) writeReviewError(w http.ResponseWriter, err error) {
	var invalid *item.Invalid
	switch {
	case errors.Is(err, review.ErrItemNotFound):
		writeError(w, http.StatusNotFound, "not_found", "item not found")
	case errors.Is(err, review.ErrUnknownUser):
		writeError(w, http.StatusBadRequest, "invalid_request", "unknown user")
	case errors.Is(err, review.ErrNotReviewable):
		writeError(w, http.StatusConflict, "not_reviewable", err.Error())
	case errors.Is(err, review.ErrOpenQuestions):
		writeError(w, http.StatusConflict, "open_questions", "a question at this station is unanswered")
	case errors.Is(err, review.ErrInspectionBlocking):
		writeError(w, http.StatusConflict, "inspection_blocking", err.Error())
	case errors.Is(err, review.ErrSendBackNotAllowed):
		writeError(w, http.StatusConflict, "send_back_not_allowed", "this station does not allow sending back to that station")
	case errors.As(err, &invalid) && invalid.Message != "":
		writeError(w, http.StatusBadRequest, "invalid_request", invalid.Message)
	default:
		h.log.Error("review item", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
	}
}

func (h *Server) writeArtifactError(w http.ResponseWriter, err error) {
	var invalid *item.Invalid
	if errors.As(err, &invalid) {
		message := "invalid request"
		if invalid != nil && invalid.Message != "" {
			message = invalid.Message
		}
		writeError(w, http.StatusBadRequest, "invalid_request", message)
		return
	}
	if errors.Is(err, artifacts.ErrItemNotFound) || errors.Is(err, items.ErrItemNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "item not found")
		return
	}
	if errors.Is(err, artifacts.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "artifact not found")
		return
	}
	if errors.Is(err, artifacts.ErrUnknownUser) {
		writeError(w, http.StatusBadRequest, "invalid_request", "unknown user")
		return
	}
	if errors.Is(err, artifacts.ErrNotAccepting) {
		writeError(w, http.StatusConflict, "not_accepting_artifact", "item is not accepting an artifact")
		return
	}
	if errors.Is(err, artifacts.ErrNotInspectable) {
		writeError(w, http.StatusConflict, "not_inspectable", err.Error())
		return
	}
	if errors.Is(err, artifacts.ErrAlreadyClaimed) {
		writeError(w, http.StatusConflict, "already_claimed", "item is claimed by someone else")
		return
	}
	if errors.Is(err, artifacts.ErrNoStations) {
		writeError(w, http.StatusConflict, "no_stations", "the line has no stations")
		return
	}
	if errors.Is(err, artifacts.ErrStorageUnavailable) {
		writeError(w, http.StatusServiceUnavailable, "storage_unavailable", "artifact storage is unavailable")
		return
	}
	if errors.Is(err, artifacts.ErrUnavailable) {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "stations service is unavailable")
		return
	}
	h.log.Error("artifact", "err", err)
	writeError(w, http.StatusInternalServerError, "internal", "internal error")
}

func toArtifactSummaries(list []artifacts.Artifact) []ArtifactSummary {
	out := make([]ArtifactSummary, 0, len(list))
	for _, art := range list {
		out = append(out, toArtifactSummary(art))
	}
	return out
}

func toArtifactSummary(art artifacts.Artifact) ArtifactSummary {
	sum := ArtifactSummary{
		Version:   art.Version,
		StationId: art.StationID,
		Type:      art.Type,
		Status:    art.Status,
		Note:      art.Note,
		CreatedBy: art.CreatedBy,
		CreatedAt: art.CreatedAt,
		Agent:     toClaimAgent(art.Agent),
	}
	if art.ArtifactID != "" && art.ArtifactVersion > 0 {
		id := art.ArtifactID
		version := art.ArtifactVersion
		sum.ArtifactId = &id
		sum.ArtifactVersion = &version
		if art.MediaType != "" {
			media := art.MediaType
			sum.MediaType = &media
		}
	}
	return sum
}

func toArtifact(art artifacts.Artifact) Artifact {
	return Artifact{
		Version:     art.Version,
		StationId:   art.StationID,
		Type:        art.Type,
		Status:      art.Status,
		Content:     art.Content,
		Note:        art.Note,
		CreatedBy:   art.CreatedBy,
		CreatedAt:   art.CreatedAt,
		Inspections: toInspections(art.Inspections),
		Agent:       toClaimAgent(art.Agent),
	}
}

func toCreatedArtifact(art artifacts.Artifact) Artifact {
	out := toArtifact(art)
	if art.ArtifactID != "" && art.ArtifactVersion > 0 {
		id := art.ArtifactID
		version := art.ArtifactVersion
		out.ArtifactId = &id
		out.ArtifactVersion = &version
		if art.MediaType != "" {
			media := art.MediaType
			out.MediaType = &media
		}
	}
	return out
}

func toClaimAgent(agent *artifacts.Agent) *ClaimAgent {
	if agent == nil {
		return nil
	}
	return &ClaimAgent{Id: agent.ID, Name: agent.Name}
}

func toInspections(in []artifacts.Inspection) []Inspection {
	out := make([]Inspection, 0, len(in))
	for _, row := range in {
		findings := make([]Finding, 0, len(row.Findings))
		for _, finding := range row.Findings {
			findings = append(findings, Finding{Text: finding.Text, Severity: FindingSeverity(finding.Severity)})
		}
		out = append(out, Inspection{
			By: row.By, UserId: row.UserID, Kind: InspectionKind(row.Kind),
			Verdict: InspectionVerdict(row.Verdict), Findings: findings, Summary: row.Summary, At: row.At,
			Agent: toClaimAgent(row.Agent),
		})
	}
	return out
}

func requestFindings(in *[]Finding) []artifacts.Finding {
	if in == nil {
		return nil
	}
	out := make([]artifacts.Finding, len(*in))
	for i, finding := range *in {
		out[i] = artifacts.Finding{Text: finding.Text, Severity: string(finding.Severity)}
	}
	return out
}

func (h *Server) writeMessageError(w http.ResponseWriter, err error) {
	var invalid *messages.Invalid
	if errors.As(err, &invalid) {
		message := "invalid request"
		if invalid != nil && invalid.Message != "" {
			message = invalid.Message
		}
		writeError(w, http.StatusBadRequest, "invalid_request", message)
		return
	}
	if errors.Is(err, messages.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "item not found")
		return
	}
	h.log.Error("messages", "err", err)
	writeError(w, http.StatusInternalServerError, "internal", "internal error")
}

func toMessages(list []messages.Message) []Message {
	out := make([]Message, 0, len(list))
	for _, msg := range list {
		out = append(out, toMessage(msg))
	}
	return out
}

func toMessage(msg messages.Message) Message {
	return Message{
		Id:        msg.ID,
		ItemId:    msg.ItemID,
		StationId: msg.StationID,
		Kind:      MessageKind(msg.Kind),
		Role:      MessageRole(msg.Role),
		CreatedBy: msg.CreatedBy,
		Author:    msg.Author,
		Body:      msg.Body,
		ReplyTo:   msg.ReplyTo,
		Resolved:  msg.Resolved,
		CreatedAt: msg.CreatedAt,
	}
}

func (h *Server) writeItemError(w http.ResponseWriter, err error) {
	var invalid *item.Invalid
	if errors.As(err, &invalid) {
		message := "invalid request"
		if invalid != nil && invalid.Message != "" {
			message = invalid.Message
		}
		writeError(w, http.StatusBadRequest, "invalid_request", message)
		return
	}
	if errors.Is(err, items.ErrNotFound) {
		writeError(w, http.StatusBadRequest, "invalid_request", "unknown user")
		return
	}
	h.log.Error("create item", "err", err)
	writeError(w, http.StatusInternalServerError, "internal", "internal error")
}

func toItems(list []items.Item, owned map[string]*Claim) []Item {
	out := make([]Item, 0, len(list))
	for _, it := range list {
		out = append(out, toItem(it, claimFor(owned, it.ID)))
	}
	return out
}

// CreateItemLink implements ServerInterface.
func (h *Server) CreateItemLink(w http.ResponseWriter, r *http.Request, itemID string) {
	if h.links == nil {
		h.log.Error("create link", "err", "links are not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	var body struct {
		UserID   string `json:"userId"`
		Type     string `json:"type"`
		TargetID string `json:"targetId"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	got, err := h.links.Add(r.Context(), itemID, links.Input{UserID: body.UserID, Type: body.Type, TargetID: body.TargetID})
	if err != nil {
		h.writeLinkError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, ItemLink{Type: ItemLinkType(got.Type), TargetId: got.TargetID, CreatedAt: got.CreatedAt})
}

// DeleteItemLink implements ServerInterface.
func (h *Server) DeleteItemLink(w http.ResponseWriter, r *http.Request, itemID, linkType, targetID string, params DeleteItemLinkParams) {
	if len(r.URL.Query()["userId"]) > 1 {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if h.links == nil {
		h.log.Error("delete link", "err", "links are not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	if err := h.links.Remove(r.Context(), itemID, linkType, targetID, queryString(params.UserId)); err != nil {
		h.writeLinkError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Server) writeLinkError(w http.ResponseWriter, err error) {
	var invalid *links.Invalid
	switch {
	case errors.As(err, &invalid):
		message := "invalid request"
		if invalid != nil && invalid.Message != "" {
			message = invalid.Message
		}
		writeError(w, http.StatusBadRequest, "invalid_request", message)
	case errors.Is(err, links.ErrUnknownUser):
		writeError(w, http.StatusBadRequest, "invalid_request", "unknown user")
	case errors.Is(err, links.ErrItemNotFound):
		writeError(w, http.StatusNotFound, "not_found", "item not found")
	case errors.Is(err, links.ErrTargetNotFound):
		writeError(w, http.StatusNotFound, "not_found", "target not found")
	case errors.Is(err, links.ErrMissing):
		writeError(w, http.StatusNotFound, "not_found", "link not found")
	case errors.Is(err, links.ErrCycle):
		writeError(w, http.StatusConflict, "link_cycle", err.Error())
	case errors.Is(err, links.ErrExists), errors.Is(err, links.ErrParent):
		writeError(w, http.StatusConflict, "link_exists", err.Error())
	default:
		h.log.Error("link", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
	}
}

func toLinks(l links.Lists) *ItemLinks {
	return &ItemLinks{
		DependsOn:    l.DependsOn,
		DependedOnBy: l.DependedOnBy,
		DerivedFrom:  l.DerivedFrom,
		DerivedInto:  l.DerivedInto,
	}
}

func toItem(it items.Item, claim *Claim) Item {
	return Item{
		Id:              it.ID,
		Number:          it.Number,
		Title:           it.Title,
		Description:     it.Description,
		Source:          it.Source,
		CreatedBy:       it.CreatedBy,
		CreatedAt:       it.CreatedAt,
		StationId:       it.StationID,
		Status:          ItemStatus(it.Status),
		StatusChangedAt: it.StatusChangedAt,
		RejectedAt:      it.RejectedAt,
		Claim:           claim,
		Revision:        it.Revision,
		Properties:      toProperties(it.Properties),
		Flags:           []ItemFlag{},
		Project:         toProjectRef(it.Project),
	}
}

func toProjectRef(p *items.ProjectRef) *struct {
	Id   string `json:"id"` //nolint:revive // generated Item.project uses Id
	Name string `json:"name"`
} {
	if p == nil {
		return nil
	}
	return &struct {
		Id   string `json:"id"` //nolint:revive // generated Item.project uses Id
		Name string `json:"name"`
	}{Id: p.ID, Name: p.Name}
}

// attachFlags sets the flags of each item with one read. Items keep []
// when the flag service is not configured.
func (h *Server) attachFlags(ctx context.Context, list ...*Item) error {
	if h.flags == nil || len(list) == 0 {
		return nil
	}
	ids := make([]string, len(list))
	for i, it := range list {
		ids[i] = it.Id
	}
	found, err := h.flags.ForItems(ctx, ids)
	if err != nil {
		return err
	}
	for _, it := range list {
		out := make([]ItemFlag, 0, len(found[it.Id]))
		for _, f := range found[it.Id] {
			out = append(out, ItemFlag{
				Id: f.ID, Kind: ItemFlagKind(f.Kind), Message: f.Message,
				SourceItemId: f.SourceItemID, Reason: ItemFlagReason(f.Reason), At: f.At.UTC(),
			})
		}
		it.Flags = out
	}
	return nil
}

// DeleteItemFlag implements ServerInterface.
func (h *Server) DeleteItemFlag(w http.ResponseWriter, r *http.Request, itemID, flagID string, params DeleteItemFlagParams) {
	if len(r.URL.Query()["userId"]) > 1 {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if h.flags == nil {
		h.log.Error("clear flag", "err", "flags are not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	err := h.flags.Clear(r.Context(), itemID, flagID, queryString(params.UserId))
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, flags.ErrNoUser), errors.Is(err, flags.ErrUnknownUser):
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
	case errors.Is(err, flags.ErrItemNotFound), errors.Is(err, flags.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	default:
		h.log.Error("clear flag", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
	}
}

// PutItemProperties implements ServerInterface.
func (h *Server) PutItemProperties(w http.ResponseWriter, r *http.Request, itemID string) {
	var body struct {
		UserID     string                     `json:"userId"`
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	got, err := h.items.SetProperties(r.Context(), itemID, body.UserID, body.Properties)
	if err != nil {
		h.writePropertyError(w, err)
		return
	}
	h.writeItem(w, r, got)
}

func (h *Server) writePropertyError(w http.ResponseWriter, err error) {
	var invalid *item.Invalid
	switch {
	case errors.As(err, &invalid) || errors.Is(err, items.ErrNotFound):
		h.writeItemError(w, err)
	case errors.Is(err, items.ErrItemNotFound):
		writeError(w, http.StatusNotFound, "not_found", "item not found")
	default:
		h.log.Error("set properties", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
	}
}

func (h *Server) attachEntryProperties(ctx context.Context, list []work.Entry) error {
	ids := make([]string, len(list))
	for i := range list {
		ids[i] = list[i].Item.ID
	}
	props, err := h.propertiesFor(ctx, ids)
	if err != nil {
		return err
	}
	for i := range list {
		list[i].Item.Properties = props[list[i].Item.ID]
	}
	return nil
}

func (h *Server) propertiesFor(ctx context.Context, ids []string) (map[string]items.Properties, error) {
	if h.items == nil || len(ids) == 0 {
		return map[string]items.Properties{}, nil
	}
	found, err := h.items.Properties(ctx, ids)
	if err != nil {
		return nil, err
	}
	if found == nil {
		found = map[string]items.Properties{}
	}
	return found, nil
}

func toProperties(p items.Properties) map[string]any {
	out := make(map[string]any, len(p))
	for key, value := range p {
		switch value.Kind {
		case items.KindText:
			out[key] = value.Text
		case items.KindNumber:
			out[key] = json.Number(value.Number)
		case items.KindBoolean:
			out[key] = value.Bool
		case items.KindLink:
			out[key] = map[string]string{"url": value.URL}
		}
	}
	return out
}

func projectIDOf(it items.Item) *string {
	if it.Project == nil || it.Project.ID == "" {
		return nil
	}
	id := it.Project.ID
	return &id
}

func claimFor(owned map[string]*Claim, id string) *Claim {
	if owned == nil {
		return nil
	}
	return owned[id]
}

func (h *Server) itemClaims(ctx context.Context, list []items.Item) (map[string]*Claim, error) {
	if h.claims == nil || len(list) == 0 {
		return nil, nil
	}
	states := make([]claims.State, len(list))
	for i, it := range list {
		states[i] = claims.State{ID: it.ID, Status: it.Status, StationID: it.StationID, ProjectID: projectIDOf(it)}
	}
	return h.claimsOf(ctx, states)
}

func (h *Server) workClaims(ctx context.Context, list []work.Entry) (map[string]*Claim, error) {
	if h.claims == nil || len(list) == 0 {
		return nil, nil
	}
	states := make([]claims.State, len(list))
	for i, entry := range list {
		states[i] = claims.State{ID: entry.Item.ID, Status: entry.Item.Status, StationID: entry.Item.StationID, ProjectID: projectIDOf(entry.Item)}
	}
	return h.claimsOf(ctx, states)
}

func (h *Server) oneClaim(ctx context.Context, it items.Item) (*Claim, error) {
	owned, err := h.itemClaims(ctx, []items.Item{it})
	if err != nil || owned == nil {
		return nil, err
	}
	return owned[it.ID], nil
}

func (h *Server) claimsOf(ctx context.Context, states []claims.State) (map[string]*Claim, error) {
	found, err := h.claims.Active(ctx, states)
	if err != nil {
		return nil, err
	}
	out := make(map[string]*Claim, len(found))
	for id, row := range found {
		claim := claimJSON(row)
		out[id] = &claim
	}
	return out, nil
}

// ClaimWork implements ServerInterface.
func (h *Server) ClaimWork(w http.ResponseWriter, r *http.Request, itemID string) {
	if h.claims == nil {
		h.log.Error("claim work", "err", "claims are not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	var body ClaimRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	got, err := h.claims.Claim(r.Context(), itemID, string(body.Role), body.UserId, body.Agent)
	if err != nil {
		h.writeClaimError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ClaimResponse{Claim: claimJSON(got)})
}

func claimJSON(row claims.Claim) Claim {
	out := Claim{By: row.By, Role: ClaimRole(row.Role), ExpiresAt: row.ExpiresAt}
	if row.Agent != nil {
		out.Agent = &ClaimAgent{Id: row.Agent.ID, Name: row.Agent.Name}
	}
	return out
}

// ReleaseWork implements ServerInterface.
func (h *Server) ReleaseWork(w http.ResponseWriter, r *http.Request, itemID string, params ReleaseWorkParams) {
	if len(r.URL.Query()["userId"]) > 1 {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	if queryString(params.UserId) == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "user is required")
		return
	}
	if h.claims == nil {
		h.log.Error("release work", "err", "claims are not configured")
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	if err := h.claims.Release(r.Context(), itemID, queryString(params.UserId)); err != nil {
		h.writeClaimError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Server) writeClaimError(w http.ResponseWriter, err error) {
	var invalid *claims.Invalid
	switch {
	case errors.As(err, &invalid) && invalid != nil && invalid.Message != "":
		writeError(w, http.StatusBadRequest, "invalid_request", invalid.Message)
	case errors.Is(err, claims.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "item not found")
	case errors.Is(err, claims.ErrUnknownUser):
		writeError(w, http.StatusBadRequest, "invalid_request", "unknown user")
	case errors.Is(err, claims.ErrAlreadyClaimed):
		writeError(w, http.StatusConflict, "already_claimed", "item is claimed by someone else")
	case errors.Is(err, claims.ErrNotClaimable):
		writeError(w, http.StatusConflict, "not_claimable", "item has no work for that role")
	case errors.Is(err, claims.ErrNoStations):
		writeError(w, http.StatusConflict, "no_stations", "the line has no stations")
	case errors.Is(err, claims.ErrUnavailable):
		writeError(w, http.StatusServiceUnavailable, "unavailable", "stations service is unavailable")
	default:
		h.log.Error("claim", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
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
