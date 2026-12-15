package gateway

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-openapi/internal/contract"
	"github.com/sonaops/sonaops-openapi/internal/platform"
	"github.com/sonaops/sonaops-openapi/internal/platform/store"
)

type Service struct {
	resources *platform.Resources
	queries   *store.Queries
	targets   map[string]*target
	release   atomic.Pointer[snapshot]
	verifier  *verifier
	logger    *callLogger
	metrics   metrics
}

func New(ctx context.Context, resources *platform.Resources, issuer, jwksURL, upstreamFile string) (*Service, error) {
	targets, err := readTargets(upstreamFile)
	if err != nil {
		return nil, err
	}
	keys, err := newVerifier(issuer, jwksURL)
	if err != nil {
		return nil, err
	}
	s := &Service{
		resources: resources, queries: store.New(resources.DB), targets: targets,
		verifier: keys, logger: newCallLogger(resources),
	}
	go s.watchReleases(ctx)
	go s.verifier.watch(ctx)
	return s, nil
}

func (s *Service) Close() {
	s.logger.close()
	for _, t := range s.targets {
		t.http.CloseIdleConnections()
	}
}

func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		switch r.URL.Path {
		case "/readyz":
			s.ready(w, r)
			return
		case "/metrics":
			s.writeMetrics(w)
			return
		}
	}
	s.call(w, r)
}

func (s *Service) ready(w http.ResponseWriter, r *http.Request) {
	if s.release.Load() == nil || !s.verifier.ready() {
		platform.Problem(w, 503, "Service unavailable")
		return
	}
	s.resources.Ready(w, r)
}

func (s *Service) call(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	record := callRecord{
		occurred: start.UTC(), requestID: platform.RequestID(r), method: knownMethod(r.Method),
		status: 500, code: "INTERNAL_ERROR",
	}
	w.Header().Set("X-Request-ID", record.requestID)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	defer func() {
		if recover() != nil {
			slog.Error("gateway request failed unexpectedly", "request_id", record.requestID)
			record.respond(w, 500, "INTERNAL_ERROR", "Internal server error", nil, nil)
		}
		record.latency = int32(time.Since(start).Milliseconds())
		s.metrics.observe(record.status)
		s.logger.record(record)
	}()

	current := s.release.Load()
	if current == nil {
		record.respond(w, 503, "SERVICE_UNAVAILABLE", "Gateway configuration unavailable", nil, nil)
		return
	}
	route, fields := current.match(r)
	if route == nil {
		record.respond(w, 404, "API_NOT_FOUND", "API not found", nil, nil)
		return
	}
	record.apiID = route.spec.ID

	scheme, auth, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		invalidToken(w, &record)
		return
	}
	claims, err := s.verifier.verify(r.Context(), auth)
	if err != nil {
		invalidToken(w, &record)
		return
	}
	record.appID = claims.Subject
	applicationID, _ := platform.ParseUUID(claims.Subject)
	credentialID, _ := platform.ParseUUID(claims.Credential)
	tokenID, _ := platform.ParseUUID(claims.ID)
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	networks, err := s.queries.CheckAccess(ctx, store.CheckAccessParams{
		ApplicationID: applicationID, ApiID: route.id, UpstreamID: route.upstreamID,
		CredentialID: credentialID, TokenID: tokenID,
	})
	cancel()
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		record.respond(w, 403, "ACCESS_DENIED", "Application has no access to this API", nil, nil)
		return
	case err != nil:
		record.respond(w, 503, "AUTHORIZATION_UNAVAILABLE", "Authorization unavailable", nil, nil)
		return
	case !allowedIP(platform.RemoteIP(r), networks):
		record.respond(w, 403, "IP_NOT_ALLOWED", "Source IP is not allowed", nil, nil)
		return
	}

	key := "sonaops:rate:" + route.spec.ID + ":" + claims.Subject
	allowed, err := platform.Allow(r.Context(), s.resources.Redis, key, route.spec.RatePerMinute, time.Minute)
	if err != nil {
		record.respond(w, 503, "RATE_LIMIT_UNAVAILABLE", "Rate limiter unavailable", nil, nil)
		return
	}
	if !allowed {
		w.Header().Set("Retry-After", "60")
		record.respond(w, 429, "RATE_LIMITED", "Request rate exceeded", nil, nil)
		return
	}
	mapped, inputErr := mapRequest(w, r, fields, route.spec.Request)
	if inputErr != nil {
		var details any
		if inputErr.field != "" {
			details = map[string]string{"field": inputErr.field}
		}
		record.respond(w, inputErr.status, inputErr.code, inputErr.message, nil, details)
		return
	}
	output := route.send(r.Context(), mapped, claims, record.requestID)
	record.respond(w, output.status, output.code, output.message, output.data, nil)
}

func invalidToken(w http.ResponseWriter, record *callRecord) {
	w.Header().Set("WWW-Authenticate", "Bearer realm=\"sonaops\", error=\"invalid_token\"")
	record.respond(w, 401, "INVALID_TOKEN", "Valid application access token required", nil, nil)
}

func allowedIP(raw string, networks []string) bool {
	if len(networks) == 0 {
		return true
	}
	ip, err := netip.ParseAddr(raw)
	if err != nil {
		return false
	}
	for _, raw := range networks {
		network, err := netip.ParsePrefix(raw)
		if err == nil && (network.Contains(ip) || network.Contains(ip.Unmap())) {
			return true
		}
	}
	return false
}

func knownMethod(method string) string {
	switch method {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
		return method
	default:
		return "OTHER"
	}
}

func (s *Service) watchReleases(ctx context.Context) {
	subscription := s.resources.Redis.Subscribe(ctx, contract.VersionChannel)
	defer subscription.Close()
	updates := subscription.Channel()
	poll := time.NewTicker(3 * time.Second)
	defer poll.Stop()
	for {
		if err := s.loadRelease(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("gateway release refresh failed", "error", err.Error())
		}
		select {
		case <-ctx.Done():
			return
		case <-poll.C:
		case _, open := <-updates:
			if !open {
				updates = nil
			}
		}
	}
}

func (s *Service) loadRelease(parent context.Context) error {
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	current := s.release.Load()
	if current != nil {
		var generation int64
		err := s.resources.DB.QueryRow(ctx, "SELECT generation FROM gateway.active WHERE singleton").Scan(&generation)
		if err != nil {
			return fmt.Errorf("read active generation: %w", err)
		}
		if generation <= current.generation {
			return nil
		}
	}
	row, err := s.queries.ActiveVersion(ctx)
	if err != nil {
		return fmt.Errorf("read active release: %w", err)
	}
	return s.applyRelease(row)
}

func (s *Service) applyRelease(row store.ActiveVersionRow) error {
	current := s.release.Load()
	if current != nil && current.generation >= row.Generation {
		return nil
	}
	candidate, err := compileSnapshot(row.Generation, row.VersionID.Int64, row.Snapshot, s.targets)
	if err != nil {
		s.metrics.releaseFailures.Add(1)
		return fmt.Errorf("validate release %d: %w", row.VersionID.Int64, err)
	}
	s.release.Store(candidate)
	return nil
}
