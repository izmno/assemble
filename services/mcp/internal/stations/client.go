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
	"strings"
	"time"
)

// maxBody is the most of a stations response this client reads.
const maxBody = 1 << 20

// requestTimeout bounds one stations call when the client supplies no HTTP client.
// It matches the board client's timeout.
const requestTimeout = 10 * time.Second

// Line is one stored assembly line.
type Line struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	CreatedAt string `json:"createdAt"`
}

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

// ListLines returns the stored lines in the order the stations service
// sent them: the first line, then the other lines in the order they were
// added. The list is empty when there are none.
func (c *Client) ListLines(ctx context.Context) ([]Line, error) {
	var out struct {
		Lines []Line `json:"lines"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/lines", http.StatusOK, &out); err != nil {
		return nil, err
	}
	if out.Lines == nil {
		out.Lines = []Line{}
	}
	return out.Lines, nil
}

func (c *Client) do(ctx context.Context, method, path string, want int, dst any) error {
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, nil)
	if err != nil {
		return err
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

// scrub drops the request URL so a transport error cannot carry the stations address.
func scrub(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) && ue.Err != nil {
		return fmt.Errorf("%s: %w", ue.Op, ue.Err)
	}
	return err
}
