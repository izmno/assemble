// Package items stores board items and reads each creator's current name
// from the accounts service. Each item has a current station, none while it
// is in the Inbox, and a status. A new item starts in the Inbox, or at a
// station of any stored line when the create request names one.
package items

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Izmno/assemble/pkg/item" // pragma: allowlist secret
)

// MaxList is the most items a list returns. Newest items are kept.
const MaxList = 200

// MaxRevisions is the most previous versions a list returns. Newest are kept.
const MaxRevisions = 100

// StatusInProgress is the status stored for a newly created item.
const StatusInProgress = "in_progress"

// StatusRejected is the status of an item that was rejected.
const StatusRejected = "rejected"

// maxReason is the most characters a rejection reason may contain after trimming.
const maxReason = 2000

// ErrNotFound means the creator does not exist.
var ErrNotFound = errors.New("not found")

// ErrItemNotFound means the item does not exist.
var ErrItemNotFound = errors.New("item not found")

// ErrStaleRevision means the edit named a revision that is no longer current.
var ErrStaleRevision = errors.New("stale revision")

// ErrAlreadyRejected means reject was called for an item that is already rejected.
var ErrAlreadyRejected = errors.New("item is already rejected")

// ErrNotRejected means reopen was called for an item that is not rejected.
var ErrNotRejected = errors.New("item is not rejected")

// ErrHasHistory means delete was called for an item that has an artifact, a decision, or an inspection.
var ErrHasHistory = errors.New("item has history; reject it instead")

// Item is a board entry with the creator's display name at read time.
// CreatedBy is empty when the creator no longer exists in accounts.
// StationID is nil while the item is in the Inbox.
// Number is unique, stable, and never reused.
type Item struct {
	ID              string
	Number          int64
	Title           string
	Description     *string
	Source          *string
	CreatedBy       string
	CreatedAt       time.Time
	StationID       *string
	Status          string
	StatusChangedAt time.Time
	RejectedAt      *time.Time
	Revision        int
	Properties      Properties
	Project         *ProjectRef
}

// ProjectRef is the project an item belongs to, with the project's current name.
type ProjectRef struct {
	ID   string
	Name string
}

// Record is a stored row. It keeps the creator's accounts user id, not the
// display name. StationID is nil while the item is in the Inbox.
// Revision starts at 1. RejectedAt is set only while status is rejected.
// Number is the value assigned at insert. Properties is empty when the item
// has none. ProjectID is nil when the item belongs to no project. Project
// is filled at read time from the current project row.
type Record struct {
	ID              string
	Number          int64
	Title           string
	Description     *string
	Source          *string
	UserID          string
	CreatedAt       time.Time
	StationID       *string
	Status          string
	StatusChangedAt time.Time
	RejectedAt      *time.Time
	Revision        int
	Properties      Properties
	ProjectID       *string
	Project         *ProjectRef
	// ProjectLineID is the line stored on the item's project. Nil means the
	// item has no project, or the project uses the first line. It is not
	// part of an item answer.
	ProjectLineID *string
}

// Note is the comment stored when an item is rejected. Body is the full
// comment, including the "Rejected: " prefix.
type Note struct {
	ID     string
	UserID string
	Body   string
	At     time.Time
}

// Edit is a change to an item's text or project. A nil Title keeps the title.
// Description and Source are applied only when the matching flag is set.
// A set field that is nil or empty clears that field. HasProject reports
// whether projectId was sent. A sent nil ProjectID clears the project.
type Edit struct {
	UserID         string
	Revision       int
	Title          *string
	Description    *string
	Source         *string
	HasDescription bool
	HasSource      bool
	ProjectID      *string
	HasProject     bool
}

// TextChange is the text stored when an edit changes the item.
type TextChange struct {
	Title       string
	Description *string
	Source      *string
}

// EditResult is the replacement text and project of one locked edit.
// TextChanged reports a text difference. HasProject reports that the
// request named a project. ProjectID is the value to store.
type EditResult struct {
	Text        TextChange
	TextChanged bool
	ProjectID   *string
	HasProject  bool
}

// StoredRevision is one previous version. UserID is the editor's accounts id.
type StoredRevision struct {
	Revision    int
	Title       string
	Description *string
	Source      *string
	UserID      string
	EditedAt    time.Time
}

// Revision is a previous version with the editor's display name.
// EditedBy is empty when accounts no longer knows that user.
type Revision struct {
	Revision    int
	Title       string
	Description *string
	Source      *string
	EditedBy    string
	EditedAt    time.Time
}

// Filter chooses which items List returns. The zero value lists every item.
// Inbox lists items with no station. StationID lists one station. When both
// are set, Inbox wins.
type Filter struct {
	Inbox     bool
	StationID string
}

// ParseFilter reads the stationId query value. A nil raw value lists every
// item. "inbox" lists items with no station. A canonical UUID lists that
// station, stored in lowercase. Any other value is invalid.
func ParseFilter(raw *string) (Filter, error) {
	if raw == nil {
		return Filter{}, nil
	}
	if *raw == "inbox" {
		return Filter{Inbox: true}, nil
	}
	if canonicalUUID(*raw) {
		return Filter{StationID: strings.ToLower(*raw)}, nil
	}
	return Filter{}, &item.Invalid{Message: "stationId must be a station id or inbox"}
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

// Store is the persistence used by Service.
type Store interface {
	// Insert stores rec and returns the number assigned to it.
	Insert(ctx context.Context, rec Record) (int64, error)
	// Get returns the item. A missing id is ErrItemNotFound.
	Get(ctx context.Context, id string) (Record, error)
	// GetByNumber returns the item with that number. A missing number is ErrItemNotFound.
	GetByNumber(ctx context.Context, number int64) (Record, error)
	// List returns records matching sel, at most sel.Limit, newest first.
	// A limit below 1 means MaxList. Records that share CreatedAt are in
	// reverse insertion order. BeforeAt zero means there is no cursor.
	List(ctx context.Context, sel Selection) ([]Record, error)
	// UpdateText locks the item, then calls apply with the current row.
	// apply returns the replacement text and project. Unchanged text and
	// project store nothing. A text change keeps the previous text and
	// increments revision. A project-only change keeps revision and writes
	// no text version. A real change writes one item.changed entry. editor
	// and at are kept with the previous text when it changes. A missing
	// item is ErrItemNotFound. A revision other than expect is
	// ErrStaleRevision. An error from apply stores nothing. A project id
	// that does not name a stored project is *item.Invalid.
	UpdateText(ctx context.Context, id string, expect int, editor string, at time.Time, apply func(Record) (EditResult, error)) (Record, error)
	// LookupProject returns the stored project. found is false when id
	// names none.
	LookupProject(ctx context.Context, id string) (ProjectRef, bool, error)
	// ListRevisions returns previous text, newest first. A missing item is
	// ErrItemNotFound.
	ListRevisions(ctx context.Context, id string) ([]StoredRevision, error)
	// Reject locks the item. It records the current status, sets status to
	// rejected and rejectedAt, keeps the station, releases any claim, and
	// stores note in the current conversation. An item that is already
	// rejected is ErrAlreadyRejected. A missing item is ErrItemNotFound.
	// One item.changed entry is written.
	Reject(ctx context.Context, id string, note Note) (Record, error)
	// Reopen locks the item, restores the status recorded by Reject, and
	// clears rejectedAt. The station stays. An item that is not rejected is
	// ErrNotRejected. A missing item is ErrItemNotFound. One item.changed
	// entry is written.
	Reopen(ctx context.Context, id string, at time.Time) (Record, error)
	// Delete removes the item, its messages, its claims, its text revisions,
	// and its links when it has no artifact version, decision, or inspection.
	// History is ErrHasHistory and removes nothing. A missing item is
	// ErrItemNotFound. One item.changed entry is written for the item, and
	// one for each item linked to it.
	Delete(ctx context.Context, id string, at time.Time) error
	// MergeProperties locks the item and applies patch. A nil value removes
	// that key. Keys absent from patch stay. More than 30 keys left is
	// *item.Invalid and stores nothing. A missing item is ErrItemNotFound.
	// A patch that changes a value writes one item.changed entry.
	MergeProperties(ctx context.Context, id string, at time.Time, patch map[string]*Value) (Record, error)
	// ListProperties returns the properties of the named items. An id with
	// none is absent. One query reads every id.
	ListProperties(ctx context.Context, ids []string) (map[string]Properties, error)
}

// Users resolves accounts user ids to current display names. An id that
// does not name a user is absent from the map. The board owns no user data:
// names come from the accounts API (ADR 0001).
type Users interface {
	DisplayNames(ctx context.Context, ids []string) (map[string]string, error)
}

// stations is the assembly line. Line returns station ids of every stored
// line. A nil value means the line is unavailable. Do not store a typed nil.
type stations interface {
	Line(ctx context.Context) ([]string, error)
}

// Service creates, lists, reads, and edits items.
type Service struct {
	store Store
	users Users
	line  stations
	now   func() time.Time
	ids   func() string
}

// New returns a service that reads the current time and mints UUIDs.
func New(store Store, users Users) *Service {
	return &Service{
		store: store,
		users: users,
		now:   func() time.Time { return time.Now().UTC() },
		ids:   uuid.NewString,
	}
}

// SetClock overrides the clock used for createdAt. Tests use it to pin time.
func (s *Service) SetClock(now func() time.Time) {
	if now != nil {
		s.now = now
	}
}

// SetStations sets the stations client used when a create names a station.
// A nil client leaves the line unavailable. Do not pass a typed nil.
func (s *Service) SetStations(line stations) {
	s.line = line
}

// Create validates the fields, checks with accounts that userID exists,
// stores the item, and returns it with the creator's current display name.
// An unknown user is ErrNotFound.
//
// The optional stationID starts the item at that station. Omit it, or pass
// nil, to leave the item in the Inbox. A station id is a canonical UUID;
// letter case does not matter. Anything else is *item.Invalid and the line
// is not consulted. A UUID that is not a stored station is *item.Invalid and
// nothing is stored. The stored id is the station's id. When the line is
// unavailable and a UUID is passed, Create returns an error and stores
// nothing. Without a stationID the line is not consulted.
func (s *Service) Create(ctx context.Context, userID string, in item.Input, stationID ...*string) (Item, error) {
	return s.CreateIn(ctx, userID, in, firstStation(stationID), nil)
}

func firstStation(stationID []*string) *string {
	if len(stationID) == 0 {
		return nil
	}
	return stationID[0]
}

// CreateIn stores an item, optionally at a station and in a project.
// A nil projectID stores no project. A projectID that does not name a
// stored project is *item.Invalid and nothing is stored.
func (s *Service) CreateIn(ctx context.Context, userID string, in item.Input, stationID, projectID *string) (Item, error) {
	if userID == "" {
		return Item{}, &item.Invalid{Message: "user is required"}
	}
	norm, err := item.Normalize(in)
	if err != nil {
		return Item{}, err
	}
	var stations []*string
	if stationID != nil {
		stations = []*string{stationID}
	}
	place, err := s.place(ctx, stations)
	if err != nil {
		return Item{}, err
	}
	project, err := s.projectOf(ctx, projectID)
	if err != nil {
		return Item{}, err
	}
	names, err := s.users.DisplayNames(ctx, []string{userID})
	if err != nil {
		return Item{}, err
	}
	name, ok := names[userID]
	if !ok {
		return Item{}, ErrNotFound
	}
	createdAt := s.now().UTC().Truncate(time.Microsecond)
	rec := Record{
		ID:              s.ids(),
		Title:           norm.Title,
		Description:     norm.Description,
		Source:          norm.Source,
		UserID:          userID,
		CreatedAt:       createdAt,
		StationID:       place,
		Status:          StatusInProgress,
		StatusChangedAt: createdAt,
		Revision:        1,
	}
	if project != nil {
		id := project.ID
		rec.ProjectID = &id
		rec.Project = project
	}
	number, err := s.store.Insert(ctx, rec)
	if err != nil {
		return Item{}, err
	}
	rec.Number = number
	return toItem(rec, name), nil
}

func (s *Service) projectOf(ctx context.Context, projectID *string) (*ProjectRef, error) {
	if projectID == nil {
		return nil, nil
	}
	id, err := storedProjectID(*projectID)
	if err != nil {
		return nil, err
	}
	got, found, err := s.store.LookupProject(ctx, id)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, &item.Invalid{Message: "projectId must name a stored project"}
	}
	return &got, nil
}

func storedProjectID(raw string) (string, error) {
	if !canonicalUUID(raw) {
		return "", &item.Invalid{Message: "projectId must name a stored project"}
	}
	return strings.ToLower(raw), nil
}

// place returns the station to store. A missing or nil stationID is the Inbox.
// A value that is not a canonical UUID is rejected before the line is read.
// The stored id is the line's own id.
func (s *Service) place(ctx context.Context, stationID []*string) (*string, error) {
	if len(stationID) == 0 || stationID[0] == nil {
		return nil, nil
	}
	raw := *stationID[0]
	if !canonicalUUID(raw) {
		return nil, &item.Invalid{Message: "stationId must be a station id"}
	}
	if s.line == nil {
		return nil, errors.New("stations client is not configured")
	}
	ids, err := s.line.Line(ctx)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if strings.EqualFold(id, raw) {
			found := id
			return &found, nil
		}
	}
	return nil, &item.Invalid{Message: "stationId must be a station on the line"}
}

// Edit checks the fields with the same rules as Create, then stores a change
// when the text differs. The editor is the given user. A revision other than the
// item's current one is ErrStaleRevision and stores nothing. The same text
// again returns the item unchanged. An unknown item is ErrItemNotFound.
// An unknown user is ErrNotFound.
func (s *Service) Edit(ctx context.Context, id string, in Edit) (Item, error) {
	if in.UserID == "" {
		return Item{}, &item.Invalid{Message: "user is required"}
	}
	if in.Revision < 1 {
		return Item{}, &item.Invalid{Message: "revision is required"}
	}
	prep, err := prepareEdit(in)
	if err != nil {
		return Item{}, err
	}
	cur, err := s.store.Get(ctx, id)
	if err != nil {
		return Item{}, err
	}
	ids := []string{in.UserID}
	if cur.UserID != in.UserID {
		ids = append(ids, cur.UserID)
	}
	names, err := s.users.DisplayNames(ctx, ids)
	if err != nil {
		return Item{}, err
	}
	if _, ok := names[in.UserID]; !ok {
		return Item{}, ErrNotFound
	}
	at := s.now().UTC().Truncate(time.Microsecond)
	rec, err := s.store.UpdateText(ctx, id, in.Revision, in.UserID, at, func(row Record) (EditResult, error) {
		next := TextChange{Title: row.Title, Description: row.Description, Source: row.Source}
		if prep.title != nil {
			next.Title = *prep.title
		}
		if prep.hasDescription {
			next.Description = prep.description
		}
		if prep.hasSource {
			next.Source = prep.source
		}
		changed := next.Title != row.Title || !sameString(next.Description, row.Description) || !sameString(next.Source, row.Source)
		out := EditResult{Text: next, TextChanged: changed, ProjectID: row.ProjectID, HasProject: in.HasProject}
		if !in.HasProject {
			return out, nil
		}
		if in.ProjectID == nil {
			out.ProjectID = nil
			return out, nil
		}
		id, err := storedProjectID(*in.ProjectID)
		if err != nil {
			return EditResult{}, err
		}
		out.ProjectID = &id
		return out, nil
	})
	if err != nil {
		return Item{}, err
	}
	return toItem(rec, names[cur.UserID]), nil
}

// Revisions lists previous text, newest first, at most MaxRevisions.
// An item that was never edited returns an empty list. A missing item is
// ErrItemNotFound. EditedBy is the editor's display name at read time.
func (s *Service) Revisions(ctx context.Context, id string) ([]Revision, error) {
	rows, err := s.store.ListRevisions(ctx, id)
	if err != nil {
		return nil, err
	}
	if len(rows) > MaxRevisions {
		rows = rows[:MaxRevisions]
	}
	out := make([]Revision, 0, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	seen := make(map[string]struct{}, len(rows))
	var editors []string
	for _, row := range rows {
		if _, ok := seen[row.UserID]; ok {
			continue
		}
		seen[row.UserID] = struct{}{}
		editors = append(editors, row.UserID)
	}
	names, err := s.users.DisplayNames(ctx, editors)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out = append(out, Revision{
			Revision: row.Revision, Title: row.Title, Description: row.Description,
			Source: row.Source, EditedBy: names[row.UserID], EditedAt: row.EditedAt,
		})
	}
	return out, nil
}

type preparedEdit struct {
	title          *string
	description    *string
	source         *string
	hasDescription bool
	hasSource      bool
}

func prepareEdit(in Edit) (preparedEdit, error) {
	title := "item"
	if in.Title != nil {
		title = *in.Title
	}
	var description, source *string
	if in.HasDescription {
		description = in.Description
	}
	if in.HasSource {
		source = in.Source
	}
	norm, err := item.Normalize(item.Input{Title: title, Description: description, Source: source})
	if err != nil {
		return preparedEdit{}, err
	}
	out := preparedEdit{hasDescription: in.HasDescription, hasSource: in.HasSource}
	if in.Title != nil {
		kept := norm.Title
		out.title = &kept
	}
	if in.HasDescription {
		out.description = norm.Description
	}
	if in.HasSource {
		out.source = norm.Source
	}
	return out, nil
}

func sameString(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// Get returns one item by id. CreatedBy is the creator's display name at read
// time, or empty when accounts no longer knows the user. A missing item is
// ErrItemNotFound.
func (s *Service) Get(ctx context.Context, id string) (Item, error) {
	rec, err := s.store.Get(ctx, id)
	return s.withName(ctx, rec, err)
}

// Read returns one item by id or by number. A value of 1 to 19 digits with
// no leading zero is a number. 0 and a leading zero are invalid. Any other
// value is an id. An unknown item is ErrItemNotFound.
func (s *Service) Read(ctx context.Context, ref string) (Item, error) {
	number, byNumber, err := parseItemNumber(ref)
	if err != nil {
		return Item{}, err
	}
	if byNumber {
		rec, err := s.store.GetByNumber(ctx, number)
		return s.withName(ctx, rec, err)
	}
	return s.Get(ctx, ref)
}

func (s *Service) withName(ctx context.Context, rec Record, err error) (Item, error) {
	if err != nil {
		return Item{}, err
	}
	names, err := s.users.DisplayNames(ctx, []string{rec.UserID})
	if err != nil {
		return Item{}, err
	}
	return toItem(rec, names[rec.UserID]), nil
}

// parseItemNumber reports a readable number. ok is false when ref is an id.
// More than 19 digits is an id. A value that does not fit in int64 is unknown.
func parseItemNumber(ref string) (number int64, ok bool, err error) {
	if len(ref) == 0 || len(ref) > 19 || !digitsOnly(ref) {
		return 0, false, nil
	}
	if ref[0] == '0' {
		return 0, false, &item.Invalid{Message: "item number must be a positive integer without leading zeros"}
	}
	number, err = strconv.ParseInt(ref, 10, 64)
	if err != nil {
		return 0, false, ErrItemNotFound
	}
	return number, true, nil
}

func digitsOnly(ref string) bool {
	for i := 0; i < len(ref); i++ {
		if ref[i] < '0' || ref[i] > '9' {
			return false
		}
	}
	return true
}

// List returns the newest items matching f, at most MaxList, newest first.
// The zero Filter lists every item. Items that share createdAt stay in
// reverse insertion order. This does not page.
func (s *Service) List(ctx context.Context, f Filter) ([]Item, error) {
	page, err := s.page(ctx, Selection{Filter: f, Limit: MaxList}, false)
	if err != nil {
		return nil, err
	}
	return page.Items, nil
}

func (s *Service) named(ctx context.Context, recs []Record) ([]Item, error) {
	out := make([]Item, 0, len(recs))
	if len(recs) == 0 {
		return out, nil
	}
	seen := make(map[string]struct{}, len(recs))
	var creators []string
	for _, rec := range recs {
		if _, ok := seen[rec.UserID]; !ok {
			seen[rec.UserID] = struct{}{}
			creators = append(creators, rec.UserID)
		}
	}
	names, err := s.users.DisplayNames(ctx, creators)
	if err != nil {
		return nil, err
	}
	for _, rec := range recs {
		out = append(out, toItem(rec, names[rec.UserID]))
	}
	return out, nil
}

func toItem(rec Record, name string) Item {
	return Item{
		ID:              rec.ID,
		Number:          rec.Number,
		Title:           rec.Title,
		Description:     rec.Description,
		Source:          rec.Source,
		CreatedBy:       name,
		CreatedAt:       rec.CreatedAt,
		StationID:       rec.StationID,
		Status:          rec.Status,
		StatusChangedAt: rec.StatusChangedAt,
		RejectedAt:      rec.RejectedAt,
		Revision:        rec.Revision,
		Properties:      copyProperties(rec.Properties),
		Project:         copyProject(rec.Project),
	}
}

func copyProject(p *ProjectRef) *ProjectRef {
	if p == nil {
		return nil
	}
	copied := *p
	return &copied
}
