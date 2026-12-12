package line

import (
	"context"
	"errors"
	"math"
	"time"
	"unicode/utf8"
)

const (
	maxGuidelines   = 20000
	maxInstructions = 10000

	sendBackAnyEarlier   = "any_earlier"
	sendBackPreviousOnly = "previous_only"
	sendBackNone         = "none"
)

// ErrNotFound means the station id is not on the line.
var ErrNotFound = errors.New("not found")

// ErrRevisionConflict means a save did not match the stored revision.
var ErrRevisionConflict = errors.New("revision conflict")

// ErrRevisionNotFound means that revision was never saved.
var ErrRevisionNotFound = errors.New("revision not found")

// MaxSavedBy is the longest user id stored with a configuration revision.
const MaxSavedBy = 64

// Builder holds the builder agent instruction text.
type Builder struct {
	Instructions string
}

// Inspector holds the inspector agent settings.
type Inspector struct {
	Enabled        bool
	Instructions   string
	BlocksApproval bool
}

// Config is one station's saved configuration. UpdatedAt is nil when the
// station has never been saved.
type Config struct {
	Guidelines string
	Builder    Builder
	Inspector  Inspector
	SendBack   string
	Revision   int
	UpdatedAt  *time.Time
}

// ConfigUpdate is a full replacement of a station's configuration.
type ConfigUpdate struct {
	Guidelines string
	Builder    Builder
	Inspector  Inspector
	SendBack   string
	Revision   int
	// SavedBy is the caller user id. Nil when the caller is unknown.
	SavedBy *string
}

// Revision is one saved configuration. Changed lists the sections that
// differed from the previous configuration, and is empty when nothing did.
type Revision struct {
	Number  int
	SavedBy *string
	SavedAt time.Time
	Changed []string
}

// DefaultConfig is the configuration returned for a station that has never
// been saved.
func DefaultConfig() Config {
	return Config{SendBack: sendBackAnyEarlier}
}

// ChangedSections reports which sections differ, in the order guidelines,
// builder, inspector, sendBack. The result is empty when nothing changed.
func ChangedSections(prev, next Config) []string {
	changed := []string{}
	if prev.Guidelines != next.Guidelines {
		changed = append(changed, "guidelines")
	}
	if prev.Builder != next.Builder {
		changed = append(changed, "builder")
	}
	if prev.Inspector != next.Inspector {
		changed = append(changed, "inspector")
	}
	if prev.SendBack != next.SendBack {
		changed = append(changed, "sendBack")
	}
	return changed
}

// Config returns the station's configuration, or DefaultConfig when it has
// never been saved.
func (s *Service) Config(ctx context.Context, id string) (Config, error) {
	cfg, found, err := s.store.ReadConfig(ctx, id)
	if err != nil {
		return Config{}, err
	}
	if !found {
		return Config{}, ErrNotFound
	}
	return cfg, nil
}

// SaveConfig replaces the station's configuration when expected revision
// matches. The stored revision is one higher than the caller's revision.
func (s *Service) SaveConfig(ctx context.Context, id string, in ConfigUpdate) (Config, error) {
	if err := validateConfig(in); err != nil {
		return Config{}, err
	}
	updated := s.now()
	next := Config{
		Guidelines: in.Guidelines,
		Builder:    in.Builder,
		Inspector:  in.Inspector,
		SendBack:   in.SendBack,
		Revision:   in.Revision + 1,
		UpdatedAt:  &updated,
	}
	if err := s.store.SaveConfig(ctx, id, in.Revision, next, in.SavedBy); err != nil {
		return Config{}, err
	}
	return cloneConfig(next), nil
}

// History returns saved revisions, newest first, at most 100.
// A station that has never been saved returns an empty slice.
func (s *Service) History(ctx context.Context, id string) ([]Revision, error) {
	rows, found, err := s.store.ListRevisions(ctx, id)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrNotFound
	}
	if rows == nil {
		return []Revision{}, nil
	}
	for i := range rows {
		if rows[i].Changed == nil {
			rows[i].Changed = []string{}
		}
	}
	return rows, nil
}

// ConfigAt returns the configuration stored at revision.
// UpdatedAt is the time that revision was saved.
func (s *Service) ConfigAt(ctx context.Context, id string, revision int) (Config, error) {
	cfg, station, found, err := s.store.ReadRevision(ctx, id, revision)
	if err != nil {
		return Config{}, err
	}
	if !station {
		return Config{}, ErrNotFound
	}
	if revision < 1 || !found {
		return Config{}, ErrRevisionNotFound
	}
	return cloneConfig(cfg), nil
}

func validateConfig(in ConfigUpdate) error {
	if err := validateText(in.Guidelines, maxGuidelines); err != nil {
		return err
	}
	if err := validateText(in.Builder.Instructions, maxInstructions); err != nil {
		return err
	}
	if err := validateText(in.Inspector.Instructions, maxInstructions); err != nil {
		return err
	}
	switch in.SendBack {
	case sendBackAnyEarlier, sendBackPreviousOnly, sendBackNone:
	default:
		return &Invalid{Message: "sendBack is invalid"}
	}
	if in.Revision < 0 || in.Revision > math.MaxInt32 {
		return &Invalid{Message: "revision is invalid"}
	}
	return nil
}

func validateText(value string, limit int) error {
	if utf8.RuneCountInString(value) > limit {
		return &Invalid{Message: "text is too long"}
	}
	return nil
}

func cloneConfig(cfg Config) Config {
	out := cfg
	if cfg.UpdatedAt != nil {
		t := cfg.UpdatedAt.UTC()
		out.UpdatedAt = &t
	}
	return out
}
