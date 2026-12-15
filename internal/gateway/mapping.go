package gateway

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/sonaops/sonaops-openapi/internal/contract"
)

const maxPayload = 1 << 20

type inputError struct {
	status  int
	code    string
	message string
	field   string
}

type mappedRequest struct {
	body  map[string]any
	query url.Values
	path  map[string]string
}

func mapRequest(w http.ResponseWriter, r *http.Request, path map[string]string, fields []contract.Field) (mappedRequest, *inputError) {
	out := mappedRequest{body: map[string]any{}, query: url.Values{}, path: map[string]string{}}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(r.URL.RawQuery) > 8192 {
		return out, &inputError{400, "INVALID_QUERY", "Invalid request query", ""}
	}

	var body map[string]any
	if r.Body != nil {
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxPayload))
		if err != nil {
			var size *http.MaxBytesError
			if errors.As(err, &size) {
				return out, &inputError{413, "PAYLOAD_TOO_LARGE", "Request body is too large", ""}
			}
			return out, &inputError{400, "INVALID_BODY", "Could not read request body", ""}
		}
		if len(raw) > 0 {
			if !jsonContentType(r.Header.Get("Content-Type")) {
				return out, &inputError{415, "UNSUPPORTED_MEDIA_TYPE", "Request body must be JSON", ""}
			}
			body, err = jsonObject(raw)
			if err != nil {
				return out, &inputError{400, "INVALID_BODY", "Request body must contain one JSON object", ""}
			}
		}
	}

	for _, field := range fields {
		src, srcKey, _ := strings.Cut(field.From, ".")
		dest, destKey, _ := strings.Cut(field.To, ".")
		var value any
		var exists bool
		switch src {
		case "path":
			value, exists = path[srcKey]
		case "query":
			values := query[srcKey]
			if len(values) > 1 {
				return out, &inputError{400, "INVALID_FIELD", "Query field must appear once", field.From}
			}
			if len(values) == 1 {
				value, exists = values[0], true
			}
		case "body":
			value, exists = lookup(body, srcKey)
		}
		if !exists {
			if field.Required {
				return out, &inputError{400, "MISSING_FIELD", "Required field is missing", field.From}
			}
			continue
		}
		value, valid := cast(value, field.Type, src == "path" || src == "query")
		if !valid {
			return out, &inputError{400, "INVALID_FIELD", "Field type is invalid", field.From}
		}
		switch dest {
		case "body":
			setPath(out.body, destKey, value)
		case "path", "query":
			scalar, ok := scalarString(value)
			if !ok || (dest == "path" && !contract.Segment(scalar)) {
				return out, &inputError{400, "INVALID_FIELD", "Field cannot be used as a path or query value", field.From}
			}
			if dest == "path" {
				out.path[destKey] = scalar
			} else {
				out.query.Set(destKey, scalar)
			}
		}
	}
	return out, nil
}

func jsonContentType(s string) bool {
	kind, _, err := mime.ParseMediaType(s)
	return err == nil && (kind == "application/json" ||
		(strings.HasPrefix(kind, "application/") && strings.HasSuffix(kind, "+json")))
}

func jsonObject(raw []byte) (map[string]any, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var object map[string]any
	if err := decoder.Decode(&object); err != nil || object == nil || !errors.Is(decoder.Decode(new(any)), io.EOF) {
		return nil, errors.New("expected one JSON object")
	}
	return object, nil
}

func lookup(object map[string]any, path string) (any, bool) {
	key, rest, nested := strings.Cut(path, ".")
	value, exists := object[key]
	if !exists || !nested {
		return value, exists
	}
	child, ok := value.(map[string]any)
	if !ok {
		return nil, false
	}
	return lookup(child, rest)
}

func setPath(object map[string]any, path string, value any) {
	key, rest, nested := strings.Cut(path, ".")
	if !nested {
		object[key] = value
		return
	}
	child, ok := object[key].(map[string]any)
	if !ok {
		child = map[string]any{}
		object[key] = child
	}
	setPath(child, rest, value)
}

var numberPattern = regexp.MustCompile("^(-?(0|[1-9][0-9]*))(\\.[0-9]+)?([eE][+-]?[0-9]+)?$")

func cast(value any, kind string, textInput bool) (any, bool) {
	switch kind {
	case "":
		return value, true
	case "string":
		_, ok := value.(string)
		return value, ok
	case "boolean":
		if textInput {
			switch value {
			case "true":
				return true, true
			case "false":
				return false, true
			}
		}
		_, ok := value.(bool)
		return value, ok
	case "integer", "number":
		if textInput {
			str := value.(string)
			if !numberPattern.MatchString(str) {
				return nil, false
			}
			value = json.Number(str)
		}
		number, ok := value.(json.Number)
		if !ok {
			return nil, false
		}
		if kind == "integer" {
			_, err := number.Int64()
			return number, err == nil
		}
		_, err := number.Float64()
		return number, err == nil
	case "object":
		_, ok := value.(map[string]any)
		return value, ok
	case "array":
		_, ok := value.([]any)
		return value, ok
	default:
		return nil, false
	}
}

func scalarString(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		return typed, true
	case json.Number:
		return string(typed), true
	case bool:
		return strconv.FormatBool(typed), true
	default:
		return "", false
	}
}

func selectResponse(body map[string]any, fields []contract.Field) map[string]any {
	out := map[string]any{}
	for _, field := range fields {
		value, exists := lookup(body, field.From)
		if exists {
			setPath(out, field.To, value)
		}
	}
	return out
}
