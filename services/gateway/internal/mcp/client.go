package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Session is one assistant connected to a user.
type Session struct {
	ID             string    `json:"id"`
	ClientName     string    `json:"clientName"`
	ClientVersion  string    `json:"clientVersion"`
	ConnectedAt    time.Time `json:"connectedAt"`
	LastActivityAt time.Time `json:"lastActivityAt"`
}

// APIError is an error response from the mcp service.
type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string {
	if e == nil {
		return "mcp error"
	}
	return fmt.Sprintf("mcp %d %s: %s", e.Status, e.Code, e.Message)
}

// Client calls the in-process mcp connection API.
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
	return &Client{base: strings.TrimRight(baseURL, "/"), http: c}
}

// List returns the user's connections, newest activity first.
// The slice is empty, never nil, when there are none.
func (c *Client) List(ctx context.Context, userID string) ([]Session, error) {
	var out struct {
		Connections []Session `json:"connections"`
	}
	if err := c.do(ctx, http.MethodGet, userPath(userID), http.StatusOK, &out); err != nil {
		return nil, err
	}
	if out.Connections == nil {
		out.Connections = []Session{}
	}
	return out.Connections, nil
}

// End disconnects one session. The mcp service answers 204.
func (c *Client) End(ctx context.Context, userID, sessionID string) error {
	return c.do(ctx, http.MethodDelete, userPath(userID)+"/"+url.PathEscape(sessionID), http.StatusNoContent, nil)
}

func userPath(userID string) string {
	return "/v1/users/" + url.PathEscape(userID) + "/connections"
}

func (c *Client) do(ctx context.Context, method, path string, want int, dst any) error {
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, nil)
	if err != nil {
		return err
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
	if dst == nil || len(strings.TrimSpace(string(payload))) == 0 {
		return nil
	}
	if err := json.Unmarshal(payload, dst); err != nil {
		return fmt.Errorf("decode mcp response: %w", err)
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
		body.Error.Message = "mcp request failed"
	}
	return &APIError{Status: status, Code: body.Error.Code, Message: body.Error.Message}
}

// IsStatus reports whether err is an APIError with status.
func IsStatus(err error, status int) bool {
	var api *APIError
	return errors.As(err, &api) && api.Status == status
}
