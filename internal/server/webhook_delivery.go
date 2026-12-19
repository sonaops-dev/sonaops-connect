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
	for _, origin := range []string{s.issuer, s.managementOrigin, s.serviceControl.origin, s.identityControl.origin} {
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
	s.writeRetentionMetrics(w, r)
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
	case errors.Is(err, webhook.ErrDenied):
		platform.Problem(w, 403, "Event access denied")
	case errors.Is(err, webhook.ErrInvalid):
		platform.Problem(w, 400, err.Error())
	case errors.Is(err, webhook.ErrConflict):
		platform.Problem(w, 409, err.Error())
	case errors.Is(err, webhook.ErrNotFound):
		platform.Problem(w, 404, "Event resource not found")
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
	case errors.Is(err, webhook.ErrDenied):
		return managementmcp.ToolError{Code: "ACCESS_DENIED", Message: "Event access denied"}
	case errors.Is(err, webhook.ErrInvalid):
		return managementmcp.ToolError{Code: "INVALID_INPUT", Message: err.Error()}
	case errors.Is(err, webhook.ErrConflict):
		return managementmcp.ToolError{Code: "CONFLICT", Message: err.Error()}
	case errors.Is(err, webhook.ErrNotFound):
		return managementmcp.ToolError{Code: "RESOURCE_NOT_FOUND", Message: "Event resource not found"}
	case errors.Is(err, webhook.ErrCapacity):
		return managementmcp.ToolError{Code: "RATE_LIMITED", Message: "Webhook delivery capacity reached"}
	default:
		return mcpServiceError(err)
	}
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

func (s *service) mountEventPortal(r chi.Router) {
	r.Get("/event-types", s.webhookAvailable(s.listEventTypes))
	r.Get("/event-endpoints", s.webhookAvailable(s.listEventEndpoints))
	r.Post("/event-endpoints", s.webhookAvailable(s.createEndpoint))
	r.Put("/event-endpoints/{id}", s.webhookAvailable(s.changeEndpoint("update")))
	for _, action := range []string{"pause", "resume", "verify", "rotate"} {
		r.Post("/event-endpoints/{id}/"+action, s.webhookAvailable(s.changeEndpoint(action)))
	}
	r.Post("/event-endpoints/{id}/test", s.webhookAvailable(s.testEventEndpoint))
	r.Get("/event-endpoints/{id}/deliveries", s.webhookAvailable(s.listTargetDeliveries))
	r.Get("/event-deliveries/{id}/attempts", s.webhookAvailable(s.listDeliveryAttempts))
	r.Post("/event-deliveries/{id}/replay", s.webhookAvailable(s.replayDelivery))
}

func (s *service) clientEventPermissions(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if !platform.IsUUID(id) {
		platform.Problem(w, 400, "Invalid management client")
		return
	}
	rows, err := s.DB.Query(r.Context(), `SELECT scope,resource_kind,resource_id::text FROM management.resource_permissions
 WHERE actor_type='management_client' AND actor_key=$1 ORDER BY scope,resource_kind,resource_id`, id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[resourcePermission])
	s.writeBundleResult(w, r, out, 200, err)
}

func (s *service) eventTypes(ctx context.Context) ([]webhook.EventType, error) {
	a := actor(ctx)
	if a.Role == "developer" && !platform.IsUUID(a.DeveloperID) {
		return nil, webhook.ErrDenied
	}
	items, err := s.webhooks.Types(ctx, a.DeveloperID)
	if err != nil || a.Role == "admin" || a.Role == "developer" {
		return items, err
	}
	for i := range items {
		items[i].DeveloperIDs = nil
		items[i].SourceID = ""
	}
	return filterResourceRows(ctx, s, "events:read", "event_type", items, func(item webhook.EventType) string { return item.ID })
}

func (s *service) listEventTypes(w http.ResponseWriter, r *http.Request) {
	items, err := s.eventTypes(r.Context())
	s.deliveryResult(w, r, items, 200, err)
}

func (s *service) createEventType(w http.ResponseWriter, r *http.Request) {
	if actor(r.Context()).Role != "admin" {
		platform.Problem(w, 403, "Administrator required")
		return
	}
	var in webhook.EventTypeInput
	if decode(w, r, &in) {
		v, err := s.webhooks.CreateType(r.Context(), in)
		s.deliveryResult(w, r, v, 201, err)
	}
}

func (s *service) publishEventType(w http.ResponseWriter, r *http.Request) {
	if !decode(w, r, &struct{}{}) {
		return
	}
	v, err := s.webhooks.UpdateType(r.Context(), chi.URLParam(r, "id"), nil)
	if actor(r.Context()).Role != "admin" {
		v.DeveloperIDs = nil
		v.SourceID = ""
	}
	s.deliveryResult(w, r, v, 200, err)
}

func (s *service) grantEventType(w http.ResponseWriter, r *http.Request) {
	if actor(r.Context()).Role != "admin" {
		platform.Problem(w, 403, "Administrator required")
		return
	}
	var grants webhook.Grants
	if decode(w, r, &grants) {
		v, err := s.webhooks.UpdateType(r.Context(), chi.URLParam(r, "id"), &grants)
		s.deliveryResult(w, r, v, 200, err)
	}
}

func (s *service) stageDeliveryEvent(ctx context.Context, input webhook.EventInput) (webhook.EventReceipt, error) {
	if managementAccess(ctx).ActorType() != "management_client" || !hasManagementScopes(ctx, "events:publish") {
		return webhook.EventReceipt{}, webhook.ErrDenied
	}
	return s.webhooks.Accept(ctx, actor(ctx).ID, input)
}

func (s *service) acceptDeliveryEvent(w http.ResponseWriter, r *http.Request) {
	var in webhook.EventInput
	if decode(w, r, &in, 128<<10) {
		v, err := s.stageDeliveryEvent(r.Context(), in)
		s.deliveryResult(w, r, v, 202, err)
	}
}

func (s *service) listEventEndpoints(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	a := actor(ctx)
	if a.Role == "developer" && !platform.IsUUID(a.DeveloperID) {
		platform.Problem(w, 403, "Developer required")
		return
	}
	items, err := s.webhooks.Endpoints(ctx, a.DeveloperID)
	if err == nil && a.Role != "developer" && a.Role != "admin" {
		var allowed map[string]bool
		allowed, err = s.allowedResourceIDs(ctx, "events:read", "application")
		filtered := items[:0]
		for _, item := range items {
			if allowed[item.ApplicationID] {
				filtered = append(filtered, item)
			}
		}
		items = filtered
	}
	s.deliveryResult(w, r, items, 200, err)
}

func (s *service) createEndpoint(w http.ResponseWriter, r *http.Request) {
	var in webhook.EndpointInput
	if decode(w, r, &in) {
		out, err := s.webhooks.CreateEndpoint(r.Context(), actor(r.Context()).DeveloperID, in)
		s.deliveryResult(w, r, out, 201, err)
	}
}

func (s *service) changeEndpoint(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in webhook.EndpointUpdate
		if action == "update" {
			if !decode(w, r, &in) {
				return
			}
		} else if !decode(w, r, &struct{}{}) {
			return
		}
		out, err := s.webhooks.ChangeEndpoint(r.Context(), actor(r.Context()).DeveloperID, chi.URLParam(r, "id"), action, in)
		if action == "rotate" {
			s.deliveryResult(w, r, out, 201, err)
			return
		}
		s.deliveryResult(w, r, out.Endpoint, 200, err)
	}
}

func (s *service) testEventEndpoint(w http.ResponseWriter, r *http.Request) {
	var in webhook.TestInput
	if decode(w, r, &in, 128<<10) {
		out, err := s.webhooks.Test(r.Context(), actor(r.Context()).DeveloperID, chi.URLParam(r, "id"), in)
		s.deliveryResult(w, r, out, 202, err)
	}
}

func (s *service) authorizeEndpoint(ctx context.Context, id, scope string) error {
	endpoint, err := s.webhooks.Endpoint(ctx, id)
	if err != nil {
		return err
	}
	a := actor(ctx)
	if a.Role == "developer" {
		if a.DeveloperID != endpoint.DeveloperID {
			return webhook.ErrNotFound
		}
		return nil
	}
	return s.requireResource(ctx, scope, "application", endpoint.ApplicationID)
}

func (s *service) authorizeDelivery(ctx context.Context, id, scope string) error {
	endpoint, err := s.webhooks.EndpointID(ctx, id)
	if err != nil {
		return err
	}
	return s.authorizeEndpoint(ctx, endpoint, scope)
}

func (s *service) listTargetDeliveries(w http.ResponseWriter, r *http.Request) {
	ctx, id := r.Context(), chi.URLParam(r, "id")
	if err := s.authorizeEndpoint(ctx, id, "events:read"); err != nil {
		s.deliveryResult(w, r, nil, 0, err)
		return
	}
	page, pageErr := positiveFilter(r.URL.Query().Get("page"), 1_000_000, 1)
	size, sizeErr := positiveFilter(r.URL.Query().Get("page_size"), 100, 10)
	if pageErr != nil || sizeErr != nil {
		s.deliveryResult(w, r, nil, 0, webhook.ErrInvalid)
		return
	}
	out, err := s.webhooks.ListDeliveries(ctx, id, page, size)
	s.deliveryResult(w, r, out, 200, err)
}

func (s *service) listDeliveryAttempts(w http.ResponseWriter, r *http.Request) {
	ctx, id := r.Context(), chi.URLParam(r, "id")
	if err := s.authorizeDelivery(ctx, id, "events:read"); err != nil {
		s.deliveryResult(w, r, nil, 0, err)
		return
	}
	out, err := s.webhooks.ListAttempts(ctx, id)
	s.deliveryResult(w, r, out, 200, err)
}

func (s *service) replayWebhookDelivery(ctx context.Context, id string) (webhook.Delivery, error) {
	if err := s.authorizeDelivery(ctx, id, "events:replay"); err != nil {
		return webhook.Delivery{}, err
	}
	return s.webhooks.Replay(ctx, id)
}

func (s *service) replayDelivery(w http.ResponseWriter, r *http.Request) {
	if decode(w, r, &struct{}{}) {
		out, err := s.replayWebhookDelivery(r.Context(), chi.URLParam(r, "id"))
		s.deliveryResult(w, r, out, 202, err)
	}
}
