package contract

import (
	"errors"
	"net/http"
)

const (
	StreamResumeNone     = "none"
	StreamResumeService = "service_cursor"
	MaxStreamCursorBytes = 256
)

var ErrStreamResumeUnsupported = errors.New("this stream does not support resume")
var ErrInvalidStreamCursor = errors.New("supply a single valid Last-Event-ID")

func (p *Plan) StreamCursor(headers http.Header) (string, error) {
	values := headers.Values("Last-Event-ID")
	if len(values) == 0 || !p.IsStream() {
		return "", nil
	}
	if p.StreamPolicy().Resume != StreamResumeService {
		return "", ErrStreamResumeUnsupported
	}
	if len(values) != 1 || !ValidStreamCursor(values[0]) {
		return "", ErrInvalidStreamCursor
	}
	return values[0], nil
}

func (p *Plan) ValidateEventCursor(cursor string) bool {
	if p.StreamPolicy().Resume == StreamResumeService {
		return ValidStreamCursor(cursor)
	}
	return cursor == ""
}

// A cursor is an opaque HTTP field value which can also be written to one SSE line.
func ValidStreamCursor(cursor string) bool {
	if len(cursor) == 0 || len(cursor) > MaxStreamCursorBytes {
		return false
	}
	for i := range len(cursor) {
		if c := cursor[i]; c < '!' || c > '~' || c == ',' {
			return false
		}
	}
	return true
}

func validateStreamResume(route Route, policy StreamPolicy) error {
	switch policy.Resume {
	case StreamResumeNone:
		if policy.CursorRetentionSeconds != 0 {
			return errors.New("cursor retention requires service cursor resume")
		}
	case StreamResumeService:
		if policy.Kind != "subscription" ||
			route.Method != http.MethodGet || route.ServiceMethod != http.MethodGet ||
			route.CallPolicy == nil || route.CallPolicy.PublicSemantics != "safe" || route.CallPolicy.ServiceSemantics != "safe" ||
			policy.CursorRetentionSeconds < 1 || policy.CursorRetentionSeconds > 366*24*60*60 {
			return errors.New("service cursor resume requires a safe GET subscription on both sides and a bounded retention window")
		}
	default:
		return errors.New("invalid stream resume mode")
	}
	return nil
}
