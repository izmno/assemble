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

// ClaimAgent is the named agent a claim was made as.
type ClaimAgent struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// AgentRef is a named agent snapshot on a version or inspection.
type AgentRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Claim is an active work lease. By is the claimer's display name, or empty when unknown.
// Agent is nil when the claim has no agent.
type Claim struct {
	By        string      `json:"by"`
	Agent     *ClaimAgent `json:"agent"`
	Role      string      `json:"role"`
	ExpiresAt time.Time   `json:"expiresAt"`
}

// Item is a board entry returned by the board service.
type Item struct {
	ID              string                     `json:"id"`
	Number          int64                      `json:"number"`
	Title           string                     `json:"title"`
	Description     *string                    `json:"description"`
	Source          *string                    `json:"source"`
	CreatedBy       string                     `json:"createdBy"`
	CreatedAt       time.Time                  `json:"createdAt"`
	StationID       *string                    `json:"stationId"`
	Status          string                     `json:"status"`
	StatusChangedAt time.Time                  `json:"statusChangedAt"`
	RejectedAt      *time.Time                 `json:"rejectedAt"`
	Claim           *Claim                     `json:"claim"`
	Revision        int                        `json:"revision"`
	Properties      map[string]json.RawMessage `json:"properties"`
	Links           *ItemLinks                 `json:"links"`
	Flags           []ItemFlag                 `json:"flags"`
	Project         *ItemProject               `json:"project"`
}

// ItemProject is the project an item belongs to, with the project's current name.
type ItemProject struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ItemLinks are the ids of linked items, sent on the single-item read only.
// The field order matches the gateway's generated type so it converts directly.
type ItemLinks struct {
	DependedOnBy []string `json:"dependedOnBy"`
	DependsOn    []string `json:"dependsOn"`
	DerivedFrom  []string `json:"derivedFrom"`
	DerivedInto  []string `json:"derivedInto"`
}

// ItemFlag is a notice on an item. Kind and Reason are open strings.
type ItemFlag struct {
	ID           string    `json:"id"`
	Kind         string    `json:"kind"`
	Message      string    `json:"message"`
	SourceItemID string    `json:"sourceItemId"`
	Reason       string    `json:"reason"`
	At           time.Time `json:"at"`
}

// NewLink is a link forwarded to the board. UserID is the signed-in user.
type NewLink struct {
	UserID   string
	Type     string
	TargetID string
}

// Link is a stored link from an item to TargetID.
type Link struct {
	Type      string    `json:"type"`
	TargetID  string    `json:"targetId"`
	CreatedAt time.Time `json:"createdAt"`
}

// WorkStation is the station shown on a work entry.
type WorkStation struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Artifact string `json:"artifact"`
}

// WorkInstructions is the station text for the requested role.
type WorkInstructions struct {
	Guidelines string `json:"guidelines"`
	Role       string `json:"role"`
}

// WorkerRef is the agent assigned to a station. Name is the agent's current name.
type WorkerRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// WorkEntry is one waiting item and the context that role needs.
// Worker is nil when the board omits it or sends null.
type WorkEntry struct {
	Item            Item             `json:"item"`
	Station         WorkStation      `json:"station"`
	Instructions    WorkInstructions `json:"instructions"`
	CurrentArtifact *Artifact        `json:"currentArtifact"`
	Feedback        []Message        `json:"feedback"`
	Claim           *Claim           `json:"claim"`
	Worker          *WorkerRef       `json:"worker"`
}

// NewItem is the create body. UserID is the accounts user id.
// A nil StationID is left out of the board body, which leaves the item in the Inbox.
type NewItem struct {
	UserID      string
	Title       string
	Description *string
	Source      *string
	StationID   *string
	ProjectID   *string
}

// NewArtifact is the submission forwarded to the board.
// UserID is the authenticated caller and is not taken from the request body.
// Content is sent only when ContentSet is true. ArtifactID and
// ArtifactVersion are omitted when nil. Type, Note, and Agent are omitted
// from the board body when nil.
type NewArtifact struct {
	UserID          string
	Content         string
	ContentSet      bool
	ArtifactID      *string
	ArtifactVersion *int
	Type            *string
	Note            *string
	Agent           *string
}

// ArtifactSummary is one version of an item without its content.
// ArtifactID, ArtifactVersion, and MediaType are nil for a version without
// a stored document.
type ArtifactSummary struct {
	Version         int       `json:"version"`
	StationID       string    `json:"stationId"`
	Type            string    `json:"type"`
	Status          string    `json:"status"`
	Note            *string   `json:"note"`
	CreatedBy       string    `json:"createdBy"`
	CreatedAt       time.Time `json:"createdAt"`
	Agent           *AgentRef `json:"agent"`
	ArtifactID      *string   `json:"artifactId"`
	ArtifactVersion *int      `json:"artifactVersion"`
	MediaType       *string   `json:"mediaType"`
}

// Artifact is one stored version of an item.
type Artifact struct {
	Version     int          `json:"version"`
	StationID   string       `json:"stationId"`
	Type        string       `json:"type"`
	Status      string       `json:"status"`
	Content     string       `json:"content"`
	Note        *string      `json:"note"`
	CreatedBy   string       `json:"createdBy"`
	CreatedAt   time.Time    `json:"createdAt"`
	Inspections []Inspection `json:"inspections"`
	Agent       *AgentRef    `json:"agent"`
}

// Inspection is one review of an artifact version.
type Inspection struct {
	By       string    `json:"by"`
	UserID   string    `json:"userId"`
	Kind     string    `json:"kind"`
	Verdict  string    `json:"verdict"`
	Findings []Finding `json:"findings"`
	Summary  *string   `json:"summary"`
	At       time.Time `json:"at"`
	Agent    *AgentRef `json:"agent"`
}

// Finding is one point recorded by an inspection.
type Finding struct {
	Text     string `json:"text"`
	Severity string `json:"severity"`
}

// FindingInput is one finding forwarded to the board.
type FindingInput struct {
	Text     string `json:"text"`
	Severity string `json:"severity"`
}

// NewInspection is an inspection forwarded to the board.
// UserID is the authenticated caller. Nil Findings, Summary, and Agent are omitted.
type NewInspection struct {
	UserID   string
	Kind     string
	Verdict  string
	Findings *[]FindingInput
	Summary  *string
	Agent    *string
}

// Message is one conversation entry. The board's item id and author id are
// not decoded.
type Message struct {
	ID        string    `json:"id"`
	StationID *string   `json:"stationId"`
	Kind      string    `json:"kind"`
	Role      string    `json:"role"`
	Author    string    `json:"author"`
	Body      string    `json:"body"`
	ReplyTo   *string   `json:"replyTo"`
	Resolved  bool      `json:"resolved"`
	CreatedAt time.Time `json:"createdAt"`
}

// NewMessage is the append body. CreatedBy is the authenticated caller.
// A nil ReplyTo is left out of the board body.
type NewMessage struct {
	Kind      string
	Role      string
	CreatedBy string
	Body      string
	ReplyTo   *string
}

// ItemReject is a rejection forwarded to the board.
// UserID is the signed-in user. Reason is the caller's text, untrimmed;
// the board trims it and rejects a blank or too long value.
type ItemReject struct {
	UserID string
	Reason string
}

// ItemProperties is a property change forwarded to the board.
// UserID is the signed-in user. Properties is the caller's object, unchanged.
// A null value removes that key. A nil map is sent as null.
type ItemProperties struct {
	UserID     string
	Properties map[string]json.RawMessage
}

// ItemEdit is a text change forwarded to the board.
// UserID is the signed-in user. Title is sent only when HasTitle is set.
// Description and Source are sent only when the matching flag is set.
// A nil description or source clears that field.
type ItemEdit struct {
	UserID         string
	Revision       int
	Title          *string
	HasTitle       bool
	Description    *string
	HasDescription bool
	Source         *string
	HasSource      bool
	ProjectID      *string
	HasProjectID   bool
}

// ItemRevision is one earlier version of an item's text.
// EditedBy is the editor's display name.
type ItemRevision struct {
	Revision    int       `json:"revision"`
	Title       string    `json:"title"`
	Description *string   `json:"description"`
	Source      *string   `json:"source"`
	EditedBy    string    `json:"editedBy"`
	EditedAt    time.Time `json:"editedAt"`
}

// ReviewDecision is the decision forwarded to the board.
// UserID is the signed-in user. A nil Comment is left out of the board body.
// A nil TargetStationID is left out of the board body.
type ReviewDecision struct {
	UserID          string
	Decision        string
	Comment         *string
	TargetStationID *string
}

// Decision is one recorded review decision.
// TargetStationID is set for a send-back and nil otherwise.
// Comment is nil when none was given. DecidedBy is the decider's current
// display name, empty when accounts no longer knows the user.
type Decision struct {
	ItemID          string    `json:"itemId"`
	Decision        string    `json:"decision"`
	StationID       string    `json:"stationId"`
	TargetStationID *string   `json:"targetStationId"`
	ArtifactVersion int       `json:"artifactVersion"`
	Comment         *string   `json:"comment"`
	DecidedBy       string    `json:"decidedBy"`
	At              time.Time `json:"at"`
}

// DecisionPage is one page of recorded decisions. NextCursor is nil on the last page.
type DecisionPage struct {
	Decisions  []Decision `json:"decisions"`
	NextCursor *string    `json:"nextCursor"`
}

// ItemQuery narrows an item list. A nil field is not sent; any other value
// is sent unchanged, and the board checks it.
type ItemQuery struct {
	StationID *string
	Q         *string
	Status    *string
	Limit     *string
	Cursor    *string
	ProjectID *string
}

// ItemPage is one item list. NextCursor is nil on the last page and when
// the query asked for no page.
type ItemPage struct {
	Items      []Item  `json:"items"`
	NextCursor *string `json:"nextCursor"`
}

// Change is one board feed entry. StationID is nil for the Inbox.
type Change struct {
	Seq       int64     `json:"seq"`
	Kind      string    `json:"kind"`
	ItemID    string    `json:"itemId"`
	StationID *string   `json:"stationId"`
	At        time.Time `json:"at"`
}

// ChangePage is one page of the board change feed. Next is the cursor to pass as after.
type ChangePage struct {
	Changes []Change `json:"changes"`
	Next    int64    `json:"next"`
}

// Project is a stored project returned by the board service.
type Project struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description *string   `json:"description"`
	LineID      *string   `json:"lineId"`
	CreatedAt   time.Time `json:"createdAt"`
}

// ProjectRules is a project's current rules text and revision.
type ProjectRules struct {
	Rules    string `json:"rules"`
	Revision int    `json:"revision"`
}

// ProjectRulesRevision is one saved rules revision from the board.
// SavedBy is a user id, or nil when the save recorded no caller.
type ProjectRulesRevision struct {
	Revision int       `json:"revision"`
	SavedBy  *string   `json:"savedBy"`
	SavedAt  time.Time `json:"savedAt"`
}

// WorkProject is one project referenced by waiting work, with its current rules.
type WorkProject struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Rules string `json:"rules"`
}

// WorkList is waiting work and the projects those items belong to.
type WorkList struct {
	Work     []WorkEntry
	Projects []WorkProject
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

// Client calls the board service.
type Client struct {
	base string
	http *http.Client
}

// New returns a client for baseURL. A trailing slash is trimmed.
func New(baseURL string) *Client {
	return NewWithClient(baseURL, &http.Client{Timeout: 10 * time.Second})
}

// NewWithClient is New with an explicit HTTP client. All-in-one mode passes
// an in-process transport so the request never leaves the process.
func NewWithClient(baseURL string, c *http.Client) *Client {
	if c == nil {
		c = &http.Client{Timeout: 10 * time.Second}
	}
	return &Client{
		base: strings.TrimRight(baseURL, "/"),
		http: c,
	}
}

// Create stores an item and returns it with the creator's current name.
func (c *Client) Create(ctx context.Context, in NewItem) (Item, error) {
	body := map[string]any{
		"userId":      in.UserID,
		"title":       in.Title,
		"description": in.Description,
		"source":      in.Source,
	}
	if in.StationID != nil {
		body["stationId"] = *in.StationID
	}
	if in.ProjectID != nil {
		body["projectId"] = *in.ProjectID
	}
	var out Item
	if err := c.do(ctx, http.MethodPost, "/v1/items", body, http.StatusCreated, &out); err != nil {
		return Item{}, err
	}
	return out, nil
}

// SubmitArtifact posts the next version of itemID and returns the stored artifact.
func (c *Client) SubmitArtifact(ctx context.Context, itemID string, in NewArtifact) (Artifact, error) {
	body := map[string]any{
		"userId": in.UserID,
	}
	if in.ContentSet {
		body["content"] = in.Content
	}
	if in.ArtifactID != nil {
		body["artifactId"] = *in.ArtifactID
	}
	if in.ArtifactVersion != nil {
		body["artifactVersion"] = *in.ArtifactVersion
	}
	if in.Type != nil {
		body["type"] = *in.Type
	}
	if in.Note != nil {
		body["note"] = *in.Note
	}
	if in.Agent != nil {
		body["agent"] = *in.Agent
	}
	var out Artifact
	path := "/v1/items/" + url.PathEscape(itemID) + "/artifacts"
	if err := c.do(ctx, http.MethodPost, path, body, http.StatusCreated, &out); err != nil {
		return Artifact{}, err
	}
	if out.Inspections == nil {
		out.Inspections = []Inspection{}
	}
	return out, nil
}

// GetItem returns one item. itemID may be an id or a number. The path is
// forwarded as given; the board accepts a number only on this read.
func (c *Client) GetItem(ctx context.Context, itemID string) (Item, error) {
	var out Item
	path := "/v1/items/" + url.PathEscape(itemID)
	if err := c.do(ctx, http.MethodGet, path, nil, http.StatusOK, &out); err != nil {
		return Item{}, err
	}
	return out, nil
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

// GetArtifact returns one version, including its content and inspections.
func (c *Client) GetArtifact(ctx context.Context, itemID string, version int, stationID string) (Artifact, error) {
	q := url.Values{}
	q.Set("stationId", stationID)
	path := "/v1/items/" + url.PathEscape(itemID) + "/artifacts/" + strconv.Itoa(version) + "?" + q.Encode()
	var out Artifact
	if err := c.do(ctx, http.MethodGet, path, nil, http.StatusOK, &out); err != nil {
		return Artifact{}, err
	}
	if out.Inspections == nil {
		out.Inspections = []Inspection{}
	}
	for i := range out.Inspections {
		if out.Inspections[i].Findings == nil {
			out.Inspections[i].Findings = []Finding{}
		}
	}
	return out, nil
}

// RecordInspection posts an inspection of version and returns the artifact.
func (c *Client) RecordInspection(ctx context.Context, itemID string, version int, in NewInspection) (Artifact, error) {
	body := map[string]any{
		"userId":  in.UserID,
		"kind":    in.Kind,
		"verdict": in.Verdict,
	}
	if in.Findings != nil {
		body["findings"] = *in.Findings
	}
	if in.Summary != nil {
		body["summary"] = *in.Summary
	}
	if in.Agent != nil {
		body["agent"] = *in.Agent
	}
	var out Artifact
	path := "/v1/items/" + url.PathEscape(itemID) + "/artifacts/" + strconv.Itoa(version) + "/inspection"
	if err := c.do(ctx, http.MethodPost, path, body, http.StatusOK, &out); err != nil {
		return Artifact{}, err
	}
	if out.Inspections == nil {
		out.Inspections = []Inspection{}
	}
	for i := range out.Inspections {
		if out.Inspections[i].Findings == nil {
			out.Inspections[i].Findings = []Finding{}
		}
	}
	return out, nil
}

// ListMessages returns one conversation, oldest first.
// A nil stationID omits the query so the board uses the item's current station.
func (c *Client) ListMessages(ctx context.Context, itemID string, stationID *string) ([]Message, error) {
	path := "/v1/items/" + url.PathEscape(itemID) + "/messages"
	if stationID != nil {
		q := url.Values{}
		q.Set("stationId", *stationID)
		path += "?" + q.Encode()
	}
	var out struct {
		Messages []Message `json:"messages"`
	}
	if err := c.do(ctx, http.MethodGet, path, nil, http.StatusOK, &out); err != nil {
		return nil, err
	}
	if out.Messages == nil {
		out.Messages = []Message{}
	}
	return out.Messages, nil
}

// CreateMessage appends a message and returns the stored entry.
func (c *Client) CreateMessage(ctx context.Context, itemID string, in NewMessage) (Message, error) {
	body := map[string]any{
		"kind":      in.Kind,
		"role":      in.Role,
		"createdBy": in.CreatedBy,
		"body":      in.Body,
	}
	if in.ReplyTo != nil {
		body["replyTo"] = *in.ReplyTo
	}
	var out Message
	path := "/v1/items/" + url.PathEscape(itemID) + "/messages"
	if err := c.do(ctx, http.MethodPost, path, body, http.StatusCreated, &out); err != nil {
		return Message{}, err
	}
	return out, nil
}

// RejectItem posts a rejection and returns the item.
func (c *Client) RejectItem(ctx context.Context, itemID string, in ItemReject) (Item, error) {
	body := map[string]string{
		"userId": in.UserID,
		"reason": in.Reason,
	}
	var out Item
	path := "/v1/items/" + url.PathEscape(itemID) + "/reject"
	if err := c.do(ctx, http.MethodPost, path, body, http.StatusOK, &out); err != nil {
		return Item{}, err
	}
	return out, nil
}

// ReopenItem restores a rejected item and returns it.
func (c *Client) ReopenItem(ctx context.Context, itemID, userID string) (Item, error) {
	body := map[string]string{"userId": userID}
	var out Item
	path := "/v1/items/" + url.PathEscape(itemID) + "/reopen"
	if err := c.do(ctx, http.MethodPost, path, body, http.StatusOK, &out); err != nil {
		return Item{}, err
	}
	return out, nil
}

// DeleteItem removes an item that has no history. The board answers 204.
func (c *Client) DeleteItem(ctx context.Context, itemID, userID string) error {
	q := url.Values{}
	q.Set("userId", userID)
	path := "/v1/items/" + url.PathEscape(itemID) + "?" + q.Encode()
	return c.do(ctx, http.MethodDelete, path, nil, http.StatusNoContent, nil)
}

// CreateLink links itemID to in.TargetID as in.UserID and returns the link.
func (c *Client) CreateLink(ctx context.Context, itemID string, in NewLink) (Link, error) {
	body := map[string]string{
		"userId":   in.UserID,
		"type":     in.Type,
		"targetId": in.TargetID,
	}
	var out Link
	path := "/v1/items/" + url.PathEscape(itemID) + "/links"
	if err := c.do(ctx, http.MethodPost, path, body, http.StatusCreated, &out); err != nil {
		return Link{}, err
	}
	return out, nil
}

// DeleteLink removes the linkType link from itemID to targetID as userID.
func (c *Client) DeleteLink(ctx context.Context, itemID, linkType, targetID, userID string) error {
	return c.deleteAs(ctx, "/v1/items/"+url.PathEscape(itemID)+"/links/"+url.PathEscape(linkType)+"/"+url.PathEscape(targetID), userID)
}

// ClearFlag clears flagID on itemID as userID.
func (c *Client) ClearFlag(ctx context.Context, itemID, flagID, userID string) error {
	return c.deleteAs(ctx, "/v1/items/"+url.PathEscape(itemID)+"/flags/"+url.PathEscape(flagID), userID)
}

func (c *Client) deleteAs(ctx context.Context, path, userID string) error {
	q := url.Values{"userId": {userID}}
	return c.do(ctx, http.MethodDelete, path+"?"+q.Encode(), nil, http.StatusNoContent, nil)
}

// SetProperties sets named values on itemID as in.UserID and returns the item.
func (c *Client) SetProperties(ctx context.Context, itemID string, in ItemProperties) (Item, error) {
	body := map[string]any{
		"userId":     in.UserID,
		"properties": in.Properties,
	}
	var out Item
	path := "/v1/items/" + url.PathEscape(itemID) + "/properties"
	if err := c.do(ctx, http.MethodPut, path, body, http.StatusOK, &out); err != nil {
		return Item{}, err
	}
	if out.Properties == nil {
		out.Properties = map[string]json.RawMessage{}
	}
	return out, nil
}

// UpdateItem edits itemID as in.UserID and returns the stored item.
func (c *Client) UpdateItem(ctx context.Context, itemID string, in ItemEdit) (Item, error) {
	body := map[string]any{
		"userId":   in.UserID,
		"revision": in.Revision,
	}
	if in.HasTitle {
		body["title"] = in.Title
	}
	if in.HasDescription {
		body["description"] = in.Description
	}
	if in.HasSource {
		body["source"] = in.Source
	}
	if in.HasProjectID {
		body["projectId"] = in.ProjectID
	}
	var out Item
	path := "/v1/items/" + url.PathEscape(itemID)
	if err := c.do(ctx, http.MethodPatch, path, body, http.StatusOK, &out); err != nil {
		return Item{}, err
	}
	return out, nil
}

// ListItemRevisions returns earlier text for itemID in the board's order.
func (c *Client) ListItemRevisions(ctx context.Context, itemID string) ([]ItemRevision, error) {
	var out struct {
		Revisions []ItemRevision `json:"revisions"`
	}
	path := "/v1/items/" + url.PathEscape(itemID) + "/revisions"
	if err := c.do(ctx, http.MethodGet, path, nil, http.StatusOK, &out); err != nil {
		return nil, err
	}
	if out.Revisions == nil {
		out.Revisions = []ItemRevision{}
	}
	return out.Revisions, nil
}

// ReviewItem records an approve, request_changes, or send_back decision and returns the item.
func (c *Client) ReviewItem(ctx context.Context, itemID string, in ReviewDecision) (Item, error) {
	body := map[string]any{
		"userId":   in.UserID,
		"decision": in.Decision,
	}
	if in.Comment != nil {
		body["comment"] = *in.Comment
	}
	if in.TargetStationID != nil {
		body["targetStationId"] = *in.TargetStationID
	}
	var out Item
	path := "/v1/items/" + url.PathEscape(itemID) + "/review"
	if err := c.do(ctx, http.MethodPost, path, body, http.StatusOK, &out); err != nil {
		return Item{}, err
	}
	return out, nil
}

// ListAtStation returns the items at one station, including every status.
// The value may also be inbox for items with no station.
func (c *Client) ListAtStation(ctx context.Context, stationID string) ([]Item, error) {
	q := url.Values{}
	q.Set("stationId", stationID)
	var out struct {
		Items []Item `json:"items"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/items?"+q.Encode(), nil, http.StatusOK, &out); err != nil {
		return nil, err
	}
	if out.Items == nil {
		out.Items = []Item{}
	}
	return out.Items, nil
}

// ListWork returns waiting items for role, oldest status change first.
// stationID and projectID are omitted from the query when they are empty.
// A nil agent is omitted from the query.
func (c *Client) ListWork(ctx context.Context, role, stationID, userID, projectID string, agent *string) (WorkList, error) {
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
	var out struct {
		Work     []WorkEntry   `json:"work"`
		Projects []WorkProject `json:"projects"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/work?"+q.Encode(), nil, http.StatusOK, &out); err != nil {
		return WorkList{}, err
	}
	if out.Projects == nil {
		out.Projects = []WorkProject{}
	}
	return WorkList{Work: readyWork(out.Work), Projects: out.Projects}, nil
}

// ClaimWork leases itemID to userID for role and returns the claim.
// A nil agent is omitted from the board body, which records no agent.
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

func readyWork(list []WorkEntry) []WorkEntry {
	if list == nil {
		list = []WorkEntry{}
	}
	for i := range list {
		if list[i].Feedback == nil {
			list[i].Feedback = []Message{}
		}
		art := list[i].CurrentArtifact
		if art == nil {
			continue
		}
		if art.Inspections == nil {
			art.Inspections = []Inspection{}
		}
		for j := range art.Inspections {
			if art.Inspections[j].Findings == nil {
				art.Inspections[j].Findings = []Finding{}
			}
		}
	}
	return list
}

// List returns the newest items, at most 200.
func (c *Client) List(ctx context.Context) ([]Item, error) {
	var out struct {
		Items []Item `json:"items"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/items", nil, http.StatusOK, &out); err != nil {
		return nil, err
	}
	if out.Items == nil {
		out.Items = []Item{}
	}
	return out.Items, nil
}

// ListPage returns the items that match in, newest first.
func (c *Client) ListPage(ctx context.Context, in ItemQuery) (ItemPage, error) {
	q := url.Values{}
	for _, p := range []struct {
		name  string
		value *string
	}{{"stationId", in.StationID}, {"q", in.Q}, {"status", in.Status}, {"limit", in.Limit}, {"cursor", in.Cursor}, {"projectId", in.ProjectID}} {
		if p.value != nil {
			q.Set(p.name, *p.value)
		}
	}
	path := "/v1/items"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	var out ItemPage
	if err := c.do(ctx, http.MethodGet, path, nil, http.StatusOK, &out); err != nil {
		return ItemPage{}, err
	}
	if out.Items == nil {
		out.Items = []Item{}
	}
	return out, nil
}

// ListDecisions returns one page of recorded decisions, newest first.
// since is sent as RFC 3339 UTC. A nil cursor requests the first page.
func (c *Client) ListDecisions(ctx context.Context, decision string, since time.Time, cursor *string) (DecisionPage, error) {
	q := url.Values{}
	q.Set("decision", decision)
	q.Set("since", since.UTC().Format(time.RFC3339))
	if cursor != nil {
		q.Set("cursor", *cursor)
	}
	return c.listDecisions(ctx, q)
}

// ListItemDecisions returns one page of one item's decisions, of every kind,
// newest first. A nil cursor requests the first page.
func (c *Client) ListItemDecisions(ctx context.Context, itemID string, cursor *string) (DecisionPage, error) {
	q := url.Values{}
	q.Set("itemId", itemID)
	if cursor != nil {
		q.Set("cursor", *cursor)
	}
	return c.listDecisions(ctx, q)
}

func (c *Client) listDecisions(ctx context.Context, q url.Values) (DecisionPage, error) {
	var out DecisionPage
	if err := c.do(ctx, http.MethodGet, "/v1/decisions?"+q.Encode(), nil, http.StatusOK, &out); err != nil {
		return DecisionPage{}, err
	}
	if out.Decisions == nil {
		out.Decisions = []Decision{}
	}
	return out, nil
}

// ListChanges reads one page of the change feed.
// after is a decimal sequence or the exact value latest, and is sent unchanged.
// limit is omitted when it is not positive.
func (c *Client) ListChanges(ctx context.Context, after string, limit int) (ChangePage, error) {
	q := url.Values{}
	q.Set("after", after)
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	var out ChangePage
	if err := c.do(ctx, http.MethodGet, "/v1/changes?"+q.Encode(), nil, http.StatusOK, &out); err != nil {
		return ChangePage{}, err
	}
	if out.Changes == nil {
		out.Changes = []Change{}
	}
	return out, nil
}

// ListProjects returns the projects in the board's order.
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

// CreateProject stores a project. body is the raw JSON object from the public request.
func (c *Client) CreateProject(ctx context.Context, body []byte) (Project, error) {
	var out Project
	if err := c.doRaw(ctx, http.MethodPost, "/v1/projects", body, http.StatusCreated, &out); err != nil {
		return Project{}, err
	}
	return out, nil
}

// UpdateProject changes a project. body is the raw JSON object from the public request.
func (c *Client) UpdateProject(ctx context.Context, id string, body []byte) (Project, error) {
	var out Project
	path := "/v1/projects/" + url.PathEscape(id)
	if err := c.doRaw(ctx, http.MethodPatch, path, body, http.StatusOK, &out); err != nil {
		return Project{}, err
	}
	return out, nil
}

// GetProjectRules returns projectID's current rules and revision.
func (c *Client) GetProjectRules(ctx context.Context, projectID string) (ProjectRules, error) {
	var out ProjectRules
	path := "/v1/projects/" + url.PathEscape(projectID) + "/rules"
	if err := c.do(ctx, http.MethodGet, path, nil, http.StatusOK, &out); err != nil {
		return ProjectRules{}, err
	}
	return out, nil
}

// PutProjectRules replaces projectID's rules. body is the raw JSON object from the public request.
// A non-empty userID is sent as X-User-Id so the board can record who saved.
// The header is omitted when userID is empty, and this client never copies an
// X-User-Id header from the public request.
func (c *Client) PutProjectRules(ctx context.Context, projectID, userID string, body []byte) (ProjectRules, error) {
	var out ProjectRules
	path := "/v1/projects/" + url.PathEscape(projectID) + "/rules"
	if err := c.doRawUser(ctx, http.MethodPut, path, body, userID, http.StatusOK, &out); err != nil {
		return ProjectRules{}, err
	}
	return out, nil
}

// ListProjectRulesHistory returns projectID's saved rules revisions, newest first.
func (c *Client) ListProjectRulesHistory(ctx context.Context, projectID string) ([]ProjectRulesRevision, error) {
	var out struct {
		Revisions []ProjectRulesRevision `json:"revisions"`
	}
	path := "/v1/projects/" + url.PathEscape(projectID) + "/rules/history"
	if err := c.do(ctx, http.MethodGet, path, nil, http.StatusOK, &out); err != nil {
		return nil, err
	}
	if out.Revisions == nil {
		out.Revisions = []ProjectRulesRevision{}
	}
	return out.Revisions, nil
}

// GetProjectRulesHistoryRevision returns the kept rules text of one revision.
func (c *Client) GetProjectRulesHistoryRevision(ctx context.Context, projectID string, revision int) (ProjectRules, error) {
	var out ProjectRules
	path := "/v1/projects/" + url.PathEscape(projectID) + "/rules/history/" + strconv.Itoa(revision)
	if err := c.do(ctx, http.MethodGet, path, nil, http.StatusOK, &out); err != nil {
		return ProjectRules{}, err
	}
	return out, nil
}

// Ready reports whether the board service is ready.
func (c *Client) Ready(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/readyz", nil)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("board readyz status %d", resp.StatusCode)
	}
	return nil
}

// boardBodyLimit is the most of a board response this client reads.
// An item list is at most 200 items and a revision list at most 100
// snapshots. Each description is at most 50,000 characters and each title
// at most 200, and one character is at most 4 bytes. The extra 1 MiB covers
// sources and JSON framing.
const boardBodyLimit = 200*(50000*4+200*4) + 1<<20

func (c *Client) do(ctx context.Context, method, path string, body any, want int, dst any) error {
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
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, boardBodyLimit))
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

func (c *Client) doRaw(ctx context.Context, method, path string, body []byte, want int, dst any) error {
	return c.doRawUser(ctx, method, path, body, "", want, dst)
}

func (c *Client) doRawUser(ctx context.Context, method, path string, body []byte, userID string, want int, dst any) error {
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, r)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if userID != "" {
		req.Header.Set("X-User-Id", userID)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, boardBodyLimit))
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

// IsStatus reports whether err is an APIError with status.
func IsStatus(err error, status int) bool {
	var api *APIError
	return errors.As(err, &api) && api.Status == status
}
