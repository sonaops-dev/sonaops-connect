package contract

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/mail"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxSchemaDepth = 8
	maxSchemaNodes = 256
	maxArrayItems  = 256
	maxValueDepth  = 40
	maxValueNodes  = 65536
)

var decimalPattern = regexp.MustCompile(`^(-?)(0|[1-9][0-9]*)(?:\.([0-9]+))?(?:[eE]([+-]?[0-9]+))?$`)
var allowedFormats = []string{"date", "date-time", "email", "uuid"}

func canonicalNumber(value json.Number) (json.Number, bool) {
	if len(value) > 1024 {
		return "", false
	}
	parts := decimalPattern.FindStringSubmatch(string(value))
	if parts == nil {
		return "", false
	}
	exponent := 0
	if parts[4] != "" {
		var err error
		exponent, err = strconv.Atoi(parts[4])
		if err != nil || exponent < -308 || exponent > 308 {
			return "", false
		}
	}
	digits := parts[2] + parts[3]
	position := len(parts[2]) + exponent
	withoutLeading := strings.TrimLeft(digits, "0")
	position -= len(digits) - len(withoutLeading)
	digits = strings.TrimRight(withoutLeading, "0")
	switch {
	case digits == "":
		return "0", true
	case position <= 0:
		return json.Number(parts[1] + "0." + strings.Repeat("0", -position) + digits), true
	case position >= len(digits):
		return json.Number(parts[1] + digits + strings.Repeat("0", position-len(digits))), true
	default:
		return json.Number(parts[1] + digits[:position] + "." + digits[position:]), true
	}
}

func rational(number json.Number) (*big.Rat, bool) {
	canonical, ok := canonicalNumber(number)
	if !ok {
		return nil, false
	}
	return new(big.Rat).SetString(string(canonical))
}

// DecodeJSON preserves decimal precision and rejects duplicate keys and oversized
// input trees before validation, including keys in an otherwise unknown object.
func DecodeJSON(raw []byte) (any, error) {
	if len(raw) > 1<<20 || !utf8.Valid(raw) {
		return nil, errors.New("JSON exceeds size limit or is invalid UTF-8")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	budget := maxValueNodes
	value, err := readJSON(decoder, 0, &budget, false)
	if err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("expected one JSON value")
	}
	return value, nil
}

func readJSON(decoder *json.Decoder, depth int, budget *int, normalizeNumbers bool) (any, error) {
	(*budget)--
	if depth > maxValueDepth || *budget < 0 {
		return nil, errors.New("JSON structure exceeds supported limits")
	}
	next, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	switch next {
	case json.Delim('{'):
		object := map[string]any{}
		for decoder.More() {
			token, err := decoder.Token()
			if err != nil {
				return nil, err
			}
			key := token.(string)
			if _, duplicate := object[key]; duplicate {
				return nil, errors.New("duplicate JSON object key")
			}
			object[key], err = readJSON(decoder, depth+1, budget, normalizeNumbers)
			if err != nil {
				return nil, err
			}
		}
		_, err := decoder.Token()
		return object, err
	case json.Delim('['):
		array := []any{}
		for decoder.More() {
			item, err := readJSON(decoder, depth+1, budget, normalizeNumbers)
			if err != nil {
				return nil, err
			}
			array = append(array, item)
		}
		_, err := decoder.Token()
		return array, err
	default:
		if number, isNumber := next.(json.Number); normalizeNumbers && isNumber {
			canonical, ok := canonicalNumber(number)
			if !ok {
				return nil, errors.New("JSON number exceeds supported range")
			}
			return canonical, nil
		}
		return next, nil
	}
}

func propertyName(name string) bool {
	return Identifier(name) && !slices.Contains([]string{"__proto__", "constructor", "prototype"}, name)
}

func valuePath(path string) ([]string, error) {
	if path == "" || path == "$" {
		return nil, nil
	}
	parts := strings.Split(path, ".")
	if len(parts) > maxSchemaDepth {
		return nil, errors.New("field path exceeds nesting limit")
	}
	for _, part := range parts {
		if !propertyName(part) {
			return nil, errors.New("invalid field path")
		}
	}
	return parts, nil
}

func lookupValue(root any, path []string) (any, bool) {
	for _, key := range path {
		object, ok := root.(map[string]any)
		if !ok {
			return nil, false
		}
		root, ok = object[key]
		if !ok {
			return nil, false
		}
	}
	return root, true
}

func checkSchema(s Schema, depth int, budget *int) error {
	(*budget)--
	if depth > maxSchemaDepth || *budget < 0 {
		return errors.New("schema exceeds shape limits")
	}
	if utf8.RuneCountInString(s.Description) > 1000 || !slices.Contains([]string{"object", "array", "string", "number", "integer", "boolean", "null"}, s.Type) ||
		(s.Nullable && s.Type == "null") {
		return errors.New("unsupported schema type or description")
	}
	if s.Type != "object" && (len(s.Properties) > 0 || len(s.Required) > 0) ||
		(s.Type == "array") != (s.Items != nil) ||
		s.Type != "array" && (s.MinItems != nil || s.MaxItems != nil) ||
		s.Type != "string" && (s.Format != "" || s.MinLength != nil || s.MaxLength != nil) ||
		s.Type != "number" && s.Type != "integer" && (s.Minimum != nil || s.Maximum != nil) {
		return errors.New("schema attributes do not match its type")
	}
	if len(s.Properties) > 64 || len(s.Enum) > 64 || len(s.Enum) > 0 && (s.Type == "object" || s.Type == "array") {
		return errors.New("unsupported properties or enum")
	}
	if !bounds(s.MinLength, s.MaxLength, 65536) || !bounds(s.MinItems, s.MaxItems, maxArrayItems) {
		return errors.New("invalid schema size bounds")
	}
	if s.Format != "" && !slices.Contains(allowedFormats, s.Format) {
		return errors.New("unsupported string format")
	}
	var min, max *big.Rat
	for _, pair := range []struct {
		text *json.Number
		out  **big.Rat
	}{{s.Minimum, &min}, {s.Maximum, &max}} {
		if pair.text != nil {
			var ok bool
			*pair.out, ok = rational(*pair.text)
			if !ok {
				return errors.New("invalid numeric bound")
			}
		}
	}
	if min != nil && max != nil && min.Cmp(max) > 0 {
		return errors.New("invalid numeric bounds")
	}
	seen := map[string]bool{}
	for _, name := range s.Required {
		if _, exists := s.Properties[name]; !exists || seen[name] {
			return errors.New("invalid required property")
		}
		seen[name] = true
	}
	for name, prop := range s.Properties {
		if !propertyName(name) {
			return errors.New("unsupported property name")
		}
		if err := checkSchema(prop, depth+1, budget); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	if s.Items != nil {
		if err := checkSchema(*s.Items, depth+1, budget); err != nil {
			return err
		}
	}
	enum := s.Enum
	s.Enum = nil
	enumValues := make([]any, 0, len(enum))
	for _, raw := range enum {
		value, err := DecodeJSON(raw)
		if err != nil || validateValue(s, value) != nil {
			return errors.New("invalid enum value")
		}
		for _, existing := range enumValues {
			if equalScalar(value, existing) {
				return errors.New("duplicate enum value")
			}
		}
		enumValues = append(enumValues, value)
	}
	return nil
}

func bounds(min, max *int, ceiling int) bool {
	return (min == nil || *min >= 0 && *min <= ceiling) &&
		(max == nil || *max >= 0 && *max <= ceiling) && (min == nil || max == nil || *min <= *max)
}

func withinBounds(size int, min, max *int, ceiling int) bool {
	return size <= ceiling && (min == nil || size >= *min) && (max == nil || size <= *max)
}

func validateValue(s Schema, value any) error {
	if value == nil {
		if (s.Nullable || s.Type == "null") && enumContains(s.Enum, value) {
			return nil
		}
		return errors.New("null is not allowed")
	}
	if !enumContains(s.Enum, value) {
		return errors.New("value is outside the allowed enum")
	}
	switch s.Type {
	case "string":
		text, ok := value.(string)
		if !ok || !withinBounds(utf8.RuneCountInString(text), s.MinLength, s.MaxLength, 65536) || !validFormat(text, s.Format) {
			return errors.New("expected a string matching its length and format")
		}
	case "boolean":
		if _, ok := value.(bool); !ok {
			return errors.New("expected a Boolean")
		}
	case "number", "integer":
		number, ok := value.(json.Number)
		if !ok {
			return errors.New("expected a number")
		}
		rat, ok := rational(number)
		if !ok || s.Type == "integer" && !rat.IsInt() {
			return errors.New("invalid numeric type")
		}
		if s.Minimum != nil {
			minimum, _ := rational(*s.Minimum)
			if rat.Cmp(minimum) < 0 {
				return errors.New("number is below minimum")
			}
		}
		if s.Maximum != nil {
			maximum, _ := rational(*s.Maximum)
			if rat.Cmp(maximum) > 0 {
				return errors.New("number exceeds maximum")
			}
		}
	case "object":
		object, ok := value.(map[string]any)
		if !ok {
			return errors.New("expected an object")
		}
		for key, child := range object {
			property, exists := s.Properties[key]
			if !exists {
				return errors.New("unknown object property")
			}
			if err := validateValue(property, child); err != nil {
				return fmt.Errorf("%s: %w", key, err)
			}
		}
		for _, key := range s.Required {
			if _, exists := object[key]; !exists {
				return fmt.Errorf("%s: required property is missing", key)
			}
		}
	case "array":
		items, ok := value.([]any)
		if !ok || !withinBounds(len(items), s.MinItems, s.MaxItems, maxArrayItems) {
			return errors.New("expected an array within its item bounds")
		}
		for _, item := range items {
			if err := validateValue(*s.Items, item); err != nil {
				return fmt.Errorf("array item: %w", err)
			}
		}
	default:
		return errors.New("expected null")
	}
	return nil
}

func enumContains(enum []json.RawMessage, value any) bool {
	if len(enum) == 0 {
		return true
	}
	for _, raw := range enum {
		item, _ := DecodeJSON(raw)
		if equalScalar(item, value) {
			return true
		}
	}
	return false
}

func equalScalar(left, right any) bool {
	switch typed := left.(type) {
	case json.Number:
		other, ok := right.(json.Number)
		if !ok {
			return false
		}
		a, aOK := canonicalNumber(typed)
		b, bOK := canonicalNumber(other)
		return aOK && bOK && a == b
	case string, bool, nil:
		switch right.(type) {
		case string, bool, nil:
			return left == right
		}
	}
	return false
}

func validFormat(value, format string) bool {
	switch format {
	case "date":
		_, err := time.Parse(time.DateOnly, value)
		return err == nil
	case "date-time":
		_, err := time.Parse(time.RFC3339Nano, value)
		return err == nil
	case "uuid":
		return uuidPattern.MatchString(value)
	case "email":
		address, err := mail.ParseAddress(value)
		return err == nil && address.Address == value
	default:
		return true
	}
}

// Bound the encoded result before the transport marshals it. A binding may
// reuse the same input many times, so the input limit alone is insufficient.
func withinJSONSize(value any) bool {
	remaining := (1 << 20) - 512
	var account func(any) bool
	account = func(value any) bool {
		switch item := value.(type) {
		case map[string]any:
			remaining -= 2 + len(item)
			for key, child := range item {
				raw, _ := json.Marshal(key)
				remaining -= len(raw) + 1
				if remaining < 0 || !account(child) {
					return false
				}
			}
		case []any:
			remaining -= 2 + len(item)
			for _, child := range item {
				if remaining < 0 || !account(child) {
					return false
				}
			}
		default:
			raw, err := json.Marshal(item)
			remaining -= len(raw)
			return err == nil && remaining >= 0
		}
		return remaining >= 0
	}
	return account(value)
}
