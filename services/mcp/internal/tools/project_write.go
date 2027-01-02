package tools

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	maxProjectName        = 64
	maxProjectDescription = 500
	maxProjects           = 100
)

type projectAnswer struct {
	Project listedProject `json:"project" jsonschema:"The stored project. description is null when the project has none."`
}

func projectView(id, name string, description *string) listedProject {
	return listedProject{ID: id, Name: name, Description: description}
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

func storedDescription(description *string) *string {
	if description == nil || *description == "" {
		return nil
	}
	return description
}

func projectResult(res *mcp.CallToolResult, out projectAnswer) (*mcp.CallToolResult, error) {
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
