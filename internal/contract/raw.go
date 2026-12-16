package contract

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"mime"
	"slices"
	"strings"
)

const MaxRawBytes int64 = 1 << 30
const MaxRawSampleBytes = 64 << 10

type RawBodySpec struct {
	MediaTypes []string `json:"media_types"`
	MaxBytes   int64    `json:"max_bytes"`
	Filename   string   `json:"filename,omitempty"`
}

type TransferPolicy struct {
	MaxDurationMS  int `json:"max_duration_ms"`
	IdleTimeoutMS  int `json:"idle_timeout_ms"`
	WriteTimeoutMS int `json:"write_timeout_ms"`
}

// RawPayload is execution data only. Its bytes are never expression variables.
type RawPayload struct {
	Summary     *RawSummary
	Reader      io.ReadCloser
	ContentType string
	Length      int64
}

type RawSample struct {
	ContentType string `json:"content_type"`
	Base64      string `json:"base64"`
}

type RawSummary struct {
	ContentType string `json:"content_type"`
	Bytes       int64  `json:"bytes"`
	SHA256      string `json:"sha256"`
}

func (s *RawBodySpec) Validate(request bool) error {
	if s == nil || len(s.MediaTypes) < 1 || len(s.MediaTypes) > 16 || s.MaxBytes < 1 || s.MaxBytes > MaxRawBytes {
		return errors.New("raw body requires explicit media types and a byte limit from 1 to 1 GiB")
	}
	seen := map[string]bool{}
	for _, media := range s.MediaTypes {
		kind, params, err := mime.ParseMediaType(media)
		if err != nil || kind != media || !strings.Contains(kind, "/") || strings.Contains(kind, "*") || len(params) != 0 || len(kind) > 127 || seen[kind] || kind == "text/event-stream" || kind == NDJSONMediaType {
			return errors.New("raw media types must be unique concrete types without parameters or structured stream formats")
		}
		seen[kind] = true
	}
	if s.Filename == "." || s.Filename == ".." {
		return errors.New("download filename must name a file")
	}
	if request && s.Filename != "" || len(s.Filename) > 120 || strings.ContainsAny(s.Filename, "/\\\r\n\x00") {
		return errors.New("download filename is only valid on a raw response and must be a safe basename")
	}
	return nil
}

func (s *RawBodySpec) Accepts(contentType string, length int64) error {
	if s == nil {
		return errors.New("raw body is not declared")
	}
	kind, params, err := mime.ParseMediaType(contentType)
	if err != nil || len(contentType) > 1024 || !slices.Contains(s.MediaTypes, kind) || strings.ContainsAny(contentType, "\r\n\x00") {
		return errors.New("raw body media type is not allowed")
	}
	if kind == "multipart/form-data" && (len(params["boundary"]) == 0 || len(params["boundary"]) > 70) {
		return errors.New("multipart body requires a bounded boundary")
	}
	if length < -1 {
		return errors.New("invalid raw body length")
	}
	if length > s.MaxBytes {
		return errors.New("raw body exceeds its byte limit")
	}
	return nil
}

func (s RawSample) Decode(spec *RawBodySpec) ([]byte, error) {
	if len(s.Base64) > (MaxRawSampleBytes+2)/3*4 {
		return nil, errors.New("raw sample exceeds 64 KiB")
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(s.Base64)
	if err != nil || len(raw) > MaxRawSampleBytes || base64.StdEncoding.EncodeToString(raw) != s.Base64 {
		return nil, errors.New("invalid raw sample encoding")
	}
	if err := spec.Accepts(s.ContentType, int64(len(raw))); err != nil {
		return nil, err
	}
	return raw, nil
}

func SummarizeRaw(contentType string, raw []byte) RawSummary {
	sum := sha256.Sum256(raw)
	return RawSummary{ContentType: contentType, Bytes: int64(len(raw)), SHA256: "sha256:" + hex.EncodeToString(sum[:])}
}

func validateRawTransfer(route Route) error {
	rawRequest := route.PublicRequest.Format == "raw"
	rawResponse := route.PublicResponse.Format == "raw"
	if !rawResponse && route.PublicResponse.Raw != nil {
		return errors.New("raw response configuration requires raw format")
	}
	if rawRequest {
		if err := route.PublicRequest.Raw.Validate(true); err != nil {
			return err
		}
		if err := route.UpstreamRequest.Raw.Validate(true); err != nil {
			return err
		}
	}
	if rawRequest != (route.UpstreamRequest.Format == "raw") {
		return errors.New("raw request bytes require raw format on both request sides")
	}
	if !rawRequest && !rawResponse {
		if route.TransferPolicy != nil {
			return errors.New("transfer policy requires a raw body")
		}
		return nil
	}
	p := route.TransferPolicy
	if p == nil || p.MaxDurationMS < 100 || p.MaxDurationMS > 3600000 || p.IdleTimeoutMS < 100 || p.IdleTimeoutMS > 300000 || p.WriteTimeoutMS < 100 || p.WriteTimeoutMS > 30000 || p.IdleTimeoutMS > p.MaxDurationMS {
		return errors.New("raw transfer requires bounded duration, idle and write timeouts")
	}
	if route.CallPolicy != nil && (route.CallPolicy.Retry != nil || rawRequest && route.CallPolicy.Idempotency != nil && !route.Task.UsesRawFile()) {
		return errors.New("raw transfers cannot replay bodies or use idempotency without atomic file acceptance")
	}
	if rawRequest {
		for _, media := range route.PublicRequest.Raw.MediaTypes {
			if !slices.Contains(route.UpstreamRequest.Raw.MediaTypes, media) {
				return errors.New("upstream must accept each public raw request media type")
			}
		}
		if route.PublicRequest.Raw.MaxBytes > route.UpstreamRequest.Raw.MaxBytes || route.PublicRequest.BodyRequired != route.UpstreamRequest.BodyRequired {
			return errors.New("raw request limits and required-body semantics must satisfy the upstream")
		}
	}
	if rawResponse {
		if route.PublicResponse.Mode != "single" || route.PublicResponse.Schema != nil || route.PublicResponse.Mapping != nil || len(route.PublicResponse.Events) > 0 || route.StreamPolicy != nil || route.Outcome.Success != nil {
			return errors.New("raw response cannot declare JSON projections, business predicates or events")
		}
		if err := route.PublicResponse.Raw.Validate(false); err != nil {
			return err
		}
		for _, rule := range route.Outcome.Errors {
			if rule.Business != nil {
				return errors.New("raw response errors must use HTTP status rules")
			}
		}
		for _, status := range route.Outcome.SuccessStatuses {
			if status == 204 || status == 205 || status == 206 {
				return errors.New("raw body requires a complete body-bearing success status")
			}
		}
	} else if route.PublicResponse.Raw != nil {
		return errors.New("raw response configuration requires raw format")
	}
	return nil
}

func (p *Plan) IsRawResponse() bool             { return p.rawResponse != nil }
func (p *Plan) IsTransfer() bool                { return p.transfer != nil }
func (p *Plan) RawResponse() *RawBodySpec       { return p.rawResponse }
func (p *Plan) TransferPolicy() *TransferPolicy { return p.transfer }
func (p *Plan) IsSuccessStatus(status int) bool { return p.response.success[status] }

func (p *Plan) RawSampleResult(status int, sample *RawSample) (Result, error) {
	if !p.IsRawResponse() {
		return Result{}, errors.New("raw response is not declared")
	}
	if !p.IsSuccessStatus(status) {
		return p.Respond(status, nil, false, nil), nil
	}
	if sample == nil {
		return Result{}, errors.New("raw response fixture is required")
	}
	raw, err := sample.Decode(p.rawResponse)
	if err != nil {
		return Result{}, err
	}
	return Result{Status: p.response.status, Code: "OK", Data: SummarizeRaw(sample.ContentType, raw)}, nil
}
