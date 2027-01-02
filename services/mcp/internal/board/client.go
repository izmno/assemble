package board

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// maxBody is the most of a board response this client reads.
const maxBody = 1 << 20

// requestTimeout bounds one board call when the client supplies no HTTP client.
const requestTimeout = 10 * time.Second

// ClaimAgent is the named agent a claim was made as. Name is the name recorded at claim time.
type ClaimAgent struct {
	ID   string `json:"id" jsonschema:"Agent id."`
	Name string `json:"name" jsonschema:"The agent's name at claim time."`
}

// Claim is an active work lease. By is the claimer's display name, or empty when unknown.
// Agent is the named agent the claim was made as, or null when the claim has no agent.
type Claim struct {
	By        string      `json:"by" jsonschema:"Display name of the person who holds the claim, or an empty string when that account is gone."`
	Agent     *ClaimAgent `json:"agent" jsonschema:"Agent the claim was made as, or null when the claim has no agent."`
	Role      string      `json:"role" jsonschema:"builder or inspector."`
	ExpiresAt string      `json:"expiresAt" jsonschema:"When the claim ends, as an RFC3339 timestamp."`
}

// Item is one board entry.
type Item struct {
	ID              string  `json:"id" jsonschema:"Item id."`
	Title           string  `json:"title" jsonschema:"Item title."`
	Description     *string `json:"description" jsonschema:"Item description. Null when the item has none."`
	Source          *string `json:"source" jsonschema:"Source link. Null when the item has none."`
	CreatedBy       string  `json:"createdBy" jsonschema:"Display name of the person who added the item, or an empty string when that account is gone."`
	CreatedAt       string  `json:"createdAt" jsonschema:"When the item was added, as an RFC3339 timestamp."`
	StationID       *string `json:"stationId" jsonschema:"Station that holds the item. Null means the Inbox."`
	Status          string  `json:"status" jsonschema:"Current status, such as in_progress, inspecting, awaiting_review, changes_requested, or done."`
	StatusChangedAt string  `json:"statusChangedAt" jsonschema:"When the status last changed, as an RFC3339 timestamp."`
	Claim           *Claim  `json:"claim" jsonschema:"Active claim, or null when the item is not claimed."`
}

// ProjectRef is the project summary stored with an item.
type ProjectRef struct {
	ID   string `json:"id" jsonschema:"Project id."`
	Name string `json:"name" jsonschema:"Project name."`
}

// ProjectedItem is an item and the project the board stores with it.
// Project is null when the item has none.
type ProjectedItem struct {
	Item
	Project *ProjectRef `json:"project" jsonschema:"Project the item belongs to. Null when the item has none."`
}

// ItemEdit is an item read for a project change.
// Revision is the value PATCH /v1/items/{itemId} requires.
type ItemEdit struct {
	ProjectedItem
	Revision int `json:"revision"`
}

// ItemProjectPatch sets or clears an item's project.
// UserID is the signed-in editor. Revision is the item's current revision.
// A nil ProjectID is sent as null and stores no project.
type ItemProjectPatch struct {
	UserID    string
	Revision  int
	ProjectID *string
}

// ProjectRules is a project's current rules text and revision.
type ProjectRules struct {
	Rules    string `json:"rules"`
	Revision int    `json:"revision"`
}

// Project is one stored project. Description is null when the project has none.
// LineID is null when the project uses the first line.
type Project struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	LineID      *string `json:"lineId"`
}

// WorkerRef is the agent assigned to a station.
type WorkerRef struct {
	ID   string `json:"id" jsonschema:"Agent id."`
	Name string `json:"name" jsonschema:"The agent's current name."`
}

// WorkStation is the station shown on a work entry.
type WorkStation struct {
	ID       string `json:"id" jsonschema:"Station id."`
	Name     string `json:"name" jsonschema:"Station name."`
	Artifact string `json:"artifact" jsonschema:"Name of the artifact this station produces."`
}

// WorkInstructions is the station text for the requested role.
type WorkInstructions struct {
	Guidelines string `json:"guidelines" jsonschema:"Instruction text for the requested role."`
	Role       string `json:"role" jsonschema:"Role these instructions are for: builder or inspector."`
}

// WorkItem is a waiting item and the project it belongs to.
// Project is null when the item has none.
type WorkItem struct {
	Item
	Project *ProjectRef `json:"project" jsonschema:"Project the item belongs to. Null when the item has none."`
}

// WorkProject is one project referenced by listed work, with its current rules.
type WorkProject struct {
	ID    string `json:"id" jsonschema:"Project id."`
	Name  string `json:"name" jsonschema:"Project name."`
	Rules string `json:"rules" jsonschema:"Project rules. Empty when the project has none."`
}

// ListedWork is waiting work and the distinct projects those items belong to.
type ListedWork struct {
	Work     []WorkEntry   `json:"work"`
	Projects []WorkProject `json:"projects"`
}

// WorkEntry is one waiting item and the context that role needs.
// Worker is the agent this station uses for the work, or null when the
// station has none, the role is inspector, or the board omitted the field.
type WorkEntry struct {
	Item            WorkItem         `json:"item" jsonschema:"The waiting item."`
	Station         WorkStation      `json:"station" jsonschema:"Station that holds the item."`
	Instructions    WorkInstructions `json:"instructions" jsonschema:"Instructions for the role that was requested."`
	CurrentArtifact *Artifact        `json:"currentArtifact" jsonschema:"Current artifact at the item's station, or null when that station holds none."`
	Feedback        []Message        `json:"feedback" jsonschema:"Open feedback, oldest first. Empty when there is none."`
	Claim           *Claim           `json:"claim" jsonschema:"Active claim, or null when the item is not claimed."`
	Worker          *WorkerRef       `json:"worker" jsonschema:"The agent this station uses for the work. Null when the station has no worker or the role is inspector."`
}

// ArtifactSummary is one version of an item without its content.
// Agent is the named agent the version was submitted as, or null when it has none.
type ArtifactSummary struct {
	Version   int         `json:"version" jsonschema:"Version number at this station, starting at 1."`
	StationID string      `json:"stationId" jsonschema:"Station that holds this version."`
	Type      string      `json:"type" jsonschema:"Kind of artifact. text is the type the board accepts."`
	Status    string      `json:"status" jsonschema:"current while this is the latest version at its station, then superseded or outdated."`
	Note      *string     `json:"note" jsonschema:"Optional note. Null when the version has none."`
	CreatedBy string      `json:"createdBy" jsonschema:"Display name of the person who submitted the version."`
	CreatedAt string      `json:"createdAt" jsonschema:"When the version was submitted, as an RFC3339 timestamp."`
	Agent     *ClaimAgent `json:"agent" jsonschema:"Agent the version was submitted as, or null when the version has no agent."`
}

// Artifact is one stored version of an item, including its content.
// Agent is the named agent the version was submitted as, or null when it has none.
type Artifact struct {
	Version     int          `json:"version" jsonschema:"Version number at this station, starting at 1."`
	StationID   string       `json:"stationId" jsonschema:"Station that holds this version."`
	Type        string       `json:"type" jsonschema:"Kind of artifact. text is the type the board accepts."`
	Status      string       `json:"status" jsonschema:"current while this is the latest version at its station, then superseded or outdated."`
	Content     string       `json:"content" jsonschema:"Artifact content."`
	Note        *string      `json:"note" jsonschema:"Optional note. Null when the version has none."`
	CreatedBy   string       `json:"createdBy" jsonschema:"Display name of the person who submitted the version."`
	CreatedAt   string       `json:"createdAt" jsonschema:"When the version was submitted, as an RFC3339 timestamp."`
	Inspections []Inspection `json:"inspections" jsonschema:"Inspections of this version, oldest first. Empty when there are none."`
	Agent       *ClaimAgent  `json:"agent" jsonschema:"Agent the version was submitted as, or null when the version has no agent."`
}

// Inspection is one review of an artifact version.
// Agent is the named agent the inspection was recorded as, or null when it has none.
type Inspection struct {
	By       string      `json:"by" jsonschema:"Display name of the inspector, or an empty string when unknown."`
	UserID   string      `json:"userId" jsonschema:"Accounts user id of the inspector."`
	Kind     string      `json:"kind" jsonschema:"human or agent."`
	Verdict  string      `json:"verdict" jsonschema:"pass or findings."`
	Findings []Finding   `json:"findings" jsonschema:"Findings recorded by this inspection. Empty when there are none."`
	Summary  *string     `json:"summary" jsonschema:"Inspection summary. Null when there is none."`
	At       string      `json:"at" jsonschema:"When the inspection was recorded, as an RFC3339 timestamp."`
	Agent    *ClaimAgent `json:"agent" jsonschema:"Agent the inspection was recorded as, or null when the inspection has no agent."`
}

// Finding is one point recorded by an inspection.
type Finding struct {
	Text     string `json:"text" jsonschema:"What the inspection found."`
	Severity string `json:"severity" jsonschema:"minor or major."`
}

// NewArtifact is an artifact submitted for an item.
// UserID is the signed-in user. Nil Type, Note, and Agent are omitted from the board body.
type NewArtifact struct {
	UserID  string
	Content string
	Type    *string
	Note    *string
	Agent   *string
}

// FindingInput is one finding sent with an inspection.
type FindingInput struct {
	Text     string `json:"text"`
	Severity string `json:"severity"`
}

// NewInspection is an inspection recorded on an artifact version.
// UserID is the signed-in user. Nil Findings, Summary, and Agent are omitted from the board body.
type NewInspection struct {
	UserID   string
	Kind     string
	Verdict  string
	Findings *[]FindingInput
	Summary  *string
	Agent    *string
}

// NewMessage is a message posted to an item's conversation.
// UserID is the signed-in user. A nil ReplyTo is omitted from the board body.
type NewMessage struct {
	UserID  string
	Role    string
	Kind    string
	Body    string
	ReplyTo *string
}

// NewItem is an item to store.
// UserID is the signed-in user. Nil Description, Source, StationID, and
// ProjectID are omitted. A nil StationID leaves the item in the Inbox.
// A nil ProjectID stores no project.
type NewItem struct {
	UserID      string
	Title       string
	Description *string
	Source      *string
	StationID   *string
	ProjectID   *string
}

// NewProject is a project to store.
// A nil Description is omitted. The board stores no description when it is
// omitted, null, or empty.
// LineID is omitted unless SetLineID is true. A nil LineID with SetLineID
// is sent as null, which stores the first line.
type NewProject struct {
	Name        string
	Description *string
	LineID      *string
	SetLineID   bool
}

// ProjectPatch is a partial project update.
// A nil Name leaves the name. SetDescription false leaves the description.
// A nil Description with SetDescription clears it.
// SetLineID false leaves the line. A nil LineID with SetLineID stores null,
// which means the first line.
type ProjectPatch struct {
	Name           *string
	Description    *string
	SetDescription bool
	LineID         *string
	SetLineID      bool
}

// ReviewDecision is a decision on an item that is awaiting review.
// UserID is the signed-in user. Nil Comment and TargetStationID are omitted from the board body.
type ReviewDecision struct {
	UserID          string
	Decision        string
	Comment         *string
	TargetStationID *string
}

// Message is one conversation entry. The board's item id and author id are not decoded.
type Message struct {
	ID        string  `json:"id" jsonschema:"Message id."`
	StationID *string `json:"stationId" jsonschema:"Station whose conversation holds the message. Null means the Inbox."`
	Kind      string  `json:"kind" jsonschema:"comment, question, or answer."`
	Role      string  `json:"role" jsonschema:"human, builder, or inspector."`
	Author    string  `json:"author" jsonschema:"Display name of the author, or an empty string when that account is gone."`
	Body      string  `json:"body" jsonschema:"Message text."`
	ReplyTo   *string `json:"replyTo" jsonschema:"Question this answer replies to. Null otherwise."`
	Resolved  bool    `json:"resolved" jsonschema:"True when this message is a question that has an answer."`
	CreatedAt string  `json:"createdAt" jsonschema:"When the message was added, as an RFC3339 timestamp."`
}

// APIError is an error response from the board service.
type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string {
	if e == nil {
		return "board error"
	}
	return fmt.Sprintf("board %d %s: %s", e.Status, e.Code, e.Message)
}

// IsStatus reports whether err is an APIError with status.
func IsStatus(err error, status int) bool {
	var api *APIError
	return errors.As(err, &api) && api.Status == status
}

// Client calls the board service.
type Client struct {
	base string
	http *http.Client
}

// New returns a client for baseURL. A trailing slash is trimmed.
func New(baseURL string) *Client {
	return NewWithClient(baseURL, &http.Client{Timeout: requestTimeout})
}

// NewWithClient is New with an explicit HTTP client. A nil client gets a
// 10 second timeout. All-in-one mode passes an in-process transport so the
// request never leaves the process.
func NewWithClient(baseURL string, c *http.Client) *Client {
	if c == nil {
		c = &http.Client{Timeout: requestTimeout}
	}
	return &Client{base: strings.TrimRight(baseURL, "/"), http: c}
}

// ListWork returns waiting items for role, oldest status change first.
// stationID is omitted from the query when it is empty. userID is the signed-in user.
// projectID is omitted when it is empty. none lists items with no project.
// A project id lists that project. An unknown project id is an empty list.
// A nil agent omits the agent query. A non-nil agent is sent as that name.
func (c *Client) ListWork(ctx context.Context, role, stationID, userID, projectID string, agent *string) (ListedWork, error) {
	q := url.Values{}
	q.Set("role", role)
	q.Set("userId", userID)
	if stationID != "" {
		q.Set("stationId", stationID)
	}
	if projectID != "" {
		q.Set("projectId", projectID)
	}
	if agent != nil {
		q.Set("agent", *agent)
	}
	var out ListedWork
	if err := c.do(ctx, http.MethodGet, "/v1/work?"+q.Encode(), nil, http.StatusOK, &out); err != nil {
		return ListedWork{}, err
	}
	out.Work = readyWork(out.Work)
	if out.Projects == nil {
		out.Projects = []WorkProject{}
	}
	return out, nil
}

// GetItem returns one item and the project the board stores with it.
func (c *Client) GetItem(ctx context.Context, itemID string) (ProjectedItem, error) {
	var out ProjectedItem
	path := "/v1/items/" + url.PathEscape(itemID)
	if err := c.do(ctx, http.MethodGet, path, nil, http.StatusOK, &out); err != nil {
		return ProjectedItem{}, err
	}
	return out, nil
}

// GetItemEdit returns one item, its project, and the revision PATCH requires.
func (c *Client) GetItemEdit(ctx context.Context, itemID string) (ItemEdit, error) {
	var out ItemEdit
	path := "/v1/items/" + url.PathEscape(itemID)
	if err := c.do(ctx, http.MethodGet, path, nil, http.StatusOK, &out); err != nil {
		return ItemEdit{}, err
	}
	return out, nil
}

// PatchItemProject stores in.ProjectID on itemID and returns the item after
// the change. A nil ProjectID is sent as null. Title, description, and
// source are omitted so the board leaves them as they are.
func (c *Client) PatchItemProject(ctx context.Context, itemID string, in ItemProjectPatch) (ProjectedItem, error) {
	body := struct {
		UserID    string  `json:"userId"`
		Revision  int     `json:"revision"`
		ProjectID *string `json:"projectId"`
	}{UserID: in.UserID, Revision: in.Revision, ProjectID: in.ProjectID}
	var out ProjectedItem
	path := "/v1/items/" + url.PathEscape(itemID)
	if err := c.do(ctx, http.MethodPatch, path, body, http.StatusOK, &out); err != nil {
		return ProjectedItem{}, err
	}
	return out, nil
}

// GetProjectRules returns projectID's current rules text.
// A project with no saved rules returns "".
func (c *Client) GetProjectRules(ctx context.Context, projectID string) (string, error) {
	out, err := c.GetProjectRulesState(ctx, projectID)
	if err != nil {
		return "", err
	}
	return out.Rules, nil
}

// GetProjectRulesState returns projectID's current rules text and revision.
// A project whose rules were never saved returns rules "" and revision 0.
func (c *Client) GetProjectRulesState(ctx context.Context, projectID string) (ProjectRules, error) {
	var out ProjectRules
	path := "/v1/projects/" + url.PathEscape(projectID) + "/rules"
	if err := c.do(ctx, http.MethodGet, path, nil, http.StatusOK, &out); err != nil {
		return ProjectRules{}, err
	}
	return out, nil
}

// ProjectRulesWrite replaces a project's rules.
// UserID is sent as X-User-Id. Revision must equal the current rules revision.
type ProjectRulesWrite struct {
	UserID   string
	Rules    string
	Revision int
}

// PutProjectRules replaces projectID's rules and returns the stored text and revision.
// UserID is sent as X-User-Id so the board records the saver.
func (c *Client) PutProjectRules(ctx context.Context, projectID string, in ProjectRulesWrite) (ProjectRules, error) {
	body := struct {
		Rules    string `json:"rules"`
		Revision int    `json:"revision"`
	}{Rules: in.Rules, Revision: in.Revision}
	var out ProjectRules
	path := "/v1/projects/" + url.PathEscape(projectID) + "/rules"
	headers := map[string]string{}
	if in.UserID != "" {
		headers["X-User-Id"] = in.UserID
	}
	if err := c.doHeader(ctx, http.MethodPut, path, body, http.StatusOK, &out, headers); err != nil {
		return ProjectRules{}, err
	}
	return out, nil
}

// ListItems returns the board's items, newest first.
// stationID is omitted from the query when it is empty. inbox lists items
// with no station. A station id lists that station. projectID is omitted
// when it is empty. none lists items with no project. A project id lists
// that project. An unknown project id is an empty list.
func (c *Client) ListItems(ctx context.Context, stationID, projectID string) ([]ProjectedItem, error) {
	path := "/v1/items"
	q := url.Values{}
	if stationID != "" {
		q.Set("stationId", stationID)
	}
	if projectID != "" {
		q.Set("projectId", projectID)
	}
	if encoded := q.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var out struct {
		Items []ProjectedItem `json:"items"`
	}
	if err := c.do(ctx, http.MethodGet, path, nil, http.StatusOK, &out); err != nil {
		return nil, err
	}
	if out.Items == nil {
		out.Items = []ProjectedItem{}
	}
	return out.Items, nil
}

// CreateItem stores in and returns the item the board stored.
func (c *Client) CreateItem(ctx context.Context, in NewItem) (ProjectedItem, error) {
	body := struct {
		Title       string  `json:"title"`
		Description *string `json:"description,omitempty"`
		Source      *string `json:"source,omitempty"`
		UserID      string  `json:"userId"`
		StationID   *string `json:"stationId,omitempty"`
		ProjectID   *string `json:"projectId,omitempty"`
	}{
		Title:       in.Title,
		Description: in.Description,
		Source:      in.Source,
		UserID:      in.UserID,
		StationID:   in.StationID,
		ProjectID:   in.ProjectID,
	}
	var out ProjectedItem
	if err := c.do(ctx, http.MethodPost, "/v1/items", body, http.StatusCreated, &out); err != nil {
		return ProjectedItem{}, err
	}
	return out, nil
}

// CreateProject stores in and returns the project the board stored.
// A nil Description is omitted from the board body.
// LineID is omitted unless SetLineID is true. A nil LineID with SetLineID
// is sent as null.
func (c *Client) CreateProject(ctx context.Context, in NewProject) (Project, error) {
	body := struct {
		Name        string          `json:"name"`
		Description *string         `json:"description,omitempty"`
		LineID      json.RawMessage `json:"lineId,omitempty"`
	}{Name: in.Name, Description: in.Description}
	if in.SetLineID {
		raw, err := jsonLineID(in.LineID)
		if err != nil {
			return Project{}, err
		}
		body.LineID = raw
	}
	var out Project
	if err := c.do(ctx, http.MethodPost, "/v1/projects", body, http.StatusCreated, &out); err != nil {
		return Project{}, err
	}
	return out, nil
}

// UpdateProject changes the supplied fields of projectID and returns the
// project after the change. A nil Name is omitted. Description is omitted
// unless SetDescription is true. A nil Description with SetDescription is
// sent as null. LineID is omitted unless SetLineID is true. A nil LineID
// with SetLineID is sent as null.
func (c *Client) UpdateProject(ctx context.Context, projectID string, in ProjectPatch) (Project, error) {
	body := map[string]any{}
	if in.Name != nil {
		body["name"] = *in.Name
	}
	if in.SetDescription {
		if in.Description == nil {
			body["description"] = nil
		} else {
			body["description"] = *in.Description
		}
	}
	if in.SetLineID {
		if in.LineID == nil {
			body["lineId"] = nil
		} else {
			body["lineId"] = *in.LineID
		}
	}
	var out Project
	path := "/v1/projects/" + url.PathEscape(projectID)
	if err := c.do(ctx, http.MethodPatch, path, body, http.StatusOK, &out); err != nil {
		return Project{}, err
	}
	return out, nil
}

func jsonLineID(lineID *string) (json.RawMessage, error) {
	if lineID == nil {
		return json.RawMessage("null"), nil
	}
	raw, err := json.Marshal(*lineID)
	if err != nil {
		return nil, err
	}
	return raw, nil
}

// ListProjects returns stored projects in the order the board sent them.
// The board sorts by name ascending, ignoring case. The list is empty when
// there are none.
func (c *Client) ListProjects(ctx context.Context) ([]Project, error) {
	var out struct {
		Projects []Project `json:"projects"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/projects", nil, http.StatusOK, &out); err != nil {
		return nil, err
	}
	if out.Projects == nil {
		out.Projects = []Project{}
	}
	return out.Projects, nil
}

// ListArtifacts returns every version of itemID, newest first, without content.
func (c *Client) ListArtifacts(ctx context.Context, itemID string) ([]ArtifactSummary, error) {
	var out struct {
		Artifacts []ArtifactSummary `json:"artifacts"`
	}
	path := "/v1/items/" + url.PathEscape(itemID) + "/artifacts"
	if err := c.do(ctx, http.MethodGet, path, nil, http.StatusOK, &out); err != nil {
		return nil, err
	}
	if out.Artifacts == nil {
		out.Artifacts = []ArtifactSummary{}
	}
	return out.Artifacts, nil
}

// GetArtifact returns one version of itemID at stationID, including its content and inspections.
func (c *Client) GetArtifact(ctx context.Context, itemID string, version int, stationID string) (Artifact, error) {
	q := url.Values{}
	q.Set("stationId", stationID)
	var out Artifact
	path := "/v1/items/" + url.PathEscape(itemID) + "/artifacts/" + strconv.Itoa(version) + "?" + q.Encode()
	if err := c.do(ctx, http.MethodGet, path, nil, http.StatusOK, &out); err != nil {
		return Artifact{}, err
	}
	normalizeArtifact(&out)
	return out, nil
}

// ListMessages returns the current station's conversation, oldest first.
// The station query is omitted so the board uses the item's current station,
// which is the Inbox when the item has none.
func (c *Client) ListMessages(ctx context.Context, itemID string) ([]Message, error) {
	var out struct {
		Messages []Message `json:"messages"`
	}
	path := "/v1/items/" + url.PathEscape(itemID) + "/messages"
	if err := c.do(ctx, http.MethodGet, path, nil, http.StatusOK, &out); err != nil {
		return nil, err
	}
	if out.Messages == nil {
		out.Messages = []Message{}
	}
	return out.Messages, nil
}

// ClaimWork leases itemID to userID for role and returns the claim.
// A nil agent claims with no agent. A non-nil agent is sent as that name.
func (c *Client) ClaimWork(ctx context.Context, itemID, role, userID string, agent *string) (Claim, error) {
	body := struct {
		Role   string  `json:"role"`
		UserID string  `json:"userId"`
		Agent  *string `json:"agent,omitempty"`
	}{Role: role, UserID: userID, Agent: agent}
	var out struct {
		Claim Claim `json:"claim"`
	}
	path := "/v1/work/" + url.PathEscape(itemID) + "/claim"
	if err := c.do(ctx, http.MethodPost, path, body, http.StatusOK, &out); err != nil {
		return Claim{}, err
	}
	return out.Claim, nil
}

// ReleaseWork deletes userID's claim on itemID. The board answers 204 when
// the claim was deleted or there was nothing to delete.
func (c *Client) ReleaseWork(ctx context.Context, itemID, userID string) error {
	q := url.Values{}
	q.Set("userId", userID)
	path := "/v1/work/" + url.PathEscape(itemID) + "/claim?" + q.Encode()
	return c.do(ctx, http.MethodDelete, path, nil, http.StatusNoContent, nil)
}

// SubmitArtifact stores the next version of itemID and returns it.
// A nil Agent is omitted from the board body. A non-nil Agent is sent as that name.
func (c *Client) SubmitArtifact(ctx context.Context, itemID string, in NewArtifact) (Artifact, error) {
	body := struct {
		UserID  string  `json:"userId"`
		Content string  `json:"content"`
		Type    *string `json:"type,omitempty"`
		Note    *string `json:"note,omitempty"`
		Agent   *string `json:"agent,omitempty"`
	}{UserID: in.UserID, Content: in.Content, Type: in.Type, Note: in.Note, Agent: in.Agent}
	var out Artifact
	path := "/v1/items/" + url.PathEscape(itemID) + "/artifacts"
	if err := c.do(ctx, http.MethodPost, path, body, http.StatusCreated, &out); err != nil {
		return Artifact{}, err
	}
	normalizeArtifact(&out)
	return out, nil
}

// RecordInspection stores an inspection of one version and returns that version
// with its active inspections, oldest first.
// A nil Agent is omitted from the board body. A non-nil Agent is sent as that name.
func (c *Client) RecordInspection(ctx context.Context, itemID string, version int, in NewInspection) (Artifact, error) {
	body := struct {
		UserID   string          `json:"userId"`
		Kind     string          `json:"kind"`
		Verdict  string          `json:"verdict"`
		Findings *[]FindingInput `json:"findings,omitempty"`
		Summary  *string         `json:"summary,omitempty"`
		Agent    *string         `json:"agent,omitempty"`
	}{UserID: in.UserID, Kind: in.Kind, Verdict: in.Verdict, Findings: in.Findings, Summary: in.Summary, Agent: in.Agent}
	var out Artifact
	path := "/v1/items/" + url.PathEscape(itemID) + "/artifacts/" + strconv.Itoa(version) + "/inspection"
	if err := c.do(ctx, http.MethodPost, path, body, http.StatusOK, &out); err != nil {
		return Artifact{}, err
	}
	normalizeArtifact(&out)
	return out, nil
}

// CreateMessage posts a message on itemID and returns the stored message.
func (c *Client) CreateMessage(ctx context.Context, itemID string, in NewMessage) (Message, error) {
	body := struct {
		Kind      string  `json:"kind"`
		Role      string  `json:"role"`
		CreatedBy string  `json:"createdBy"`
		Body      string  `json:"body"`
		ReplyTo   *string `json:"replyTo,omitempty"`
	}{Kind: in.Kind, Role: in.Role, CreatedBy: in.UserID, Body: in.Body, ReplyTo: in.ReplyTo}
	var out Message
	path := "/v1/items/" + url.PathEscape(itemID) + "/messages"
	if err := c.do(ctx, http.MethodPost, path, body, http.StatusCreated, &out); err != nil {
		return Message{}, err
	}
	return out, nil
}

// ReviewItem records in on itemID and returns the item after the decision.
func (c *Client) ReviewItem(ctx context.Context, itemID string, in ReviewDecision) (Item, error) {
	body := struct {
		UserID          string  `json:"userId"`
		Decision        string  `json:"decision"`
		Comment         *string `json:"comment,omitempty"`
		TargetStationID *string `json:"targetStationId,omitempty"`
	}{UserID: in.UserID, Decision: in.Decision, Comment: in.Comment, TargetStationID: in.TargetStationID}
	var out Item
	path := "/v1/items/" + url.PathEscape(itemID) + "/review"
	if err := c.do(ctx, http.MethodPost, path, body, http.StatusOK, &out); err != nil {
		return Item{}, err
	}
	return out, nil
}

func readyWork(list []WorkEntry) []WorkEntry {
	if list == nil {
		list = []WorkEntry{}
	}
	for i := range list {
		if list[i].Feedback == nil {
			list[i].Feedback = []Message{}
		}
		normalizeArtifact(list[i].CurrentArtifact)
	}
	return list
}

func normalizeArtifact(art *Artifact) {
	if art == nil {
		return
	}
	if art.Inspections == nil {
		art.Inspections = []Inspection{}
	}
	for i := range art.Inspections {
		if art.Inspections[i].Findings == nil {
			art.Inspections[i].Findings = []Finding{}
		}
	}
}

// do performs one board call. A non-nil body is sent as JSON. want is the
// success status. A non-empty success body is decoded into dst.
func (c *Client) do(ctx context.Context, method, path string, body any, want int, dst any) error {
	return c.doHeader(ctx, method, path, body, want, dst, nil)
}

// doHeader is do with extra request headers.
func (c *Client) doHeader(ctx context.Context, method, path string, body any, want int, dst any, headers map[string]string) error {
	var r io.Reader
	if body != nil {
		buf, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(buf)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, r)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return scrub(err)
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return err
	}
	if resp.StatusCode != want {
		return apiError(resp.StatusCode, payload)
	}
	if dst == nil || len(bytes.TrimSpace(payload)) == 0 {
		return nil
	}
	if err := json.Unmarshal(payload, dst); err != nil {
		return fmt.Errorf("decode board response: %w", err)
	}
	return nil
}

func apiError(status int, payload []byte) error {
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(payload, &body)
	if body.Error.Code == "" {
		body.Error.Code = "internal"
		body.Error.Message = "board request failed"
	}
	return &APIError{Status: status, Code: body.Error.Code, Message: body.Error.Message}
}

// scrub drops the request URL so a transport error cannot carry the board address.
func scrub(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) && ue.Err != nil {
		return fmt.Errorf("%s: %w", ue.Op, ue.Err)
	}
	return err
}
