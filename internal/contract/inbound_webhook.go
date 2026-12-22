package contract

import (
	"errors"
	"strings"
)

const WebhookPublicPathPrefix = "/api/webhooks/"
const WebhookCredentialKind = "inbound_endpoint"

func inboundPattern(path string) ([]string, error) {
	if !strings.HasPrefix(path, WebhookPublicPathPrefix) || strings.ContainsAny(path, "{}%?#") {
		return nil, errors.New("use a literal /api/webhooks/... path for an inbound endpoint")
	}
	return pattern(path)
}

type InboundBundle struct {
	APIVersion        string            `json:"api_version"`
	Kind              string            `json:"kind"`
	ServiceIdentifier string            `json:"service_identifier"`
	Definition        InboundDefinition `json:"definition"`
}

const InboundBundleKind = "InboundEndpointBundle"

type InboundEndpoint struct {
	InboundDefinition
	ServiceID string `json:"service_id"`
}

type InboundDefinition struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	Path string `json:"path"`

	ServicePath      string      `json:"service_path"`
	RequestMode      string      `json:"request_mode"`
	PublicRequest    RequestSpec `json:"public_request"`
	ServiceRequest   RequestSpec `json:"service_request"`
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
	if e.Bindings == nil || !ResourceKey(e.Key) || !uuidPattern.MatchString(e.ServiceID) || !strings.HasPrefix(e.Path, WebhookPublicPathPrefix) || strings.ContainsAny(e.Path, "{}%?#") || len(e.PublicRequest.Path)+len(e.PublicRequest.Query)+len(e.PublicRequest.Headers) != 0 {
		return Route{}, nil, errors.New("use a stable endpoint key and literal POST /api/webhooks/... path without unsigned parameters")
	}
	if e.ToleranceSeconds < 30 || e.ToleranceSeconds > 300 || e.RetentionSeconds < 3600 || e.RetentionSeconds > 2592000 || e.MaxBodyBytes < 1 || e.MaxBodyBytes > 1<<20 {
		return Route{}, nil, errors.New("invalid webhook clock tolerance, retention or body limit")
	}
	if e.PublicRequest.Format != "json" || !e.PublicRequest.BodyRequired || e.ServiceRequest.Format != "json" || e.RequestMode == "transform" && !e.ServiceRequest.BodyRequired {
		return Route{}, nil, errors.New("webhooks require JSON input and a required service JSON body")
	}
	r := Route{
		ID: id, Name: e.Name, Path: e.Path, Method: "POST",
		ServiceID: e.ServiceID, ServicePath: e.ServicePath, ServiceMethod: "POST",
		RequestMode: e.RequestMode, PublicRequest: e.PublicRequest, ServiceRequest: e.ServiceRequest, Bindings: e.Bindings,
		TimeoutMS: e.TimeoutMS, RatePerMinute: e.RatePerMinute,
		ResponseMode: "transform", PublicResponse: ResponseSpec{Mode: "single", Format: "json", Status: 204},
	}
	plan, err := compileResolvedRoute(r, true)
	return r, plan, err
}
