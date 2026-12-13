// Package work lists the items waiting for a builder or one inspector.
package work

import (
	"context"
	"errors"
	"strings"

	"github.com/Izmno/assemble/services/board/internal/artifacts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/messages"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/stations"  // pragma: allowlist secret
)

const (
	// RoleBuilder lists items a builder can pick up.
	RoleBuilder = "builder"
	// RoleInspector lists items one inspector has not yet inspected.
	RoleInspector = "inspector"
	maxWork       = 200
	maxFeedback   = 50
)

// Invalid is a parameter check the handler returns as 400.
type Invalid struct{ Message string }

func (e *Invalid) Error() string {
	if e == nil || e.Message == "" {
		return "invalid request"
	}
	return e.Message
}

// Station is the station shown on a work entry.
type Station struct{ ID, Name, Artifact string }

// Instructions is the station text for the requested role.
type Instructions struct{ Guidelines, Role string }

// Entry is one waiting item and the context that role needs.
type Entry struct {
	Item         items.Item
	Station      Station
	Instructions Instructions
	Current      *artifacts.Artifact
	Feedback     []messages.Message
}

// Store reads waiting items, the current artifact, its inspections, and the conversation.
type Store interface {
	ListBuilder(ctx context.Context, stationID string) ([]items.Record, error)
	ListInspector(ctx context.Context, stationID string) ([]items.Record, error)
	Current(ctx context.Context, itemID, stationID string) (artifacts.Record, bool, error)
	Inspections(ctx context.Context, itemID, stationID string, version int) ([]artifacts.InspectionRecord, error)
	Messages(ctx context.Context, itemID, stationID string) ([]messages.Record, error)
}

// Stations reads the line and one station's configuration.
type Stations interface {
	Stations(ctx context.Context) ([]stations.Station, error)
	Config(ctx context.Context, id string) (stations.Config, error)
}

// Users resolves accounts user ids to display names. An unknown id is absent.
type Users interface {
	DisplayNames(ctx context.Context, ids []string) (map[string]string, error)
}

// Service lists waiting work. A nil stations client fails the list.
type Service struct {
	store Store
	line  Stations
	users Users
}

// New returns a work list. line may be nil when no stations client is configured.
func New(store Store, line Stations, users Users) *Service {
	return &Service{store: store, line: line, users: users}
}

type candidate struct {
	row     items.Record
	station stations.Station
	cfg     stations.Config
	art     *artifacts.Record
	insps   []artifacts.InspectionRecord
}

// List returns waiting items. An empty stationID means every station. Parameter errors are *Invalid.
func (s *Service) List(ctx context.Context, role, stationID, userID string) ([]Entry, error) {
	stationID, err := prepare(role, stationID, userID)
	if err != nil {
		return nil, err
	}
	if s.line == nil {
		return nil, errors.New("stations client is not configured")
	}
	picked, err := s.pick(ctx, role, stationID, userID)
	if err != nil {
		return nil, err
	}
	return s.assemble(ctx, role, picked)
}

func prepare(role, stationID, userID string) (string, error) {
	if role != RoleBuilder && role != RoleInspector {
		return "", &Invalid{Message: "role must be builder or inspector"}
	}
	if stationID != "" && !canonicalUUID(stationID) {
		return "", &Invalid{Message: "stationId must be a station id"}
	}
	if role == RoleInspector && userID == "" {
		return "", &Invalid{Message: "userId is required for inspector"}
	}
	return strings.ToLower(stationID), nil
}

func (s *Service) pick(ctx context.Context, role, stationID, userID string) ([]candidate, error) {
	line, err := s.line.Stations(ctx)
	if err != nil {
		return nil, err
	}
	known := make(map[string]stations.Station, len(line))
	for _, st := range line {
		known[st.ID] = st
	}
	var rows []items.Record
	if role == RoleBuilder {
		rows, err = s.store.ListBuilder(ctx, stationID)
	} else {
		rows, err = s.store.ListInspector(ctx, stationID)
	}
	if err != nil {
		return nil, err
	}
	cfgs := map[string]stations.Config{}
	out := make([]candidate, 0)
	for _, row := range rows {
		if len(out) == maxWork {
			break
		}
		got, ok, err := s.consider(ctx, role, userID, row, known, cfgs)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, got)
		}
	}
	return out, nil
}

func (s *Service) consider(ctx context.Context, role, userID string, row items.Record, known map[string]stations.Station, cfgs map[string]stations.Config) (candidate, bool, error) {
	if row.StationID == nil {
		return candidate{}, false, nil
	}
	id := *row.StationID
	st, ok := known[id]
	if !ok {
		return candidate{}, false, nil
	}
	cfg, err := s.config(ctx, cfgs, id)
	if err != nil || (role == RoleInspector && !cfg.InspectorEnabled) {
		return candidate{}, false, err
	}
	art, found, err := s.store.Current(ctx, row.ID, id)
	if err != nil {
		return candidate{}, false, err
	}
	var insps []artifacts.InspectionRecord
	if found {
		if insps, err = s.store.Inspections(ctx, row.ID, id, art.Version); err != nil {
			return candidate{}, false, err
		}
	}
	if role == RoleInspector && (!found || seen(insps, userID)) {
		return candidate{}, false, nil
	}
	got := candidate{row: row, station: st, cfg: cfg, insps: insps}
	if found {
		got.art = &art
	}
	return got, true, nil
}

func (s *Service) config(ctx context.Context, cache map[string]stations.Config, id string) (stations.Config, error) {
	if cfg, ok := cache[id]; ok {
		return cfg, nil
	}
	cfg, err := s.line.Config(ctx, id)
	if err != nil {
		return stations.Config{}, err
	}
	cache[id] = cfg
	return cfg, nil
}

func seen(rows []artifacts.InspectionRecord, userID string) bool {
	for _, row := range rows {
		if row.UserID == userID {
			return true
		}
	}
	return false
}

func (s *Service) assemble(ctx context.Context, role string, picked []candidate) ([]Entry, error) {
	type held struct {
		c  candidate
		fb []messages.Record
	}
	helds := make([]held, len(picked))
	seenIDs := map[string]struct{}{}
	var ids []string
	add := func(id string) {
		if id == "" {
			return
		}
		if _, ok := seenIDs[id]; ok {
			return
		}
		seenIDs[id] = struct{}{}
		ids = append(ids, id)
	}
	for i, c := range picked {
		add(c.row.UserID)
		if c.art != nil {
			add(c.art.UserID)
		}
		for _, ins := range c.insps {
			add(ins.UserID)
		}
		msgs, err := s.store.Messages(ctx, c.row.ID, *c.row.StationID)
		if err != nil {
			return nil, err
		}
		fb := feedback(msgs, c.art)
		for _, msg := range fb {
			add(msg.CreatedBy)
		}
		helds[i] = held{c, fb}
	}
	names, err := s.users.DisplayNames(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(helds))
	for _, h := range helds {
		out = append(out, entry(role, h.c, h.fb, names))
	}
	return out, nil
}

func entry(role string, c candidate, fb []messages.Record, names map[string]string) Entry {
	text := c.cfg.BuilderInstructions
	if role == RoleInspector {
		text = c.cfg.InspectorInstructions
	}
	return Entry{
		Item:         itemOf(c.row, names[c.row.UserID]),
		Station:      Station{ID: c.station.ID, Name: c.station.Name, Artifact: c.station.Artifact},
		Instructions: Instructions{Guidelines: c.cfg.Guidelines, Role: text},
		Current:      artifactOf(c.art, c.insps, names), Feedback: messagesOf(fb, names),
	}
}

func itemOf(rec items.Record, name string) items.Item {
	return items.Item{
		ID: rec.ID, Title: rec.Title, Description: rec.Description, Source: rec.Source, CreatedBy: name,
		CreatedAt: rec.CreatedAt, StationID: rec.StationID, Status: rec.Status, StatusChangedAt: rec.StatusChangedAt,
	}
}

func artifactOf(rec *artifacts.Record, insps []artifacts.InspectionRecord, names map[string]string) *artifacts.Artifact {
	if rec == nil {
		return nil
	}
	rows := make([]artifacts.Inspection, 0, len(insps))
	for _, ins := range insps {
		findings := ins.Findings
		if findings == nil {
			findings = []artifacts.Finding{}
		}
		rows = append(rows, artifacts.Inspection{
			By: names[ins.UserID], UserID: ins.UserID, Kind: ins.Kind, Verdict: ins.Verdict,
			Findings: findings, Summary: ins.Summary, At: ins.At,
		})
	}
	return &artifacts.Artifact{
		Version: rec.Version, StationID: rec.StationID, Type: rec.Type, Status: rec.Status, Content: rec.Content,
		Note: rec.Note, CreatedBy: names[rec.UserID], CreatedAt: rec.CreatedAt, Inspections: rows,
	}
}

func messagesOf(recs []messages.Record, names map[string]string) []messages.Message {
	out := make([]messages.Message, 0, len(recs))
	for _, rec := range recs {
		out = append(out, messages.Message{
			ID: rec.ID, ItemID: rec.ItemID, StationID: rec.StationID, Kind: rec.Kind, Role: rec.Role,
			CreatedBy: rec.CreatedBy, Author: names[rec.CreatedBy], Body: rec.Body, ReplyTo: rec.ReplyTo,
			Resolved: rec.HasReply, CreatedAt: rec.CreatedAt,
		})
	}
	return out
}

func feedback(msgs []messages.Record, art *artifacts.Record) []messages.Record {
	out := make([]messages.Record, 0)
	for _, msg := range msgs {
		switch msg.Kind {
		case messages.KindQuestion:
			if msg.HasReply {
				continue
			}
		case messages.KindComment:
			if art != nil && msg.CreatedAt.Before(art.CreatedAt) {
				continue
			}
		default:
			continue
		}
		out = append(out, msg)
	}
	if len(out) > maxFeedback {
		out = out[len(out)-maxFeedback:]
	}
	return out
}

func canonicalUUID(s string) bool {
	if len(s) != 36 || s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
		return false
	}
	for i := 0; i < 36; i++ {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			continue
		}
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
			return false
		}
	}
	return true
}
