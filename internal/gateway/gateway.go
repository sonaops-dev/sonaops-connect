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
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
)

type Service struct {
	tracing          *tracing
	instanceName     string
	backendAuth      backendAuthState
	activeChecks     sync.Map
	pendingSince     time.Time
	resources        *platform.Resources
	queries          *store.Queries
	egress           egressPolicy
	controlToken     string
	controlCIDR      netip.Prefix
	portalHost       string
	portalSecure     bool
	pending          pendingSockets
	publicHost       string
	portalCookie     string
	masterKey        []byte
	probes           chan struct{}
	healthSlots      chan struct{}
	webhookAdmission chan struct{}
	watchDone        chan struct{}
	cancelWatch      context.CancelFunc
	lifecycle        context.Context
	releaseMu        sync.Mutex
	retired          []*snapshot
	status           controlStatus
	attemptedVersion int64
	release          atomic.Pointer[snapshot]
	verifier         *verifier
	logger           *callLogger
	metrics          metrics
}

type Config struct {
	TraceEndpoint    string
	TraceSampleRatio string
	InstanceName     string
	MasterKey        []byte
	ControlToken     string
	ControlCIDR      string
	ConsoleOrigin    string
	PortalOrigin     string
	PlatformCIDRs    []string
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
	traces, err := newTracing(ctx, config.TraceEndpoint, config.TraceSampleRatio)
	if err != nil {
		return nil, err
	}
	watchContext, cancelWatch := context.WithCancel(ctx)
	s := &Service{
		tracing:      traces,
		instanceName: config.InstanceName,
		resources:    resources, queries: store.New(resources.DB), egress: policy,
		verifier: keys, logger: newCallLogger(resources), masterKey: config.MasterKey,
		controlToken: config.ControlToken, controlCIDR: controlCIDRs[0], probes: make(chan struct{}, 4), healthSlots: make(chan struct{}, 16),
		webhookAdmission: make(chan struct{}, 16),
		publicHost:       identityOrigin.Host, portalHost: portalOrigin.Host, portalSecure: portalOrigin.Scheme == "https",
		portalCookie: platform.BrowserCookieName(config.PortalOrigin, "sonaops_session_sonaops-portal"),
		watchDone:    make(chan struct{}), cancelWatch: cancelWatch, lifecycle: watchContext, status: controlStatus{InstanceID: instanceID()},
	}
	go s.watchReleases(watchContext)
	go s.verifier.Watch(watchContext)
	go s.pruneWebhookReceipts(watchContext)
	return s, nil
}

func (s *Service) Close() {
	s.cancelWatch()
	<-s.watchDone
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	if id, ok := platform.ParseUUID(s.status.InstanceID); ok {
		_ = s.queries.StopGatewayInstance(ctx, id)
	}
	cancel()
	s.logger.close()
	s.tracing.close()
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
	var debug *debugSocket
	var open *socketOpen
	start := time.Now()
	incomingContext := r.Context()
	writer := &metricResponseWriter{ResponseWriter: w}
	w = writer
	s.metrics.requests.active.Add(1)
	record := callRecord{
		clock:    timeline{start: start},
		occurred: start.UTC(), requestID: platform.RequestID(r), method: knownMethod(r.Method),
		status: 500, code: "INTERNAL_ERROR", responseFormat: "unmatched",
	}
	s.tracing.begin(&record)
	w.Header().Set("X-Request-ID", record.requestID)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	defer func() {
		failure := recover()
		if failure != nil && failure != http.ErrAbortHandler {
			slog.Error("gateway request failed unexpectedly", "request_id", record.requestID)
			record.terminate(reasonInternal)
			if record.committed {
				failure = http.ErrAbortHandler
			} else {
				record.respond(w, 500, "INTERNAL_ERROR", "Internal server error", nil, nil)
			}
		}
		if debug != nil {
			debug.close(1008, record.requestID, strings.ToUpper(string(record.execution.reason)))
		}
		record.latency = int32(time.Since(start).Milliseconds())
		record.finish(incomingContext, writer)
		record.timing = record.clock.finish(writer.writes)
		record.endTrace()
		record.clock = timeline{}
		s.metrics.stages.observe(record.timing)
		s.metrics.requests.active.Add(-1)
		s.metrics.requests.observe(record, time.Since(start))
		s.metrics.observe(record.status)
		s.metrics.streams.observe(record, time.Now())
		s.logger.record(record)
		if failure == http.ErrAbortHandler {
			panic(failure)
		}
	}()

	fromPortal := s.portalHost != "" && strings.EqualFold(r.Host, s.portalHost)
	if r.URL.Path == debugPath {
		record.format, record.responseFormat = "websocket", "websocket"
		debug, open = s.openDebug(w, r, &record)
		if open == nil {
			return
		}
	} else if !strings.HasPrefix(r.URL.Path, contract.PublicRoutePrefix) ||
		s.publicHost != "" && !fromPortal && !strings.EqualFold(r.Host, s.publicHost) {
		record.terminate(reasonRequestRejected)
		record.respond(w, 404, "API_NOT_FOUND", "API not found", nil, nil)
		return
	}
	current := s.acquireRelease()
	if current == nil {
		record.terminate(reasonDependency)
		record.respond(w, 503, "SERVICE_UNAVAILABLE", "Gateway configuration unavailable", nil, nil)
		return
	}
	defer current.release()
	if current.version > 0 {
		record.version = new(current.version)
	}
	if s.publicFenced(time.Now()) {
		record.terminate(reasonDependency)
		record.respond(w, 503, "RELEASE_NOT_CONVERGED", "Gateway has not loaded the desired release", nil, nil)
		return
	}
	if open != nil {
		r = open.request(r, current)
		if r == nil {
			record.fail(w, executionFailure{reasonRequestRejected, 400, "INVALID_DEBUG_ROUTE", "Invalid debug route"})
			return
		}
	}
	route, fields := current.match(r)
	if route != nil && route.inbound == nil && (r.URL.Path == "/api/webhooks" || strings.HasPrefix(r.URL.Path, contract.WebhookPublicPathPrefix)) {
		route = nil
	}
	if route == nil {
		record.terminate(reasonRequestRejected)
		record.respond(w, 404, "API_NOT_FOUND", "API not found", nil, nil)
		return
	}
	record.apiID = route.spec.ID
	record.upstreamID = route.spec.UpstreamID
	record.responseFormat = route.spec.PublicResponse.Format
	record.format = record.responseFormat
	if route.plan.IsTransfer() {
		record.format = "raw"
	}
	if route.plan.IsStream() {
		record.streamKind = route.plan.StreamPolicy().Kind
	}
	if route.inbound != nil {
		if fromPortal {
			record.terminate(reasonRequestRejected)
			record.respond(w, 404, "API_NOT_FOUND", "API not found", nil, nil)
			return
		}
		s.serveInboundWebhook(w, r, route, current, &record)
		return
	}

	record.clock.phase(phaseAuthentication)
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
	record.clock.phase(phaseAuthorization)
	record.appID = claims.Subject
	applicationID, _ := platform.ParseUUID(claims.Subject)
	credentialID, _ := platform.ParseUUID(claims.Credential)
	tokenID, _ := platform.ParseUUID(claims.ID)
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	if fromPortal && !s.authorizePortalCall(ctx, w, r, &record, claims.DeveloperID) {
		return
	}
	accessParams := store.CheckAccessParams{
		ApplicationID: applicationID, ApiID: route.id, UpstreamID: route.upstreamID,
		CredentialID: credentialID, TokenID: tokenID,
	}
	access, err := route.checkAccess(ctx, accessParams, s.queries.CheckAccess)
	cancel()
	switch {
	case errors.Is(err, errTaskDependencyDenied):
		record.terminate(reasonAuthorization)
		record.respond(w, 403, "TASK_DEPENDENCY_REQUIRED", "Task submission requires access to its declared status and recovery operations", nil, nil)
		return
	case errors.Is(err, pgx.ErrNoRows):
		record.terminate(reasonAuthorization)
		record.respond(w, 403, "ACCESS_DENIED", "Application has no access to this API", nil, nil)
		return
	case err != nil:
		record.terminate(reasonDependency)
		record.respond(w, 503, "AUTHORIZATION_UNAVAILABLE", "Authorization unavailable", nil, nil)
		return
	case !allowedIP(platform.RemoteIP(r), access.IpAllowlist):
		record.terminate(reasonAuthorization)
		record.respond(w, 403, "IP_NOT_ALLOWED", "Source IP is not allowed", nil, nil)
		return
	}

	record.clock.phase(phaseAdmission)
	var applicationGovernance contract.GovernanceLimits
	if err := contract.DecodeDocument(access.Governance, &applicationGovernance); err != nil {
		record.terminate(reasonDependency)
		record.respond(w, 503, "POLICY_UNAVAILABLE", "Application policy unavailable", nil, nil)
		return
	}
	effective, err := contract.ResolveGovernance(current.policy, route.upstream.spec, route.governanceSpec(), &applicationGovernance)
	if err != nil {
		record.terminate(reasonDependency)
		record.respond(w, 503, "POLICY_UNAVAILABLE", "Effective policy unavailable", nil, nil)
		return
	}
	scoped := *route
	route = &scoped
	route.metrics = &s.metrics
	route.release = current
	route.evaluation = contract.NewEvaluationBudget(contract.RequestEvaluationCostLimit)
	if route.plan.IsStream() {
		route.evaluation = contract.NewStreamEvaluationBudget()
	}
	route.governance = effective.Limits
	route.spec.TimeoutMS = effective.Limits.TimeoutMS
	route.spec.RatePerMinute = effective.Limits.RatePerMinute
	key := "sonaops:rate:" + route.spec.ID + ":" + claims.Subject
	allowed, err := platform.Allow(r.Context(), s.resources.Redis, key, route.spec.RatePerMinute, time.Minute)
	if err != nil {
		record.terminate(reasonDependency)
		record.respond(w, 503, "RATE_LIMIT_UNAVAILABLE", "Rate limiter unavailable", nil, nil)
		return
	}
	if !allowed {
		w.Header().Set("Retry-After", "60")
		record.terminate(reasonRate)
		record.respond(w, 429, "RATE_LIMITED", "Request rate exceeded", nil, nil)
		return
	}
	for _, bucket := range []struct {
		key   string
		limit int
	}{{"application:" + claims.Subject, route.governance.ApplicationRatePerMinute}, {"api:" + route.spec.ID, route.governance.APIRatePerMinute}, {"upstream:" + route.spec.UpstreamID, route.governance.UpstreamRatePerMinute}, {"instance:" + s.status.InstanceID, route.governance.InstanceRatePerMinute}} {
		allowed, err := platform.Allow(r.Context(), s.resources.Redis, "sonaops:aggregate-rate:"+bucket.key, bucket.limit, time.Minute)
		if err != nil {
			record.terminate(reasonDependency)
			record.respond(w, 503, "RATE_LIMIT_UNAVAILABLE", "Rate limiter unavailable", nil, nil)
			return
		}
		if !allowed {
			w.Header().Set("Retry-After", "60")
			record.terminate(reasonRate)
			record.respond(w, 429, "RATE_LIMITED", "Aggregate request rate exceeded", nil, nil)
			return
		}
	}
	record.clock.phase(phaseIdle)
	if route.plan.IsWebSocket() {
		if failure := validateWebSocketHandshake(r, route.plan.WebSocketLimits()); failure != nil {
			if failure.status == http.StatusUpgradeRequired {
				w.Header().Set("Upgrade", "websocket")
			}
			record.fail(w, *failure)
			return
		}
	} else if r.Header.Get("Upgrade") != "" {
		record.fail(w, executionFailure{reasonRequestRejected, 400, "UPGRADE_NOT_SUPPORTED", "This API does not support protocol upgrades"})
		return
	} else if !route.negotiateResponse(w, r, &record) {
		return
	}
	tokenContext, stopToken := context.WithDeadlineCause(r.Context(), claims.ExpiresAt.Time, errStreamTokenExpired)
	defer stopToken()
	r = r.WithContext(tokenContext)
	record.clock.phase(phaseRequestMapping)
	input, inputErr := readAPIRequest(w, r, fields, route)
	if tokenContext.Err() != nil {
		record.fail(w, failureForCause(executionCause(tokenContext)))
		return
	}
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
	mapped, err := route.plan.BuildWithBudget(input, invocation, route.evaluation)
	if err != nil {
		if errors.Is(err, contract.ErrEvaluationBudget) {
			record.fail(w, executionFailure{reasonEvaluation, 503, "EVALUATION_BUDGET_EXCEEDED", "Request mapping exceeded its evaluation budget"})
		} else {
			respondInputError(w, &record, mappingError(err))
		}
		return
	}
	if err := bindIdempotency(r, route, input, &mapped); err != nil {
		record.terminate(reasonRequestRejected)
		record.respond(w, 400, "INVALID_IDEMPOTENCY_KEY", err.Error(), nil, nil)
		return
	}
	record.clock.phase(phaseIdle)
	token, err := identity()
	if err != nil {
		respondInputError(w, &record, mappingError(err))
		return
	}
	if route.plan.IsStream() || route.plan.IsTransfer() || route.plan.IsWebSocket() {
		record.clock.phase(phaseAdmission)
		lease, admitted, err := s.acquireStream(r.Context(), route, claims.Subject)
		record.clock.phase(phaseIdle)
		if tokenContext.Err() != nil {
			lease.release()
			record.fail(w, failureForCause(executionCause(tokenContext)))
			return
		}
		if err != nil {
			record.terminate(reasonDependency)
			record.respond(w, 503, "STREAM_QUOTA_UNAVAILABLE", "Continuous request quota unavailable", nil, nil)
			return
		}
		if !admitted {
			record.terminate(reasonConcurrency)
			record.respond(w, 429, "STREAM_LIMIT_EXCEEDED", "Continuous request concurrency limit exceeded", nil, nil)
			return
		}
		defer lease.release()
		if err := s.prepareBackendAuth(r.Context(), route, token); err != nil {
			respondInputError(w, &record, mappingError(err))
			return
		}
		checks := make(chan struct{}, 1)
		s.activeChecks.Store(record.requestID, checks)
		defer s.activeChecks.Delete(record.requestID)
		check := func(parent context.Context) error {
			if route.auth != nil {
				if err := route.auth.check(parent); err != nil {
					return err
				}
			}
			if err := lease.renew(parent); err != nil {
				return errors.Join(errLiveDependency, err)
			}
			checkContext, stop := context.WithTimeout(parent, 3*time.Second)
			defer stop()
			if debug != nil {
				if err := s.verifySession(checkContext, debug.session, claims.DeveloperID); err != nil {
					return err
				}
			}
			networks, err := route.checkAccess(checkContext, accessParams, s.queries.CheckAccess)
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, errTaskDependencyDenied) {
					return errTransferAuthorizationLost
				}
				return errors.Join(errLiveDependency, err)
			}
			if !allowedIP(platform.RemoteIP(r), networks.IpAllowlist) {
				return errTransferAuthorizationLost
			}
			var latestApplication contract.GovernanceLimits
			if err := contract.DecodeDocument(networks.Governance, &latestApplication); err != nil {
				return errors.Join(errLiveDependency, err)
			}
			policy := current.policy
			if latest := s.release.Load(); latest != nil {
				policy = latest.policy
			}
			latest, err := contract.ResolveGovernance(policy, route.upstream.spec, route.governanceSpec(), &latestApplication)
			if err != nil {
				return errors.Join(errLiveDependency, err)
			}
			if latest.Limits.TighterThan(route.governance) {
				return errTransferAuthorizationLost
			}
			return nil
		}
		if route.plan.IsWebSocket() {
			route.sendWebSocket(w, r, &record, mapped, token, check, checks, s.lifecycle, debug)
		} else if route.plan.IsTransfer() {
			transferRequest, finish := beginTransfer(w, r, route, &mapped, check, checks)
			defer finish()
			if err := requireRawByte(transferRequest, route, mapped); err != nil {
				if errors.Is(err, errMissingRawBody) {
					record.terminate(reasonRequestRejected)
					record.respond(w, 400, "INVALID_BODY", "Required raw body is missing or unreadable", nil, map[string]string{"field": "body"})
				} else {
					record.fail(w, failureForCause(err))
				}
				return
			}
			if route.plan.IsStream() {
				route.sendStream(w, transferRequest, &record, mapped, token, nil)
			} else {
				route.sendTransfer(w, transferRequest, &record, mapped, token)
			}
		} else {
			route.sendStream(w, r, &record, mapped, token, check, checks)
		}
		return
	}
	if err := s.prepareBackendAuth(r.Context(), route, token); err != nil {
		respondInputError(w, &record, mappingError(err))
		return
	}
	output := route.sendWithDiagnostics(r.Context(), mapped, record.requestID, token, nil, &record)
	record.respondResult(w, output)
}

func respondInputError(w http.ResponseWriter, record *callRecord, err *inputError) {
	// Never persist user-controlled field names, field values or validator text.
	if err.code == "INVALID_FIELD" || (err.code == "INVALID_BODY" && err.field == "body") {
		prefix, _, _ := strings.Cut(err.field, ".")
		switch prefix {
		case "path", "header", "query", "body":
			record.inputDeviation = "request_" + prefix
		default:
			record.inputDeviation = "request_field"
		}
	}

	var details any
	if err.field != "" {
		details = map[string]string{"field": err.field}
	}
	switch err.status {
	case 413:
		record.terminate(reasonUploadLimit)
	case 503:
		record.terminate(reasonUpstreamAuth)
	case 500:
		record.terminate(reasonInternal)
	default:
		record.terminate(reasonRequestRejected)
	}
	record.respond(w, err.status, err.code, err.message, nil, details)
}

func invalidToken(w http.ResponseWriter, record *callRecord) {
	w.Header().Set("WWW-Authenticate", "Bearer realm=\"sonaops\", error=\"invalid_token\"")
	record.terminate(reasonAuthentication)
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
	subscription := s.resources.Redis.Subscribe(ctx, contract.VersionChannel, contract.AuthorizationChannel)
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
		case message, open := <-updates:
			if !open {
				updates = nil
			} else if message.Channel == contract.AuthorizationChannel {
				s.signalStreamChecks()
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
	s.attemptedVersion = row.VersionID.Int64
	if s.pendingSince.IsZero() {
		s.pendingSince = time.Now()
	}
	candidate, err := compileSnapshot(row.Generation, row.VersionID.Int64, row.Snapshot, s.egress)
	if err != nil {
		s.metrics.releaseFailures.Add(1)
		s.status.Error = err.Error()
		return fmt.Errorf("validate release %d: %w", row.VersionID.Int64, err)
	}
	candidate.inheritCircuits(current)
	s.release.Store(candidate)
	s.startHealthChecks(candidate)
	s.status.Generation = candidate.generation
	s.status.ReleaseID = candidate.version
	s.status.SchemaVersion = candidate.schema
	s.status.Error = ""
	s.pendingSince = time.Time{}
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
		s.retired = append(s.retired, current)
	}
	return nil
}

func (s *Service) setLoadError(message string) {
	s.releaseMu.Lock()
	s.status.Error = message
	if message != "" {
		if s.pendingSince.IsZero() {
			s.pendingSince = time.Now()
		}
	} else if s.status.Generation == s.status.AttemptedGeneration {
		s.pendingSince = time.Time{}
	}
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
	current := s.release.Load()
	retired := s.drainingSnapshots()
	attempted := s.attemptedVersion
	serving := status.ReleaseID > 0 && (s.pendingSince.IsZero() || time.Since(s.pendingSince) < 30*time.Second)
	s.releaseMu.Unlock()
	id, ok := platform.ParseUUID(status.InstanceID)
	if !ok {
		return
	}
	details := []rune(status.Error)
	ctx, cancel := context.WithTimeout(parent, time.Second)
	defer cancel()
	err := s.queries.ReportGatewayInstance(ctx, store.ReportGatewayInstanceParams{
		InstanceID: id, InstanceName: s.instanceName, DesiredGeneration: status.AttemptedGeneration, LoadedGeneration: status.Generation,
		LoadedVersionID:    pgtype.Int8{Int64: status.ReleaseID, Valid: status.ReleaseID > 0},
		AttemptedVersionID: pgtype.Int8{Int64: attempted, Valid: attempted > 0},
		SnapshotDigest:     status.SnapshotDigest, Ready: status.Error == "" && status.Generation == status.AttemptedGeneration,
		Serving: serving, LoadError: string(details[:min(1000, len(details))]),
	})
	if err != nil {
		slog.Warn("gateway instance acknowledgement failed", "instance_id", status.InstanceID)
		return
	}
	if current != nil {
		s.publishRuntime(parent, status.InstanceID, current, retired)
	}
}

func (s *Service) publicFenced(now time.Time) bool {
	s.releaseMu.Lock()
	defer s.releaseMu.Unlock()
	return !s.pendingSince.IsZero() && now.Sub(s.pendingSince) >= 30*time.Second
}

func (s *Service) signalStreamChecks() {
	s.activeChecks.Range(func(_, value any) bool {
		select {
		case value.(chan struct{}) <- struct{}{}:
		default:
		}
		return true
	})
}
