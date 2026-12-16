package gateway

import (
	"mime"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var acceptQuality = regexp.MustCompile(`^(0(\.[0-9]{0,3})?|1(\.0{0,3})?)$`)

type mediaRange struct {
	kind    string
	params  map[string]string
	quality float64
}

type acceptHeader []mediaRange

func parseAccept(values []string) acceptHeader {
	if len(values) == 0 {
		return acceptHeader{{kind: "*/*", quality: 1}}
	}
	var ranges acceptHeader
	for _, value := range values {
		for _, entry := range splitAccept(value) {
			kind, params, err := mime.ParseMediaType(entry)
			major, minor, valid := strings.Cut(kind, "/")
			if err != nil || !valid || major == "*" && minor != "*" {
				continue
			}
			quality := 1.0
			if weight, exists := params["q"]; exists {
				quality = 0
				if acceptQuality.MatchString(weight) {
					quality, _ = strconv.ParseFloat(weight, 64)
				}
				delete(params, "q")
			}
			ranges = append(ranges, mediaRange{kind, params, quality})
		}
	}
	return ranges
}

// A comma in a quoted media parameter belongs to the parameter value.
func splitAccept(value string) []string {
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
		case !quoted && value[i] == ',':
			entries = append(entries, value[start:i])
			start = i + 1
		}
	}
	if !quoted {
		entries = append(entries, value[start:])
	}
	return entries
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

type mediaPreference struct {
	value       string
	quality     float64
	specificity int
	paramCount  int
}

func (p mediaPreference) moreSpecific(other mediaPreference) bool {
	return p.specificity > other.specificity ||
		p.specificity == other.specificity && p.paramCount > other.paramCount
}

// The most specific matching range determines quality, including exclusions.
func (a acceptHeader) preference(kind string, params map[string]string) mediaPreference {
	best := mediaPreference{specificity: -1}
	for _, r := range a {
		specificity := r.specificity(kind)
		if specificity < 0 {
			continue
		}
		matches := true
		for name, want := range r.params {
			got, exists := params[name]
			if !exists || (name == "charset" && !strings.EqualFold(want, got)) ||
				(name != "charset" && want != got) {
				matches = false
				break
			}
		}
		if !matches {
			continue
		}
		candidate := mediaPreference{quality: r.quality, specificity: specificity, paramCount: len(r.params)}
		if candidate.moreSpecific(best) ||
			(!best.moreSpecific(candidate) && betterEqualSpecificity(candidate.quality, best.quality)) {
			best = candidate
		}
	}
	return best
}

// Equally specific conflicting exclusions take precedence. Otherwise honor the
// higher preference, independent of how an intermediary splits field lines.
func betterEqualSpecificity(candidate, current float64) bool {
	return candidate == 0 || current != 0 && candidate > current
}

type negotiatedMedia struct {
	kind        string
	client      acceptHeader
	preferences []mediaPreference
}

type responseMedia []negotiatedMedia

func (a acceptHeader) negotiate(item *route) responseMedia {
	kind := "application/json"
	if item.plan.IsStream() {
		kind = "text/event-stream"
	}
	if !item.plan.IsRawResponse() {
		p := a.preference(kind, map[string]string{"charset": "utf-8"})
		if p.quality == 0 {
			return nil
		}
		p.value = kind
		// The gateway renders the fixed public content type. The upstream may
		// omit the charset parameter on the representation it sends.
		return responseMedia{{kind: kind, preferences: []mediaPreference{p}}}
	}

	var media responseMedia
	for _, kind := range item.spec.PublicResponse.Raw.MediaTypes {
		candidates := map[string]mediaPreference{}
		baseline := a.preference(kind, nil)
		for _, r := range a {
			specificity := r.specificity(kind)
			if specificity < baseline.specificity || specificity < 0 || r.quality == 0 && len(r.params) == 0 {
				continue
			}
			p := mediaPreference{
				value: mime.FormatMediaType(kind, r.params), quality: r.quality,
				specificity: specificity, paramCount: len(r.params),
			}
			if p.value == "" {
				continue
			}
			if previous, exists := candidates[p.value]; !exists || p.moreSpecific(previous) ||
				(!previous.moreSpecific(p) && betterEqualSpecificity(p.quality, previous.quality)) {
				candidates[p.value] = p
			}
		}
		var preferences []mediaPreference
		available := false
		for _, p := range candidates {
			// A range may be completely overridden by a more specific
			// matching range with fewer parameters.
			_, params, _ := mime.ParseMediaType(p.value)
			best := a.preference(kind, params)
			if best.specificity != p.specificity || best.paramCount != p.paramCount {
				continue
			}
			preferences = append(preferences, p)
			available = available || p.quality > 0
		}
		if available {
			media = append(media, negotiatedMedia{kind, a, preferences})
		}
	}
	return media
}

// Only approved concrete types are forwarded. A parameter-specific exclusion
// accompanies accepted variants of the same type to preserve their boundary.
func (m responseMedia) header() string {
	var preferences []mediaPreference
	for _, choice := range m {
		preferences = append(preferences, choice.preferences...)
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
	values := make([]string, 0, len(preferences))
	for _, p := range preferences {
		value := p.value
		if p.quality != 1 {
			value += ";q=" + strconv.FormatFloat(p.quality, 'f', -1, 64)
		}
		values = append(values, value)
	}
	return strings.Join(values, ", ")
}

func (m responseMedia) accepts(contentType string) bool {
	kind, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		return false
	}
	for _, choice := range m {
		if choice.kind == kind {
			return choice.client == nil || choice.client.preference(kind, params).quality > 0
		}
	}
	return false
}
