// Package review records one decision on an item's current artifact version.
//
// Approve moves the item to the next station on its current station's line
// and sets it in progress, or sets it done on the last station of that line.
// Requesting changes keeps the station and sets changes_requested. Sending
// back moves the item to an earlier station on the same line, sets
// changes_requested, and outdates current artifacts on later stations of
// that line. The item can be reviewed only while it is awaiting review at a
// station that has a current artifact version. Approve also requires every
// question at that station to be answered, and is rejected when the station
// inspector blocks approval and the current version has a major finding.
package review

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/Izmno/assemble/pkg/item"                         // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/stations" // pragma: allowlist secret
)

const (
	// DecisionApprove accepts the current version and moves the item on.
	DecisionApprove = "approve"
	// DecisionRequestChanges keeps the item at the station for another version.
	DecisionRequestChanges = "request_changes"
	// DecisionSendBack returns the item to an earlier station on the line.
	DecisionSendBack = "send_back"
	// MaxComment is the most characters in a comment, counted in Unicode code points.
	MaxComment = 2000
)

const (
	statusAwaitingReview   = "awaiting_review"
	statusInProgress       = "in_progress"
	statusChangesRequested = "changes_requested"
	statusDone             = "done"
	decisionApproved       = "approved"
	decisionSentBack       = "sent_back"
	sendBackAnyEarlier     = "any_earlier"
	sendBackPreviousOnly   = "previous_only"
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

// ErrInspectionBlocking means a major finding on the current version blocks approval.
var ErrInspectionBlocking = errors.New("a major inspection finding blocks approval")

// ErrSendBackNotAllowed means this station's rule rejects the chosen target.
var ErrSendBackNotAllowed = errors.New("this station does not allow sending back to that station")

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
	Revision                       int
	Number                         int64
	Project                        *items.ProjectRef
}

// State is an item row seen under the decision lock.
type State struct {
	ID, Status                                         string
	StationID                                          *string
	CurrentVersion, OpenQuestions, BlockingInspections int
}

// Plan is the decision row, the comment posted on MessageStationID,
// the stations whose current artifacts to outdate, and the station and
// status to store on the item.
type Plan struct {
	ID, ItemID, StationID, Decision, UserID    string
	MessageID, Body, NextStationID, NextStatus string
	MessageStationID                           string
	Comment                                    *string
	TargetStationID                            *string
	Outdate                                    []string
	ArtifactVersion                            int
	At                                         time.Time
}

// Input is a review request after JSON decoding.
// TargetStationID is set only for send_back.
type Input struct {
	UserID          string
	Decision        string
	Comment         *string
	TargetStationID *string
}

// Store is the persistence used by Service.
// GetItem returns ErrItemNotFound when the item does not exist.
// Decide runs build inside a transaction that locks the item. An error
// from build is returned unchanged and nothing is stored.
type Store interface {
	GetItem(ctx context.Context, id string) (ItemRecord, error)
	Decide(ctx context.Context, itemID string, build func(State) (Plan, error)) (ItemRecord, error)
}

// Line is the assembly line. Stations returns the stations of every stored
// line. Line returns the first line's station ids, which Inbox placement
// still uses. SendBack returns the station's send-back rule. Inspector
// returns the station's inspector settings. stations.ErrNotFound means that
// station is not on the line.
type Line interface {
	Stations(ctx context.Context) ([]stations.Station, error)
	Line(ctx context.Context) ([]string, error)
	SendBack(ctx context.Context, stationID string) (string, error)
	Inspector(ctx context.Context, stationID string) (stations.Inspector, error)
}

// Service records review decisions.
type Service struct {
	store Store
	users items.Users
	line  Line
	now   func() time.Time
}

// New returns a service that reads the current time and mints UUIDs.
// line may be nil; approve and send_back then fail before a transaction.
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
// decider exists, the assembly line for an approval or a send-back, then the
// item's station and status under the row lock. An unknown item is
// ErrItemNotFound. An unknown decider is ErrUnknownUser. An item that cannot
// be reviewed is ErrNotReviewable. Approve with an unanswered question is
// ErrOpenQuestions. Approve blocked by a major finding is
// ErrInspectionBlocking. A send-back the station rule rejects is
// ErrSendBackNotAllowed. A bad field is *item.Invalid.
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
	line, rule, insp, err := s.assembly(ctx, norm.decision, rec.StationID)
	if err != nil {
		return items.Item{}, err
	}
	updated, err := s.store.Decide(ctx, itemID, func(state State) (Plan, error) {
		return s.plan(state, norm, line, rec.StationID, rule, insp)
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

// assembly reads the line before the item lock. Approve also reads the
// pre-read station's inspector settings. SendBack runs only when that
// station is on the line. A nil client or a stations error other than
// stations.ErrNotFound is returned to the caller. ErrNotFound leaves the
// inspector off, and for send-back drops the station from the snapshot so
// the locked check treats it as off the line.
func (s *Service) assembly(ctx context.Context, decision string, station *string) ([]stations.Station, string, stations.Inspector, error) {
	if decision != DecisionApprove && decision != DecisionSendBack {
		return nil, "", stations.Inspector{}, nil
	}
	if s.line == nil {
		return nil, "", stations.Inspector{}, errors.New("stations line is not configured")
	}
	all, err := s.line.Stations(ctx)
	if err != nil {
		return nil, "", stations.Inspector{}, err
	}
	if decision == DecisionApprove {
		insp, err := s.inspectorOf(ctx, station)
		if err != nil {
			return nil, "", stations.Inspector{}, err
		}
		return all, "", insp, nil
	}
	if station == nil || stationIndex(idsOf(lineOf(all, *station)), *station) < 0 {
		return all, "", stations.Inspector{}, nil
	}
	rule, err := s.line.SendBack(ctx, *station)
	if errors.Is(err, stations.ErrNotFound) {
		return dropStation(all, *station), "", stations.Inspector{}, nil
	}
	if err != nil {
		return nil, "", stations.Inspector{}, err
	}
	return all, rule, stations.Inspector{}, nil
}

func (s *Service) inspectorOf(ctx context.Context, station *string) (stations.Inspector, error) {
	if station == nil {
		return stations.Inspector{}, nil
	}
	cfg, err := s.line.Inspector(ctx, *station)
	if errors.Is(err, stations.ErrNotFound) {
		return stations.Inspector{}, nil
	}
	return cfg, err
}

type normalized struct {
	userID   string
	decision string
	comment  *string
	target   *string
}

func normalize(in Input) (normalized, error) {
	if in.UserID == "" {
		return normalized{}, &item.Invalid{Message: "user is required"}
	}
	switch in.Decision {
	case DecisionApprove, DecisionRequestChanges, DecisionSendBack:
	default:
		return normalized{}, &item.Invalid{Message: "decision must be approve, request_changes or send_back"}
	}
	target, err := targetOf(in.Decision, in.TargetStationID)
	if err != nil {
		return normalized{}, err
	}
	comment, err := commentOf(in.Comment)
	if err != nil {
		return normalized{}, err
	}
	if comment == nil && (in.Decision == DecisionRequestChanges || in.Decision == DecisionSendBack) {
		return normalized{}, &item.Invalid{Message: "comment is required"}
	}
	return normalized{userID: in.UserID, decision: in.Decision, comment: comment, target: target}, nil
}

func targetOf(decision string, raw *string) (*string, error) {
	if decision == DecisionSendBack {
		if raw == nil || *raw == "" {
			return nil, &item.Invalid{Message: "targetStationId is required for send_back"}
		}
		return raw, nil
	}
	if raw != nil {
		return nil, &item.Invalid{Message: "targetStationId is only allowed with send_back"}
	}
	return nil, nil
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

func (s *Service) plan(state State, norm normalized, all []stations.Station, prior *string, rule string, insp stations.Inspector) (Plan, error) {
	if state.StationID == nil || state.Status != statusAwaitingReview || state.CurrentVersion < 1 {
		return Plan{}, notReviewable("item is not awaiting review")
	}
	if norm.decision == DecisionSendBack && !sameID(state.StationID, prior) {
		return Plan{}, notReviewable("item is not awaiting review")
	}
	station := *state.StationID
	line := idsOf(lineOf(all, station))
	if norm.decision == DecisionSendBack {
		return s.sendBackPlan(state, norm, all, line, station, rule)
	}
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
		if insp.Enabled && insp.BlocksApproval && state.BlockingInspections > 0 {
			return Plan{}, ErrInspectionBlocking
		}
		stored = decisionApproved
		nextStatus = statusDone
		if idx+1 < len(line) {
			nextStation = line[idx+1]
			nextStatus = statusInProgress
		}
	}
	return s.finish(state, norm, station, stored, station, nextStation, nextStatus, nil, nil), nil
}

func (s *Service) sendBackPlan(state State, norm normalized, all []stations.Station, line []string, station, rule string) (Plan, error) {
	idx := stationIndex(line, station)
	if idx < 0 {
		return Plan{}, notReviewable("item is not at a station on the line")
	}
	target := *norm.target
	tidx := stationIndex(line, target)
	if tidx < 0 {
		if otherLine(all, station, target) {
			return Plan{}, ErrSendBackNotAllowed
		}
		return Plan{}, &item.Invalid{Message: "target must be an earlier station on the line"}
	}
	if tidx >= idx {
		return Plan{}, &item.Invalid{Message: "target must be an earlier station on the line"}
	}
	if !sendBackAllowed(rule, idx, tidx) {
		return Plan{}, ErrSendBackNotAllowed
	}
	outdate := append([]string{}, line[tidx+1:]...)
	return s.finish(state, norm, station, decisionSentBack, target, target, statusChangesRequested, norm.target, outdate), nil
}

func (s *Service) finish(state State, norm normalized, station, stored, messageStation, nextStation, nextStatus string, target *string, outdate []string) Plan {
	at := s.now().UTC().Truncate(time.Microsecond)
	return Plan{
		ID: uuid.NewString(), ItemID: state.ID, StationID: station, ArtifactVersion: state.CurrentVersion,
		Decision: stored, Comment: norm.comment, UserID: norm.userID, MessageID: uuid.NewString(),
		Body:             messageBody(norm.decision, station, state.CurrentVersion, norm.comment),
		MessageStationID: messageStation, TargetStationID: target, Outdate: outdate,
		NextStationID: nextStation, NextStatus: nextStatus, At: at,
	}
}

func sendBackAllowed(rule string, from, to int) bool {
	switch rule {
	case sendBackAnyEarlier:
		return to < from
	case sendBackPreviousOnly:
		return to == from-1
	default:
		return false
	}
}

func sameID(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func dropStation(all []stations.Station, id string) []stations.Station {
	out := make([]stations.Station, 0, len(all))
	for _, station := range all {
		if station.ID != id {
			out = append(out, station)
		}
	}
	return out
}

func lineOf(all []stations.Station, stationID string) []stations.Station {
	lineID, ok := lineIDOf(all, stationID)
	if !ok {
		return nil
	}
	out := make([]stations.Station, 0)
	for _, station := range all {
		if station.LineID == lineID {
			out = append(out, station)
		}
	}
	return out
}

func lineIDOf(all []stations.Station, stationID string) (string, bool) {
	for _, station := range all {
		if station.ID == stationID {
			return station.LineID, true
		}
	}
	return "", false
}

func idsOf(line []stations.Station) []string {
	ids := make([]string, len(line))
	for i, station := range line {
		ids[i] = station.ID
	}
	return ids
}

func otherLine(all []stations.Station, current, target string) bool {
	from, fromOK := lineIDOf(all, current)
	to, toOK := lineIDOf(all, target)
	return fromOK && toOK && from != to
}

func stationIndex(line []string, id string) int {
	for i, station := range line {
		if station == id {
			return i
		}
	}
	return -1
}

func messageBody(decision, station string, version int, comment *string) string {
	body := fmt.Sprintf("Requested changes on v%d.", version)
	switch decision {
	case DecisionApprove:
		body = fmt.Sprintf("Approved v%d.", version)
	case DecisionSendBack:
		body = fmt.Sprintf("Sent back from station %s after v%d.", station, version)
	}
	if comment != nil {
		body += "\n\n" + *comment
	}
	return body
}

func toItem(rec ItemRecord, name string) items.Item {
	return items.Item{
		ID: rec.ID, Number: rec.Number, Title: rec.Title, Description: rec.Description, Source: rec.Source,
		CreatedBy: name, CreatedAt: rec.CreatedAt, StationID: rec.StationID,
		Status: rec.Status, StatusChangedAt: rec.StatusChangedAt, Revision: rec.Revision,
		Project: rec.Project,
	}
}
