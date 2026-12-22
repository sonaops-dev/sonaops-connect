package contract

import (
	"errors"
	"strconv"
	"strings"
)

const PublicRoutePrefix = "/api/"

var errBusinessPath = errors.New("public business paths must use /api/vN/business with exactly one canonical positive version")

func validAPIMajorVersion(version string) bool {
	number, ok := strings.CutPrefix(version, "v")
	if !ok || number == "" || number[0] == '0' {
		return false
	}
	// ParseUint alone also accepts the leading plus sign.
	for i := range len(number) {
		if number[i] < '0' || number[i] > '9' {
			return false
		}
	}
	_, err := strconv.ParseUint(number, 10, 64)
	return err == nil
}

func reservedBusinessSegment(segment string, first bool) bool {
	if first && strings.EqualFold(segment, "api") {
		return true
	}
	if len(segment) < 2 || segment[0] != 'v' && segment[0] != 'V' {
		return false
	}
	for i := 1; i < len(segment); i++ {
		if segment[i] < '0' || segment[i] > '9' {
			return false
		}
	}
	return true
}

func validateBusinessSegments(segments []string) error {
	for i, segment := range segments {
		if reservedBusinessSegment(segment, i == 0) {
			return errors.New("business paths cannot include an API prefix or a version segment")
		}
	}
	return nil
}

// ValidateBusinessPath accepts a relative route template such as demo/orders/{id}.
func ValidateBusinessPath(business string) error {
	if business == "" || strings.HasPrefix(business, "/") {
		return errors.New("enter a business path without a leading slash or version")
	}
	segments, err := pattern("/" + business)
	if err != nil {
		return err
	}
	return validateBusinessSegments(segments)
}

// BuildBusinessAPIPath produces the only public route for a business path at version.
func BuildBusinessAPIPath(version, business string) (string, error) {
	if !validAPIMajorVersion(version) {
		return "", errBusinessPath
	}
	if err := ValidateBusinessPath(business); err != nil {
		return "", err
	}
	path := PublicRoutePrefix + version + "/" + business
	if len(path) > maxPathBytes {
		return "", errors.New("public business path exceeds its size limit")
	}
	return path, nil
}

func businessAPIPattern(path string) ([]string, error) {
	segments, err := pattern(path)
	if err != nil || len(segments) < 3 || segments[0] != "api" || !validAPIMajorVersion(segments[1]) {
		return nil, errBusinessPath
	}
	if err := validateBusinessSegments(segments[2:]); err != nil {
		return nil, err
	}
	return segments, nil
}

// ParseBusinessAPIPath validates and splits the canonical published route template.
func ParseBusinessAPIPath(path string) (version, business string, err error) {
	segments, err := businessAPIPattern(path)
	if err != nil {
		return "", "", err
	}
	version = segments[1]
	return version, path[len(PublicRoutePrefix)+len(version)+1:], nil
}

// HasBusinessAPIPrefix checks the literal prefix on an escaped request path.
// The route matcher separately validates decoded business segments and captures.
func HasBusinessAPIPrefix(escapedPath string) bool {
	path, prefixed := strings.CutPrefix(escapedPath, PublicRoutePrefix)
	if !prefixed {
		return false
	}
	version, business, separated := strings.Cut(path, "/")
	return separated && business != "" && validAPIMajorVersion(version)
}
