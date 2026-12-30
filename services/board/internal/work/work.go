// Package work lists the items waiting for a builder or one inspector.
package work

import (
	"context"
	"errors"
	"regexp"
	"sort"
	"strings"
	"time"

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
	msgProject    = "projectId must be a project id or none"
	msgAgentRole  = "agent is only allowed for inspector"
	// PDFWordsBudget is the total time GET /v1/work spends reading PDF words.
	PDFWordsBudget = 5 * time.Second
)

// ErrUnavailable means the stations service could not be reached to look up an agent.
var ErrUnavailable = errors.New("stations service is unavailable")

// Invalid is a parameter check the handler returns as 400.
type Invalid struct{ Message string }

func (e *Invalid) Error() string { return e.Message }

// Station is the station shown on a work entry.
type Station struct{ ID, Name, Artifact string }

// Instructions is the station text for the requested role.
type Instructions struct{ Guidelines, Role string }

// WorkerRef is the agent assigned to a station.
type WorkerRef struct {
	ID   string
	Name string
}

// Entry is one waiting item and the context that role needs.
type Entry struct {
	Item         items.Item
	Station      Station
	Instructions Instructions
	Current      *artifacts.Artifact
	Feedback     []messages.Message
	Worker       *WorkerRef
}

// Project is one project referenced by the returned work, with its current rules.
type Project struct {
	ID, Name, Rules string
}

// Listed is the waiting work and the distinct projects those items belong to.
type Listed struct {
	Work     []Entry
	Projects []Project
}

// Store reads waiting items, the current artifact, its inspections, and the conversation.
type Store interface {
	ListBuilder(ctx context.Context, stationID string) ([]items.Record, error)
	ListInbox(ctx context.Context) ([]items.Record, error)
	ListInspector(ctx context.Context, stationID string) ([]items.Record, error)
	Current(ctx context.Context, itemID, stationID string) (artifacts.Record, bool, error)
	Inspections(ctx context.Context, itemID, stationID string, version int) ([]artifacts.InspectionRecord, error)
	Messages(ctx context.Context, itemID, stationID string) ([]messages.Record, error)
	// InboxMessages returns the Inbox conversation, oldest first.
	// An Inbox item stays there until its first artifact is submitted, so its
	// open questions are not yet stored at the station the work list reports.
	InboxMessages(ctx context.Context, itemID string) ([]messages.Record, error)
	// RulesByProjectIDs returns saved rules for the given project ids.
	// A project with no saved rules is omitted; the caller treats that as "".
	RulesByProjectIDs(ctx context.Context, ids []string) (map[string]string, error)
}

// Stations reads every line's stations, the first line, one station's
// configuration, and stored agents. Line is the first line, used when an
// Inbox item has no project line. Stations returns stations of every stored line.
type Stations interface {
	Stations(ctx context.Context) ([]stations.Station, error)
	Line(ctx context.Context) ([]string, error)
	Config(ctx context.Context, id string) (stations.Config, error)
	Agents(ctx context.Context) ([]stations.Agent, error)
}

// Users resolves accounts user ids to display names. An unknown id is absent.
type Users interface {
	DisplayNames(ctx context.Context, ids []string) (map[string]string, error)
}

// Service lists waiting work. A nil stations client fails the list.
type Service struct {
	store     Store
	line      Stations
	users     Users
	docs      artifacts.Docs
	pdfBudget time.Duration
}

// New returns a work list. line may be nil when no stations client is configured.
func New(store Store, line Stations, users Users) *Service {
	return &Service{store: store, line: line, users: users, pdfBudget: PDFWordsBudget}
}

// SetDocs sets the artifacts client used to fill currentArtifact content.
// A nil client makes a referenced current version fail the list.
func (s *Service) SetDocs(docs artifacts.Docs) {
	s.docs = docs
}

type candidate struct {
	row     items.Record
	station stations.Station
	cfg     stations.Config
	art     *artifacts.Record
	insps   []artifacts.InspectionRecord
	fb      []messages.Record
	inbox   bool
}

// List returns waiting items. An empty stationID means every station. Parameter errors are *Invalid.
// A nil agent keeps the inspector list for that user. A non-nil agent is resolved
// for role inspector and rejected for role builder.
func (s *Service) List(ctx context.Context, role, stationID, userID string, projectID *string, agent *string) (Listed, error) {
	stationID, err := prepare(role, stationID, userID)
	if err != nil {
		return Listed{}, err
	}
	project, err := parseProject(projectID)
	if err != nil {
		return Listed{}, err
	}
	if s.line == nil {
		return Listed{}, errors.New("stations client is not configured")
	}
	agentID, err := s.agentFilter(ctx, role, agent)
	if err != nil {
		return Listed{}, err
	}
	picked, err := s.pick(ctx, role, stationID, userID, project, agentID)
	if err != nil {
		return Listed{}, err
	}
	if err := s.fillCurrent(ctx, picked); err != nil {
		return Listed{}, err
	}
	entries, err := s.assemble(ctx, role, picked)
	if err != nil {
		return Listed{}, err
	}
	projects, err := s.workProjects(ctx, entries)
	if err != nil {
		return Listed{}, err
	}
	return Listed{Work: entries, Projects: projects}, nil
}

// workProjects returns one entry per distinct project on the assembled work,
// with current rules, sorted by name ignoring case and then by id.
func (s *Service) workProjects(ctx context.Context, entries []Entry) ([]Project, error) {
	ids, names := distinctProjects(entries)
	out := make([]Project, 0, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rules, err := s.store.RulesByProjectIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		out = append(out, Project{ID: id, Name: names[id], Rules: rules[id]})
	}
	sort.Slice(out, func(i, j int) bool {
		ni, nj := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
		if ni != nj {
			return ni < nj
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func distinctProjects(entries []Entry) ([]string, map[string]string) {
	names := map[string]string{}
	ids := make([]string, 0)
	for _, entry := range entries {
		if entry.Item.Project == nil || entry.Item.Project.ID == "" {
			continue
		}
		id := entry.Item.Project.ID
		if _, seen := names[id]; seen {
			continue
		}
		names[id] = entry.Item.Project.Name
		ids = append(ids, id)
	}
	return ids, names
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

type projectFilter struct {
	set  bool
	none bool
	id   string
}

func parseProject(raw *string) (projectFilter, error) {
	if raw == nil {
		return projectFilter{}, nil
	}
	if *raw == "none" {
		return projectFilter{set: true, none: true}, nil
	}
	if canonicalUUID(*raw) {
		return projectFilter{set: true, id: strings.ToLower(*raw)}, nil
	}
	return projectFilter{}, &Invalid{Message: msgProject}
}

func keepProject(rows []items.Record, project projectFilter) []items.Record {
	if !project.set {
		return rows
	}
	out := make([]items.Record, 0, len(rows))
	for _, row := range rows {
		if matchProject(row, project) {
			out = append(out, row)
		}
	}
	return out
}

func matchProject(row items.Record, project projectFilter) bool {
	if project.none {
		return row.ProjectID == nil
	}
	return row.ProjectID != nil && strings.EqualFold(*row.ProjectID, project.id)
}

func (s *Service) agentFilter(ctx context.Context, role string, agent *string) (string, error) {
	if agent == nil {
		return "", nil
	}
	if role != RoleInspector {
		return "", &Invalid{Message: msgAgentRole}
	}
	return s.resolveAgent(ctx, *agent)
}

func (s *Service) resolveAgent(ctx context.Context, name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return "", &Invalid{Message: "agent name is empty"}
	}
	list, err := s.line.Agents(ctx)
	if err != nil {
		return "", ErrUnavailable
	}
	for _, agent := range list {
		if strings.EqualFold(agent.Name, trimmed) {
			return agent.ID, nil
		}
	}
	return "", &Invalid{Message: "unknown agent"}
}

func (s *Service) pick(ctx context.Context, role, stationID, userID string, project projectFilter, agentID string) ([]candidate, error) {
	line, err := s.line.Stations(ctx)
	if err != nil {
		return nil, err
	}
	known := make(map[string]stations.Station, len(line))
	for _, st := range line {
		known[st.ID] = st
	}
	firstIDs, err := s.line.Line(ctx)
	if err != nil {
		return nil, err
	}
	rows, inboxIDs, err := s.waiting(ctx, role, stationID, firstIDs, line, project)
	if err != nil {
		return nil, err
	}
	cfgs := map[string]stations.Config{}
	out := make([]candidate, 0)
	for _, row := range rows {
		if len(out) == maxWork {
			break
		}
		if row.StationID == nil {
			continue
		}
		st, ok := known[*row.StationID]
		if !ok {
			continue
		}
		cfg, ok := cfgs[*row.StationID]
		if !ok {
			cfg, err = s.line.Config(ctx, *row.StationID)
			if err != nil {
				return nil, err
			}
			cfgs[*row.StationID] = cfg
		}
		if role == RoleInspector && !cfg.InspectorEnabled {
			continue
		}
		art, found, err := s.store.Current(ctx, row.ID, *row.StationID)
		if err != nil {
			return nil, err
		}
		var insps []artifacts.InspectionRecord
		if found {
			insps, err = s.store.Inspections(ctx, row.ID, *row.StationID, art.Version)
			if err != nil {
				return nil, err
			}
		}
		if role == RoleInspector && (!found || inspected(insps, userID, agentID)) {
			continue
		}
		_, fromInbox := inboxIDs[row.ID]
		got := candidate{row: row, station: st, cfg: cfg, insps: insps, inbox: fromInbox}
		if found {
			got.art = &art
		}
		out = append(out, got)
	}
	return out, nil
}

func (s *Service) waiting(ctx context.Context, role, stationID string, firstIDs []string, all []stations.Station, project projectFilter) ([]items.Record, map[string]struct{}, error) {
	var rows []items.Record
	var err error
	if role == RoleBuilder {
		rows, err = s.store.ListBuilder(ctx, stationID)
	} else {
		rows, err = s.store.ListInspector(ctx, stationID)
	}
	if err != nil {
		return nil, nil, err
	}
	rows = keepProject(rows, project)
	if role != RoleBuilder {
		return rows, nil, nil
	}
	inbox, err := s.store.ListInbox(ctx)
	if err != nil || len(inbox) == 0 {
		return rows, nil, err
	}
	inbox = keepProject(inbox, project)
	if len(inbox) == 0 {
		return rows, nil, nil
	}
	starts := inboxStarts(inbox, all, firstIDs, stationID)
	if len(starts) == 0 {
		return rows, nil, nil
	}
	placed, ids := placeInbox(rows, inbox, starts)
	return placed, ids, nil
}

func inboxStarts(inbox []items.Record, all []stations.Station, firstIDs []string, stationID string) map[string]string {
	out := make(map[string]string, len(inbox))
	for _, row := range inbox {
		id, ok := stations.StartStation(all, firstIDs, row.ProjectLineID)
		if !ok {
			continue
		}
		if stationID != "" && !strings.EqualFold(stationID, id) {
			continue
		}
		out[row.ID] = id
	}
	return out
}

// placeInbox reports Inbox items at their start station, after that station's
// own items. The returned set is those Inbox item ids. Their station is
// rewritten for the list, and the conversation is still the Inbox until the
// first artifact lands. A start station with no own items in the list puts
// those Inbox items first, matching the earlier first-line placement.
func placeInbox(rows, inbox []items.Record, starts map[string]string) ([]items.Record, map[string]struct{}) {
	groups := map[string][]items.Record{}
	order := make([]string, 0)
	ids := make(map[string]struct{}, len(starts))
	for _, row := range inbox {
		start, ok := starts[row.ID]
		if !ok {
			continue
		}
		ids[row.ID] = struct{}{}
		if _, seen := groups[start]; !seen {
			order = append(order, start)
		}
		placed := row
		placed.StationID = new(string)
		*placed.StationID = start
		groups[start] = append(groups[start], placed)
	}
	kept := make([]items.Record, 0, len(rows))
	last := map[string]int{}
	for _, row := range rows {
		if row.StationID == nil {
			continue
		}
		kept = append(kept, row)
		last[*row.StationID] = len(kept)
	}
	out := make([]items.Record, 0, len(kept)+len(ids))
	for _, start := range order {
		if last[start] == 0 {
			out = append(out, groups[start]...)
		}
	}
	for i, row := range kept {
		out = append(out, row)
		if row.StationID != nil && last[*row.StationID] == i+1 {
			out = append(out, groups[*row.StationID]...)
		}
	}
	return out, ids
}

func inspected(rows []artifacts.InspectionRecord, userID, agentID string) bool {
	for _, row := range rows {
		if row.UserID != userID {
			continue
		}
		if agentID == "" {
			return true
		}
		if row.AgentID != nil && *row.AgentID == agentID {
			return true
		}
	}
	return false
}

func (s *Service) assemble(ctx context.Context, role string, picked []candidate) ([]Entry, error) {
	var ids []string
	for i, c := range picked {
		ids = append(ids, c.row.UserID)
		if c.art != nil {
			ids = append(ids, c.art.UserID)
		}
		for _, ins := range c.insps {
			ids = append(ids, ins.UserID)
		}
		var msgs []messages.Record
		var err error
		if c.inbox {
			msgs, err = s.store.InboxMessages(ctx, c.row.ID)
		} else {
			msgs, err = s.store.Messages(ctx, c.row.ID, *c.row.StationID)
		}
		if err != nil {
			return nil, err
		}
		picked[i].fb = openFeedback(msgs, c.art)
		for _, msg := range picked[i].fb {
			ids = append(ids, msg.CreatedBy)
		}
	}
	names, err := s.users.DisplayNames(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(picked))
	for _, c := range picked {
		out = append(out, build(role, c, names))
	}
	return out, nil
}

func build(role string, c candidate, names map[string]string) Entry {
	text := c.cfg.BuilderInstructions
	if role == RoleInspector {
		text = c.cfg.InspectorInstructions
	}
	return Entry{
		Item:    items.Item{ID: c.row.ID, Number: c.row.Number, Title: c.row.Title, Description: c.row.Description, Source: c.row.Source, CreatedBy: names[c.row.UserID], CreatedAt: c.row.CreatedAt, StationID: c.row.StationID, Status: c.row.Status, StatusChangedAt: c.row.StatusChangedAt, Revision: c.row.Revision, Project: c.row.Project},
		Station: Station{ID: c.station.ID, Name: c.station.Name, Artifact: c.station.Artifact}, Instructions: Instructions{Guidelines: c.cfg.Guidelines, Role: text},
		Current: currentOf(c.art, c.insps, names), Feedback: messagesOf(c.fb, names),
		Worker: workerOf(role, c.station),
	}
}

func workerOf(role string, st stations.Station) *WorkerRef {
	if role != RoleBuilder || st.Worker == nil {
		return nil
	}
	return &WorkerRef{ID: st.Worker.ID, Name: st.Worker.Name}
}

func (s *Service) fillCurrent(ctx context.Context, picked []candidate) error {
	var spent time.Duration
	for i := range picked {
		if err := s.fillOne(ctx, &picked[i], &spent); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) fillOne(ctx context.Context, picked *candidate, spent *time.Duration) error {
	if picked.art == nil {
		return nil
	}
	if picked.art.ArtifactID == "" || picked.art.ArtifactVersion < 1 {
		return nil
	}
	if s.docs == nil {
		return artifacts.ErrStorageUnavailable
	}
	media := picked.art.MediaType
	if media == "" {
		media = artifacts.MediaTypeMarkdown
	}
	if media != artifacts.MediaTypePDF {
		content, err := artifacts.ReadPlain(ctx, s.docs, *picked.art)
		if err != nil {
			return artifacts.ErrStorageUnavailable
		}
		picked.art.Content = content
		return nil
	}
	return s.fillPDF(ctx, picked, spent)
}

type pdfRead struct {
	content string
	err     error
}

func (s *Service) fillPDF(ctx context.Context, picked *candidate, spent *time.Duration) error {
	remain := s.pdfBudget - *spent
	if remain <= 0 {
		picked.art.Content = ""
		return nil
	}
	readCtx, cancel := context.WithTimeout(ctx, remain)
	defer cancel()
	start := time.Now()
	done := make(chan pdfRead, 1)
	rec := *picked.art
	go func() {
		content, err := artifacts.ReadPlain(readCtx, s.docs, rec)
		done <- pdfRead{content: content, err: err}
	}()
	select {
	case got := <-done:
		*spent += time.Since(start)
		return applyPDFRead(ctx, readCtx, picked, got)
	case <-readCtx.Done():
		*spent += time.Since(start)
		select {
		case got := <-done:
			return applyPDFRead(ctx, readCtx, picked, got)
		default:
			if ctx.Err() != nil {
				return artifacts.ErrStorageUnavailable
			}
			picked.art.Content = ""
			return nil
		}
	}
}

func applyPDFRead(ctx, readCtx context.Context, picked *candidate, got pdfRead) error {
	if got.err != nil && (ctx.Err() != nil || readCtx.Err() == nil) {
		return artifacts.ErrStorageUnavailable
	}
	if got.err != nil {
		got.content = ""
	}
	picked.art.Content = got.content
	return nil
}

func currentOf(rec *artifacts.Record, insps []artifacts.InspectionRecord, names map[string]string) *artifacts.Artifact {
	if rec == nil || rec.ArtifactID == "" || rec.ArtifactVersion < 1 {
		return nil
	}
	rows := make([]artifacts.Inspection, 0, len(insps))
	for _, ins := range insps {
		if ins.Findings == nil {
			ins.Findings = []artifacts.Finding{}
		}
		rows = append(rows, artifacts.Inspection{By: names[ins.UserID], UserID: ins.UserID, Kind: ins.Kind, Verdict: ins.Verdict, Findings: ins.Findings, Summary: ins.Summary, At: ins.At, Agent: inspectionAgentOf(ins)})
	}
	art := artifacts.Artifact{Version: rec.Version, StationID: rec.StationID, Type: rec.Type, Status: rec.Status, Content: rec.Content, Note: rec.Note, CreatedBy: names[rec.UserID], CreatedAt: rec.CreatedAt, Inspections: rows}
	if rec.AgentID != nil && *rec.AgentID != "" && rec.AgentName != nil {
		art.Agent = &artifacts.Agent{ID: *rec.AgentID, Name: *rec.AgentName}
	}
	return &art
}

func inspectionAgentOf(ins artifacts.InspectionRecord) *artifacts.Agent {
	if ins.AgentID == nil || *ins.AgentID == "" || ins.AgentName == nil {
		return nil
	}
	return &artifacts.Agent{ID: *ins.AgentID, Name: *ins.AgentName}
}

func messagesOf(recs []messages.Record, names map[string]string) []messages.Message {
	out := make([]messages.Message, 0, len(recs))
	for _, rec := range recs {
		out = append(out, messages.Message{ID: rec.ID, ItemID: rec.ItemID, StationID: rec.StationID, Kind: rec.Kind, Role: rec.Role, CreatedBy: rec.CreatedBy, Author: names[rec.CreatedBy], Body: rec.Body, ReplyTo: rec.ReplyTo, Resolved: rec.HasReply, CreatedAt: rec.CreatedAt})
	}
	return out
}

func openFeedback(msgs []messages.Record, art *artifacts.Record) []messages.Record {
	out := make([]messages.Record, 0)
	for _, msg := range msgs {
		question := msg.Kind == messages.KindQuestion && !msg.HasReply
		comment := msg.Kind == messages.KindComment && (art == nil || !msg.CreatedAt.Before(art.CreatedAt))
		if question || comment {
			out = append(out, msg)
		}
	}
	if len(out) > maxFeedback {
		return out[len(out)-maxFeedback:]
	}
	return out
}

var uuidPattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func canonicalUUID(s string) bool { return uuidPattern.MatchString(s) }
