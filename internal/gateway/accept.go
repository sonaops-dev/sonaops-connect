package gateway

import (
	"mime"
	"strconv"
	"strings"
)

// A more specific exclusion takes precedence over a wildcard's quality.
func acceptsResponse(header, mediaType string) bool {
	if strings.TrimSpace(header) == "" {
		return true
	}
	desired := strings.SplitN(mediaType, "/", 2)
	best := -1
	quality := 0.0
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
		case kind == mediaType:
			specificity = 2
		case parts[0] == desired[0] && parts[1] == "*":
			specificity = 1
		case kind == "*/*":
			specificity = 0
		}
		if specificity < 0 {
			continue
		}
		q := 1.0
		if raw, exists := parameters["q"]; exists {
			parsed, err := strconv.ParseFloat(raw, 64)
			if err != nil || parsed < 0 || parsed > 1 {
				q = 0
			} else {
				q = parsed
			}
		}
		if specificity > best {
			best = specificity
			quality = q
		} else if specificity == best && q > quality {
			quality = q
		}
	}
	return best >= 0 && quality > 0
}
