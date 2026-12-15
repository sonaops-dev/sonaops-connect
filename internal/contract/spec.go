package contract

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const VersionChannel = "sonaops:release"

type Envelope struct {
	Code      string    `json:"code"`
	Message   string    `json:"message"`
	Timestamp time.Time `json:"timestamp"`
	RequestID string    `json:"request_id"`
	Data      any       `json:"data"`
	Details   any       `json:"details,omitempty"`
}

type Field struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Type     string `json:"type,omitempty"`
	Required bool   `json:"required,omitempty"`
}

type ErrorRule struct {
	UpstreamStatus int    `json:"upstream_status"`
	Status         int    `json:"status"`
	Code           string `json:"code"`
	Message        string `json:"message"`
}

type Route struct {
	ID             string      `json:"id,omitempty"`
	Name           string      `json:"name"`
	Description    string      `json:"description,omitempty"`
	GroupID        string      `json:"group_id"`
	Group          string      `json:"group,omitempty"`
	UpstreamID     string      `json:"upstream_id"`
	Target         string      `json:"target,omitempty"`
	Method         string      `json:"method"`
	Path           string      `json:"path"`
	UpstreamMethod string      `json:"upstream_method"`
	UpstreamPath   string      `json:"upstream_path"`
	TimeoutMS      int         `json:"timeout_ms"`
	RatePerMinute  int         `json:"rate_per_minute"`
	Request        []Field     `json:"request"`
	Response       []Field     `json:"response"`
	Errors         []ErrorRule `json:"errors"`
}

var token = regexp.MustCompile("^[-_A-Za-z0-9]{1,80}$")
var code = regexp.MustCompile("^[A-Z][A-Z0-9_]{1,63}$")

func Identifier(s string) bool { return token.MatchString(s) }

func Segment(s string) bool {
	return utf8.ValidString(s) && len(s) <= 256 && s != "." && s != ".." && s != "" &&
		!strings.ContainsAny(s, "/\\\x00\r\n")
}

func pattern(s string) ([]string, error) {
	if !strings.HasPrefix(s, "/") || len(s) > 512 || strings.Contains(s, "//") {
		return nil, errors.New("invalid path")
	}
	if s == "/" {
		return nil, nil
	}
	segments := strings.Split(s[1:], "/")
	seen := map[string]bool{}
	for _, v := range segments {
		if strings.HasPrefix(v, "{") && strings.HasSuffix(v, "}") {
			key := v[1 : len(v)-1]
			if !Identifier(key) || seen[key] {
				return nil, errors.New("invalid or repeated path parameter")
			}
			seen[key] = true
			continue
		}
		if !Identifier(v) && !(strings.Contains(v, ".") && Segment(v) && !strings.ContainsAny(v, "?#%{} ")) {
			return nil, errors.New("invalid literal path segment")
		}
	}
	return segments, nil
}

func Validate(r Route) error {
	if strings.TrimSpace(r.Name) == "" || len(r.Name) > 120 || len(r.Description) > 4000 {
		return errors.New("invalid API name or description")
	}
	if !slices.Contains([]string{"GET", "POST", "PUT", "PATCH", "DELETE"}, r.Method) ||
		!slices.Contains([]string{"GET", "POST", "PUT", "PATCH", "DELETE"}, r.UpstreamMethod) {
		return errors.New("unsupported HTTP method")
	}
	public, err := pattern(r.Path)
	if err != nil || len(public) < 2 || public[0] != "openapi" {
		return errors.New("public path must start with /openapi/")
	}
	upstream, err := pattern(r.UpstreamPath)
	if err != nil {
		return err
	}
	if r.TimeoutMS < 100 || r.TimeoutMS > 10000 || r.RatePerMinute < 1 || r.RatePerMinute > 60000 {
		return errors.New("timeout or rate limit outside supported range")
	}
	if len(r.Request) > 64 || len(r.Response) > 64 || len(r.Errors) > 64 {
		return errors.New("too many mapping rules")
	}
	destinations := []string{}
	for _, f := range r.Request {
		if err := requestField(f, public, upstream); err != nil {
			return err
		}
		destinations = append(destinations, f.To)
	}
	if err := uniquePaths(destinations); err != nil {
		return err
	}
	for _, part := range upstream {
		if name, ok := strings.CutPrefix(part, "{"); ok && !slices.Contains(destinations, "path."+strings.TrimSuffix(name, "}")) {
			return errors.New("an upstream path variable has no mapping")
		}
	}
	destinations = nil
	for _, f := range r.Response {
		if !fieldPath(f.From) || !fieldPath(f.To) || f.Required || f.Type != "" {
			return errors.New("invalid response field mapping")
		}
		destinations = append(destinations, f.To)
	}
	if err := uniquePaths(destinations); err != nil {
		return err
	}
	seen := map[int]bool{}
	for _, e := range r.Errors {
		if e.UpstreamStatus < 400 || e.UpstreamStatus > 599 || e.Status < 400 || e.Status > 599 ||
			!code.MatchString(e.Code) || len(e.Message) < 1 || len(e.Message) > 200 || seen[e.UpstreamStatus] {
			return errors.New("invalid or duplicate error mapping")
		}
		seen[e.UpstreamStatus] = true
	}
	return nil
}

func requestField(f Field, public, upstream []string) error {
	from, fromKey, _ := strings.Cut(f.From, ".")
	to, toKey, _ := strings.Cut(f.To, ".")
	if !validSource(from, fromKey, public) || !validSource(to, toKey, upstream) {
		return fmt.Errorf("invalid mapping %q to %q", f.From, f.To)
	}
	if !slices.Contains([]string{"", "string", "integer", "number", "boolean", "object", "array"}, f.Type) {
		return errors.New("unsupported field type")
	}
	if (to != "body" || from != "body") && (f.Type == "object" || f.Type == "array") {
		return errors.New("structured fields require body-to-body mapping")
	}
	if to == "path" && !f.Required {
		return errors.New("an upstream path field must be required")
	}
	return nil
}

func validSource(kind, key string, segments []string) bool {
	switch kind {
	case "body":
		return fieldPath(key)
	case "query":
		return Identifier(key)
	case "path":
		return slices.Contains(segments, "{"+key+"}")
	default:
		return false
	}
}

func fieldPath(s string) bool {
	parts := strings.Split(s, ".")
	if len(parts) > 8 {
		return false
	}
	for _, p := range parts {
		if !Identifier(p) || slices.Contains([]string{"__proto__", "constructor", "prototype"}, p) {
			return false
		}
	}
	return true
}

func uniquePaths(paths []string) error {
	slices.Sort(paths)
	for i := 1; i < len(paths); i++ {
		a, b := paths[i-1], paths[i]
		if a == b || strings.HasPrefix(b, a+".") {
			return errors.New("mapping destinations overlap")
		}
	}
	return nil
}

func Shape(r Route) string {
	parts, _ := pattern(r.Path)
	for i, p := range parts {
		if strings.HasPrefix(p, "{") {
			parts[i] = "{}"
		}
	}
	return r.Method + " /" + strings.Join(parts, "/")
}

func Match(route Route, req *http.Request) (map[string]string, bool) {
	if route.Method != req.Method {
		return nil, false
	}
	encoded := strings.Split(strings.TrimPrefix(req.URL.EscapedPath(), "/"), "/")
	parts := strings.Split(route.Path[1:], "/")
	if len(parts) != len(encoded) {
		return nil, false
	}
	fields := map[string]string{}
	for i, raw := range encoded {
		v, err := url.PathUnescape(raw)
		if err != nil || !Segment(v) {
			return nil, false
		}
		if strings.HasPrefix(parts[i], "{") {
			fields[parts[i][1:len(parts[i])-1]] = v
		} else if parts[i] != v {
			return nil, false
		}
	}
	return fields, true
}
