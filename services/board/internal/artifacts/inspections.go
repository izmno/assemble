package artifacts

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/Izmno/assemble/pkg/item"                         // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/stations" // pragma: allowlist secret
)

const (
	// KindHuman is an inspection recorded by a person.
	KindHuman = "human"
	// KindAgent is an inspection recorded by an agent.
	KindAgent = "agent"
	// VerdictPass accepts the version. It cannot include a major finding.
	VerdictPass = "pass"
	// VerdictFindings records one or more findings on the version.
	VerdictFindings = "findings"
	// SeverityMinor is a finding that does not block approval.
	SeverityMinor = "minor"
	// SeverityMajor is a finding that can block approval.
	SeverityMajor = "major"
)

const (
	maxFindings     = 50
	maxFindingRunes = 2000
	maxSummaryRunes = 2000
	maxBodyRunes    = 10000
)

// ErrNotInspectable means the item cannot take an inspection. The text is
// "item is not open for inspection" or "only the current version can be inspected".
var ErrNotInspectable = errors.New("item is not open for inspection")

// inspectError is ErrNotInspectable with its own message.
type inspectError struct{ msg string }

func (e *inspectError) Error() string { return e.msg }

func (e *inspectError) Is(target error) bool { return target == ErrNotInspectable }

func notInspectable(msg string) error {
	if msg == ErrNotInspectable.Error() {
		return ErrNotInspectable
	}
	return &inspectError{msg: msg}
}

// Finding is one line of an inspection, kept in the order it was recorded.
type Finding struct {
	Text     string `json:"text"`
	Severity string `json:"severity"`
}

// Inspection is one active inspection with the inspector's display name.
// By is empty when the name is unknown. Findings is empty when there are none.
// Agent is nil when the inspection was recorded without an agent.
type Inspection struct {
	By, UserID, Kind, Verdict string
	Findings                  []Finding
	Summary                   *string
	At                        time.Time
	Agent                     *Agent
}

// InspectionRecord is a stored inspection. UserID is the accounts user id.
// AgentID and AgentName are nil when the inspection has no agent.
type InspectionRecord struct {
	UserID    string
	Kind      string
	Verdict   string
	Findings  []Finding
	Summary   *string
	At        time.Time
	AgentID   *string
	AgentName *string
}

// InspectionInput is a record request after JSON decoding.
// A nil Findings slice means the field was omitted or null.
// Agent is the optional agent name. Nil means no agent.
type InspectionInput struct {
	UserID   string
	Kind     string
	Verdict  string
	Findings []Finding
	Summary  *string
	Agent    *string
}

// Locked is the item row under the inspection lock.
// Artifact is nil when that version is not at the current station.
type Locked struct {
	ID, Status string
	StationID  *string
	Artifact   *Record
}

// Plan is one inspection and the conversation line stored with it.
// NextStatus is empty when the item status should stay as it is.
// AgentID and AgentName are nil when the inspection has no agent.
type Plan struct {
	ID, ItemID, StationID, UserID, Kind, Verdict, MessageID, Body, NextStatus string
	Version                                                                   int
	Findings                                                                  []Finding
	Major                                                                     int
	Summary                                                                   *string
	At                                                                        time.Time
	AgentID, AgentName                                                        *string
}

// Inspect records one inspection of the version at the item's current station.
// Field checks run before any lookup. An unknown item is ErrItemNotFound.
// An unknown user is ErrUnknownUser. A missing version is ErrNotFound.
// An item that cannot be inspected is ErrNotInspectable. A legacy current
// version without a reference is ErrNotFound and stores nothing. A bad field
// is *item.Invalid. After the row is stored, a failure to read display names
// is logged and the names in the result are empty. Content is the raw bytes
// of the pinned artifacts version.
func (s *Service) Inspect(ctx context.Context, itemID string, version int, in InspectionInput) (Artifact, error) {
	if version < 1 || version > maxVersion {
		return Artifact{}, &item.Invalid{Message: "version must be a positive integer"}
	}
	norm, err := normalizeInspection(in)
	if err != nil {
		return Artifact{}, err
	}
	if err := s.ensureItem(ctx, itemID); err != nil {
		return Artifact{}, err
	}
	if _, err := s.knownUser(ctx, norm.userID); err != nil {
		return Artifact{}, err
	}
	resolved, err := s.resolveAgent(ctx, in.Agent)
	if err != nil {
		return Artifact{}, err
	}
	norm.agent = resolved
	rec, rows, err := s.store.Inspect(ctx, itemID, version, func(locked Locked) (Plan, error) {
		return s.inspectionPlan(locked, norm)
	})
	if err != nil {
		return Artifact{}, err
	}
	art, err := s.present(ctx, rec, rows, true)
	if err != nil {
		return Artifact{}, err
	}
	return s.withPlain(ctx, art, rec)
}

func (s *Service) knownUser(ctx context.Context, id string) (string, error) {
	names, err := s.users.DisplayNames(ctx, []string{id})
	if err != nil {
		return "", err
	}
	name, ok := names[id]
	if !ok {
		return "", ErrUnknownUser
	}
	return name, nil
}

func (s *Service) nextStatus(ctx context.Context, stationID *string) (string, error) {
	if stationID == nil || s.stations == nil {
		return statusAwaitingReview, nil
	}
	cfg, err := s.stations.Inspector(ctx, *stationID)
	if errors.Is(err, stations.ErrNotFound) {
		return statusAwaitingReview, nil
	}
	if err != nil {
		return "", err
	}
	if cfg.Enabled {
		return StatusInspecting, nil
	}
	return statusAwaitingReview, nil
}

func (s *Service) inspectionPlan(locked Locked, norm inspectionNorm) (Plan, error) {
	if locked.StationID == nil || (locked.Status != StatusInspecting && locked.Status != statusAwaitingReview) {
		return Plan{}, notInspectable(ErrNotInspectable.Error())
	}
	if locked.Artifact == nil {
		return Plan{}, ErrNotFound
	}
	if locked.Artifact.Status != StatusCurrent {
		return Plan{}, notInspectable("only the current version can be inspected")
	}
	at := s.now().UTC().Truncate(time.Microsecond)
	plan := Plan{
		ID: uuid.NewString(), ItemID: locked.ID, StationID: *locked.StationID,
		Version: locked.Artifact.Version, UserID: norm.userID, Kind: norm.kind, Verdict: norm.verdict,
		Findings: norm.findings, Major: majorCount(norm.findings), Summary: norm.summary, At: at,
		MessageID: uuid.NewString(),
		Body:      inspectionBody(locked.Artifact.Version, norm.kind, norm.verdict, norm.summary, norm.findings),
	}
	if norm.agent != nil {
		id, name := norm.agent.ID, norm.agent.Name
		plan.AgentID, plan.AgentName = &id, &name
	}
	if locked.Status == StatusInspecting {
		plan.NextStatus = statusAwaitingReview
	}
	return plan, nil
}

type inspectionNorm struct {
	userID   string
	kind     string
	verdict  string
	findings []Finding
	summary  *string
	agent    *Agent
}

func normalizeInspection(in InspectionInput) (inspectionNorm, error) {
	if in.UserID == "" {
		return inspectionNorm{}, &item.Invalid{Message: "user is required"}
	}
	if in.Kind != KindHuman && in.Kind != KindAgent {
		return inspectionNorm{}, &item.Invalid{Message: "kind must be human or agent"}
	}
	if in.Kind == KindHuman && in.Agent != nil {
		return inspectionNorm{}, &item.Invalid{Message: "agent is only allowed when kind is agent"}
	}
	if in.Verdict != VerdictPass && in.Verdict != VerdictFindings {
		return inspectionNorm{}, &item.Invalid{Message: "verdict must be pass or findings"}
	}
	findings, err := findingsOf(in.Findings)
	if err != nil {
		return inspectionNorm{}, err
	}
	if in.Verdict == VerdictFindings && len(findings) == 0 {
		return inspectionNorm{}, &item.Invalid{Message: "a findings verdict needs at least one finding"}
	}
	if in.Verdict == VerdictPass && majorCount(findings) > 0 {
		return inspectionNorm{}, &item.Invalid{Message: "a pass cannot have a major finding"}
	}
	summary, err := summaryOf(in.Summary)
	if err != nil {
		return inspectionNorm{}, err
	}
	return inspectionNorm{userID: in.UserID, kind: in.Kind, verdict: in.Verdict, findings: findings, summary: summary}, nil
}

func findingsOf(in []Finding) ([]Finding, error) {
	if len(in) > maxFindings {
		return nil, &item.Invalid{Message: "findings must have at most 50 entries"}
	}
	out := make([]Finding, 0, len(in))
	for _, finding := range in {
		text := strings.TrimSpace(finding.Text)
		if text == "" {
			return nil, &item.Invalid{Message: "finding text is required"}
		}
		if utf8.RuneCountInString(text) > maxFindingRunes {
			return nil, &item.Invalid{Message: "finding text must be at most 2000 characters"}
		}
		if finding.Severity != SeverityMinor && finding.Severity != SeverityMajor {
			return nil, &item.Invalid{Message: "severity must be minor or major"}
		}
		out = append(out, Finding{Text: text, Severity: finding.Severity})
	}
	return out, nil
}

func summaryOf(raw *string) (*string, error) {
	if raw == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		return nil, nil
	}
	if utf8.RuneCountInString(trimmed) > maxSummaryRunes {
		return nil, &item.Invalid{Message: "summary must be at most 2000 characters"}
	}
	return &trimmed, nil
}

func majorCount(findings []Finding) int {
	n := 0
	for _, finding := range findings {
		if finding.Severity == SeverityMajor {
			n++
		}
	}
	return n
}

func inspectionBody(version int, kind, verdict string, summary *string, findings []Finding) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Inspection of v%d (%s): %s.", version, kind, verdict)
	if summary != nil {
		b.WriteString("\n\n")
		b.WriteString(*summary)
	}
	if len(findings) > 0 {
		b.WriteString("\n\n")
		for i, finding := range findings {
			if i > 0 {
				b.WriteByte('\n')
			}
			b.WriteString("- ")
			b.WriteString(finding.Severity)
			b.WriteString(": ")
			b.WriteString(finding.Text)
		}
	}
	return cutBody(b.String())
}

func inspectionAgent(row InspectionRecord) *Agent {
	if row.AgentID == nil || *row.AgentID == "" || row.AgentName == nil {
		return nil
	}
	return &Agent{ID: *row.AgentID, Name: *row.AgentName}
}

func cutBody(body string) string {
	if utf8.RuneCountInString(body) <= maxBodyRunes {
		return body
	}
	const suffix = "…(truncated)"
	keep := maxBodyRunes - utf8.RuneCountInString(suffix)
	return string([]rune(body)[:keep]) + suffix
}

func (s *Service) present(ctx context.Context, rec Record, rows []InspectionRecord, degrade bool) (Artifact, error) {
	names, err := s.users.DisplayNames(ctx, nameIDs(rec.UserID, rows))
	if err != nil {
		if !degrade {
			return Artifact{}, err
		}
		slog.WarnContext(ctx, "inspection names", "err", err)
		names = map[string]string{}
	}
	art := toArtifact(rec, names[rec.UserID])
	art.Inspections = inspectionsOf(rows, names)
	return art, nil
}

func nameIDs(creator string, rows []InspectionRecord) []string {
	ids := make([]string, 0, 1+len(rows))
	seen := make(map[string]struct{}, 1+len(rows))
	add := func(id string) {
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	add(creator)
	for _, row := range rows {
		add(row.UserID)
	}
	return ids
}

func inspectionsOf(rows []InspectionRecord, names map[string]string) []Inspection {
	out := make([]Inspection, 0, len(rows))
	for _, row := range rows {
		findings := row.Findings
		if findings == nil {
			findings = []Finding{}
		}
		out = append(out, Inspection{
			By: names[row.UserID], UserID: row.UserID, Kind: row.Kind, Verdict: row.Verdict,
			Findings: findings, Summary: row.Summary, At: row.At, Agent: inspectionAgent(row),
		})
	}
	return out
}
