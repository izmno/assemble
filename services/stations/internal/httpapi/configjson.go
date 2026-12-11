package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"

	"github.com/Izmno/assemble/services/stations/internal/line" // pragma: allowlist secret
)

// nonNegativeInt matches a JSON number that is a base-10 integer of zero or
// more, without an exponent or a fractional part.
var nonNegativeInt = regexp.MustCompile(`^(0|[1-9][0-9]*)$`)

func decodeConfigUpdate(body []byte) (line.ConfigUpdate, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	var raw map[string]json.RawMessage
	if err := dec.Decode(&raw); err != nil {
		return line.ConfigUpdate{}, err
	}
	if dec.More() {
		return line.ConfigUpdate{}, errors.New("trailing json")
	}
	if err := rejectUnknown(raw, "guidelines", "builder", "inspector", "sendBack", "revision", "updatedAt"); err != nil {
		return line.ConfigUpdate{}, err
	}
	guidelines, err := requiredString(raw, "guidelines")
	if err != nil {
		return line.ConfigUpdate{}, err
	}
	builder, err := decodeBuilder(raw["builder"])
	if err != nil {
		return line.ConfigUpdate{}, err
	}
	inspector, err := decodeInspector(raw["inspector"])
	if err != nil {
		return line.ConfigUpdate{}, err
	}
	sendBack, err := requiredString(raw, "sendBack")
	if err != nil {
		return line.ConfigUpdate{}, err
	}
	revision, err := requiredRevision(raw["revision"])
	if err != nil {
		return line.ConfigUpdate{}, err
	}
	return line.ConfigUpdate{
		Guidelines: guidelines,
		Builder:    builder,
		Inspector:  inspector,
		SendBack:   sendBack,
		Revision:   revision,
	}, nil
}

func decodeBuilder(raw json.RawMessage) (line.Builder, error) {
	fields, err := objectFields(raw, "instructions")
	if err != nil {
		return line.Builder{}, err
	}
	instructions, err := requiredString(fields, "instructions")
	if err != nil {
		return line.Builder{}, err
	}
	return line.Builder{Instructions: instructions}, nil
}

func decodeInspector(raw json.RawMessage) (line.Inspector, error) {
	fields, err := objectFields(raw, "enabled", "instructions", "blocksApproval")
	if err != nil {
		return line.Inspector{}, err
	}
	enabled, err := requiredBool(fields, "enabled")
	if err != nil {
		return line.Inspector{}, err
	}
	instructions, err := requiredString(fields, "instructions")
	if err != nil {
		return line.Inspector{}, err
	}
	blocks, err := requiredBool(fields, "blocksApproval")
	if err != nil {
		return line.Inspector{}, err
	}
	return line.Inspector{
		Enabled:        enabled,
		Instructions:   instructions,
		BlocksApproval: blocks,
	}, nil
}

func objectFields(raw json.RawMessage, allowed ...string) (map[string]json.RawMessage, error) {
	if len(raw) == 0 || raw[0] != '{' {
		return nil, errors.New("expected object")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	var fields map[string]json.RawMessage
	if err := dec.Decode(&fields); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, errors.New("trailing json")
	}
	if err := rejectUnknown(fields, allowed...); err != nil {
		return nil, err
	}
	return fields, nil
}

func rejectUnknown(fields map[string]json.RawMessage, allowed ...string) error {
	known := make(map[string]struct{}, len(allowed))
	for _, key := range allowed {
		known[key] = struct{}{}
	}
	for key := range fields {
		if _, ok := known[key]; !ok {
			return errors.New("unknown field")
		}
	}
	return nil
}

func requiredString(fields map[string]json.RawMessage, key string) (string, error) {
	raw, ok := fields[key]
	if !ok || len(raw) == 0 || raw[0] != '"' {
		return "", errors.New("expected string")
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", err
	}
	return value, nil
}

func requiredBool(fields map[string]json.RawMessage, key string) (bool, error) {
	raw, ok := fields[key]
	if !ok {
		return false, errors.New("expected boolean")
	}
	switch string(bytes.TrimSpace(raw)) {
	case "true":
		return true, nil
	case "false":
		return false, nil
	default:
		return false, errors.New("expected boolean")
	}
}

func requiredRevision(raw json.RawMessage) (int, error) {
	token := bytes.TrimSpace(raw)
	if !nonNegativeInt.Match(token) {
		return 0, errors.New("expected revision")
	}
	n, err := strconv.Atoi(string(token))
	if err != nil {
		return 0, errors.New("expected revision")
	}
	return n, nil
}
