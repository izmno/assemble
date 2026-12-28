package artifacts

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

// Type is one artifact type as the artifacts service stores it.
type Type struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Kind      string    `json:"kind"`
	Version   int       `json:"version"`
	MediaType string    `json:"mediaType"`
	MaxBytes  *int      `json:"maxBytes"`
	CreatedBy *string   `json:"createdBy"`
	CreatedAt time.Time `json:"createdAt"`
}

// Version is the facts of one stored artifact version.
type Version struct {
	ID          string    `json:"id"`
	Version     int       `json:"version"`
	TypeID      string    `json:"typeId"`
	TypeVersion int       `json:"typeVersion"`
	MediaType   string    `json:"mediaType"`
	SizeBytes   int       `json:"sizeBytes"`
	SHA256      string    `json:"sha256"`
	CreatedBy   string    `json:"createdBy"`
	CreatedAt   time.Time `json:"createdAt"`
}

const defaultBodyLimit = 1 << 20

// APIError is an error response from the artifacts service.
type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string {
	if e == nil {
		return "artifacts error"
	}
	return fmt.Sprintf("artifacts %d %s: %s", e.Status, e.Code, e.Message)
}

// Client calls the artifacts service.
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

// List returns the artifact types in the order the artifacts service gives them.
func (c *Client) List(ctx context.Context) ([]Type, error) {
	var out struct {
		Types []Type `json:"types"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/types", nil, "", http.StatusOK, &out); err != nil {
		return nil, err
	}
	if out.Types == nil {
		out.Types = []Type{}
	}
	return out.Types, nil
}

// Create stores an artifact type. body is the raw JSON object from the public
// request. A non-empty userID is sent as X-User-Id. The header is omitted when
// userID is empty, and this client never copies an X-User-Id header from the
// public request.
func (c *Client) Create(ctx context.Context, userID string, body []byte) (Type, error) {
	var out Type
	if err := c.do(ctx, http.MethodPost, "/v1/types", body, userID, http.StatusCreated, &out); err != nil {
		return Type{}, err
	}
	return out, nil
}

// Get returns one artifact type.
func (c *Client) Get(ctx context.Context, id string) (Type, error) {
	var out Type
	if err := c.do(ctx, http.MethodGet, typePath(id), nil, "", http.StatusOK, &out); err != nil {
		return Type{}, err
	}
	return out, nil
}

// AddTypeVersion stores the next version of an artifact type. body is the raw
// JSON object from the public request. A non-empty userID is sent as X-User-Id.
func (c *Client) AddTypeVersion(ctx context.Context, userID, id string, body []byte) (Type, error) {
	var out Type
	if err := c.do(ctx, http.MethodPost, typePath(id)+"/versions", body, userID, http.StatusCreated, &out); err != nil {
		return Type{}, err
	}
	return out, nil
}

// GetTypeVersion returns one exact version of an artifact type.
func (c *Client) GetTypeVersion(ctx context.Context, id string, version int) (Type, error) {
	var out Type
	path := typePath(id) + "/versions/" + strconv.Itoa(version)
	if err := c.do(ctx, http.MethodGet, path, nil, "", http.StatusOK, &out); err != nil {
		return Type{}, err
	}
	return out, nil
}

func typePath(id string) string {
	return "/v1/types/" + url.PathEscape(id)
}

// CreateArtifact stores a Markdown artifact. body is the JSON object forwarded
// to the artifacts service. A non-empty userID is sent as X-User-Id.
func (c *Client) CreateArtifact(ctx context.Context, userID string, body []byte) (Version, error) {
	var out Version
	if err := c.do(ctx, http.MethodPost, "/v1/artifacts", body, userID, http.StatusCreated, &out); err != nil {
		return Version{}, err
	}
	return out, nil
}

// CreatePDFArtifact stores a PDF artifact. body is the raw PDF bytes
// forwarded to the artifacts service with Content-Type application/pdf.
// A non-empty userID is sent as X-User-Id. The header is omitted when
// userID is empty, and this client never copies an X-User-Id header
// from the public request.
func (c *Client) CreatePDFArtifact(ctx context.Context, userID string, body []byte) (Version, error) {
	var out Version
	if err := c.doTyped(ctx, http.MethodPost, "/v1/artifacts", body, "application/pdf", userID, http.StatusCreated, &out); err != nil {
		return Version{}, err
	}
	return out, nil
}

// AddArtifactVersion stores the next version of an artifact. body is the JSON
// object forwarded to the artifacts service. A non-empty userID is sent as
// X-User-Id. The header is omitted when userID is empty, and this client never
// copies an X-User-Id header from the public request.
func (c *Client) AddArtifactVersion(ctx context.Context, userID, artifactID string, body []byte) (Version, error) {
	var out Version
	path := "/v1/artifacts/" + url.PathEscape(artifactID) + "/versions"
	if err := c.do(ctx, http.MethodPost, path, body, userID, http.StatusCreated, &out); err != nil {
		return Version{}, err
	}
	return out, nil
}

// AddPDFVersion stores the next PDF version of an artifact. body is the raw
// PDF bytes forwarded with Content-Type application/pdf. A non-empty userID
// is sent as X-User-Id.
func (c *Client) AddPDFVersion(ctx context.Context, userID, artifactID string, body []byte) (Version, error) {
	var out Version
	path := "/v1/artifacts/" + url.PathEscape(artifactID) + "/versions"
	if err := c.doTyped(ctx, http.MethodPost, path, body, "application/pdf", userID, http.StatusCreated, &out); err != nil {
		return Version{}, err
	}
	return out, nil
}

// GetArtifact returns the facts of the latest stored version.
func (c *Client) GetArtifact(ctx context.Context, artifactID string) (Version, error) {
	var out Version
	if err := c.do(ctx, http.MethodGet, "/v1/artifacts/"+url.PathEscape(artifactID), nil, "", http.StatusOK, &out); err != nil {
		return Version{}, err
	}
	return out, nil
}

// ListArtifactVersions returns every stored version, newest first.
func (c *Client) ListArtifactVersions(ctx context.Context, artifactID string) ([]Version, error) {
	var out struct {
		Versions []Version `json:"versions"`
	}
	path := "/v1/artifacts/" + url.PathEscape(artifactID) + "/versions"
	if err := c.do(ctx, http.MethodGet, path, nil, "", http.StatusOK, &out); err != nil {
		return nil, err
	}
	if out.Versions == nil {
		out.Versions = []Version{}
	}
	return out.Versions, nil
}

// GetArtifactVersion returns the facts of one stored version.
func (c *Client) GetArtifactVersion(ctx context.Context, artifactID string, version int) (Version, error) {
	var out Version
	if err := c.do(ctx, http.MethodGet, artifactVersionPath(artifactID, version), nil, "", http.StatusOK, &out); err != nil {
		return Version{}, err
	}
	return out, nil
}

// GetArtifactVersionRaw returns the stored bytes of one version.
func (c *Client) GetArtifactVersionRaw(ctx context.Context, artifactID string, version int) ([]byte, error) {
	body, _, err := c.GetArtifactVersionRawDocument(ctx, artifactID, version)
	return body, err
}

// GetArtifactVersionRawDocument returns the stored bytes of one version and
// the Content-Type the artifacts service set on that response.
func (c *Client) GetArtifactVersionRawDocument(ctx context.Context, artifactID string, version int) ([]byte, string, error) {
	return c.getArtifactBytesWithType(ctx, artifactVersionPath(artifactID, version)+"/raw")
}

// GetArtifactVersionRendered returns the rendered HTML bytes of one version.
func (c *Client) GetArtifactVersionRendered(ctx context.Context, artifactID string, version int) ([]byte, error) {
	return c.getArtifactBytes(ctx, artifactVersionPath(artifactID, version)+"/rendered")
}

// GetArtifactVersionText returns the plain-text bytes of one version.
func (c *Client) GetArtifactVersionText(ctx context.Context, artifactID string, version int) ([]byte, error) {
	return c.getArtifactBytes(ctx, artifactVersionPath(artifactID, version)+"/text")
}

func (c *Client) getArtifactBytes(ctx context.Context, path string) ([]byte, error) {
	payload, _, err := c.getArtifactBytesWithType(ctx, path)
	return payload, err
}

func (c *Client) getArtifactBytesWithType(ctx context.Context, path string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, "", apiError(resp.StatusCode, payload)
	}
	return payload, resp.Header.Get("Content-Type"), nil
}

func artifactVersionPath(artifactID string, version int) string {
	return "/v1/artifacts/" + url.PathEscape(artifactID) + "/versions/" + strconv.Itoa(version)
}

func (c *Client) do(ctx context.Context, method, path string, body []byte, userID string, want int, dst any) error {
	contentType := ""
	if body != nil {
		contentType = "application/json"
	}
	return c.doTyped(ctx, method, path, body, contentType, userID, want, dst)
}

func (c *Client) doTyped(ctx context.Context, method, path string, body []byte, contentType, userID string, want int, dst any) error {
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, r)
	if err != nil {
		return err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if userID != "" {
		req.Header.Set("X-User-Id", userID)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, int64(defaultBodyLimit)))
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
		return fmt.Errorf("decode artifacts response: %w", err)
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
		body.Error.Message = "artifacts request failed"
	}
	return &APIError{Status: status, Code: body.Error.Code, Message: body.Error.Message}
}

// IsStatus reports whether err is an APIError with status.
func IsStatus(err error, status int) bool {
	var api *APIError
	return errors.As(err, &api) && api.Status == status
}
