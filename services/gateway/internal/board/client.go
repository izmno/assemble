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

// Item is a board entry returned by the board service.
type Item struct {
	ID              string    `json:"id"`
	Title           string    `json:"title"`
	Description     *string   `json:"description"`
	Source          *string   `json:"source"`
	CreatedBy       string    `json:"createdBy"`
	CreatedAt       time.Time `json:"createdAt"`
	StationID       *string   `json:"stationId"`
	Status          string    `json:"status"`
	StatusChangedAt time.Time `json:"statusChangedAt"`
}

// NewItem is the create body. UserID is the accounts user id.
type NewItem struct {
	UserID      string
	Title       string
	Description *string
	Source      *string
}

// NewArtifact is the submission forwarded to the board.
// UserID is the authenticated caller and is not taken from the request body.
// Type and Note are omitted from the board body when nil.
type NewArtifact struct {
	UserID  string
	Content string
	Type    *string
	Note    *string
}

// ArtifactSummary is one version of an item without its content.
type ArtifactSummary struct {
	Version   int       `json:"version"`
	StationID string    `json:"stationId"`
	Type      string    `json:"type"`
	Status    string    `json:"status"`
	Note      *string   `json:"note"`
	CreatedBy string    `json:"createdBy"`
	CreatedAt time.Time `json:"createdAt"`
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
}

// Finding is one point recorded by an inspection.
type Finding struct {
	Text     string `json:"text"`
	Severity string `json:"severity"`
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
	var out Item
	if err := c.do(ctx, http.MethodPost, "/v1/items", body, http.StatusCreated, &out); err != nil {
		return Item{}, err
	}
	return out, nil
}

// SubmitArtifact posts the next version of itemID and returns the stored artifact.
func (c *Client) SubmitArtifact(ctx context.Context, itemID string, in NewArtifact) (Artifact, error) {
	body := map[string]any{
		"userId":  in.UserID,
		"content": in.Content,
	}
	if in.Type != nil {
		body["type"] = *in.Type
	}
	if in.Note != nil {
		body["note"] = *in.Note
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

// GetItem returns one item.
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
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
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
