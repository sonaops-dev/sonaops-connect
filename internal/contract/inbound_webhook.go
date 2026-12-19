package contract

import (
	"errors"
	"strings"
)

const WebhookPublicPathPrefix = "/api/webhooks/"
const WebhookCredentialKind = "inbound_endpoint"

type InboundBundle struct {
	APIVersion         string            `json:"api_version"`
	Kind               string            `json:"kind"`
	UpstreamIdentifier string            `json:"upstream_identifier"`
	Definition         InboundDefinition `json:"definition"`
}

const InboundBundleKind = "InboundEndpointBundle"

type InboundEndpoint struct {
	InboundDefinition
	UpstreamID string `json:"upstream_id"`
}

type InboundDefinition struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	Path string `json:"path"`

	UpstreamPath     string      `json:"upstream_path"`
	RequestMode      string      `json:"request_mode"`
	PublicRequest    RequestSpec `json:"public_request"`
	UpstreamRequest  RequestSpec `json:"upstream_request"`
	Bindings         []Binding   `json:"bindings"`
	ToleranceSeconds int         `json:"tolerance_seconds"`
	RetentionSeconds int         `json:"retention_seconds"`
	MaxBodyBytes     int         `json:"max_body_bytes"`
	TimeoutMS        int         `json:"timeout_ms"`
	RatePerMinute    int         `json:"rate_per_minute"`
}

type InboundRevision struct {
	ID         string          `json:"id"`
	Revision   string          `json:"revision"`
	Definition InboundEndpoint `json:"definition"`
}

func (e InboundEndpoint) Compile(id string) (Route, *Plan, error) {
	if e.Bindings == nil || !ResourceKey(e.Key) || !uuidPattern.MatchString(e.UpstreamID) || !strings.HasPrefix(e.Path, WebhookPublicPathPrefix) || strings.ContainsAny(e.Path, "{}%?#") || len(e.PublicRequest.Path)+len(e.PublicRequest.Query)+len(e.PublicRequest.Headers) != 0 {
		return Route{}, nil, errors.New("use a stable endpoint key and literal POST /api/webhooks/... path without unsigned parameters")
	}
	if e.ToleranceSeconds < 30 || e.ToleranceSeconds > 300 || e.RetentionSeconds < 3600 || e.RetentionSeconds > 2592000 || e.MaxBodyBytes < 1 || e.MaxBodyBytes > 1<<20 {
		return Route{}, nil, errors.New("invalid webhook clock tolerance, retention or body limit")
	}
	if e.PublicRequest.Format != "json" || !e.PublicRequest.BodyRequired || e.UpstreamRequest.Format != "json" || e.RequestMode == "transform" && !e.UpstreamRequest.BodyRequired {
		return Route{}, nil, errors.New("webhooks require JSON input and a required upstream JSON body")
	}
	r := Route{
		ID: id, Name: e.Name, Path: e.Path, Method: "POST",
		UpstreamID: e.UpstreamID, UpstreamPath: e.UpstreamPath, UpstreamMethod: "POST",
		RequestMode: e.RequestMode, PublicRequest: e.PublicRequest, UpstreamRequest: e.UpstreamRequest, Bindings: e.Bindings,
		TimeoutMS: e.TimeoutMS, RatePerMinute: e.RatePerMinute,
		ResponseMode: "transform", PublicResponse: ResponseSpec{Mode: "single", Format: "json", Status: 204},
	}
	plan, err := compileResolvedRoute(r, true)
	return r, plan, err
}
