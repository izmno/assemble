// Package artifactstore is the board's client for the artifacts service.
//
// Submit stores Markdown through POST /v1/artifacts. Reads fetch the raw
// bytes of a pinned version. All-in-one mode looks up the in-process
// artifacts handler on first use, because board is mounted before artifacts.
package artifactstore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Izmno/assemble/pkg/inproc"  // pragma: allowlist secret
	"github.com/Izmno/assemble/pkg/runtime" // pragma: allowlist secret
)

const artifactsName = "artifacts"

// ErrUnavailable means the artifacts service could not store or return content.
var ErrUnavailable = errors.New("artifact storage is unavailable")

// maxRaw is the most bytes a raw read accepts.
const maxRaw = 8 << 20

// Client posts Markdown artifacts to the artifacts service.
type Client struct {
	base string
	http *http.Client
	log  *slog.Logger
}

// New returns a client for baseURL. A trailing slash is trimmed.
func New(baseURL string, log *slog.Logger) *Client {
	return NewWithClient(baseURL, nil, log)
}

// NewWithClient is New with an explicit HTTP client. A nil client gets a
// 10 second timeout.
func NewWithClient(baseURL string, c *http.Client, log *slog.Logger) *Client {
	if c == nil {
		c = &http.Client{Timeout: 10 * time.Second}
	}
	if log == nil {
		log = slog.Default()
	}
	return &Client{base: strings.TrimRight(baseURL, "/"), http: c, log: log}
}

// Lazy looks up the in-process artifacts handler on each store. The
// handler is absent while board is mounting, and present after artifacts
// has mounted.
type Lazy struct {
	deps runtime.Deps
	log  *slog.Logger
}

// NewLazy returns a client that resolves the artifacts handler from deps.
func NewLazy(deps runtime.Deps, log *slog.Logger) *Lazy {
	if log == nil {
		log = slog.Default()
	}
	return &Lazy{deps: deps, log: log}
}

// StoreMarkdown implements artifacts.Docs.
func (c *Lazy) StoreMarkdown(ctx context.Context, userID, content string) (string, int, error) {
	client, err := c.client()
	if err != nil {
		return "", 0, err
	}
	return client.StoreMarkdown(ctx, userID, content)
}

// Raw implements artifacts.Docs.
func (c *Lazy) Raw(ctx context.Context, artifactID string, artifactVersion int) (string, error) {
	client, err := c.client()
	if err != nil {
		return "", err
	}
	return client.Raw(ctx, artifactID, artifactVersion)
}

func (c *Lazy) client() (*Client, error) {
	h := c.deps.Handler(artifactsName)
	if h == nil {
		c.log.Error("artifacts store", "err", "artifacts handler is not registered")
		return nil, ErrUnavailable
	}
	return NewWithClient(inproc.BaseURL, inproc.Client(h), c.log), nil
}

// StoreMarkdown posts content as a new Markdown artifact. The request
// omits typeId so the built-in markdown type is used. A non-201 response,
// a timeout, or an unreachable service is ErrUnavailable. Content is never
// written to the log.
func (c *Client) StoreMarkdown(ctx context.Context, userID, content string) (string, int, error) {
	body, err := marshalContent(content)
	if err != nil {
		c.log.Error("artifacts store", "err", err)
		return "", 0, ErrUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/v1/artifacts", bytes.NewReader(body))
	if err != nil {
		c.log.Error("artifacts store", "err", err)
		return "", 0, ErrUnavailable
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-User-Id", userID)
	resp, err := c.http.Do(req)
	if err != nil {
		c.log.Error("artifacts store", "err", err)
		return "", 0, ErrUnavailable
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		c.log.Error("artifacts store", "err", err)
		return "", 0, ErrUnavailable
	}
	if resp.StatusCode != http.StatusCreated {
		c.log.Error("artifacts store", "status", resp.StatusCode)
		return "", 0, ErrUnavailable
	}
	var out struct {
		ID      string `json:"id"`
		Version int    `json:"version"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(payload), &out); err != nil || out.ID == "" {
		c.log.Error("artifacts store", "err", "invalid create response")
		return "", 0, ErrUnavailable
	}
	return out.ID, 1, nil
}

// Raw fetches the raw bytes of one pinned artifact version. A non-200
// response, a timeout, or an unreachable service is ErrUnavailable.
// Content is never written to the log.
func (c *Client) Raw(ctx context.Context, artifactID string, artifactVersion int) (string, error) {
	path := c.base + "/v1/artifacts/" + url.PathEscape(artifactID) + "/versions/" + strconv.Itoa(artifactVersion) + "/raw"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, path, nil)
	if err != nil {
		c.log.Error("artifacts read", "err", err)
		return "", ErrUnavailable
	}
	resp, err := c.http.Do(req)
	if err != nil {
		c.log.Error("artifacts read", "err", err)
		return "", ErrUnavailable
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxRaw+1))
	if err != nil {
		c.log.Error("artifacts read", "err", err)
		return "", ErrUnavailable
	}
	if resp.StatusCode != http.StatusOK || len(payload) > maxRaw {
		c.log.Error("artifacts read", "status", resp.StatusCode)
		return "", ErrUnavailable
	}
	return string(payload), nil
}

func marshalContent(content string) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(struct {
		Content string `json:"content"`
	}{Content: content}); err != nil {
		return nil, fmt.Errorf("encode artifact: %w", err)
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}
