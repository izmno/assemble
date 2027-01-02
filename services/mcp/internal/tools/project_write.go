package tools

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Izmno/assemble/services/mcp/internal/board" // pragma: allowlist secret
)

const (
	maxProjectName        = 64
	maxProjectDescription = 500
	maxProjectRules       = 10000
	maxProjects           = 100
)

type ruledProject struct {
	ID            string  `json:"id" jsonschema:"Project id."`
	Name          string  `json:"name" jsonschema:"Project name."`
	Description   *string `json:"description" jsonschema:"Project description. Null when the project has none."`
	Rules         string  `json:"rules" jsonschema:"Project rules. Empty when the rules were never saved or were removed."`
	RulesRevision int     `json:"rulesRevision" jsonschema:"Rules revision. 0 when the rules were never saved. Pass this value with rules on update_project."`
	LineID        *string `json:"lineId" jsonschema:"Line this project uses. Null means the first line."`
}

type projectRulesAnswer struct {
	Project ruledProject `json:"project" jsonschema:"The stored project with its rules. description is null when the project has none. rules is empty and rulesRevision is 0 when the rules were never saved. lineId is null when the project uses the first line."`
}

func ruledProjectView(id, name string, description *string, rules string, revision int, lineID *string) ruledProject {
	return ruledProject{ID: id, Name: name, Description: description, Rules: rules, RulesRevision: revision, LineID: lineID}
}

var errUnknownLine = errors.New("invalid_request: check the line with list_lines")

func decodeLineID(raw json.RawMessage) (*string, error) {
	line, ok := jsonStringOrNull(raw)
	if !ok {
		return nil, errUnknownLine
	}
	return line, nil
}

func decodeProjectArgs(raw json.RawMessage, allowed map[string]bool) (map[string]json.RawMessage, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return map[string]json.RawMessage{}, nil
	}
	if bytes.Equal(raw, []byte("null")) || raw[0] != '{' {
		return nil, errors.New("invalid_request: arguments are not valid")
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return nil, errors.New("invalid_request: arguments are not valid")
	}
	for key := range obj {
		if !allowed[key] {
			return nil, errors.New("invalid_request: arguments are not valid")
		}
	}
	return obj, nil
}

func jsonString(raw json.RawMessage) (string, bool) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '"' {
		return "", false
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", false
	}
	return s, true
}

func jsonStringOrNull(raw json.RawMessage) (*string, bool) {
	raw = bytes.TrimSpace(raw)
	if bytes.Equal(raw, []byte("null")) {
		return nil, true
	}
	s, ok := jsonString(raw)
	if !ok {
		return nil, false
	}
	return &s, true
}

func projectName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || utf8.RuneCountInString(name) > maxProjectName {
		return "", errors.New("invalid_request: name must be 1 to 64 characters")
	}
	return name, nil
}

func checkProjectDescription(description *string) error {
	if description == nil {
		return nil
	}
	if utf8.RuneCountInString(*description) > maxProjectDescription {
		return errors.New("invalid_request: description must be at most 500 characters")
	}
	return nil
}

func checkProjectRules(rules string) error {
	if utf8.RuneCountInString(rules) > maxProjectRules {
		return errors.New("invalid_request: rules must be at most 10000 characters")
	}
	return nil
}

func jsonInt(raw json.RawMessage) (int, bool) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] < '0' || raw[0] > '9' {
		return 0, false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var n json.Number
	if err := dec.Decode(&n); err != nil {
		return 0, false
	}
	i, err := n.Int64()
	if err != nil || i < 0 || i > int64(^uint(0)>>1) {
		return 0, false
	}
	return int(i), true
}

func findListedProject(projects []board.Project, id string) (board.Project, bool) {
	for _, project := range projects {
		if project.ID == id {
			return project, true
		}
	}
	return board.Project{}, false
}

func storedDescription(description *string) *string {
	if description == nil || *description == "" {
		return nil
	}
	return description
}

func projectRulesResult(res *mcp.CallToolResult, out projectRulesAnswer) (*mcp.CallToolResult, error) {
	return marshalToolResult(res, out)
}

func marshalToolResult(res *mcp.CallToolResult, out any) (*mcp.CallToolResult, error) {
	if res == nil {
		res = &mcp.CallToolResult{}
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	res.StructuredContent = json.RawMessage(raw)
	if res.Content == nil {
		res.Content = []mcp.Content{&mcp.TextContent{Text: string(raw)}}
	}
	return res, nil
}
