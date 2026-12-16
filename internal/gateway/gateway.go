package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
)

type Service struct {
	resources    *platform.Resources
	queries      *store.Queries
	egress       egressPolicy
	controlToken string
	controlCIDR  netip.Prefix
	portalHost   string
	publicHost   string
	portalCookie string
	masterKey    []byte
	probes       chan struct{}
	watchDone    chan struct{}
	cancelWatch  context.CancelFunc
	releaseMu    sync.Mutex
	status       controlStatus
	release      atomic.Pointer[snapshot]
	verifier     *verifier
	logger       *callLogger
	metrics      metrics
}

type Config struct {
	MasterKey     []byte
	ControlToken  string
	ControlCIDR   string
	ConsoleOrigin string
	PortalOrigin  string
	PlatformCIDRs []string
}

func New(ctx context.Context, resources *platform.Resources, issuer, jwksURL string, config Config) (*Service, error) {
	if len(config.MasterKey) != 32 || len(config.ControlToken) != 64 {
		return nil, errors.New("invalid upstream control credentials")
	}
	controlCIDRs, err := parseCIDRs([]string{config.ControlCIDR})
	if err != nil || len(controlCIDRs) != 1 || controlCIDRs[0].Bits() == 0 {
		return nil, errors.New("invalid gateway control CIDR")
	}
	keys, err := newVerifier(issuer, jwksURL)
	if err != nil {
		return nil, err
	}
	jwks, err := url.Parse(jwksURL)
	if err != nil {
		return nil, errors.New("invalid JWKS endpoint")
	}
	pg := resources.DB.Config().ConnConfig
	redisHost, _, err := net.SplitHostPort(resources.Redis.Options().Addr)
	if err != nil {
		return nil, errors.New("invalid Redis endpoint")
	}
	identityOrigin, err := url.Parse(issuer)
	if err != nil || identityOrigin.Hostname() == "" {
		return nil, errors.New("invalid identity issuer")
	}
	portalOrigin, err := url.Parse(config.PortalOrigin)
	if err != nil || portalOrigin.Hostname() == "" || strings.EqualFold(identityOrigin.Host, portalOrigin.Host) {
		return nil, errors.New("invalid developer portal origin")
	}
	consoleOrigin, err := url.Parse(config.ConsoleOrigin)
	if err != nil || consoleOrigin.Hostname() == "" {
		return nil, errors.New("invalid console origin")
	}
	if len(config.PlatformCIDRs) == 0 {
		return nil, errors.New("protected platform network CIDRs are required")
	}
	const hostGateway = "sonaops-host-gateway"
	endpoints := []string{pg.Host, redisHost, jwks.Hostname(), consoleOrigin.Hostname(), identityOrigin.Hostname(),
		portalOrigin.Hostname(), hostGateway}
	for _, fallback := range pg.Fallbacks {
		endpoints = append(endpoints, fallback.Host)
	}
	protected := []string{"auth", "auth-control", "edge", "gateway", "gateway-control", "postgres", "redis", "server",
		"metadata", "metadata.google.internal", "instance-data", "host.docker.internal", "gateway.docker.internal"}
	policy, err := newEgressPolicy(config.PlatformCIDRs, protected, endpoints)
	if err != nil {
		return nil, err
	}
	policy.protectedNetworks = append(policy.protectedNetworks, controlCIDRs[0])
	watchContext, cancelWatch := context.WithCancel(ctx)
	s := &Service{
		resources: resources, queries: store.New(resources.DB), egress: policy,
		verifier: keys, logger: newCallLogger(resources), masterKey: config.MasterKey,
		controlToken: config.ControlToken, controlCIDR: controlCIDRs[0], probes: make(chan struct{}, 4),
		publicHost: identityOrigin.Host, portalHost: portalOrigin.Host,
		portalCookie: platform.BrowserCookieName(config.PortalOrigin, "sonaops_session_sonaops-portal"),
		watchDone:    make(chan struct{}), cancelWatch: cancelWatch, status: controlStatus{InstanceID: instanceID()},
	}
	go s.watchReleases(watchContext)
	go s.verifier.Watch(watchContext)
	return s, nil
}

func (s *Service) Close() {
	s.cancelWatch()
	<-s.watchDone
	s.logger.close()
	if current := s.release.Swap(nil); current != nil {
		current.retire()
	}
}

func (s *Service) acquireRelease() *snapshot {
	for {
		current := s.release.Load()
		if current == nil || current.acquire() {
			return current
		}
	}
}

func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/internal/") {
		s.serveControl(w, r)
		return
	}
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
	if s.release.Load() == nil || !s.verifier.Ready() || !s.instanceReady() {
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

	fromPortal := s.portalHost != "" && strings.EqualFold(r.Host, s.portalHost)
	if !strings.HasPrefix(r.URL.Path, contract.PublicRoutePrefix) ||
		s.publicHost != "" && !fromPortal && !strings.EqualFold(r.Host, s.publicHost) {
		record.respond(w, 404, "API_NOT_FOUND", "API not found", nil, nil)
		return
	}
	current := s.acquireRelease()
	if current == nil {
		record.respond(w, 503, "SERVICE_UNAVAILABLE", "Gateway configuration unavailable", nil, nil)
		return
	}
	defer current.release()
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
	defer cancel()
	if fromPortal && !s.authorizePortalCall(ctx, w, r, &record, claims.DeveloperID) {
		return
	}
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
	input, inputErr := readRequest(w, r, fields)
	if inputErr != nil {
		respondInputError(w, &record, inputErr)
		return
	}
	invocation := contract.Invocation{
		ApplicationID: claims.Subject, DeveloperID: claims.DeveloperID, APIID: route.spec.ID,
		RequestID: record.requestID, ClientIP: platform.RemoteIP(r),
	}
	identity := s.identityFor(r.Context(), route, invocation, "")
	invocation.Credential = credentialResolver(identity)
	mapped, err := route.plan.Build(input, invocation)
	if err != nil {
		respondInputError(w, &record, mappingError(err))
		return
	}
	token, err := identity()
	if err != nil {
		respondInputError(w, &record, mappingError(err))
		return
	}
	if route.plan.IsStream() {
		accept := r.Header.Get("Accept")
		if accept != "" && !strings.Contains(accept, "text/event-stream") && !strings.Contains(accept, "*/*") {
			record.respond(w, 406, "NOT_ACCEPTABLE", "Accept text/event-stream for this API", nil, nil)
			return
		}
		if r.Header.Get("Last-Event-ID") != "" {
			record.respond(w, 400, "RESUME_NOT_SUPPORTED", "This stream does not support resume", nil, nil)
			return
		}
		lease, admitted, err := s.acquireStream(r.Context(), route, claims.Subject)
		if err != nil {
			record.respond(w, 503, "STREAM_QUOTA_UNAVAILABLE", "Stream quota unavailable", nil, nil)
			return
		}
		if !admitted {
			record.respond(w, 429, "STREAM_LIMIT_EXCEEDED", "Stream concurrency limit exceeded", nil, nil)
			return
		}
		defer lease.release()
		streamContext, cancelStream := context.WithDeadline(r.Context(), claims.ExpiresAt.Time)
		defer cancelStream()
		route.sendStream(w, r.WithContext(streamContext), &record, mapped, token, func(parent context.Context) error {
			if err := lease.renew(parent); err != nil {
				return err
			}
			checkContext, stop := context.WithTimeout(parent, 3*time.Second)
			defer stop()
			networks, err := s.queries.CheckAccess(checkContext, store.CheckAccessParams{ApplicationID: applicationID, ApiID: route.id, UpstreamID: route.upstreamID, CredentialID: credentialID, TokenID: tokenID})
			if err != nil {
				return err
			}
			if !allowedIP(platform.RemoteIP(r), networks) {
				return errors.New("source denied")
			}
			return nil
		})
		return
	}
	output := route.send(r.Context(), mapped, record.requestID, token)
	record.respond(w, output.Status, output.Code, output.Message, output.Data, nil)

}

func respondInputError(w http.ResponseWriter, record *callRecord, err *inputError) {
	var details any
	if err.field != "" {
		details = map[string]string{"field": err.field}
	}
	record.respond(w, err.status, err.code, err.message, nil, details)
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
	defer close(s.watchDone)
	subscription := s.resources.Redis.Subscribe(ctx, contract.VersionChannel)
	defer subscription.Close()
	updates := subscription.Channel()
	poll := time.NewTicker(3 * time.Second)
	defer poll.Stop()
	for {
		if err := s.loadRelease(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("gateway release refresh failed", "instance_id", s.status.InstanceID, "error", err.Error())
		}
		s.reportInstance(ctx)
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
			s.setLoadError("Could not read active release generation")
			return errors.New("could not read active release generation")
		}
		if generation <= current.generation {
			if generation == current.generation {
				s.setLoadError("")
				return nil
			}
			s.setLoadError("Active release generation moved backwards")
			return errors.New("active release generation moved backwards")
		}
	}
	row, err := s.queries.ActiveVersion(ctx)
	if err != nil {
		s.setLoadError("Could not read active release")
		return errors.New("could not read active release")
	}
	return s.applyRelease(row)
}

func (s *Service) applyRelease(row store.ActiveVersionRow) error {
	s.releaseMu.Lock()
	defer s.releaseMu.Unlock()
	current := s.release.Load()
	if current != nil && current.generation >= row.Generation {
		return nil
	}
	s.status.AttemptedGeneration = row.Generation
	candidate, err := compileSnapshot(row.Generation, row.VersionID.Int64, row.Snapshot, s.egress)
	if err != nil {
		s.metrics.releaseFailures.Add(1)
		s.status.Error = err.Error()
		return fmt.Errorf("validate release %d: %w", row.VersionID.Int64, err)
	}
	s.release.Store(candidate)
	s.status.Generation = candidate.generation
	s.status.ReleaseID = candidate.version
	s.status.SchemaVersion = candidate.schema
	s.status.Error = ""
	var document struct {
		PayloadHash string `json:"payload_hash"`
	}
	if json.Unmarshal(row.Snapshot, &document) == nil && document.PayloadHash != "" {
		s.status.SnapshotDigest = "sha256:" + document.PayloadHash
	}
	slog.Info("gateway loaded release", "instance_id", s.status.InstanceID,
		"release_id", candidate.version, "generation", candidate.generation, "schema_version", candidate.schema)
	if current != nil {
		current.retire()
	}
	return nil
}

func (s *Service) setLoadError(message string) {
	s.releaseMu.Lock()
	s.status.Error = message
	s.releaseMu.Unlock()
}

func (s *Service) instanceReady() bool {
	s.releaseMu.Lock()
	defer s.releaseMu.Unlock()
	return s.status.Error == "" && s.status.Generation == s.status.AttemptedGeneration
}
func (s *Service) reportInstance(parent context.Context) {
	s.releaseMu.Lock()
	status := s.status
	s.releaseMu.Unlock()
	id, ok := platform.ParseUUID(status.InstanceID)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(parent, time.Second)
	defer cancel()
	err := s.queries.ReportGatewayInstance(ctx, store.ReportGatewayInstanceParams{InstanceID: id, DesiredGeneration: status.AttemptedGeneration, LoadedGeneration: status.Generation, SnapshotDigest: status.SnapshotDigest, Ready: status.Error == "" && status.Generation == status.AttemptedGeneration, LoadError: status.Error})
	if err != nil {
		slog.Warn("gateway instance acknowledgement failed", "instance_id", status.InstanceID)
	}
}
