// Package accounts is the board's client for the accounts service.
//
// The board stores the creator's accounts user id on each item and reads
// display names through the accounts API, never from the accounts tables
// (ADR 0001). All-in-one mode passes an in-process transport, so the call
// does not leave the process.
package accounts

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// maxLookup is the most ids the accounts API accepts in one request.
const maxLookup = 200

// Client calls the accounts service.
type Client struct {
	base string
	http *http.Client
}

// New returns a client for baseURL. A trailing slash is trimmed.
func New(baseURL string) *Client {
	return NewWithClient(baseURL, nil)
}

// NewWithClient is New with an explicit HTTP client. A nil client gets a
// 10 second timeout.
func NewWithClient(baseURL string, c *http.Client) *Client {
	if c == nil {
		c = &http.Client{Timeout: 10 * time.Second}
	}
	return &Client{base: strings.TrimRight(baseURL, "/"), http: c}
}

// DisplayNames implements items.Users. It returns the current display name
// of every id that names a user; other ids are absent from the map. ids
// should not repeat. More than 200 ids are sent in several requests.
func (c *Client) DisplayNames(ctx context.Context, ids []string) (map[string]string, error) {
	names := make(map[string]string, len(ids))
	for start := 0; start < len(ids); start += maxLookup {
		end := min(start+maxLookup, len(ids))
		q := url.Values{}
		for _, id := range ids[start:end] {
			q.Add("id", id)
		}
		var out struct {
			Users []struct {
				ID          string `json:"id"`
				DisplayName string `json:"displayName"`
			} `json:"users"`
		}
		if err := c.get(ctx, "/v1/users?"+q.Encode(), &out); err != nil {
			return nil, err
		}
		for _, u := range out.Users {
			names[u.ID] = u.DisplayName
		}
	}
	return names, nil
}

func (c *Client) get(ctx context.Context, path string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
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
	if resp.StatusCode != http.StatusOK {
		return apiError(resp.StatusCode, payload)
	}
	if err := json.Unmarshal(bytes.TrimSpace(payload), dst); err != nil {
		return fmt.Errorf("decode accounts response: %w", err)
	}
	return nil
}

func apiError(status int, payload []byte) error {
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(payload, &body)
	if body.Error.Code == "" {
		body.Error.Code = "internal"
	}
	return fmt.Errorf("accounts %d %s", status, body.Error.Code)
}
