// Package stations is the board's client for the stations service.
//
// The board reads the assembly line through the stations API and never
// from the stations tables (ADR 0001). All-in-one mode passes an in-process
// transport, so the call does not leave the process.
package stations

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

// Client calls the stations service.
type Client struct {
	base string
	http *http.Client
}

// New returns a client for baseURL. A trailing slash is trimmed.
func New(baseURL string) *Client { return NewWithClient(baseURL, nil) }

// NewWithClient is New with an explicit HTTP client. A nil client gets a
// 10 second timeout.
func NewWithClient(baseURL string, c *http.Client) *Client {
	if c == nil {
		c = &http.Client{Timeout: 10 * time.Second}
	}
	return &Client{base: strings.TrimRight(baseURL, "/"), http: c}
}

// Line returns station ids in ascending position order.
func (c *Client) Line(ctx context.Context) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/v1/stations", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("stations %d", resp.StatusCode)
	}
	var out struct {
		Stations []struct {
			ID       string `json:"id"`
			Position int    `json:"position"`
		} `json:"stations"`
	}
	if err := json.Unmarshal(payload, &out); err != nil {
		return nil, fmt.Errorf("decode stations response: %w", err)
	}
	sort.SliceStable(out.Stations, func(i, j int) bool { return out.Stations[i].Position < out.Stations[j].Position })
	ids := make([]string, len(out.Stations))
	for i, station := range out.Stations {
		ids[i] = station.ID
	}
	return ids, nil
}
