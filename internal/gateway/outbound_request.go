package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

// buildUpstreamRequest is shared by JSON, SSE and raw execution. Only declared
// business headers, gateway credentials and trusted identity enter the request.
func (item *route) buildUpstreamRequest(ctx context.Context, node *backendNode, mapped contract.BuiltRequest, requestID, token string) (*http.Request, error) {
	destination := node.origin
	path, ok := item.destinationPath(mapped.Path)
	if !ok {
		return nil, errors.New("invalid destination")
	}
	destination.Path = path
	destination.RawQuery = mapped.Query.Encode()
	if len(destination.RawQuery) > maxQuery {
		return nil, errors.New("query too large")
	}
	var body io.Reader
	if mapped.Raw != nil {
		body = mapped.Raw.Reader
	}
	if mapped.HasBody {
		raw := mapped.JSONBytes
		var err error
		if raw == nil {
			raw, err = json.Marshal(mapped.Body)
		}
		if err != nil || len(raw) > maxPayload {
			return nil, errors.New("body too large")
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, item.spec.UpstreamMethod, destination.String(), body)
	if err != nil {
		return nil, err
	}
	for name, values := range mapped.Headers {
		if businessHeader(name) {
			for _, v := range values {
				req.Header.Add(name, v)
			}
		}
	}
	item.applyBackendAuth(req, token)
	req.Header.Set("X-Request-ID", requestID)
	if mapped.WebhookEventID != "" {
		req.Header.Set("X-Sonaops-Webhook-ID", mapped.WebhookEventID)
	}
	if mapped.IdempotencyKey != "" {
		req.Header.Set("Idempotency-Key", mapped.IdempotencyKey)
		req.Header.Set("X-Sonaops-Request-Digest", mapped.RequestDigest)
		if uncertainWrite(item) && (req.Body == nil || req.Body == http.NoBody) {
			req.GetBody = func() (io.ReadCloser, error) {
				return io.NopCloser(bytes.NewReader(nil)), nil
			}
			req.Body, _ = req.GetBody()
			req.ContentLength = -1
		}
	}
	if mapped.HasBody {
		mediaType := "application/json"
		if mapped.JSONBytes != nil && mapped.JSONContentType != "" {
			mediaType = mapped.JSONContentType
		}
		req.Header.Set("Content-Type", mediaType)
	}
	if mapped.Raw != nil {
		req.Header.Set("Content-Type", mapped.Raw.ContentType)
		req.ContentLength = mapped.Raw.Length
		req.GetBody = nil
	}
	if mapped.ContentDigest != nil {
		req.Header.Set("Content-Digest", contract.SHA256ContentDigest(*mapped.ContentDigest))
	}
	return req, nil
}
