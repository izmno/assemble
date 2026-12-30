// Package artifacts stores one version of an item's artifact per submission.
//
// A version belongs to the item's current station. Submitting a version
// supersedes the current version at that station. The item status becomes
// inspecting when that station's inspector is enabled, and awaiting_review
// otherwise. The item accepts a version while it is at a station and its
// status is in_progress or changes_requested. An Inbox item with status
// in_progress is accepted as well: version 1 is stored at the start station
// of the item's start line, and the item moves there.
package artifacts

import (
	"context"
	"errors"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/Izmno/assemble/pkg/item"                         // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/stations" // pragma: allowlist secret
)

const (
	// TypeText is the only artifact type the board stores.
	TypeText = "text"
	// StatusCurrent is the version the station holds now.
	StatusCurrent = "current"
	// StatusSuperseded is a version replaced by a newer one.
	StatusSuperseded = "superseded"
	// StatusOutdated is a current version left behind when work is sent back.
	StatusOutdated = "outdated"
	// StatusInspecting is the item status until the first inspection is recorded.
	StatusInspecting = "inspecting"
	// MaxContent is the most characters in content, counted in Unicode code points.
	MaxContent = 100000
	// MaxNote is the most characters in a note, counted in Unicode code points.
	MaxNote = 2000
	// MaxList is the most versions a list returns.
	MaxList = 500
	// MediaTypeMarkdown is the media type of a stored Markdown document.
	MediaTypeMarkdown = "text/markdown"
	// MediaTypeHTML is the media type of a stored HTML document.
	MediaTypeHTML = "text/html"
	// MediaTypePDF is the media type of a stored PDF document.
	MediaTypePDF = "application/pdf"
	// ShortenedMark is appended when stored-document text exceeds MaxContent.
	ShortenedMark = "[Shortened to 100,000 characters.]"
)

// maxVersion is the largest version number the board stores.
const maxVersion = 4294967295

const (
	statusInProgress       = "in_progress"
	statusChangesRequested = "changes_requested"
	statusAwaitingReview   = "awaiting_review"
)

// ErrItemNotFound means the item does not exist.
var ErrItemNotFound = errors.New("item not found")

// ErrNotFound means that version does not exist on the item at that station.
var ErrNotFound = errors.New("artifact not found")

// ErrUnknownUser means accounts has no user with that id.
var ErrUnknownUser = errors.New("unknown user")

// ErrNotAccepting means the item is not in a status that takes an artifact.
var ErrNotAccepting = errors.New("item is not accepting an artifact")

// ErrAlreadyClaimed means another user, or another named agent of the same
// user, holds the active claim for this role.
var ErrAlreadyClaimed = errors.New("item is claimed by someone else")

// ErrUnavailable means the stations service could not be reached.
var ErrUnavailable = errors.New("stations service is unavailable")

// ErrNoStations means the assembly line has no stations.
var ErrNoStations = errors.New("the line has no stations")

// ErrStorageUnavailable means the artifacts service could not store or return content.
var ErrStorageUnavailable = errors.New("artifact storage is unavailable")

// ErrDocumentMissing means the artifacts service has no such document version.
var ErrDocumentMissing = errors.New("stored document not found")

// ErrUnreadable means the artifacts service could not read the words of a PDF.
var ErrUnreadable = errors.New("pdf words cannot be read")

// Agent is the named agent a version was submitted as. Name is the name at submit time.
type Agent struct {
	ID, Name string
}

// Artifact is a stored version with the submitter's display name.
// CreatedBy is that name at submit time. Note is nil when the version has none.
// Agent is nil when the version was submitted without an agent.
// ArtifactID, ArtifactVersion, and MediaType name the stored document.
// They are empty on a legacy version that has no stored document reference.
type Artifact struct {
	Version         int
	StationID       string
	Type            string
	Status          string
	Content         string
	Note            *string
	CreatedBy       string
	CreatedAt       time.Time
	Inspections     []Inspection
	Agent           *Agent
	ArtifactID      string
	ArtifactVersion int
	MediaType       string
}

// Input is a create request after JSON decoding. A nil Type means the field
// was omitted and defaults to text. A non-nil Type must be exactly text.
// Agent is the optional agent name. Nil means no agent.
// ContentSet is true when the request included content. ArtifactID and
// ArtifactVersion name a stored document when content is omitted.
type Input struct {
	UserID          string
	Content         string
	ContentSet      bool
	ArtifactID      *string
	ArtifactVersion *int
	Type            *string
	Note            *string
	Agent           *string
}

// ItemState is an item row seen under the submit lock. StationID is nil in the Inbox.
type ItemState struct {
	ID        string
	StationID *string
	Status    string
}

// Record is a stored version. UserID is the accounts user id, not the display name.
type Record struct {
	ID              string
	ItemID          string
	StationID       string
	Version         int
	Type            string
	Status          string
	Content         string
	Note            *string
	UserID          string
	CreatedAt       time.Time
	ArtifactID      string
	ArtifactVersion int
	MediaType       string
	AgentID         *string
	AgentName       *string
}

// Submission is the station read before the submit lock and the status to store.
// Take is the start station when the item was in the Inbox. The store writes
// version 1 there, moves the item, and moves Inbox messages in that transaction.
type Submission struct {
	StationID *string
	Status    string
	Take      *string
}

// Store is the persistence used by Service.
// ItemExists is false when the item is missing.
// ItemStation reports whether the item exists and its current station.
// StationID is nil in the Inbox. A missing item is found false.
// List returns every station's versions, newest first, at most MaxList,
// without content. Rows that share CreatedAt are in reverse insertion order.
// Get returns one version, including content. A missing version is ErrNotFound.
// ListInspections returns the active inspections of one version, oldest first.
// Submit runs build inside a transaction that locks the item. The locked
// station must still be sub.StationID. latest is the highest version at the
// destination station (sub.Take when the item is in the Inbox, otherwise the
// item's station), or 0 when that station has no versions. The item status
// becomes sub.Status. When sub.Take is set and the item is still in the
// Inbox, the item and its Inbox messages move to that station. An error
// from build stores nothing.
// Inspect runs build inside a transaction that locks the item. An error
// from build is returned unchanged and nothing is stored.
type Store interface {
	ItemExists(ctx context.Context, id string) (bool, error)
	ItemStation(ctx context.Context, id string) (found bool, stationID *string, err error)
	List(ctx context.Context, itemID string) ([]Record, error)
	Get(ctx context.Context, itemID, stationID string, version int) (Record, error)
	ListInspections(ctx context.Context, itemID, stationID string, version int) ([]InspectionRecord, error)
	Submit(ctx context.Context, itemID string, sub Submission, build func(ItemState, int) (Record, error)) (Record, error)
	Inspect(ctx context.Context, itemID string, version int, build func(Locked) (Plan, error)) (Record, []InspectionRecord, error)
}

// inspectors is the stations client. A nil client means the inspector is off.
// Line returns the first line's station ids in position order. Stations
// returns every stored line. Callers must not store a typed nil
// *stations.Client in this interface.
type inspectors interface {
	Inspector(ctx context.Context, stationID string) (stations.Inspector, error)
	Line(ctx context.Context) ([]string, error)
	Stations(ctx context.Context) ([]stations.Station, error)
}

// projectLines reads the line stored on a project. A nil line means the first line.
type projectLines interface {
	LineIDs(ctx context.Context, projectIDs []string) (map[string]*string, error)
}

// itemProjects reads the project and project line of one item.
type itemProjects interface {
	ItemProject(ctx context.Context, itemID string) (projectID, lineID *string, err error)
}

// agents lists named agents stored by the stations service.
type agents interface {
	Agents(ctx context.Context) ([]stations.Agent, error)
}

// Docs stores Markdown in the artifacts service and reads a pinned version.
// StoreMarkdown returns the new artifact id. Raw returns the exact stored
// bytes. Version returns the media type of one stored version. OpenPlain
// streams the plain text of a Markdown, HTML, or PDF version: stored
// Markdown bytes, or the HTML or PDF /text extraction. A PDF whose words
// cannot be read is ErrUnreadable. None of these methods log content.
type Docs interface {
	StoreMarkdown(ctx context.Context, userID, content string) (id string, version int, err error)
	Raw(ctx context.Context, artifactID string, artifactVersion int) (string, error)
	Version(ctx context.Context, artifactID string, artifactVersion int) (mediaType string, err error)
	OpenPlain(ctx context.Context, artifactID string, artifactVersion int, mediaType string) (io.ReadCloser, error)
}

// Service submits artifact versions and reads them back.
type Service struct {
	store    Store
	users    items.Users
	stations inspectors
	agents   agents
	projects projectLines
	docs     Docs
	now      func() time.Time
}

// New returns a service that reads the current time and mints UUIDs.
func New(store Store, users items.Users) *Service {
	return &Service{
		store: store,
		users: users,
		now:   func() time.Time { return time.Now().UTC() },
	}
}

// SetClock overrides the clock used for createdAt. Tests use it to pin time.
func (s *Service) SetClock(now func() time.Time) {
	if now != nil {
		s.now = now
	}
}

// SetStations sets the stations client used to choose the status on submit.
// A nil client leaves the inspector off. Do not pass a typed nil.
// When line can list agents, named submissions resolve against that list.
func (s *Service) SetStations(line inspectors) {
	s.stations = line
	if named, ok := line.(agents); ok {
		s.agents = named
	}
}

// SetDocs sets the artifacts service client used on submit. A nil client
// makes Create return ErrStorageUnavailable after the unlocked checks.
func (s *Service) SetDocs(docs Docs) {
	s.docs = docs
}

// SetProjectLines sets the project-line lookup used when an Inbox item is
// submitted. A nil value leaves Inbox submits on the first line.
func (s *Service) SetProjectLines(lines projectLines) {
	s.projects = lines
}

// Create stores the next artifact version. Checks run in order: fields, the
// item exists, the user exists, then the item's station and status under the
// row lock. An unknown item is ErrItemNotFound. An unknown user is
// ErrUnknownUser. An item that is not accepting a version is ErrNotAccepting.
// An Inbox item whose start line has no stations is ErrNoStations. A bad field is *item.Invalid.
func (s *Service) Create(ctx context.Context, itemID string, in Input) (Artifact, error) {
	norm, err := normalize(in)
	if err != nil {
		return Artifact{}, err
	}
	found, stationID, err := s.store.ItemStation(ctx, itemID)
	if err != nil {
		return Artifact{}, err
	}
	if !found {
		return Artifact{}, ErrItemNotFound
	}
	name, err := s.knownUser(ctx, norm.userID)
	if err != nil {
		return Artifact{}, err
	}
	resolved, err := s.resolveAgent(ctx, in.Agent)
	if err != nil {
		return Artifact{}, err
	}
	norm.agent = resolved
	place := stationID
	var take *string
	if stationID == nil {
		first, err := s.startStation(ctx, itemID)
		if err != nil {
			return Artifact{}, err
		}
		place = &first
		take = place
	}
	status, err := s.nextStatus(ctx, place)
	if err != nil {
		return Artifact{}, err
	}
	artifactID, artifactVersion, err := s.pinDocument(ctx, &norm)
	if err != nil {
		return Artifact{}, err
	}
	rec, err := s.store.Submit(ctx, itemID, Submission{StationID: stationID, Status: status, Take: take}, func(state ItemState, latest int) (Record, error) {
		if take != nil {
			if state.StationID != nil || state.Status != statusInProgress {
				return Record{}, ErrNotAccepting
			}
			return s.version(state, *take, latest+1, norm, artifactID, artifactVersion), nil
		}
		if !accepting(state) {
			return Record{}, ErrNotAccepting
		}
		return s.version(state, *state.StationID, latest+1, norm, artifactID, artifactVersion), nil
	})
	if err != nil {
		return Artifact{}, err
	}
	return toArtifact(rec, name), nil
}

// List returns versions from every station of the item, newest first, at
// most MaxList. Content is empty. An unknown item is ErrItemNotFound.
// CreatedBy is the submitter's display name, or empty when accounts no
// longer knows the user. An item with no versions does not call accounts.
func (s *Service) List(ctx context.Context, itemID string) ([]Artifact, error) {
	if err := s.ensureItem(ctx, itemID); err != nil {
		return nil, err
	}
	recs, err := s.store.List(ctx, itemID)
	if err != nil {
		return nil, err
	}
	if len(recs) > MaxList {
		recs = recs[:MaxList]
	}
	return s.withNames(ctx, recs)
}

// Get returns one version and its content. stationID must be a canonical
// UUID, stored and compared in lowercase. version must be from 1 through
// 4294967295. Those checks run before the item is read. An unknown item is
// ErrItemNotFound. A missing version is ErrNotFound. A legacy version
// without a reference is ErrNotFound. Any status is returned. CreatedBy is
// the submitter's display name, or empty when accounts no longer knows the
// user. Content is the plain text of the pinned document, shortened when
// it exceeds MaxContent.
func (s *Service) Get(ctx context.Context, itemID, stationID string, version int) (Artifact, error) {
	stationID, err := canonicalStation(stationID)
	if err != nil {
		return Artifact{}, err
	}
	if version < 1 || version > maxVersion {
		return Artifact{}, &item.Invalid{Message: "version must be a positive integer"}
	}
	if err := s.ensureItem(ctx, itemID); err != nil {
		return Artifact{}, err
	}
	rec, err := s.store.Get(ctx, itemID, stationID, version)
	if err != nil {
		return Artifact{}, err
	}
	if !referenced(rec) {
		return Artifact{}, ErrNotFound
	}
	rows, err := s.store.ListInspections(ctx, itemID, rec.StationID, rec.Version)
	if err != nil {
		return Artifact{}, err
	}
	art, err := s.present(ctx, rec, rows, false)
	if err != nil {
		return Artifact{}, err
	}
	return s.withPlain(ctx, art, rec)
}

func (s *Service) ensureItem(ctx context.Context, itemID string) error {
	ok, err := s.store.ItemExists(ctx, itemID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrItemNotFound
	}
	return nil
}

func (s *Service) withNames(ctx context.Context, recs []Record) ([]Artifact, error) {
	out := make([]Artifact, 0, len(recs))
	if len(recs) == 0 {
		return out, nil
	}
	seen := make(map[string]struct{}, len(recs))
	var ids []string
	for _, rec := range recs {
		if _, ok := seen[rec.UserID]; ok {
			continue
		}
		seen[rec.UserID] = struct{}{}
		ids = append(ids, rec.UserID)
	}
	names, err := s.users.DisplayNames(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, rec := range recs {
		out = append(out, toArtifact(rec, names[rec.UserID]))
	}
	return out, nil
}

func canonicalStation(raw string) (string, error) {
	if !canonicalUUID(raw) {
		return "", &item.Invalid{Message: "stationId must be a station id"}
	}
	return strings.ToLower(raw), nil
}

func canonicalUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if s[i] != '-' {
				return false
			}
			continue
		}
		if !hexDigit(s[i]) {
			return false
		}
	}
	return true
}

func hexDigit(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func (s *Service) startStation(ctx context.Context, itemID string) (string, error) {
	if s.stations == nil {
		return "", errors.New("stations client is not configured")
	}
	lineID, err := s.inboxLine(ctx, itemID)
	if err != nil {
		return "", err
	}
	first, err := s.stations.Line(ctx)
	if err != nil {
		return "", err
	}
	var all []stations.Station
	if lineID != nil {
		all, err = s.stations.Stations(ctx)
		if err != nil {
			return "", err
		}
	}
	id, ok := stations.StartStation(all, first, lineID)
	if !ok {
		return "", ErrNoStations
	}
	return id, nil
}

func (s *Service) inboxLine(ctx context.Context, itemID string) (*string, error) {
	if itemID == "" {
		return nil, nil
	}
	src, ok := s.store.(itemProjects)
	if !ok {
		return nil, nil
	}
	projectID, lineID, err := src.ItemProject(ctx, itemID)
	if err != nil {
		return nil, err
	}
	if lineID != nil {
		return lineID, nil
	}
	if projectID == nil || s.projects == nil {
		return nil, nil
	}
	lines, err := s.projects.LineIDs(ctx, []string{*projectID})
	if err != nil {
		return nil, err
	}
	return lines[*projectID], nil
}

func (s *Service) storeMarkdown(ctx context.Context, userID, content string) (string, int, error) {
	if s.docs == nil {
		return "", 0, ErrStorageUnavailable
	}
	id, _, err := s.docs.StoreMarkdown(ctx, userID, content)
	if err != nil || id == "" {
		return "", 0, ErrStorageUnavailable
	}
	return id, 1, nil
}

func (s *Service) pinDocument(ctx context.Context, norm *normalized) (string, int, error) {
	if !norm.byRef {
		id, version, err := s.storeMarkdown(ctx, norm.userID, norm.content)
		if err != nil {
			return "", 0, err
		}
		norm.mediaType = MediaTypeMarkdown
		return id, version, nil
	}
	text, media, err := s.referenceText(ctx, norm.artifactID, norm.artifactVersion)
	if err != nil {
		return "", 0, err
	}
	norm.content = text
	norm.mediaType = media
	return norm.artifactID, norm.artifactVersion, nil
}

func (s *Service) referenceText(ctx context.Context, artifactID string, artifactVersion int) (string, string, error) {
	if s.docs == nil {
		return "", "", ErrStorageUnavailable
	}
	media, err := s.docs.Version(ctx, artifactID, artifactVersion)
	if err != nil {
		return "", "", documentError(err)
	}
	switch media {
	case MediaTypeMarkdown, MediaTypeHTML, MediaTypePDF:
	default:
		return "", "", &item.Invalid{Message: "stored document must be Markdown, HTML, or PDF"}
	}
	text, err := readDocument(ctx, s.docs, artifactID, artifactVersion, media)
	if err != nil {
		if media == MediaTypePDF && errors.Is(err, ErrUnreadable) {
			return "", media, nil
		}
		return "", "", documentError(err)
	}
	return text, media, nil
}

func documentError(err error) error {
	if errors.Is(err, ErrDocumentMissing) {
		return &item.Invalid{Message: "stored document not found"}
	}
	return ErrStorageUnavailable
}

func referenced(rec Record) bool {
	return rec.ArtifactID != "" && rec.ArtifactVersion > 0
}

func (s *Service) withPlain(ctx context.Context, art Artifact, rec Record) (Artifact, error) {
	content, err := ReadPlain(ctx, s.docs, rec)
	if err != nil {
		return Artifact{}, err
	}
	art.Content = content
	return art, nil
}

// ReadPlain returns the plain text of a pinned document. HTML and PDF use
// the artifacts /text extraction. Markdown uses the stored text. The result
// is at most MaxContent characters and is read with a bounded stream. A PDF
// whose words cannot be read returns empty content.
func ReadPlain(ctx context.Context, docs Docs, rec Record) (string, error) {
	if docs == nil {
		return "", ErrStorageUnavailable
	}
	media := rec.MediaType
	if media == "" {
		media = MediaTypeMarkdown
	}
	if media != MediaTypeMarkdown && media != MediaTypeHTML && media != MediaTypePDF {
		return "", ErrStorageUnavailable
	}
	text, err := readDocument(ctx, docs, rec.ArtifactID, rec.ArtifactVersion, media)
	if err != nil {
		if media == MediaTypePDF && errors.Is(err, ErrUnreadable) {
			return "", nil
		}
		return "", ErrStorageUnavailable
	}
	return text, nil
}

func readDocument(ctx context.Context, docs Docs, artifactID string, artifactVersion int, media string) (string, error) {
	body, err := docs.OpenPlain(ctx, artifactID, artifactVersion, media)
	if err != nil {
		return "", err
	}
	defer body.Close()
	text, err := readPreview(body)
	if err != nil {
		return "", err
	}
	return text, nil
}

func (s *Service) version(state ItemState, stationID string, version int, norm normalized, artifactID string, artifactVersion int) Record {
	rec := Record{
		ID:              uuid.NewString(),
		ItemID:          state.ID,
		StationID:       stationID,
		Version:         version,
		Type:            norm.typ,
		Status:          StatusCurrent,
		Content:         norm.content,
		Note:            norm.note,
		UserID:          norm.userID,
		CreatedAt:       s.now().UTC().Truncate(time.Microsecond),
		ArtifactID:      artifactID,
		ArtifactVersion: artifactVersion,
		MediaType:       norm.mediaType,
	}
	if rec.MediaType == "" {
		rec.MediaType = MediaTypeMarkdown
	}
	if norm.agent != nil {
		id, name := norm.agent.ID, norm.agent.Name
		rec.AgentID, rec.AgentName = &id, &name
	}
	return rec
}

func accepting(state ItemState) bool {
	if state.StationID == nil {
		return false
	}
	switch state.Status {
	case statusInProgress, statusChangesRequested:
		return true
	default:
		return false
	}
}

type normalized struct {
	userID          string
	content         string
	typ             string
	note            *string
	agent           *Agent
	byRef           bool
	artifactID      string
	artifactVersion int
	mediaType       string
}

func normalize(in Input) (normalized, error) {
	if in.UserID == "" {
		return normalized{}, &item.Invalid{Message: "user is required"}
	}
	hasContent := in.ContentSet || in.Content != ""
	hasID := in.ArtifactID != nil
	hasVer := in.ArtifactVersion != nil
	if hasContent && (hasID || hasVer) {
		return normalized{}, &item.Invalid{Message: "submit either content or artifactId with artifactVersion"}
	}
	if hasID || hasVer {
		if !hasID || !hasVer || strings.TrimSpace(*in.ArtifactID) == "" {
			return normalized{}, &item.Invalid{Message: "artifactId and artifactVersion are required"}
		}
		if *in.ArtifactVersion < 1 {
			return normalized{}, &item.Invalid{Message: "artifactVersion must be a positive integer"}
		}
		note, err := noteOf(in.Note)
		if err != nil {
			return normalized{}, err
		}
		typ, err := typeOf(in.Type)
		if err != nil {
			return normalized{}, err
		}
		return normalized{
			userID:          in.UserID,
			typ:             typ,
			note:            note,
			byRef:           true,
			artifactID:      strings.TrimSpace(*in.ArtifactID),
			artifactVersion: *in.ArtifactVersion,
		}, nil
	}
	if strings.TrimSpace(in.Content) == "" {
		return normalized{}, &item.Invalid{Message: "content is required"}
	}
	if utf8.RuneCountInString(in.Content) > MaxContent {
		return normalized{}, &item.Invalid{Message: "content must be at most 100000 characters"}
	}
	note, err := noteOf(in.Note)
	if err != nil {
		return normalized{}, err
	}
	typ, err := typeOf(in.Type)
	if err != nil {
		return normalized{}, err
	}
	return normalized{userID: in.UserID, content: in.Content, typ: typ, note: note}, nil
}

func noteOf(raw *string) (*string, error) {
	if raw == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		return nil, nil
	}
	if utf8.RuneCountInString(trimmed) > MaxNote {
		return nil, &item.Invalid{Message: "note must be at most 2000 characters"}
	}
	return &trimmed, nil
}

func typeOf(raw *string) (string, error) {
	if raw == nil {
		return TypeText, nil
	}
	if *raw != TypeText {
		return "", &item.Invalid{Message: "type must be text"}
	}
	return TypeText, nil
}

func toArtifact(rec Record, name string) Artifact {
	art := Artifact{
		Version:     rec.Version,
		StationID:   rec.StationID,
		Type:        rec.Type,
		Status:      rec.Status,
		Content:     rec.Content,
		Note:        rec.Note,
		CreatedBy:   name,
		CreatedAt:   rec.CreatedAt,
		Inspections: []Inspection{},
		Agent:       agentOf(rec),
	}
	if referenced(rec) {
		art.ArtifactID = rec.ArtifactID
		art.ArtifactVersion = rec.ArtifactVersion
		art.MediaType = rec.MediaType
		if art.MediaType == "" {
			art.MediaType = MediaTypeMarkdown
		}
	}
	return art
}

func agentOf(rec Record) *Agent {
	if rec.AgentID == nil || *rec.AgentID == "" || rec.AgentName == nil {
		return nil
	}
	return &Agent{ID: *rec.AgentID, Name: *rec.AgentName}
}

func (s *Service) resolveAgent(ctx context.Context, name *string) (*Agent, error) {
	if name == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*name)
	if trimmed == "" {
		return nil, &item.Invalid{Message: "agent name is empty"}
	}
	if s.agents == nil {
		return nil, ErrUnavailable
	}
	list, err := s.agents.Agents(ctx)
	if err != nil {
		return nil, ErrUnavailable
	}
	for _, agent := range list {
		if strings.EqualFold(agent.Name, trimmed) {
			return &Agent{ID: agent.ID, Name: agent.Name}, nil
		}
	}
	return nil, &item.Invalid{Message: "unknown agent"}
}

func readPreview(r io.Reader) (string, error) {
	var b strings.Builder
	buf := make([]byte, 4096)
	var pending []byte
	runes := 0
	for {
		n, err := r.Read(buf)
		pending = append(pending, buf[:n]...)
		for len(pending) > 0 {
			if !utf8.FullRune(pending) && err == nil {
				break
			}
			ru, size := utf8.DecodeRune(pending)
			pending = pending[size:]
			b.WriteRune(ru)
			runes++
			if runes > MaxContent {
				return shortenPreview(b.String()), nil
			}
		}
		if err == io.EOF {
			if len(pending) > 0 {
				b.Write(pending)
			}
			return b.String(), nil
		}
		if err != nil {
			return "", err
		}
	}
}

func shortenPreview(text string) string {
	suffix := "\n" + ShortenedMark
	keep := MaxContent - utf8.RuneCountInString(suffix)
	runes := []rune(text)
	if len(runes) > keep {
		runes = runes[:keep]
	}
	out := string(runes) + suffix
	if utf8.RuneCountInString(out) > MaxContent {
		return string([]rune(out)[:MaxContent])
	}
	return out
}
