package gateway

import (
	"mime"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	maxAcceptBytes      = 8 << 10
	maxAcceptCandidates = 64
	maxAcceptParameters = 16
)

var acceptQuality = regexp.MustCompile(`^(0(\.[0-9]{0,3})?|1(\.0{0,3})?)$`)

type mediaRange struct {
	kind    string
	params  map[string]string
	quality float64
}

type acceptHeader struct {
	ranges  []mediaRange
	limited bool
}

func parseAccept(values []string) acceptHeader {
	if len(values) == 0 {
		return acceptHeader{ranges: []mediaRange{{kind: "*/*", quality: 1}}}
	}
	bytes := len(values) - 1
	for _, value := range values {
		bytes += len(value)
		if bytes > maxAcceptBytes {
			return acceptHeader{limited: true}
		}
	}
	var parsed acceptHeader
	remaining := maxAcceptCandidates
	for _, value := range values {
		entries, ok := splitMediaList(value, ',', remaining)
		if !ok {
			return acceptHeader{limited: true}
		}
		remaining -= len(entries)
		for _, entry := range entries {
			parts, ok := splitMediaList(entry, ';', maxAcceptParameters+1)
			if !ok {
				return acceptHeader{limited: true}
			}
			kind, params, err := mime.ParseMediaType(entry)
			major, minor, valid := strings.Cut(kind, "/")
			if err != nil || !valid || major == "*" && minor != "*" {
				continue
			}
			quality := mediaQuality(params, parts[1:])
			if charset, exists := params["charset"]; exists {
				params["charset"] = strings.ToLower(charset)
			}
			parsed.ranges = append(parsed.ranges, mediaRange{kind, params, quality})
		}
	}
	return parsed
}

// Separators inside a quoted media parameter are part of its value.
func splitMediaList(value string, separator byte, limit int) ([]string, bool) {
	var entries []string
	start := 0
	quoted, escaped := false, false
	for i := 0; i < len(value); i++ {
		switch {
		case escaped:
			escaped = false
		case quoted && value[i] == '\\':
			escaped = true
		case value[i] == '"':
			quoted = !quoted
		case !quoted && value[i] == separator:
			if len(entries) == limit {
				return nil, false
			}
			entries = append(entries, value[start:i])
			start = i + 1
		}
	}
	if len(entries) == limit {
		return nil, false
	}
	return append(entries, value[start:]), true
}

func mediaQuality(params map[string]string, parts []string) float64 {
	_, hasQuality := params["q"]
	if !hasQuality {
		return 1
	}
	delete(params, "q")
	for _, part := range parts {
		name, weight, ok := strings.Cut(part, "=")
		if ok && strings.EqualFold(strings.TrimSpace(name), "q") {
			weight = strings.TrimSpace(weight)
			if !acceptQuality.MatchString(weight) {
				return 0
			}
			quality, _ := strconv.ParseFloat(weight, 64)
			return quality
		}
	}
	return 0
}

func (r mediaRange) specificity(kind string) int {
	switch {
	case r.kind == kind:
		return 2
	case r.kind == "*/*":
		return 0
	default:
		major, _, _ := strings.Cut(kind, "/")
		if r.kind == major+"/*" {
			return 1
		}
		return -1
	}
}

func (r mediaRange) matchesParameters(params map[string]string) bool {
	for name, want := range r.params {
		got, exists := params[name]
		if !exists {
			return false
		}
		if name == "charset" && strings.EqualFold(want, got) {
			continue
		}
		if want != got {
			return false
		}
	}
	return true
}

type mediaPreference struct {
	value       string
	params      map[string]string
	quality     float64
	specificity int
	paramCount  int
}

func (p mediaPreference) moreSpecific(other mediaPreference) bool {
	return p.specificity > other.specificity ||
		p.specificity == other.specificity && p.paramCount > other.paramCount
}

// The most specific matching range determines quality. Equally specific
// exclusions take precedence, then the higher positive preference wins.
func (a acceptHeader) preference(kind string, params map[string]string) mediaPreference {
	best := mediaPreference{specificity: -1}
	for _, r := range a.ranges {
		specificity := r.specificity(kind)
		if specificity < 0 || !r.matchesParameters(params) {
			continue
		}
		candidate := mediaPreference{quality: r.quality, specificity: specificity, paramCount: len(r.params)}
		if candidate.moreSpecific(best) ||
			(!best.moreSpecific(candidate) && (candidate.quality == 0 || best.quality != 0 && candidate.quality > best.quality)) {
			best = candidate
		}
	}
	return best
}

type responseMedia struct {
	outbound string
	rawKinds []string
	client   acceptHeader
	limited  bool
}

func (item *route) negotiateResponse(w http.ResponseWriter, r *http.Request, record *callRecord) bool {
	item.media = parseAccept(r.Header.Values("Accept")).negotiate(item)
	if item.media.limited {
		record.terminate(reasonRequestRejected)
		record.respond(w, http.StatusRequestHeaderFieldsTooLarge, "ACCEPT_LIMIT_EXCEEDED", "Requested media preferences exceed negotiation limits", nil, nil)
		return false
	}
	if item.media.header() == "" {
		record.terminate(reasonRequestRejected)
		record.respond(w, http.StatusNotAcceptable, "NOT_ACCEPTABLE", "Requested response media type is unavailable", nil, nil)
		return false
	}
	return true
}

func (a acceptHeader) negotiate(item *route) responseMedia {
	if a.limited {
		return responseMedia{limited: true}
	}
	if item.plan.DirectResponse() {
		return a.negotiateJSON()
	}
	if !item.plan.IsRawResponse() {
		kind := "application/json"
		if item.plan.IsStream() {
			kind = item.plan.StreamMediaType()
		}
		if a.preference(kind, map[string]string{"charset": "utf-8"}).quality == 0 {
			return responseMedia{}
		}
		// The gateway generates the fixed public representation. Upstream
		// media are set and validated independently by their protocol handlers.
		return responseMedia{outbound: kind}
	}

	var preferences []mediaPreference
	var approved []string
	for _, kind := range item.spec.PublicResponse.Raw.MediaTypes {
		variants, ok := a.rawPreferences(kind, maxAcceptCandidates-len(preferences))
		if !ok {
			return responseMedia{limited: true}
		}
		if len(variants) == 0 {
			continue
		}
		approved = append(approved, kind)
		preferences = append(preferences, variants...)
	}

	slices.SortFunc(preferences, func(a, b mediaPreference) int {
		switch {
		case a.quality > b.quality:
			return -1
		case a.quality < b.quality:
			return 1
		case a.moreSpecific(b):
			return -1
		case b.moreSpecific(a):
			return 1
		default:
			return strings.Compare(a.value, b.value)
		}
	})
	var outbound strings.Builder
	for _, p := range preferences {
		if outbound.Len() > 0 {
			outbound.WriteString(", ")
		}
		outbound.WriteString(p.value)
		if p.quality != 1 {
			outbound.WriteString(";q=")
			outbound.WriteString(strconv.FormatFloat(p.quality, 'f', -1, 64))
		}
		if outbound.Len() > maxAcceptBytes {
			return responseMedia{limited: true}
		}
	}
	return responseMedia{outbound: outbound.String(), rawKinds: approved, client: a}
}

func (a acceptHeader) rawPreferences(kind string, remaining int) ([]mediaPreference, bool) {
	var variants []mediaPreference
	seen := make(map[string]bool)
	available := false
	for _, r := range a.ranges {
		if r.specificity(kind) < 0 {
			continue
		}
		value := mime.FormatMediaType(kind, r.params)
		if value == "" || seen[value] {
			continue
		}
		p := a.preference(kind, r.params)
		// Skip a range masked by a less constrained one, and a zero
		// weight for a bare type that has no positive default.
		if p.paramCount != len(r.params) || p.quality == 0 && len(r.params) == 0 {
			continue
		}
		p.value, p.params = value, r.params
		seen[value] = true
		variants = append(variants, p)
		available = available || p.quality > 0
	}
	if !available {
		return nil, true
	}
	if len(variants) > remaining {
		return nil, false
	}

	// Expanding wildcards to concrete types removes one level of precedence.
	// On overlapping variants with different weights, emit the effective
	// weight on their combined parameters so it remains the most specific.
	for i := 0; i < len(variants); i++ {
		left := variants[i]
		for _, right := range variants[:i] {
			if left.quality == right.quality {
				continue
			}
			params := overlappingParameters(left.params, right.params)
			if params == nil {
				continue
			}
			value := mime.FormatMediaType(kind, params)
			if seen[value] {
				continue
			}
			p := a.preference(kind, params)
			projected := right
			if len(left.params) > len(right.params) || len(left.params) == len(right.params) && left.quality > right.quality {
				projected = left
			}
			if p.quality == projected.quality {
				continue
			}
			parameterCount := len(params)
			if p.quality != 1 {
				parameterCount++
			}
			if len(variants) == remaining || parameterCount > maxAcceptParameters {
				return nil, false
			}
			p.value, p.params = value, params
			seen[value] = true
			variants = append(variants, p)
		}
	}
	return variants, true
}

func overlappingParameters(left, right map[string]string) map[string]string {
	var shared int
	for name, value := range left {
		if other, exists := right[name]; exists {
			if other != value {
				return nil
			}
			shared++
		}
	}
	if shared == min(len(left), len(right)) {
		return nil
	}
	combined := make(map[string]string, len(left)+len(right)-shared)
	for name, value := range left {
		combined[name] = value
	}
	for name, value := range right {
		combined[name] = value
	}
	return combined
}

func (m responseMedia) header() string {
	return m.outbound
}

func (m responseMedia) accepts(contentType string) bool {
	kind, params, err := mime.ParseMediaType(contentType)
	return err == nil && slices.Contains(m.rawKinds, kind) && m.client.preference(kind, params).quality > 0
}
