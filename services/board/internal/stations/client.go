// Package stations is the board's client for the stations service.
//
// The board reads the assembly line through the stations API and never
// from the stations tables (ADR 0001). All-in-one mode passes an in-process
// transport, so the call does not leave the process.
package stations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// ErrNotFound means the stations service has no station with that id.
var ErrNotFound = errors.New("station not found")

// Inspector is a station's inspector settings.
type Inspector struct {
	Enabled        bool `json:"enabled"`
	BlocksApproval bool `json:"blocksApproval"`
}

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

// WorkerRef is the agent assigned to a station.
type WorkerRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Agent is a named agent stored by the stations service.
type Agent struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Station is one station on the line.
type Station struct {
	ID       string
	Name     string
	Artifact string
	Worker   *WorkerRef
}

// Config is the configuration text and inspector switch for one station.
type Config struct {
	Guidelines            string
	BuilderInstructions   string
	InspectorInstructions string
	InspectorEnabled      bool
}

// Stations returns the stations on the line, in ascending position order.
func (c *Client) Stations(ctx context.Context) ([]Station, error) {
	payload, status, err := c.get(ctx, c.base+"/v1/stations")
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("stations %d", status)
	}
	var out struct {
		Stations []struct {
			ID       string     `json:"id"`
			Name     string     `json:"name"`
			Artifact string     `json:"artifact"`
			Position int        `json:"position"`
			Worker   *WorkerRef `json:"worker"`
		} `json:"stations"`
	}
	if err := json.Unmarshal(payload, &out); err != nil {
		return nil, fmt.Errorf("decode stations response: %w", err)
	}
	sort.SliceStable(out.Stations, func(i, j int) bool { return out.Stations[i].Position < out.Stations[j].Position })
	list := make([]Station, len(out.Stations))
	for i, station := range out.Stations {
		list[i] = Station{ID: station.ID, Name: station.Name, Artifact: station.Artifact, Worker: station.Worker}
	}
	return list, nil
}

// Config returns the station configuration. A missing station is ErrNotFound.
func (c *Client) Config(ctx context.Context, stationID string) (Config, error) {
	cfg, err := c.stationConfig(ctx, stationID)
	if err != nil {
		return Config{}, err
	}
	return Config{
		Guidelines:            cfg.Guidelines,
		BuilderInstructions:   cfg.Builder.Instructions,
		InspectorInstructions: cfg.Inspector.Instructions,
		InspectorEnabled:      cfg.Inspector.Enabled,
	}, nil
}

// Lines returns the ids of stored lines, first line first.
func (c *Client) Lines(ctx context.Context) ([]string, error) {
	payload, status, err := c.get(ctx, c.base+"/v1/lines")
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("stations %d", status)
	}
	var out struct {
		Lines []struct {
			ID string `json:"id"`
		} `json:"lines"`
	}
	if err := json.Unmarshal(payload, &out); err != nil {
		return nil, fmt.Errorf("decode stations response: %w", err)
	}
	ids := make([]string, len(out.Lines))
	for i, line := range out.Lines {
		ids[i] = line.ID
	}
	return ids, nil
}

// Agents returns the stored agents. The list may be empty.
func (c *Client) Agents(ctx context.Context) ([]Agent, error) {
	payload, status, err := c.get(ctx, c.base+"/v1/agents")
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("stations %d", status)
	}
	var out struct {
		Agents []Agent `json:"agents"`
	}
	if err := json.Unmarshal(payload, &out); err != nil {
		return nil, fmt.Errorf("decode stations response: %w", err)
	}
	if out.Agents == nil {
		return []Agent{}, nil
	}
	return out.Agents, nil
}

// Line returns station ids in ascending position order.
func (c *Client) Line(ctx context.Context) ([]string, error) {
	payload, status, err := c.get(ctx, c.base+"/v1/stations")
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("stations %d", status)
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

// SendBack returns the station's send-back rule.
// A missing station is ErrNotFound. Other non-200 responses and undecodable
// bodies are errors.
func (c *Client) SendBack(ctx context.Context, stationID string) (string, error) {
	cfg, err := c.stationConfig(ctx, stationID)
	if err != nil {
		return "", err
	}
	return cfg.SendBack, nil
}

// Inspector returns whether the station asks for inspection and whether a
// major finding blocks approval. A missing station is ErrNotFound.
func (c *Client) Inspector(ctx context.Context, stationID string) (Inspector, error) {
	cfg, err := c.stationConfig(ctx, stationID)
	if err != nil {
		return Inspector{}, err
	}
	return Inspector{Enabled: cfg.Inspector.Enabled, BlocksApproval: cfg.Inspector.BlocksApproval}, nil
}

type stationConfig struct {
	Guidelines string `json:"guidelines"`
	SendBack   string `json:"sendBack"`
	Builder    struct {
		Instructions string `json:"instructions"`
	} `json:"builder"`
	Inspector struct {
		Enabled        bool   `json:"enabled"`
		BlocksApproval bool   `json:"blocksApproval"`
		Instructions   string `json:"instructions"`
	} `json:"inspector"`
}

func (c *Client) stationConfig(ctx context.Context, stationID string) (stationConfig, error) {
	payload, status, err := c.get(ctx, c.base+"/v1/stations/"+url.PathEscape(stationID)+"/config")
	if err != nil {
		return stationConfig{}, err
	}
	if status == http.StatusNotFound {
		return stationConfig{}, ErrNotFound
	}
	if status != http.StatusOK {
		return stationConfig{}, fmt.Errorf("stations %d", status)
	}
	var out stationConfig
	if err := json.Unmarshal(payload, &out); err != nil {
		return stationConfig{}, fmt.Errorf("decode stations response: %w", err)
	}
	return out, nil
}

func (c *Client) get(ctx context.Context, rawURL string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, 0, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, 0, err
	}
	return payload, resp.StatusCode, nil
}
