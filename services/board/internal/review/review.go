// Package review records one decision on an item's current artifact version.
//
// Approve moves the item to the next station and sets it in progress, or
// sets it done on the last station. Requesting changes keeps the station
// and sets changes_requested. The item can be reviewed only while it is
// awaiting review at a station that has a current artifact version. Approve
// also requires every question at that station to be answered.
package review

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/Izmno/assemble/pkg/item"                      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items" // pragma: allowlist secret
)

const (
	// DecisionApprove accepts the current version and moves the item on.
	DecisionApprove = "approve"
	// DecisionRequestChanges keeps the item at the station for another version.
	DecisionRequestChanges = "request_changes"
	// MaxComment is the most characters in a comment, counted in Unicode code points.
	MaxComment = 2000
)

const (
	statusAwaitingReview   = "awaiting_review"
	statusInProgress       = "in_progress"
	statusChangesRequested = "changes_requested"
	statusDone             = "done"
	decisionApproved       = "approved"
)

// ErrItemNotFound means the item does not exist.
var ErrItemNotFound = errors.New("item not found")

// ErrUnknownUser means accounts has no user with the decider's id.
var ErrUnknownUser = errors.New("unknown user")

// ErrNotReviewable means the item cannot take a decision. The text is
// "item is not awaiting review" or "item is not at a station on the line".
var ErrNotReviewable = errors.New("item is not awaiting review")

// ErrOpenQuestions means a question at the station under review has no answer.
var ErrOpenQuestions = errors.New("a question at this station is unanswered")

// stationError is ErrNotReviewable with its own message.
type stationError struct{ msg string }

func (e *stationError) Error() string { return e.msg }

func (e *stationError) Is(target error) bool { return target == ErrNotReviewable }

func notReviewable(msg string) error {
	if msg == ErrNotReviewable.Error() {
		return ErrNotReviewable
	}
	return &stationError{msg: msg}
}

// ItemRecord is a stored item. UserID is the creator's accounts user id.
// StationID is nil while the item is in the Inbox.
type ItemRecord struct {
	ID, Title, UserID, Status      string
	Description, Source, StationID *string
	CreatedAt, StatusChangedAt     time.Time
}

// State is an item row seen under the decision lock.
type State struct {
	ID, Status                    string
	StationID                     *string
	CurrentVersion, OpenQuestions int
}

// Plan is the decision row, the comment posted on the station under review,
// and the station and status to store on the item.
type Plan struct {
	ID, ItemID, StationID, Decision, UserID    string
	MessageID, Body, NextStationID, NextStatus string
	Comment                                    *string
	ArtifactVersion                            int
	At                                         time.Time
}

// Input is a review request after JSON decoding.
type Input struct {
	UserID   string
	Decision string
	Comment  *string
}

// Store is the persistence used by Service.
// GetItem returns ErrItemNotFound when the item does not exist.
// Decide runs build inside a transaction that locks the item. An error
// from build is returned unchanged and nothing is stored.
type Store interface {
	GetItem(ctx context.Context, id string) (ItemRecord, error)
	Decide(ctx context.Context, itemID string, build func(State) (Plan, error)) (ItemRecord, error)
}

// Line is the assembly line. Line returns station ids in position order.
type Line interface {
	Line(ctx context.Context) ([]string, error)
}

// Service records review decisions.
type Service struct {
	store Store
	users items.Users
	line  Line
	now   func() time.Time
}

// New returns a service that reads the current time and mints UUIDs.
// line may be nil; approve then fails before it opens a transaction.
func New(store Store, users items.Users, line Line) *Service {
	return &Service{
		store: store,
		users: users,
		line:  line,
		now:   func() time.Time { return time.Now().UTC() },
	}
}

// SetClock overrides the clock used for the decision and the status change.
// Tests use it to pin time.
func (s *Service) SetClock(now func() time.Time) {
	if now != nil {
		s.now = now
	}
}

// Decide stores one review decision and returns the item with the creator's
// current display name. Checks run in order: fields, the item exists, the
// decider exists, the assembly line for an approval, then the item's station
// and status under the row lock. An unknown item is ErrItemNotFound. An
// unknown decider is ErrUnknownUser. An item that cannot be reviewed is
// ErrNotReviewable. Approve with an unanswered question is ErrOpenQuestions.
// A bad field is *item.Invalid.
func (s *Service) Decide(ctx context.Context, itemID string, in Input) (items.Item, error) {
	norm, err := normalize(in)
	if err != nil {
		return items.Item{}, err
	}
	rec, err := s.store.GetItem(ctx, itemID)
	if err != nil {
		return items.Item{}, err
	}
	names, err := s.users.DisplayNames(ctx, lookupIDs(norm.userID, rec.UserID))
	if err != nil {
		return items.Item{}, err
	}
	if _, ok := names[norm.userID]; !ok {
		return items.Item{}, ErrUnknownUser
	}
	var line []string
	if norm.decision == DecisionApprove {
		if s.line == nil {
			return items.Item{}, errors.New("stations line is not configured")
		}
		line, err = s.line.Line(ctx)
		if err != nil {
			return items.Item{}, err
		}
	}
	updated, err := s.store.Decide(ctx, itemID, func(state State) (Plan, error) {
		return s.plan(state, norm, line)
	})
	if err != nil {
		return items.Item{}, err
	}
	return toItem(updated, names[rec.UserID]), nil
}

func lookupIDs(decider, creator string) []string {
	if decider == creator {
		return []string{decider}
	}
	return []string{decider, creator}
}

type normalized struct {
	userID   string
	decision string
	comment  *string
}

func normalize(in Input) (normalized, error) {
	if in.UserID == "" {
		return normalized{}, &item.Invalid{Message: "user is required"}
	}
	if in.Decision != DecisionApprove && in.Decision != DecisionRequestChanges {
		return normalized{}, &item.Invalid{Message: "decision must be approve or request_changes"}
	}
	comment, err := commentOf(in.Comment)
	if err != nil {
		return normalized{}, err
	}
	if in.Decision == DecisionRequestChanges && comment == nil {
		return normalized{}, &item.Invalid{Message: "comment is required"}
	}
	return normalized{userID: in.UserID, decision: in.Decision, comment: comment}, nil
}

func commentOf(raw *string) (*string, error) {
	if raw == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		return nil, nil
	}
	if utf8.RuneCountInString(trimmed) > MaxComment {
		return nil, &item.Invalid{Message: "comment must be at most 2000 characters"}
	}
	return &trimmed, nil
}

func (s *Service) plan(state State, norm normalized, line []string) (Plan, error) {
	if state.StationID == nil || state.Status != statusAwaitingReview || state.CurrentVersion < 1 {
		return Plan{}, notReviewable("item is not awaiting review")
	}
	station := *state.StationID
	nextStation, nextStatus := station, statusChangesRequested
	stored := statusChangesRequested
	if norm.decision == DecisionApprove {
		idx := stationIndex(line, station)
		if idx < 0 {
			return Plan{}, notReviewable("item is not at a station on the line")
		}
		if state.OpenQuestions != 0 {
			return Plan{}, ErrOpenQuestions
		}
		stored = decisionApproved
		nextStatus = statusDone
		if idx+1 < len(line) {
			nextStation = line[idx+1]
			nextStatus = statusInProgress
		}
	}
	at := s.now().UTC().Truncate(time.Microsecond)
	return Plan{
		ID: uuid.NewString(), ItemID: state.ID, StationID: station, ArtifactVersion: state.CurrentVersion,
		Decision: stored, Comment: norm.comment, UserID: norm.userID, MessageID: uuid.NewString(),
		Body:          messageBody(norm.decision, state.CurrentVersion, norm.comment),
		NextStationID: nextStation, NextStatus: nextStatus, At: at,
	}, nil
}

func stationIndex(line []string, id string) int {
	for i, station := range line {
		if station == id {
			return i
		}
	}
	return -1
}

func messageBody(decision string, version int, comment *string) string {
	body := fmt.Sprintf("Requested changes on v%d.", version)
	if decision == DecisionApprove {
		body = fmt.Sprintf("Approved v%d.", version)
	}
	if comment != nil {
		body += "\n\n" + *comment
	}
	return body
}

func toItem(rec ItemRecord, name string) items.Item {
	return items.Item{
		ID: rec.ID, Title: rec.Title, Description: rec.Description, Source: rec.Source,
		CreatedBy: name, CreatedAt: rec.CreatedAt, StationID: rec.StationID,
		Status: rec.Status, StatusChangedAt: rec.StatusChangedAt,
	}
}
