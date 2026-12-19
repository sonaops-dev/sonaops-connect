package server

import (
	"encoding/base64"
	"mime"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

// Stored opaque-body cases describe only the shape of a synthetic payload.
// Bytes are generated in memory at execution and never persisted in the library.
type syntheticRaw struct {
	Request  *zeroPayload `json:"request,omitempty"`
	Response *zeroPayload `json:"response,omitempty"`
}

type zeroPayload struct {
	ContentType string `json:"content_type"`
	Bytes       *int   `json:"bytes"`
}

func (p zeroPayload) sample() (*contract.RawSample, error) {
	if p.Bytes == nil || *p.Bytes < 0 || *p.Bytes > contract.MaxRawSampleBytes || len(p.ContentType) > 256 {
		return nil, bundleInputError("Synthetic payload requires 0 to 65536 bytes and a media type")
	}
	if _, _, err := mime.ParseMediaType(p.ContentType); err != nil {
		return nil, bundleInputError("Invalid synthetic payload media type")
	}
	return &contract.RawSample{ContentType: p.ContentType, Base64: base64.StdEncoding.EncodeToString(make([]byte, *p.Bytes))}, nil
}

func (r syntheticRaw) apply(c *candidateSample) error {
	if r.Request == nil && r.Response == nil || c.Input.Raw != nil || c.Fixture.Raw != nil || r.Request != nil && len(c.Input.Body) > 0 || r.Response != nil && (c.ExpectedValidation != nil || len(c.Fixture.Body) > 0 || len(c.Fixture.Events) > 0 || c.Fixture.Records != nil || len(c.Fixture.Messages) > 0) {
		return bundleInputError("Use synthetic payloads only for opaque request or response bodies")
	}
	var err error
	if r.Request != nil {
		c.Input.Raw, err = r.Request.sample()
		if err != nil {
			return err
		}
	}
	if r.Response != nil {
		c.Fixture.Raw, err = r.Response.sample()
	}
	return err
}
