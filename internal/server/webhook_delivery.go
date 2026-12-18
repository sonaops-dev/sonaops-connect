package server

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sonaops/sonaops-connect/internal/contract"
	managementmcp "github.com/sonaops/sonaops-connect/internal/mcp"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/webhook"
)

func (s *service) startWebhookDelivery(ctx context.Context) {
	protected := []string{"auth", "auth-control", "edge", "gateway", "gateway-control", "postgres", "redis", "server",
		"metadata", "metadata.google.internal", "instance-data", "host.docker.internal", "gateway.docker.internal", "sonaops-host-gateway"}
	database := s.DB.Config().ConnConfig
	protected = append(protected, database.Host)
	for _, fallback := range database.Fallbacks {
		protected = append(protected, fallback.Host)
	}
	if host, _, err := net.SplitHostPort(s.Redis.Options().Addr); err == nil {
		protected = append(protected, host)
	}
	for _, origin := range []string{s.issuer, s.managementOrigin, s.upstreamControl.origin, s.identityControl.origin} {
		if parsed, err := url.Parse(origin); err == nil && parsed.Hostname() != "" {
			protected = append(protected, parsed.Hostname())
		}
	}
	for _, site := range s.browsers {
		if parsed, err := url.Parse(site.origin); err == nil && parsed.Hostname() != "" {
			protected = append(protected, parsed.Hostname())
		}
	}
	service, err := webhook.New(s.DB, s.masterKey, strings.Split(platform.Required("PLATFORM_NETWORK_CIDRS"), ","), protected)
	if err != nil {
		slog.Error("webhook delivery configuration is invalid", "error", err)
		return
	}
	s.webhooks = service
	service.SetAuditor(audit)
	go service.Run(ctx)
}

func (s *service) metrics(w http.ResponseWriter, r *http.Request) {
	s.Resources.Metrics("server", func() bool { _, ok := s.policy.Current(); return ok })(w, r)
	if s.webhooks == nil {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Second)
	defer cancel()
	if err := s.webhooks.Metrics(ctx, w); err != nil {
		slog.Debug("webhook metric collection failed", "error", err)
	}
}

func (s *service) deliveryResult(w http.ResponseWriter, r *http.Request, value any, status int, err error) {
	switch {
	case errors.Is(err, webhook.ErrInvalid):
		platform.Problem(w, 400, err.Error())
	case errors.Is(err, webhook.ErrConflict):
		platform.Problem(w, 409, err.Error())
	case errors.Is(err, webhook.ErrNotFound):
		platform.Problem(w, 404, "Webhook target or delivery not found")
	case errors.Is(err, webhook.ErrCapacity):
		w.Header().Set("Retry-After", "5")
		platform.Problem(w, 429, "Webhook delivery capacity reached")
	case status == http.StatusNoContent && err == nil:
		w.WriteHeader(status)
	default:
		s.writeBundleResult(w, r, value, status, err)
	}
}

func mcpWebhookError(err error) error {
	switch {
	case errors.Is(err, webhook.ErrInvalid):
		return managementmcp.ToolError{Code: "INVALID_INPUT", Message: err.Error()}
	case errors.Is(err, webhook.ErrConflict):
		return managementmcp.ToolError{Code: "CONFLICT", Message: err.Error()}
	case errors.Is(err, webhook.ErrNotFound):
		return managementmcp.ToolError{Code: "RESOURCE_NOT_FOUND", Message: "Webhook target or delivery not found"}
	case errors.Is(err, webhook.ErrCapacity):
		return managementmcp.ToolError{Code: "RATE_LIMITED", Message: "Webhook delivery capacity reached"}
	default:
		return mcpServiceError(err)
	}
}

func (s *service) loadDeliveryTarget(ctx context.Context, key, scope string) (webhook.Target, error) {
	target, err := s.webhooks.Target(ctx, key)
	if err != nil {
		return target, err
	}
	return target, s.requireResource(ctx, scope, "webhook_target", target.ID)
}

func (s *service) deliveryTargets(ctx context.Context) ([]webhook.Target, error) {
	items, err := s.webhooks.ListTargets(ctx)
	if err != nil {
		return nil, err
	}
	return filterResourceRows(ctx, s, "webhooks:read", "webhook_target", items)
}

func (s *service) newDeliveryTarget(ctx context.Context, in webhook.TargetInput) (webhook.TargetCredential, error) {
	if actor(ctx).Role != "admin" {
		return webhook.TargetCredential{}, &pgconn.PgError{Code: "42501", Message: "Administrator required to create a delivery destination"}
	}
	return s.webhooks.CreateTarget(ctx, in)
}

func (s *service) stageDeliveryEvent(ctx context.Context, input webhook.EventInput) (webhook.EventReceipt, error) {
	if err := webhook.ValidateEventInput(input); err != nil {
		return webhook.EventReceipt{}, err
	}
	for _, key := range input.Targets {
		if _, err := s.loadDeliveryTarget(ctx, key, "webhooks:send"); err != nil {
			return webhook.EventReceipt{}, err
		}
	}
	source := managementAccess(ctx).ActorType() + ":" + actor(ctx).ID
	return s.webhooks.Accept(ctx, source, input)
}

func (s *service) authorizeDelivery(ctx context.Context, id, scope string) error {
	if !platform.IsUUID(id) {
		return webhook.ErrInvalid
	}
	key, err := s.webhooks.TargetKey(ctx, id)
	if err != nil {
		return err
	}
	_, err = s.loadDeliveryTarget(ctx, key, scope)
	return err
}

func (s *service) replayWebhookDelivery(ctx context.Context, id string) (webhook.Delivery, error) {
	if err := s.authorizeDelivery(ctx, id, "webhooks:replay"); err != nil {
		return webhook.Delivery{}, err
	}
	return s.webhooks.Replay(ctx, id)
}

func (s *service) webhookAvailable(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if s.webhooks == nil {
			platform.Problem(w, 503, "Webhook delivery is unavailable")
			return
		}
		next(w, r)
	}
}

func (s *service) listDeliveryTargets(w http.ResponseWriter, r *http.Request) {
	out, err := s.deliveryTargets(r.Context())
	s.deliveryResult(w, r, out, 200, err)
}

func (s *service) createDeliveryTarget(w http.ResponseWriter, r *http.Request) {
	var in webhook.TargetInput
	if decode(w, r, &in) {
		out, err := s.newDeliveryTarget(r.Context(), in)
		s.deliveryResult(w, r, out, 201, err)
	}
}

func (s *service) acceptDeliveryEvent(w http.ResponseWriter, r *http.Request) {
	var in webhook.EventInput
	if decode(w, r, &in, 2<<20) {
		out, err := s.stageDeliveryEvent(r.Context(), in)
		s.deliveryResult(w, r, out, 202, err)
	}
}

func (s *service) listTargetDeliveries(w http.ResponseWriter, r *http.Request) {
	ctx, key := r.Context(), chi.URLParam(r, "key")
	if _, err := s.loadDeliveryTarget(ctx, key, "webhooks:read"); err != nil {
		s.deliveryResult(w, r, nil, 0, err)
		return
	}
	page, pageErr := positiveFilter(r.URL.Query().Get("page"), 1_000_000, 1)
	size, sizeErr := positiveFilter(r.URL.Query().Get("page_size"), 100, 10)
	if pageErr != nil || sizeErr != nil {
		s.deliveryResult(w, r, nil, 0, webhook.ErrInvalid)
		return
	}
	out, err := s.webhooks.ListDeliveries(ctx, key, page, size)
	s.deliveryResult(w, r, out, 200, err)
}

func (s *service) listDeliveryAttempts(w http.ResponseWriter, r *http.Request) {
	ctx, id := r.Context(), chi.URLParam(r, "id")
	if err := s.authorizeDelivery(ctx, id, "webhooks:read"); err != nil {
		s.deliveryResult(w, r, nil, 0, err)
		return
	}
	out, err := s.webhooks.ListAttempts(ctx, id)
	s.deliveryResult(w, r, out, 200, err)
}

func (s *service) replayDelivery(w http.ResponseWriter, r *http.Request) {
	if decode(w, r, &struct{}{}) {
		out, err := s.replayWebhookDelivery(r.Context(), chi.URLParam(r, "id"))
		s.deliveryResult(w, r, out, 202, err)
	}
}

func (s *service) rotateDeliveryTarget(w http.ResponseWriter, r *http.Request) {
	if !decode(w, r, &struct{}{}) {
		return
	}
	ctx, key := r.Context(), chi.URLParam(r, "key")
	_, err := s.loadDeliveryTarget(ctx, key, "webhooks:targets")
	if err != nil {
		s.deliveryResult(w, r, nil, 0, err)
		return
	}
	out, err := s.webhooks.RotateTarget(ctx, key)
	s.deliveryResult(w, r, out, 201, err)
}

func (s *service) disableDeliveryTarget(w http.ResponseWriter, r *http.Request) {
	if !decode(w, r, &struct{}{}) {
		return
	}
	ctx, key := r.Context(), chi.URLParam(r, "key")
	_, err := s.loadDeliveryTarget(ctx, key, "webhooks:targets")
	if err == nil {
		err = s.webhooks.DisableTarget(ctx, key)
	}
	s.deliveryResult(w, r, nil, 204, err)
}

func (s *service) validateInboundProfiles(ctx context.Context, tx pgx.Tx, current, routes []contract.Route) error {
	before := make(map[string]contract.Route, len(current))
	for _, route := range current {
		before[route.ID] = route
	}
	for _, route := range routes {
		if route.InboundWebhook == nil {
			continue
		}
		previous := before[route.ID]
		if previous.InboundWebhook != nil && *previous.InboundWebhook == *route.InboundWebhook &&
			previous.UpstreamID == route.UpstreamID && previous.UpstreamRevision == route.UpstreamRevision &&
			previous.Path == route.Path {
			continue
		}
		var profile string
		err := tx.QueryRow(ctx, `
SELECT p.id::text FROM management.webhook_profiles p
 JOIN management.webhook_credentials c ON c.profile_id=p.id AND c.state='active'
 WHERE p.upstream_id=$1 AND p.key=$2 AND p.enabled FOR SHARE OF p,c`,
			route.UpstreamID, route.InboundWebhook.ProfileKey).Scan(&profile)
		if errors.Is(err, pgx.ErrNoRows) {
			return releaseFault{"Activate an inbound webhook signing key for " + route.Path}
		}
		if err != nil {
			return err
		}
	}
	return nil
}
