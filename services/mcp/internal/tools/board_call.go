package tools

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/Izmno/assemble/services/mcp/internal/board" // pragma: allowlist secret
)

// Board is the board API the work tools call.
// A nil Board makes those tools report that the board is unavailable.
type Board interface {
	// ListWork returns items waiting for role, oldest status change first.
	// An empty stationID lists every station. userID is the signed-in user.
	// An empty projectID lists every project. "none" lists items with no project.
	// A project id lists that project. An unknown project id is an empty list.
	// A nil agent keeps the inspector list for that user. A non-nil agent is
	// forwarded as that name.
	ListWork(ctx context.Context, role, stationID, userID, projectID string, agent *string) (board.ListedWork, error)
	// GetItem returns one item and the project it belongs to.
	// Project is null when the item has none.
	GetItem(ctx context.Context, itemID string) (board.ProjectedItem, error)
	// GetItemEdit returns one item, its project, and the revision a project change requires.
	GetItemEdit(ctx context.Context, itemID string) (board.ItemEdit, error)
	// PatchItemProject stores in.ProjectID on itemID.
	// A nil ProjectID stores no project. Title, description, and source stay as they are.
	PatchItemProject(ctx context.Context, itemID string, in board.ItemProjectPatch) (board.ProjectedItem, error)
	// GetProjectRules returns the project's current rules text.
	// A project with no saved rules returns "".
	GetProjectRules(ctx context.Context, projectID string) (string, error)
	// GetProjectRulesState returns the project's current rules text and revision.
	// A project whose rules were never saved returns rules "" and revision 0.
	GetProjectRulesState(ctx context.Context, projectID string) (board.ProjectRules, error)
	// PutProjectRules replaces the project's rules.
	// UserID is the signed-in saver. Revision must equal the current rules revision.
	PutProjectRules(ctx context.Context, projectID string, in board.ProjectRulesWrite) (board.ProjectRules, error)
	// CreateItem stores an item for in.UserID.
	// A nil StationID leaves the item in the Inbox.
	// A nil ProjectID stores no project.
	CreateItem(ctx context.Context, in board.NewItem) (board.ProjectedItem, error)
	// ListItems returns items newest first.
	// An empty stationID lists every item. "inbox" lists items with no station.
	// A station id lists that station. An unknown station id is an empty list.
	// An empty projectID lists every project. "none" lists items with no project.
	// A project id lists that project. An unknown project id is an empty list.
	ListItems(ctx context.Context, stationID, projectID string) ([]board.ProjectedItem, error)
	// ListProjects returns stored projects, name ascending ignoring case.
	ListProjects(ctx context.Context) ([]board.Project, error)
	// CreateProject stores in and returns the project the board stored.
	// A nil Description is omitted. LineID is omitted unless SetLineID.
	// A nil LineID with SetLineID stores the first line.
	CreateProject(ctx context.Context, in board.NewProject) (board.Project, error)
	// UpdateProject changes the supplied fields of projectID.
	// A nil Name is omitted. Description is omitted unless SetDescription.
	// LineID is omitted unless SetLineID. A nil LineID with SetLineID
	// stores the first line.
	UpdateProject(ctx context.Context, projectID string, in board.ProjectPatch) (board.Project, error)
	// ListArtifacts returns every version of itemID, newest first, without content.
	ListArtifacts(ctx context.Context, itemID string) ([]board.ArtifactSummary, error)
	// GetArtifact returns one version of itemID at stationID, including its content and inspections.
	GetArtifact(ctx context.Context, itemID string, version int, stationID string) (board.Artifact, error)
	// ListMessages returns the current station's conversation, oldest first.
	// An item in the Inbox yields the Inbox conversation.
	ListMessages(ctx context.Context, itemID string) ([]board.Message, error)
	// ClaimWork leases itemID to userID for role and returns the claim.
	// A nil agent claims with no agent. A non-nil agent is forwarded as that name.
	ClaimWork(ctx context.Context, itemID, role, userID string, agent *string) (board.Claim, error)
	// ReleaseWork deletes userID's claim on itemID.
	// The board answers success when the claim was deleted or there was nothing to delete.
	ReleaseWork(ctx context.Context, itemID, userID string) error
	// SubmitArtifact stores the next artifact version of itemID for in.UserID.
	// A nil Agent submits with no agent. A non-nil Agent is forwarded as that name.
	SubmitArtifact(ctx context.Context, itemID string, in board.NewArtifact) (board.Artifact, error)
	// RecordInspection stores an inspection of one artifact version for in.UserID.
	// The board returns that version and its active inspections.
	// A nil Agent inspects with no agent. A non-nil Agent is forwarded as that name.
	RecordInspection(ctx context.Context, itemID string, version int, in board.NewInspection) (board.Artifact, error)
	// CreateMessage posts a message to itemID's conversation for in.UserID.
	CreateMessage(ctx context.Context, itemID string, in board.NewMessage) (board.Message, error)
	// ReviewItem records in.Decision on itemID for in.UserID and returns the item.
	ReviewItem(ctx context.Context, itemID string, in board.ReviewDecision) (board.Item, error)
}

var errBoardUnconfigured = errors.New("unavailable: board is not configured")

func boardFailure(err error) error {
	var api *board.APIError
	if errors.As(err, &api) {
		switch api.Status {
		case http.StatusBadRequest:
			return fmt.Errorf("invalid_request: %s", textOr(api.Message, "invalid request"))
		case http.StatusNotFound:
			return fmt.Errorf("not_found: %s", textOr(api.Message, "not found"))
		default:
			return fmt.Errorf("unavailable: %s", textOr(api.Message, "board request failed"))
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("unavailable: board request timed out")
	}
	return fmt.Errorf("unavailable: %w", err)
}

// rulesFailure maps a project-rules read to unavailable. A missing item is
// not_found; a rules read that fails for any reason is unavailable, so the
// caller never receives an item without the rules that belong with it.
func rulesFailure(err error) error {
	var api *board.APIError
	if errors.As(err, &api) {
		return fmt.Errorf("unavailable: %s", textOr(api.Message, "board request failed"))
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("unavailable: board request timed out")
	}
	return fmt.Errorf("unavailable: %w", err)
}

// claimFailure maps claim_work and release_work errors. A 409 uses the
// board's code. A 404 names the missing item. Every other failure uses the
// same mapping as list_work and get_item.
func claimFailure(err error) error {
	var api *board.APIError
	if errors.As(err, &api) && api.Status == http.StatusConflict {
		switch api.Code {
		case "already_claimed":
			return fmt.Errorf("already_claimed: %s", textOr(api.Message, "item is claimed by someone else"))
		case "not_claimable":
			return fmt.Errorf("not_claimable: %s", textOr(api.Message, "item has no work for that role"))
		case "no_stations":
			return fmt.Errorf("no_stations: %s", textOr(api.Message, "the line has no stations"))
		}
	}
	if errors.As(err, &api) && api.Status == http.StatusNotFound {
		return fmt.Errorf("not_found: %s", textOr(api.Message, "item not found"))
	}
	return boardFailure(err)
}

// claimWorkFailure maps claim_work errors. An unknown agent name is named
// in the invalid_request message when the board omitted it.
func claimWorkFailure(err error, agent *string) error {
	mapped := claimFailure(err)
	if agent == nil {
		return mapped
	}
	name := strings.TrimSpace(*agent)
	if name == "" {
		return mapped
	}
	var api *board.APIError
	if !errors.As(err, &api) || api.Status != http.StatusBadRequest {
		return mapped
	}
	msg := textOr(api.Message, "invalid request")
	if msg != "unknown agent" {
		return mapped
	}
	return fmt.Errorf("invalid_request: unknown agent %q", name)
}

// submitAgentFailure maps submit_artifact and submit_inspection errors.
// An unknown agent name is named in the invalid_request message when the
// board omitted it.
func submitAgentFailure(err error, agent *string) error {
	mapped := submitFailure(err)
	if agent == nil {
		return mapped
	}
	name := strings.TrimSpace(*agent)
	if name == "" {
		return mapped
	}
	var api *board.APIError
	if !errors.As(err, &api) || api.Status != http.StatusBadRequest {
		return mapped
	}
	msg := textOr(api.Message, "invalid request")
	if msg != "unknown agent" {
		return mapped
	}
	return fmt.Errorf("invalid_request: unknown agent %q", name)
}

// submitFailure maps submit_artifact and submit_inspection errors. A 409
// uses the board's code. Every other failure uses the same mapping as
// list_work and get_item.
func submitFailure(err error) error {
	var api *board.APIError
	if errors.As(err, &api) && api.Status == http.StatusConflict {
		switch api.Code {
		case "not_accepting_artifact":
			return fmt.Errorf("not_accepting_artifact: %s", textOr(api.Message, "item is not accepting an artifact"))
		case "already_claimed":
			return fmt.Errorf("already_claimed: %s", textOr(api.Message, "item is claimed by someone else"))
		case "not_inspectable":
			return fmt.Errorf("not_inspectable: %s", textOr(api.Message, "item is not open for inspection"))
		case "no_stations":
			return fmt.Errorf("no_stations: %s", textOr(api.Message, "the line has no stations"))
		}
	}
	return boardFailure(err)
}

// reviewFailure maps review_item errors. A 409 uses the board's code when
// the item cannot take that decision. Every other failure uses the same
// mapping as list_work and get_item.
func reviewFailure(err error) error {
	var api *board.APIError
	if errors.As(err, &api) && api.Status == http.StatusConflict {
		switch api.Code {
		case "not_reviewable":
			return fmt.Errorf("not_reviewable: %s", textOr(api.Message, "item is not awaiting review"))
		case "open_questions":
			return fmt.Errorf("open_questions: %s", textOr(api.Message, "item has an unanswered question"))
		case "inspection_blocking":
			return fmt.Errorf("inspection_blocking: %s", textOr(api.Message, "a blocking inspection finding remains"))
		case "send_back_not_allowed":
			return fmt.Errorf("send_back_not_allowed: %s", textOr(api.Message, "target station is not allowed"))
		}
	}
	return boardFailure(err)
}

// projectRulesReadFailure maps a rules read for get_project and the
// project write tools. An unknown or malformed project is not_found.
// Every other failure is unavailable.
func projectRulesReadFailure(err error) error {
	var api *board.APIError
	if errors.As(err, &api) && api.Status == http.StatusNotFound {
		return fmt.Errorf("not_found: %s", textOr(api.Message, "project not found"))
	}
	return rulesFailure(err)
}

// projectRulesWriteFailure maps a rules write. A 409 stale_revision uses
// that code. A 404 is not_found. Every other failure is unavailable.
func projectRulesWriteFailure(err error) error {
	var api *board.APIError
	if errors.As(err, &api) && api.Status == http.StatusConflict && api.Code == "stale_revision" {
		return errors.New("stale_revision: read the project again with get_project and add the change")
	}
	if errors.As(err, &api) && api.Status == http.StatusNotFound {
		return fmt.Errorf("not_found: %s", textOr(api.Message, "project not found"))
	}
	return boardFailure(err)
}

func rulesErrorCode(err error) string {
	text := err.Error()
	code, _, _ := strings.Cut(text, ":")
	if code == "" {
		return "unavailable"
	}
	return code
}

func partialRulesFailure(err error) error {
	return fmt.Errorf("%s: the name or description was saved and the rules were not", rulesErrorCode(projectRulesWriteFailure(err)))
}

// projectFailure maps create_project and update_project errors.
// A 409 name_taken uses that code. Every other failure uses the same
// mapping as list_work and get_item.
func projectFailure(err error) error {
	var api *board.APIError
	if errors.As(err, &api) && api.Status == http.StatusConflict && api.Code == "name_taken" {
		return fmt.Errorf("name_taken: %s", textOr(api.Message, "a project with this name already exists"))
	}
	if errors.As(err, &api) && api.Status == http.StatusNotFound {
		return fmt.Errorf("not_found: %s", textOr(api.Message, "project not found"))
	}
	return boardFailure(err)
}

// projectLineFailure maps a project write that supplied a non-null lineId.
// A 400 is an unknown line. Every other failure uses projectFailure.
func projectLineFailure(err error, lineID *string, supplied bool) error {
	var api *board.APIError
	if supplied && lineID != nil && errors.As(err, &api) && api.Status == http.StatusBadRequest {
		return errUnknownLine
	}
	return projectFailure(err)
}

// moveReadFailure maps a GET of the item before a project change.
// An unknown or malformed item is not_found. Every other failure uses the
// same mapping as list_work and get_item.
func moveReadFailure(err error) error {
	var api *board.APIError
	if errors.As(err, &api) && (api.Status == http.StatusNotFound || api.Status == http.StatusBadRequest) {
		return fmt.Errorf("not_found: %s", textOr(api.Message, "item not found"))
	}
	return boardFailure(err)
}

// moveWriteFailure maps PATCH of an item's project.
// A 409 stale_revision uses that code. Every other failure uses the same
// mapping as list_work and get_item.
func moveWriteFailure(err error) error {
	var api *board.APIError
	if errors.As(err, &api) && api.Status == http.StatusConflict && api.Code == "stale_revision" {
		return fmt.Errorf("stale_revision: %s", textOr(api.Message, "item was changed by someone else"))
	}
	if errors.As(err, &api) && api.Status == http.StatusNotFound {
		return fmt.Errorf("not_found: %s", textOr(api.Message, "item not found"))
	}
	return boardFailure(err)
}

func isStaleRevision(err error) bool {
	var api *board.APIError
	return errors.As(err, &api) && api.Status == http.StatusConflict && api.Code == "stale_revision"
}

func textOr(message, fallback string) string {
	if message == "" {
		return fallback
	}
	return message
}

func normalizeWork(list []board.WorkEntry) []board.WorkEntry {
	if list == nil {
		return []board.WorkEntry{}
	}
	for i := range list {
		list[i].Feedback = nonempty(list[i].Feedback)
		normalizeArtifact(list[i].CurrentArtifact)
	}
	return list
}

func normalizeArtifact(art *board.Artifact) {
	if art == nil {
		return
	}
	art.Inspections = nonempty(art.Inspections)
	for i := range art.Inspections {
		art.Inspections[i].Findings = nonempty(art.Inspections[i].Findings)
	}
}

func nonempty[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}

// concreteArrays publishes slices as arrays. A missing list is [], not null.
func concreteArrays(s *jsonschema.Schema) {
	if s == nil {
		return
	}
	if s.Type == "" && len(s.Types) == 2 && slices.Contains(s.Types, "null") && slices.Contains(s.Types, "array") {
		s.Type = "array"
		s.Types = nil
	}
	for _, p := range s.Properties {
		concreteArrays(p)
	}
	concreteArrays(s.Items)
	concreteArrays(s.AdditionalProperties)
}
