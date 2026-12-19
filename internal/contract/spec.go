package contract

import (
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const VersionChannel = "sonaops:release"
const AuthorizationChannel = "sonaops:authorization"
const PublicRoutePrefix = "/api/"

type Envelope struct {
	Code      string    `json:"code"`
	Message   string    `json:"message"`
	Timestamp time.Time `json:"timestamp"`
	RequestID string    `json:"request_id"`
	Data      any       `json:"data"`
	Details   any       `json:"details,omitempty"`
}

type Route struct {
	WebSocketPolicy *WebSocketPolicy  `json:"websocket_policy,omitempty"`
	ConsumerVersion *ConsumerVersion  `json:"consumer_version,omitempty"`
	Task            *TaskOperation    `json:"task,omitempty"`
	TransferPolicy  *TransferPolicy   `json:"transfer_policy,omitempty"`
	SchemaCatalog   []SchemaRevision  `json:"-"`
	Governance      *GovernanceLimits `json:"governance,omitempty"`
	CallPolicy      *CallPolicy       `json:"call_policy,omitempty"`
	StreamPolicy    *StreamPolicy     `json:"stream_policy,omitempty"`
	ID              string            `json:"id,omitempty"`
	Name            string            `json:"name"`
	Description     string            `json:"description,omitempty"`
	ProductID       string            `json:"product_id,omitempty"`
	Product         string            `json:"product,omitempty"`
	GroupID         string            `json:"group_id"`
	Group           string            `json:"group,omitempty"`
	ServiceID       string            `json:"service_id"`
	Method          string            `json:"method"`
	Path            string            `json:"path"`
	ServiceMethod   string            `json:"service_method"`
	ServicePath     string            `json:"service_path"`
	TimeoutMS       int               `json:"timeout_ms"`
	RatePerMinute   int               `json:"rate_per_minute"`
	RequestMode     string            `json:"request_mode"`
	ResponseMode    string            `json:"response_mode"`
	PublicRequest   RequestSpec       `json:"public_request"`
	ServiceRequest  RequestSpec       `json:"service_request"`
	Bindings        []Binding         `json:"bindings"`
	PublicResponse  ResponseSpec      `json:"public_response"`
	Outcome         Outcome           `json:"outcome"`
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

func validateRoute(r Route, inbound bool) error {
	if !inbound && (strings.HasPrefix(r.Path, WebhookPublicPathPrefix) || r.Path == "/api/webhooks") {
		return errors.New("the /api/webhooks path is reserved for inbound endpoints")
	}
	if err := r.ConsumerVersion.Validate(); err != nil {
		return err
	}
	if err := validateTask(r); err != nil {
		return err
	}
	if err := r.Governance.Validate(); err != nil {
		return err
	}
	if err := r.CallPolicy.Validate(r.Method, r.ServiceMethod, r.PublicResponse.Mode == "events" || r.PublicResponse.Mode == "records"); err != nil {
		return err
	}
	if strings.TrimSpace(r.Name) == "" || len(r.Name) > 120 || len(r.Description) > 4000 {
		return errors.New("invalid API name or description")
	}
	if !slices.Contains([]string{"GET", "POST", "PUT", "PATCH", "DELETE"}, r.Method) ||
		!slices.Contains([]string{"GET", "POST", "PUT", "PATCH", "DELETE"}, r.ServiceMethod) {
		return errors.New("unsupported HTTP method")
	}
	public, err := pattern(r.Path)
	if err != nil || len(public) < 2 || public[0] != "api" || public[1] == "api" {
		return errors.New("public path must use the /api/ prefix once")
	}
	if _, err := pattern(r.ServicePath); err != nil {
		return err
	}
	if (r.TimeoutMS != 0 && !within(r.TimeoutMS, 100, 10000)) ||
		(r.RatePerMinute != 0 && !within(r.RatePerMinute, 1, 60000)) {
		return errors.New("timeout or rate limit outside supported range")
	}
	return nil
}

func Validate(r Route) error {
	_, err := Compile(r)
	return err
}

func Overlaps(first, second Route) bool {
	if first.Method != second.Method {
		return false
	}
	left, _ := pattern(first.Path)
	right, _ := pattern(second.Path)
	if len(left) != len(right) {
		return false
	}
	for i, part := range left {
		if part != right[i] && !strings.HasPrefix(part, "{") && !strings.HasPrefix(right[i], "{") {
			return false
		}
	}
	return true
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
		if err != nil || !Segment(v) || i == 1 && v == "api" {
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
