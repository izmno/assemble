package accounts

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

// User is the public user shape shared with the gateway API.
type User struct {
	ID          string    `json:"id"`
	Email       string    `json:"email"`
	DisplayName string    `json:"displayName"`
	AvatarURL   *string   `json:"avatarUrl"`
	CreatedAt   time.Time `json:"createdAt"`
}

// Session is a server-side session created at login.
type Session struct {
	ID        string    `json:"id"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// VerifiedKey is an API key the accounts service accepted, together with its owner.
type VerifiedKey struct {
	KeyID string
	User  User
}

// APIKey is one key without its secret.
type APIKey struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	CreatedAt  time.Time  `json:"createdAt"`
	ExpiresAt  time.Time  `json:"expiresAt"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
}

// CreatedAPIKey is a new key. Secret is set only here.
type CreatedAPIKey struct {
	APIKey
	Secret string `json:"secret"`
}

// Identity is the verified OIDC identity sent to accounts.
type Identity struct {
	Issuer      string
	Subject     string
	Email       string
	DisplayName string
	AvatarURL   *string
}

// APIError is an error response from the accounts service.
type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string {
	if e == nil {
		return "accounts error"
	}
	return fmt.Sprintf("accounts %d %s: %s", e.Status, e.Code, e.Message)
}

// Client calls the accounts service.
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

// CreateSession upserts the user and creates a session.
func (c *Client) CreateSession(ctx context.Context, in Identity) (User, Session, error) {
	body := map[string]any{
		"issuer":      in.Issuer,
		"subject":     in.Subject,
		"email":       in.Email,
		"displayName": in.DisplayName,
		"avatarUrl":   in.AvatarURL,
	}
	var out struct {
		Session Session `json:"session"`
		User    User    `json:"user"`
	}
	if err := c.do(ctx, http.MethodPost, "/v1/sessions", body, http.StatusCreated, &out); err != nil {
		return User{}, Session{}, err
	}
	return out.User, out.Session, nil
}

// Session returns the user for a live session.
func (c *Client) Session(ctx context.Context, id string) (User, error) {
	var out struct {
		User User `json:"user"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/sessions/"+url.PathEscape(id), nil, http.StatusOK, &out); err != nil {
		return User{}, err
	}
	return out.User, nil
}

// DeleteSession deletes a session. An unknown id is success.
func (c *Client) DeleteSession(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/v1/sessions/"+url.PathEscape(id), nil, http.StatusNoContent, nil)
}

// maxUserLookup is the most ids the accounts API accepts in one request.
const maxUserLookup = 200

// Users returns the accounts records for ids. An empty ids slice returns an
// empty slice and does not call accounts. Ids that accounts does not know
// are omitted. Duplicate ids are sent once. More than 200 distinct ids are
// sent in several requests.
func (c *Client) Users(ctx context.Context, ids []string) ([]User, error) {
	if len(ids) == 0 {
		return []User{}, nil
	}
	ids = distinctIDs(ids)
	out := make([]User, 0)
	for start := 0; start < len(ids); start += maxUserLookup {
		end := min(start+maxUserLookup, len(ids))
		batch, err := c.usersBatch(ctx, ids[start:end])
		if err != nil {
			return nil, err
		}
		out = append(out, batch...)
	}
	return out, nil
}

func (c *Client) usersBatch(ctx context.Context, ids []string) ([]User, error) {
	q := url.Values{}
	for _, id := range ids {
		q.Add("id", id)
	}
	var out struct {
		Users []User `json:"users"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/users?"+q.Encode(), nil, http.StatusOK, &out); err != nil {
		return nil, err
	}
	if out.Users == nil {
		return []User{}, nil
	}
	return out.Users, nil
}

func distinctIDs(ids []string) []string {
	seen := make(map[string]struct{}, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

// VerifyAPIKey checks key with POST /v1/api-keys/verify.
// An empty owner id is an error. Error text does not include key.
func (c *Client) VerifyAPIKey(ctx context.Context, key string) (VerifiedKey, error) {
	var out struct {
		APIKey struct {
			ID string `json:"id"`
		} `json:"apiKey"`
		User User `json:"user"`
	}
	if err := c.do(ctx, http.MethodPost, "/v1/api-keys/verify", map[string]string{"key": key}, http.StatusOK, &out); err != nil {
		return VerifiedKey{}, err
	}
	if out.User.ID == "" {
		return VerifiedKey{}, errors.New("accounts verify: empty user id")
	}
	return VerifiedKey{KeyID: out.APIKey.ID, User: out.User}, nil
}

// ListAPIKeys returns the user's keys. Accounts orders them newest first.
// None is an empty slice.
func (c *Client) ListAPIKeys(ctx context.Context, userID string) ([]APIKey, error) {
	var out struct {
		Items []APIKey `json:"items"`
	}
	path := "/v1/users/" + url.PathEscape(userID) + "/api-keys"
	if err := c.do(ctx, http.MethodGet, path, nil, http.StatusOK, &out); err != nil {
		return nil, err
	}
	if out.Items == nil {
		return []APIKey{}, nil
	}
	return out.Items, nil
}

// CreateAPIKey creates a key. name is sent unchanged. Secret is only in the result.
func (c *Client) CreateAPIKey(ctx context.Context, userID, name string) (CreatedAPIKey, error) {
	var out CreatedAPIKey
	path := "/v1/users/" + url.PathEscape(userID) + "/api-keys"
	if err := c.do(ctx, http.MethodPost, path, map[string]string{"name": name}, http.StatusCreated, &out); err != nil {
		return CreatedAPIKey{}, err
	}
	return out, nil
}

// DeleteAPIKey deletes one of the user's keys.
func (c *Client) DeleteAPIKey(ctx context.Context, userID, keyID string) error {
	path := "/v1/users/" + url.PathEscape(userID) + "/api-keys/" + url.PathEscape(keyID)
	return c.do(ctx, http.MethodDelete, path, nil, http.StatusNoContent, nil)
}

// UpdateDisplayName sets the user's display name.
func (c *Client) UpdateDisplayName(ctx context.Context, userID, name string) (User, error) {
	var out User
	body := map[string]string{"displayName": name}
	if err := c.do(ctx, http.MethodPatch, "/v1/users/"+url.PathEscape(userID), body, http.StatusOK, &out); err != nil {
		return User{}, err
	}
	return out, nil
}

// Ready reports whether the accounts service is ready.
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
		return fmt.Errorf("accounts readyz status %d", resp.StatusCode)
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
		return fmt.Errorf("decode accounts response: %w", err)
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
		body.Error.Message = "accounts request failed"
	}
	return &APIError{Status: status, Code: body.Error.Code, Message: body.Error.Message}
}

// IsStatus reports whether err is an APIError with status.
func IsStatus(err error, status int) bool {
	var api *APIError
	return errors.As(err, &api) && api.Status == status
}
