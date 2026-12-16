package gateway

import (
	"math"
	"mime"
	"slices"
	"strconv"
	"strings"
)

// The most specific matching range determines quality, including exclusions.
func responsePreference(header, mediaType string) (float64, int) {
	if strings.TrimSpace(header) == "" {
		return 1, 0
	}
	desired, actualParams, err := mime.ParseMediaType(mediaType)
	if err != nil {
		return 0, -1
	}
	desiredParts := strings.SplitN(desired, "/", 2)
	if len(desiredParts) != 2 {
		return 0, -1
	}
	best, quality := -1, 0.0
	for _, entry := range strings.Split(header, ",") {
		kind, parameters, err := mime.ParseMediaType(strings.TrimSpace(entry))
		if err != nil {
			continue
		}
		parts := strings.SplitN(kind, "/", 2)
		if len(parts) != 2 {
			continue
		}
		specificity := -1
		switch {
		case kind == desired:
			specificity = 200
		case parts[0] == desiredParts[0] && parts[1] == "*":
			specificity = 100
		case kind == "*/*":
			specificity = 0
		}
		if specificity < 0 {
			continue
		}
		q := 1.0
		matches := true
		for name, value := range parameters {
			if name == "q" {
				parsed, err := strconv.ParseFloat(value, 64)
				if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) || parsed < 0 || parsed > 1 {
					q = 0
				} else {
					q = parsed
				}
			} else if actualParams[name] != value {
				matches = false
			} else {
				specificity++
			}
		}
		if !matches {
			continue
		}
		if specificity > best {
			best, quality = specificity, q
		} else if specificity == best && q > quality {
			quality = q
		}
	}
	return quality, best
}
func acceptsResponse(header, mediaType string) bool {
	quality, specificity := responsePreference(header, mediaType)
	return specificity >= 0 && quality > 0
}

// Only approved, client-acceptable media reach the upstream. Their order carries
// client quality preferences without forwarding untrusted Accept syntax.
func negotiateResponse(item *route, header string) []string {
	media := []string{"application/json"}
	if item.plan.IsStream() {
		media = []string{"text/event-stream"}
	}
	if item.plan.IsRawResponse() {
		media = item.spec.PublicResponse.Raw.MediaTypes
	}
	type preference struct {
		media       string
		quality     float64
		specificity int
	}
	accepted := []preference{}
	for _, kind := range media {
		quality, specificity := responsePreference(header, kind)
		if quality > 0 && specificity >= 0 {
			accepted = append(accepted, preference{kind, quality, specificity})
		}
	}
	slices.SortStableFunc(accepted, func(a, b preference) int {
		if a.quality != b.quality {
			if a.quality > b.quality {
				return -1
			}
			return 1
		}
		return b.specificity - a.specificity
	})
	result := make([]string, len(accepted))
	for i, p := range accepted {
		result[i] = p.media
	}
	return result
}
