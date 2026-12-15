package items

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Izmno/assemble/pkg/item" // pragma: allowlist secret
)

const (
	// MaxProperties is the most keys one item may have after a merge.
	MaxProperties = 30
	// KindText is a string of 1 to 500 characters.
	KindText = "text"
	// KindNumber is a finite JSON number, stored as it was written.
	KindNumber = "number"
	// KindBoolean is yes or no.
	KindBoolean = "boolean"
	// KindLink is an absolute http or https URL.
	KindLink = "link"

	maxPropertyText = 500
	maxPropertyURL  = 2000
)

// Properties is an item's named values. An empty map means there are none.
type Properties map[string]Value

// Value is one property. Number is the JSON number as it was written.
type Value struct {
	Kind   string
	Text   string
	Number string
	Bool   bool
	URL    string
}

var (
	propertyKey       = regexp.MustCompile(`^[a-z][a-zA-Z0-9]{0,39}$`)
	errPropertyType   = errors.New("must be a string, number, boolean or {url}")
	errPropertyText   = errors.New("must be 1 to 500 characters")
	errPropertyNumber = errors.New("must be a finite number")
	errPropertyURL    = errors.New("must be an absolute http or https URL of at most 2000 characters")
)

// SetProperties merges raw JSON values onto the item. A null value removes
// its key. The request is checked before anything is stored. An unknown user
// is ErrNotFound. An unknown item is ErrItemNotFound.
func (s *Service) SetProperties(ctx context.Context, id, userID string, raw map[string]json.RawMessage) (Item, error) {
	userID, err := actingUser(userID)
	if err != nil {
		return Item{}, err
	}
	patch, err := parsePatch(raw)
	if err != nil {
		return Item{}, err
	}
	cur, names, err := s.actor(ctx, id, userID)
	if err != nil {
		return Item{}, err
	}
	at := s.now().UTC().Truncate(time.Microsecond)
	rec, err := s.store.MergeProperties(ctx, id, at, patch)
	if err != nil {
		return Item{}, err
	}
	return toItem(rec, names[cur.UserID]), nil
}

// Properties reads the named items' properties in one query. An id with none
// is absent from the map.
func (s *Service) Properties(ctx context.Context, ids []string) (map[string]Properties, error) {
	if len(ids) == 0 {
		return map[string]Properties{}, nil
	}
	found, err := s.store.ListProperties(ctx, ids)
	if err != nil {
		return nil, err
	}
	if found == nil {
		found = map[string]Properties{}
	}
	for id, props := range found {
		found[id] = copyProperties(props)
	}
	return found, nil
}

// ApplyProperties merges patch onto cur. A nil value removes the key.
// More than MaxProperties keys is *item.Invalid and cur is left unused.
// changed is false when every named value was already stored that way.
func ApplyProperties(cur Properties, patch map[string]*Value) (Properties, bool, error) {
	next := copyProperties(cur)
	changed := false
	for key, value := range patch {
		if value == nil {
			if _, ok := next[key]; ok {
				delete(next, key)
				changed = true
			}
			continue
		}
		if old, ok := next[key]; ok && old.same(*value) {
			continue
		}
		next[key] = *value
		changed = true
	}
	if len(next) > MaxProperties {
		return nil, false, &item.Invalid{Message: "at most 30 properties per item"}
	}
	return next, changed, nil
}

// EncodeProperty is the kind and stored text of a value.
func EncodeProperty(v Value) (kind, raw string) {
	switch v.Kind {
	case KindText:
		return v.Kind, v.Text
	case KindNumber:
		return v.Kind, v.Number
	case KindBoolean:
		if v.Bool {
			return v.Kind, "true"
		}
		return v.Kind, "false"
	default:
		return KindLink, v.URL
	}
}

// DecodeProperty rebuilds a value from its stored kind and text.
func DecodeProperty(kind, raw string) (Value, error) {
	switch kind {
	case KindText:
		return Value{Kind: kind, Text: raw}, nil
	case KindNumber:
		return Value{Kind: kind, Number: raw}, nil
	case KindBoolean:
		return Value{Kind: kind, Bool: raw == "true"}, nil
	case KindLink:
		return Value{Kind: kind, URL: raw}, nil
	default:
		return Value{}, errors.New("unknown property kind")
	}
}

func (v Value) same(o Value) bool {
	if v.Kind != o.Kind {
		return false
	}
	switch v.Kind {
	case KindText:
		return v.Text == o.Text
	case KindNumber:
		return v.Number == o.Number
	case KindBoolean:
		return v.Bool == o.Bool
	default:
		return v.URL == o.URL
	}
}

func copyProperties(in Properties) Properties {
	out := make(Properties, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func parsePatch(raw map[string]json.RawMessage) (map[string]*Value, error) {
	if raw == nil {
		return nil, &item.Invalid{Message: "properties is required"}
	}
	keys := make([]string, 0, len(raw))
	for key := range raw {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make(map[string]*Value, len(keys))
	for _, key := range keys {
		if !propertyKey.MatchString(key) {
			return nil, propertyError(key, "invalid key")
		}
		value, err := parseValue(raw[key])
		if err != nil {
			return nil, propertyError(key, err.Error())
		}
		out[key] = value
	}
	return out, nil
}

func propertyError(key, reason string) error {
	return &item.Invalid{Message: "property " + key + ": " + reason}
}

func parseValue(raw json.RawMessage) (*Value, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return nil, errPropertyType
	}
	if bytes.Equal(raw, []byte("null")) {
		return nil, nil
	}
	switch raw[0] {
	case '"':
		var text string
		if err := json.Unmarshal(raw, &text); err != nil {
			return nil, errPropertyType
		}
		if text == "" || utf8.RuneCountInString(text) > maxPropertyText {
			return nil, errPropertyText
		}
		return &Value{Kind: KindText, Text: text}, nil
	case 't', 'f':
		var yes bool
		if err := json.Unmarshal(raw, &yes); err != nil {
			return nil, errPropertyType
		}
		return &Value{Kind: KindBoolean, Bool: yes}, nil
	case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		var number json.Number
		if err := dec.Decode(&number); err != nil {
			return nil, errPropertyType
		}
		parsed, err := number.Float64()
		if err != nil || math.IsInf(parsed, 0) || math.IsNaN(parsed) {
			return nil, errPropertyNumber
		}
		return &Value{Kind: KindNumber, Number: number.String()}, nil
	case '{':
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(raw, &obj); err != nil || len(obj) != 1 {
			return nil, errPropertyType
		}
		urlRaw, ok := obj["url"]
		if !ok {
			return nil, errPropertyType
		}
		var link string
		if err := json.Unmarshal(urlRaw, &link); err != nil {
			return nil, errPropertyType
		}
		if !validPropertyURL(link) {
			return nil, errPropertyURL
		}
		return &Value{Kind: KindLink, URL: link}, nil
	default:
		return nil, errPropertyType
	}
}

func validPropertyURL(raw string) bool {
	if raw == "" || utf8.RuneCountInString(raw) > maxPropertyURL {
		return false
	}
	parsed, err := url.Parse(raw)
	if err != nil || !parsed.IsAbs() || parsed.Host == "" {
		return false
	}
	if port := parsed.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n > 65535 {
			return false
		}
	}
	return strings.EqualFold(parsed.Scheme, "http") || strings.EqualFold(parsed.Scheme, "https")
}
