// Package accounts is the mcp service's client for the accounts API.
//
// Lookup reads one user by sign-in identity. VerifyKey checks an API key.
// It does not import the gateway's client.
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

// lookupTimeout bounds one accounts request.
const lookupTimeout = 5 * time.Second

// ErrNoAccount means accounts has no user for this sign-in.
// A 404 or 400 from GET /v1/users returns it.
var ErrNoAccount = errors.New("no account")

// ErrInvalidKey means the API key was rejected.
// A 400 or 401 from POST /v1/api-keys/verify returns it.
var ErrInvalidKey = errors.New("invalid api key")

// User is the Assemble account mapped from a sign-in.
type User struct {
	ID          string `json:"id"`
	Email       string `json:"email"`
	DisplayName string `json:"displayName"`
	// KeyID is set by VerifyKey from apiKey.id. Lookup leaves it empty.
	KeyID string `json:"-"`
}

// Client calls the accounts service.
type Client struct {
	base string
	http *http.Client
}

// New returns a client for baseURL. A trailing slash is trimmed.
// A nil HTTP client gets a 10 second timeout. Each call still cancels after 5 seconds.
func New(baseURL string, c *http.Client) *Client {
	if c == nil {
		c = &http.Client{Timeout: 10 * time.Second}
	}
	return &Client{base: strings.TrimRight(baseURL, "/"), http: c}
}

// Lookup fetches the user for issuer and subject.
// Network errors, timeouts, and 5xx responses are wrapped and do not include
// the issuer or subject. 404 and 400 return ErrNoAccount.
func (c *Client) Lookup(ctx context.Context, issuer, subject string) (User, error) {
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	q := url.Values{}
	q.Set("issuer", issuer)
	q.Set("subject", subject)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/v1/users?"+q.Encode(), nil)
	if err != nil {
		return User{}, fmt.Errorf("accounts lookup: %w", err)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return User{}, fmt.Errorf("accounts lookup: %w", scrub(err))
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return User{}, fmt.Errorf("accounts lookup: %w", err)
	}
	switch resp.StatusCode {
	case http.StatusOK:
		var user User
		if err := json.Unmarshal(body, &user); err != nil {
			return User{}, fmt.Errorf("accounts lookup: %w", err)
		}
		return user, nil
	case http.StatusNotFound, http.StatusBadRequest:
		return User{}, ErrNoAccount
	default:
		return User{}, fmt.Errorf("accounts lookup: status %d", resp.StatusCode)
	}
}

// VerifyKey checks an API key with POST /v1/api-keys/verify and returns its owner.
// The call is canceled after 5 seconds. Network errors, timeouts, undecodable
// bodies, an empty user id, an empty API key id, and any status other than
// 200, 400, and 401 are wrapped and do not include the key. 400 and 401
// return ErrInvalidKey.
func (c *Client) VerifyKey(ctx context.Context, key string) (User, error) {
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	payload, err := json.Marshal(struct {
		Key string `json:"key"`
	}{Key: key})
	if err != nil {
		return User{}, fmt.Errorf("accounts verify: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/v1/api-keys/verify", bytes.NewReader(payload))
	if err != nil {
		return User{}, fmt.Errorf("accounts verify: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return User{}, fmt.Errorf("accounts verify: %w", scrub(err))
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return User{}, fmt.Errorf("accounts verify: %w", err)
	}
	switch resp.StatusCode {
	case http.StatusOK:
		var out struct {
			APIKey struct {
				ID string `json:"id"`
			} `json:"apiKey"`
			User User `json:"user"`
		}
		if err := json.Unmarshal(body, &out); err != nil {
			return User{}, fmt.Errorf("accounts verify: %w", err)
		}
		if out.User.ID == "" {
			return User{}, errors.New("accounts verify: empty user id")
		}
		if out.APIKey.ID == "" {
			return User{}, errors.New("accounts verify: empty api key id")
		}
		out.User.KeyID = out.APIKey.ID
		return out.User, nil
	case http.StatusUnauthorized, http.StatusBadRequest:
		return User{}, ErrInvalidKey
	default:
		return User{}, fmt.Errorf("accounts verify: status %d", resp.StatusCode)
	}
}

// scrub drops the request URL so a wrapped transport error cannot carry
// the issuer, subject, or API key.
func scrub(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) && ue.Err != nil {
		return fmt.Errorf("%s: %w", ue.Op, ue.Err)
	}
	return err
}
