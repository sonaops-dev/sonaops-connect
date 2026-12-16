package contract

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
)

const (
	WebhookPublicPathPrefix  = "/api/webhooks/"
	StandardWebhooksProtocol = "standard_webhooks"
	WebhookCredentialKind    = "inbound_webhook"
)

type InboundWebhookPolicy struct {
	Protocol         string `json:"protocol"`
	ProfileKey       string `json:"profile_key"`
	ToleranceSeconds int    `json:"tolerance_seconds"`
	RetentionSeconds int    `json:"retention_seconds"`
	MaxBodyBytes     int    `json:"max_body_bytes"`
}

type PublicInboundWebhook struct {
	Protocol         string `json:"protocol"`
	ToleranceSeconds int    `json:"tolerance_seconds"`
	RetentionSeconds int    `json:"retention_seconds"`
	MaxBodyBytes     int    `json:"max_body_bytes"`
}

func (p InboundWebhookPolicy) public() *PublicInboundWebhook {
	return &PublicInboundWebhook{p.Protocol, p.ToleranceSeconds, p.RetentionSeconds, p.MaxBodyBytes}
}

func validateInboundWebhook(route Route) error {
	policy := route.InboundWebhook
	if policy == nil {
		if strings.HasPrefix(route.Path, WebhookPublicPathPrefix) || route.Path == strings.TrimSuffix(WebhookPublicPathPrefix, "/") {
			return errors.New("the webhook path prefix requires an inbound webhook policy")
		}
		return nil
	}
	if policy.Protocol != StandardWebhooksProtocol || !ResourceKey(policy.ProfileKey) {
		return errors.New("inbound webhook requires the Standard Webhooks protocol and an upstream profile key")
	}
	if policy.ToleranceSeconds < 30 || policy.ToleranceSeconds > 300 ||
		policy.RetentionSeconds < 3600 || policy.RetentionSeconds > 30*24*3600 ||
		policy.MaxBodyBytes < 1 || policy.MaxBodyBytes > 1<<20 {
		return errors.New("invalid webhook clock tolerance, replay retention or body limit")
	}
	if route.Method != http.MethodPost || route.UpstreamMethod != http.MethodPost ||
		!strings.HasPrefix(route.Path, WebhookPublicPathPrefix) || strings.ContainsAny(route.Path, "{}") ||
		len(route.PublicRequest.Path) != 0 || len(route.PublicRequest.Query) != 0 || len(route.PublicRequest.Headers) != 0 {
		return errors.New("inbound webhook requires a literal POST webhook path without unsigned public parameters")
	}
	if route.PublicRequest.Format != "json" || !route.PublicRequest.BodyRequired ||
		route.UpstreamRequest.Format != "json" || !route.UpstreamRequest.BodyRequired ||
		route.PublicResponse.Mode != "single" || route.PublicResponse.Format != "json" ||
		route.PublicResponse.Status != http.StatusNoContent || route.PublicResponse.Schema != nil || route.PublicResponse.Mapping != nil {
		return errors.New("inbound webhook requires JSON input and a 204 acknowledgement")
	}
	if route.CallPolicy != nil || route.Task != nil || route.StreamPolicy != nil || route.TransferPolicy != nil || route.WebSocketPolicy != nil {
		return errors.New("inbound webhook policy owns delivery idempotency and requires a single acknowledgement")
	}
	return nil
}

func ValidateInboundWebhookRoutes(routes []Route) error {
	seen := map[[2]string]string{}
	for _, route := range routes {
		if err := validateInboundWebhook(route); err != nil {
			return err
		}
		if route.InboundWebhook == nil {
			continue
		}
		key := [2]string{route.UpstreamID, route.InboundWebhook.ProfileKey}
		if prior, exists := seen[key]; exists {
			return fmt.Errorf("inbound webhook %s and %s require different signing profiles", prior, route.Path)
		}
		seen[key] = route.Path
	}
	return nil
}
