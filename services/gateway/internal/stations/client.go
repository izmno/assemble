package stations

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

// WorkerRef is the agent assigned to a station.
type WorkerRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Station is one step on a line.
type Station struct {
	ID        string     `json:"id"`
	LineID    string     `json:"lineId"`
	Name      string     `json:"name"`
	Artifact  string     `json:"artifact"`
	Position  int        `json:"position"`
	WipLimit  *int       `json:"wipLimit"`
	Worker    *WorkerRef `json:"worker"`
	CreatedAt time.Time  `json:"createdAt"`
}

// Agent is a named worker the line can assign to a station.
type Agent struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Instructions string    `json:"instructions"`
	Revision     int       `json:"revision"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// Line is one named assembly line.
type Line struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
}

const (
	defaultBodyLimit = 1 << 20
	agentListLimit   = 8 << 20
)

// APIError is an error response from the stations service.
type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string {
	if e == nil {
		return "stations error"
	}
	return fmt.Sprintf("stations %d %s: %s", e.Status, e.Code, e.Message)
}

// Client calls the stations service.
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

// List returns the stations of the first line, ordered by position.
func (c *Client) List(ctx context.Context) ([]Station, error) {
	return c.ListLine(ctx, "")
}

// ListLine returns stations for lineID. An empty lineID is the first line.
// The value "all" is the stations of every line, in line order then position.
func (c *Client) ListLine(ctx context.Context, lineID string) ([]Station, error) {
	path := "/v1/stations"
	if lineID != "" {
		path += "?lineId=" + url.QueryEscape(lineID)
	}
	var out struct {
		Stations []Station `json:"stations"`
	}
	if err := c.do(ctx, http.MethodGet, path, nil, http.StatusOK, &out); err != nil {
		return nil, err
	}
	if out.Stations == nil {
		out.Stations = []Station{}
	}
	return out.Stations, nil
}

// Create adds a station. body is the raw JSON object from the public request.
func (c *Client) Create(ctx context.Context, body []byte) (Station, error) {
	var out Station
	if err := c.do(ctx, http.MethodPost, "/v1/stations", body, http.StatusCreated, &out); err != nil {
		return Station{}, err
	}
	return out, nil
}

// Update changes a station. body is the raw JSON object from the public
// request. A non-empty userID is sent as X-User-Id so stations can record who
// changed the station. The header is omitted when userID is empty, and this
// client never copies an X-User-Id header from the public request.
func (c *Client) Update(ctx context.Context, id, userID string, body []byte) (Station, error) {
	var out Station
	if err := c.doUser(ctx, http.MethodPatch, stationPath(id), body, userID, http.StatusOK, &out); err != nil {
		return Station{}, err
	}
	return out, nil
}

// Delete removes a station. The stations service responds 204 with no body.
func (c *Client) Delete(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, stationPath(id), nil, http.StatusNoContent, nil)
}

// GetConfig returns the raw configuration JSON for a station.
func (c *Client) GetConfig(ctx context.Context, id string) (json.RawMessage, error) {
	var out json.RawMessage
	if err := c.do(ctx, http.MethodGet, configPath(id), nil, http.StatusOK, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// History returns the raw revision-list JSON for a station.
func (c *Client) History(ctx context.Context, id string) (json.RawMessage, error) {
	var out json.RawMessage
	if err := c.do(ctx, http.MethodGet, configPath(id)+"/history", nil, http.StatusOK, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ConfigAt returns the raw configuration JSON at a saved revision.
func (c *Client) ConfigAt(ctx context.Context, id string, revision int) (json.RawMessage, error) {
	var out json.RawMessage
	path := configPath(id) + "/history/" + strconv.Itoa(revision)
	if err := c.do(ctx, http.MethodGet, path, nil, http.StatusOK, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// PutConfig replaces a station's configuration. body is the raw JSON object
// from the public request. A non-empty userID is sent as X-User-Id. The
// header is omitted when userID is empty, and this client never copies an
// X-User-Id header from the public request.
func (c *Client) PutConfig(ctx context.Context, id, userID string, body []byte) (json.RawMessage, error) {
	var out json.RawMessage
	if err := c.doUser(ctx, http.MethodPut, configPath(id), body, userID, http.StatusOK, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ListAgents returns the named agents, ordered by name ignoring case.
// The response may hold 100 agents with 10,000-character instructions,
// so the body is read with a larger limit than other stations calls.
func (c *Client) ListAgents(ctx context.Context) ([]Agent, error) {
	var out struct {
		Agents []Agent `json:"agents"`
	}
	if err := c.doLimit(ctx, http.MethodGet, "/v1/agents", nil, "", http.StatusOK, agentListLimit, &out); err != nil {
		return nil, err
	}
	if out.Agents == nil {
		out.Agents = []Agent{}
	}
	return out.Agents, nil
}

// CreateAgent stores a named agent. body is the raw JSON object from the public request.
func (c *Client) CreateAgent(ctx context.Context, body []byte) (Agent, error) {
	var out Agent
	if err := c.do(ctx, http.MethodPost, "/v1/agents", body, http.StatusCreated, &out); err != nil {
		return Agent{}, err
	}
	return out, nil
}

// UpdateAgent changes an agent. body is the raw JSON object from the public
// request. A non-empty userID is sent as X-User-Id so stations can record who
// changed a worker. The header is omitted when userID is empty, and this
// client never copies an X-User-Id header from the public request.
func (c *Client) UpdateAgent(ctx context.Context, id, userID string, body []byte) (Agent, error) {
	var out Agent
	if err := c.doUser(ctx, http.MethodPatch, agentPath(id), body, userID, http.StatusOK, &out); err != nil {
		return Agent{}, err
	}
	return out, nil
}

// ListLines returns the lines: the first line, then the others in the
// order they were added.
func (c *Client) ListLines(ctx context.Context) ([]Line, error) {
	var out struct {
		Lines []Line `json:"lines"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/lines", nil, http.StatusOK, &out); err != nil {
		return nil, err
	}
	if out.Lines == nil {
		out.Lines = []Line{}
	}
	return out.Lines, nil
}

// CreateLine stores a named line. body is the raw JSON object from the public request.
func (c *Client) CreateLine(ctx context.Context, body []byte) (Line, error) {
	var out Line
	if err := c.do(ctx, http.MethodPost, "/v1/lines", body, http.StatusCreated, &out); err != nil {
		return Line{}, err
	}
	return out, nil
}

// UpdateLine changes a line. body is the raw JSON object from the public request.
func (c *Client) UpdateLine(ctx context.Context, id string, body []byte) (Line, error) {
	var out Line
	if err := c.do(ctx, http.MethodPatch, linePath(id), body, http.StatusOK, &out); err != nil {
		return Line{}, err
	}
	return out, nil
}

func stationPath(id string) string {
	return "/v1/stations/" + url.PathEscape(id)
}

func linePath(id string) string {
	return "/v1/lines/" + url.PathEscape(id)
}

func agentPath(id string) string {
	return "/v1/agents/" + url.PathEscape(id)
}

func configPath(id string) string {
	return stationPath(id) + "/config"
}

// Ready reports whether the stations service is ready.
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
		return fmt.Errorf("stations readyz status %d", resp.StatusCode)
	}
	return nil
}

func (c *Client) do(ctx context.Context, method, path string, body []byte, want int, dst any) error {
	return c.doUser(ctx, method, path, body, "", want, dst)
}

func (c *Client) doUser(ctx context.Context, method, path string, body []byte, userID string, want int, dst any) error {
	return c.doLimit(ctx, method, path, body, userID, want, defaultBodyLimit, dst)
}

func (c *Client) doLimit(ctx context.Context, method, path string, body []byte, userID string, want, limit int, dst any) error {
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
	payload, err := io.ReadAll(io.LimitReader(resp.Body, int64(limit)))
	if err != nil {
		return err
	}
	if resp.StatusCode != want {
		return apiError(resp.StatusCode, payload)
	}
	// A 204 has an empty body and a nil destination.
	if dst == nil || len(bytes.TrimSpace(payload)) == 0 {
		return nil
	}
	if err := json.Unmarshal(payload, dst); err != nil {
		return fmt.Errorf("decode stations response: %w", err)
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
		body.Error.Message = "stations request failed"
	}
	return &APIError{Status: status, Code: body.Error.Code, Message: body.Error.Message}
}

// IsStatus reports whether err is an APIError with status.
func IsStatus(err error, status int) bool {
	var api *APIError
	return errors.As(err, &api) && api.Status == status
}
