package gateway

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
)

type Service struct {
	tracing          *tracing
	successRecorder  *applicationSuccessRecorder
	instanceID       string
	instanceName     string
	backendAuth      backendAuthState
	activeChecks     sync.Map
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
	release          atomic.Pointer[releaseState]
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
		return nil, errors.New("invalid service control credentials")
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
		instanceID:   instanceID(),
		instanceName: config.InstanceName,
		resources:    resources, queries: store.New(resources.DB), egress: policy,
		verifier: keys, logger: newCallLogger(resources), masterKey: config.MasterKey,
		controlToken: config.ControlToken, controlCIDR: controlCIDRs[0], probes: make(chan struct{}, 4), healthSlots: make(chan struct{}, 16),
		webhookAdmission: make(chan struct{}, 16),
		publicHost:       identityOrigin.Host, portalHost: portalOrigin.Host, portalSecure: portalOrigin.Scheme == "https",
		portalCookie: platform.BrowserCookieName(config.PortalOrigin, "sonaops_session_sonaops-portal"),
		watchDone:    make(chan struct{}), cancelWatch: cancelWatch, lifecycle: watchContext,
	}
	s.successRecorder = newApplicationSuccessRecorder(s.queries.RecordApplicationSuccesses)
	go s.watchReleases(watchContext)
	go s.verifier.Watch(watchContext)
	go s.pruneWebhookReceipts(watchContext)
	return s, nil
}

func (s *Service) Close() {
	s.cancelWatch()
	<-s.watchDone
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	if id, ok := platform.ParseUUID(s.instanceID); ok {
		_ = s.queries.StopGatewayInstance(ctx, id)
	}
	cancel()
	milestonesDone := s.successRecorder.close()
	s.logger.close()
	<-milestonesDone
	s.tracing.close()
	if state := s.release.Swap(nil); state != nil && state.snapshot != nil {
		state.snapshot.retire()
	}
}

func (s *Service) acquireRelease() releaseState {
	for {
		state := s.releaseState()
		if state.snapshot == nil || state.snapshot.acquire() {
			return state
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
	if !s.releaseState().ready() || !s.verifier.Ready() {
		platform.Problem(w, 503, "Service unavailable")
		return
	}
	s.resources.Ready(w, r)
}

func (s *Service) call(w http.ResponseWriter, r *http.Request) {
	var debug *debugSocket
	var open *socketOpen
	var firstSuccessApp pgtype.UUID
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
		record.finish(incomingContext, writer)
		record.timing = record.clock.finish(writer.writes)
		s.metrics.streams.observe(record, time.Now())
		if firstSuccessApp.Valid && record.execution.outcome == "success" && s.successRecorder != nil {
			s.successRecorder.confirm(firstSuccessApp, record.occurred)
		}
		elapsed := time.Since(start)
		record.latency = int32(elapsed.Milliseconds())
		record.endTrace()
		record.clock = timeline{}
		s.metrics.stages.observe(record.timing)
		s.metrics.requests.active.Add(-1)
		s.metrics.requests.observe(record, elapsed)
		s.metrics.observe(record.status)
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
	} else if (!contract.HasBusinessAPIPrefix(r.URL.EscapedPath()) && !strings.HasPrefix(r.URL.Path, contract.WebhookPublicPathPrefix)) ||
		s.publicHost != "" && !fromPortal && !strings.EqualFold(r.Host, s.publicHost) {
		record.terminate(reasonRequestRejected)
		record.respond(w, 404, "API_NOT_FOUND", "API not found", nil, nil)
		return
	}
	state := s.acquireRelease()
	current := state.snapshot
	if current == nil {
		record.terminate(reasonDependency)
		record.respond(w, 503, "SERVICE_UNAVAILABLE", "Gateway configuration unavailable", nil, nil)
		return
	}
	defer current.release()
	if current.version > 0 {
		record.version = new(current.version)
	}
	if state.fenced(time.Now()) {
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
	if route == nil {
		record.terminate(reasonRequestRejected)
		record.respond(w, 404, "API_NOT_FOUND", "API not found", nil, nil)
		return
	}
	record.apiID = route.spec.ID
	record.serviceID = route.spec.ServiceID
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

	app, authorized := s.authorizeApplication(w, r, route, fromPortal, &record)
	if !authorized {
		return
	}
	if !app.access.FirstSuccessAt.Valid || record.occurred.Before(app.access.FirstSuccessAt.Time) {
		firstSuccessApp = app.params.ApplicationID
	}
	route = s.admitApplication(w, r, route, current, app, &record)
	if route == nil || !route.admitProtocol(w, r, &record) {
		return
	}
	claims := app.claims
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
		if err := s.prepareServiceAuth(r.Context(), route, token); err != nil {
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
			return s.recheckApplication(parent, route, app, invocation.ClientIP, debug)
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
	if err := s.prepareServiceAuth(r.Context(), route, token); err != nil {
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
		record.terminate(reasonServiceAuth)
	case 500:
		record.terminate(reasonInternal)
	default:
		record.terminate(reasonRequestRejected)
	}
	record.respond(w, err.status, err.code, err.message, nil, details)
}

func knownMethod(method string) string {
	switch method {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
		return method
	default:
		return "OTHER"
	}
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
