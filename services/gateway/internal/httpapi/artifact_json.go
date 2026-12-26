package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

type createArtifactFields struct {
	Content     json.RawMessage `json:"content"`
	TypeID      json.RawMessage `json:"typeId"`
	TypeVersion json.RawMessage `json:"typeVersion"`
}

type addArtifactVersionFields struct {
	Content json.RawMessage `json:"content"`
}

type forwardedArtifact struct {
	Content     string          `json:"content"`
	TypeID      json.RawMessage `json:"typeId,omitempty"`
	TypeVersion json.RawMessage `json:"typeVersion,omitempty"`
}

type forwardedAddArtifactVersion struct {
	Content string `json:"content"`
}

// parseCreateArtifact checks the public body and returns the decoded content
// plus a JSON object to forward. Invalid UTF-8 and unpaired surrogate escapes
// are rejected; encoding/json would otherwise replace them with U+FFFD.
func parseCreateArtifact(body []byte) (string, []byte, error) {
	if !utf8.Valid(body) {
		return "", nil, errors.New("invalid utf-8")
	}
	if err := rejectUnpairedSurrogates(body); err != nil {
		return "", nil, err
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return "", nil, errors.New("expected object")
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	var raw createArtifactFields
	if err := dec.Decode(&raw); err != nil {
		return "", nil, err
	}
	if dec.More() {
		return "", nil, errors.New("trailing json")
	}
	content, err := jsonUTF8String(raw.Content)
	if err != nil {
		return "", nil, err
	}
	forwarded, err := encodeForwardedArtifact(forwardedArtifact{
		Content:     content,
		TypeID:      bytes.TrimSpace(raw.TypeID),
		TypeVersion: bytes.TrimSpace(raw.TypeVersion),
	})
	if err != nil {
		return "", nil, err
	}
	return content, forwarded, nil
}

// parseAddArtifactVersion checks the public body and returns the decoded
// content plus a JSON object to forward. Empty content is forwarded so the
// artifacts service can reject it. Invalid UTF-8 and unpaired surrogate
// escapes are rejected; encoding/json would otherwise replace them with U+FFFD.
func parseAddArtifactVersion(body []byte) (string, []byte, error) {
	if !utf8.Valid(body) {
		return "", nil, errors.New("invalid utf-8")
	}
	if err := rejectUnpairedSurrogates(body); err != nil {
		return "", nil, err
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return "", nil, errors.New("expected object")
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	var raw addArtifactVersionFields
	if err := dec.Decode(&raw); err != nil {
		return "", nil, err
	}
	if dec.More() {
		return "", nil, errors.New("trailing json")
	}
	content, err := jsonUTF8String(raw.Content)
	if err != nil {
		return "", nil, err
	}
	forwarded, err := encodeForwardedAddArtifactVersion(forwardedAddArtifactVersion{Content: content})
	if err != nil {
		return "", nil, err
	}
	return content, forwarded, nil
}

func encodeForwardedArtifact(v forwardedArtifact) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

func encodeForwardedAddArtifactVersion(v forwardedAddArtifactVersion) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

func jsonUTF8String(raw json.RawMessage) (string, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) < 2 || raw[0] != '"' {
		return "", errors.New("expected string")
	}
	var b strings.Builder
	i := 1
	for i < len(raw) {
		c := raw[i]
		if c == '"' {
			if i != len(raw)-1 {
				return "", errors.New("expected string")
			}
			return b.String(), nil
		}
		if c == '\\' {
			next, err := decodeJSONEscape(raw, i, &b)
			if err != nil {
				return "", err
			}
			i = next
			continue
		}
		if c < 0x20 {
			return "", errors.New("invalid string")
		}
		r, size := utf8.DecodeRune(raw[i:])
		if r == utf8.RuneError && size == 1 {
			return "", errors.New("invalid utf-8")
		}
		b.WriteRune(r)
		i += size
	}
	return "", errors.New("expected string")
}

func decodeJSONEscape(raw []byte, i int, b *strings.Builder) (int, error) {
	if i+1 >= len(raw) {
		return 0, errors.New("invalid escape")
	}
	switch raw[i+1] {
	case '"', '\\', '/':
		b.WriteByte(raw[i+1])
		return i + 2, nil
	case 'b':
		b.WriteByte('\b')
		return i + 2, nil
	case 'f':
		b.WriteByte('\f')
		return i + 2, nil
	case 'n':
		b.WriteByte('\n')
		return i + 2, nil
	case 'r':
		b.WriteByte('\r')
		return i + 2, nil
	case 't':
		b.WriteByte('\t')
		return i + 2, nil
	case 'u':
		return decodeJSONUnicodeEscape(raw, i, b)
	default:
		return 0, errors.New("invalid escape")
	}
}

func decodeJSONUnicodeEscape(raw []byte, i int, b *strings.Builder) (int, error) {
	r, next, err := readJSONHex4(raw, i)
	if err != nil {
		return 0, err
	}
	if utf16.IsSurrogate(rune(r)) {
		if r < 0xDC00 && next+6 <= len(raw) && raw[next] == '\\' && raw[next+1] == 'u' {
			low, after, err := readJSONHex4(raw, next)
			if err != nil {
				return 0, err
			}
			combined := utf16.DecodeRune(rune(r), rune(low))
			if combined == utf8.RuneError {
				return 0, errors.New("unpaired surrogate")
			}
			b.WriteRune(combined)
			return after, nil
		}
		return 0, errors.New("unpaired surrogate")
	}
	b.WriteRune(rune(r))
	return next, nil
}

func readJSONHex4(raw []byte, i int) (uint16, int, error) {
	if i+6 > len(raw) || raw[i] != '\\' || raw[i+1] != 'u' {
		return 0, 0, errors.New("invalid escape")
	}
	v, err := strconv.ParseUint(string(raw[i+2:i+6]), 16, 16)
	if err != nil {
		return 0, 0, err
	}
	return uint16(v), i + 6, nil
}

// rejectUnpairedSurrogates walks JSON strings and rejects unpaired UTF-16
// surrogate escapes anywhere in the body, including typeId.
func rejectUnpairedSurrogates(body []byte) error {
	inString := false
	escape := false
	for i := 0; i < len(body); i++ {
		c := body[i]
		if !inString {
			if c == '"' {
				inString = true
			}
			continue
		}
		if escape {
			escape = false
			if c != 'u' {
				continue
			}
			r, next, err := readJSONHex4(body, i-1)
			if err != nil {
				return err
			}
			if utf16.IsSurrogate(rune(r)) {
				if r >= 0xDC00 {
					return errors.New("unpaired surrogate")
				}
				if next+6 > len(body) || body[next] != '\\' || body[next+1] != 'u' {
					return errors.New("unpaired surrogate")
				}
				low, after, err := readJSONHex4(body, next)
				if err != nil {
					return err
				}
				if utf16.DecodeRune(rune(r), rune(low)) == utf8.RuneError {
					return errors.New("unpaired surrogate")
				}
				i = after - 1
				continue
			}
			i = next - 1
			continue
		}
		if c == '\\' {
			escape = true
			continue
		}
		if c == '"' {
			inString = false
		}
	}
	return nil
}
