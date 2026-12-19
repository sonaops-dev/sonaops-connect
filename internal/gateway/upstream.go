package gateway

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

const (
	upstreamDialTimeout = 3 * time.Second
	upstreamKeepAlive   = 30 * time.Second
	upstreamIdleTimeout = 60 * time.Second
)

type signingKey struct {
	id     string
	secret []byte
}

type upstream struct {
	authMu   sync.Mutex
	tlsPools []tlsPoolEntry
	spec     contract.Upstream
	pool     *nodePool
	pools    outboundPools
}

// Long-lived bodies consume a stream lease and must never queue behind the
// short-request connection limit, or exhaust the pool serving JSON and probes.
type outboundPools struct {
	short, continuous *http.Client
}

func newOutboundPools(transport *http.Transport, streamLimit int) outboundPools {
	makeClient := func(t *http.Transport) *http.Client {
		return &http.Client{Transport: t, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	streams := transport.Clone()
	streams.MaxConnsPerHost = streamLimit
	return outboundPools{short: makeClient(transport), continuous: makeClient(streams)}
}

func (p outboundPools) client(plan *contract.Plan) *http.Client {
	if plan != nil && (plan.IsStream() || plan.IsTransfer()) {
		return p.continuous
	}
	return p.short
}

func (p outboundPools) closeIdle() {
	p.short.CloseIdleConnections()
	p.continuous.CloseIdleConnections()
}

func newUpstream(spec contract.Upstream, policy egressPolicy, defaults contract.RuntimePolicy) (*upstream, error) {
	if err := spec.Validate(); err != nil {
		return nil, err
	}
	cidrs, err := policy.upstreamCIDRs(spec)
	if err != nil {
		return nil, err
	}
	if spec.BreakerFailures == 0 {
		spec.BreakerFailures = defaults.DefaultBreakerFailures
	}
	if spec.BreakerCooldownMS == 0 {
		spec.BreakerCooldownMS = defaults.DefaultBreakerCooldownMS
	}
	pool := newNodePool(spec)
	origins := make(map[string]url.URL, len(pool.nodes))
	for _, node := range pool.nodes {
		origins[node.origin.Host] = node.origin
	}
	limit := min(defaults.MaxStreamsPerInstance, defaults.MaxStreamsPerUpstream)
	return &upstream{
		spec: spec, pool: pool, pools: newOutboundPools(policy.nodeTransport(origins, cidrs), limit),
	}, nil
}

type upstreamIdentity struct {
	WebhookEventID string `json:"webhook_event_id,omitempty"`
	DeveloperID    string `json:"developer_id,omitempty"`
	APIID          string `json:"api_id"`
	RequestID      string `json:"request_id"`
	Test           bool   `json:"test,omitempty"`
	jwt.RegisteredClaims
}

func (t *upstream) signIdentity(subject, developerID, apiID, requestID string, test bool, key signingKey, webhookEvent ...string) (string, error) {
	now := time.Now().UTC()
	identity := upstreamIdentity{
		DeveloperID: developerID, APIID: apiID, RequestID: requestID, Test: test,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer: "sonaops-gateway", Subject: subject, Audience: jwt.ClaimStrings{t.spec.Identifier},
			ID: platform.UUID(), IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(30 * time.Second)),
		},
	}
	if len(webhookEvent) > 0 {
		identity.WebhookEventID = webhookEvent[0]
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, identity)
	token.Header["typ"] = "sonaops-upstream+jwt"
	if test {
		token.Header["typ"] = "sonaops-upstream-test+jwt"
	}
	if identity.WebhookEventID != "" {
		token.Header["typ"] = "sonaops-upstream-webhook+jwt"
	}
	token.Header["kid"] = key.id
	return token.SignedString(key.secret)
}

func (s *Service) identityFor(ctx context.Context, item *route, invocation contract.Invocation, testActor string) func() (string, error) {
	return sync.OnceValues(func() (string, error) {
		identity := ""
		if item.upstream.spec.CallerIdentity.Type == "signed_jwt" {
			keyCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			credential, err := s.queries.GetUpstreamCredential(keyCtx, item.upstreamID)
			if err != nil {
				return "", errUpstreamAuthUnavailable
			}
			keyID := credential.ID.String()
			item.identityCredentialID = keyID
			secret, err := platform.OpenUpstreamKey(s.masterKey, item.spec.UpstreamID, keyID, credential.Ciphertext)
			if err != nil || len(secret) != 32 {
				clear(secret)
				return "", errUpstreamAuthUnavailable
			}
			defer clear(secret)
			subject := invocation.ApplicationID
			developerID := invocation.DeveloperID
			if testActor != "" {
				subject = testActor
				developerID = ""
			}
			token, err := item.upstream.signIdentity(subject, developerID, invocation.APIID,
				invocation.RequestID, testActor != "", signingKey{id: keyID, secret: secret}, invocation.WebhookEventID)
			if err != nil {
				return "", errUpstreamAuthUnavailable
			}
			identity = token
		}
		return identity, nil
	})
}

func credentialResolver(identity func() (string, error)) func(string) (string, error) {
	return func(ref string) (string, error) {
		if ref != "upstream_identity" {
			return "", errUpstreamAuthUnavailable
		}
		return identity()
	}
}

func (item *route) destinationPath(values map[string]string) (string, bool) {
	segments := strings.Split(item.spec.UpstreamPath, "/")
	for i, segment := range segments {
		if strings.HasPrefix(segment, "{") {
			value := values[segment[1:len(segment)-1]]
			if !contract.Segment(value) {
				return "", false
			}
			segments[i] = value
		}
	}
	return strings.Join(segments, "/"), true
}

type upstreamDiagnostic struct {
	Status int    `json:"status"`
	Body   string `json:"body"`
	Count  int    `json:"count,omitempty"`
}

func (diagnostic *upstreamDiagnostic) observe(value any, present bool) {
	if !present {
		diagnostic.Body = "empty"
		return
	}
	switch value := value.(type) {
	case nil:
		diagnostic.Body = "null"
	case map[string]any:
		diagnostic.Body, diagnostic.Count = "object", len(value)
	case []any:
		diagnostic.Body, diagnostic.Count = "array", len(value)
	default:
		diagnostic.Body = "scalar"
	}
}

func (item *route) send(parent context.Context, mapped contract.BuiltRequest, requestID, token string) contract.Result {
	return item.sendWithDiagnostics(parent, mapped, requestID, token, nil, nil)
}

func (item *route) sendWithDiagnostics(parent context.Context, mapped contract.BuiltRequest, requestID, token string, diagnostic *upstreamDiagnostic, record *callRecord) contract.Result {
	if record == nil {
		record = &callRecord{}
		defer record.settle()
	}
	if !item.observeUpstream(record) {
		return result(503, "UPSTREAM_UNAVAILABLE", "Upstream temporarily unavailable")
	}
	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)
	timeout := time.Duration(item.spec.TimeoutMS) * time.Millisecond
	var stopHeaders func() bool
	if item.plan.IsTransfer() {
		stopHeaders = responseHeaderTimeout(ctx, mapped, timeout, func() { cancel(errUpstreamHeaderTimeout) })
		defer stopHeaders()
	} else {
		timer := time.AfterFunc(timeout, func() { cancel(errUpstreamHeaderTimeout) })
		defer timer.Stop()
	}
	req, err := item.buildUpstreamRequest(ctx, record.sample.node, mapped, requestID, token)
	if err != nil {
		record.terminate(reasonInternal)
		return result(500, "INTERNAL_ERROR", "Invalid outbound request")
	}
	if item.plan.DirectResponse() {
		req.Header.Set("Accept-Encoding", "identity")
		accept := item.media.header()
		if accept == "" {
			accept = "application/json"
		}
		req.Header.Set("Accept", accept)
	} else {
		req.Header.Set("Accept", "application/json")
	}
	req, wrote := attachWriteTrace(req)
	response, err := retryCall(ctx, item, req, wrote, record)
	stopped := stopHeaders == nil || stopHeaders()
	if err != nil || !stopped {
		if response != nil {
			response.Body.Close()
		}
		return item.outboundFailure(record, ctx, wrote.Load() || response != nil, err)
	}
	defer response.Body.Close()
	if diagnostic != nil {
		diagnostic.Status, diagnostic.Body = response.StatusCode, "not inspected"
	}
	if item.plan.DirectResponse() {
		return item.directJSONResult(ctx, response, diagnostic, record, token)
	}
	decoded, hasBody, err := item.readUpstreamJSON(ctx, response, diagnostic)
	if err != nil {
		return item.outboundFailure(record, ctx, true, err)
	}
	if item.plan.IsTransfer() && item.plan.IsSuccessStatus(response.StatusCode) {
		if err := awaitUpload(ctx, mapped); err != nil {
			return item.outboundFailure(record, ctx, true, err)
		}
	}
	record.clock.phase(phaseResponseMapping)
	defer record.clock.phase(phaseIdle)
	public := item.plan.RespondWithBudget(response.StatusCode, decoded, hasBody, item.evaluation, mapped.PublicPath)
	public.Data = item.redactBackend(public.Data, token)
	if public.Successful() && item.plan.ValidatePublicData(public.Data) != nil {
		return item.unconfirmed(record, true, invalidResponseFailure)
	}
	if public.Successful() {
		headers, err := contract.TaskHeaders(item.spec.Task, public, mapped.PublicPath)
		if err != nil {
			return item.unconfirmed(record, true, invalidResponseFailure)
		}
		record.responseHeaders = headers
	}
	return item.mappedResult(record, response.StatusCode, public)
}

var invalidResponseFailure = executionFailure{reasonInvalidResponse, 502, "UPSTREAM_RESPONSE_INVALID", "Upstream response does not match the API contract"}

func (item *route) observeUpstream(record *callRecord) bool {
	record.sample = item.upstream.pool.take(nil)
	if record.sample == nil {
		record.terminate(reasonUpstreamUnavailable)
		return false
	}
	return true
}

func (item *route) mappedResult(record *callRecord, upstreamStatus int, public contract.Result) contract.Result {
	switch err := public.ResponseError(); {
	case errors.Is(err, contract.ErrEvaluationBudget):
		return item.unconfirmed(record, true, executionFailure{reasonEvaluation, public.Status, public.Code, public.Message})
	case err != nil:
		return item.unconfirmed(record, true, invalidResponseFailure)
	}
	record.execution.writeUnknown = false
	record.execution.upstream = httpObservation(upstreamStatus)
	switch {
	case public.Successful():
		record.terminate(reasonCompleted)
	case record.execution.upstream == circuitFailure:
		record.terminate(reasonUpstreamStatus)
	default:
		record.terminate(reasonBusinessRejected)
	}
	return public
}

func (item *route) readUpstreamJSON(ctx context.Context, response *http.Response, diagnostic *upstreamDiagnostic) (any, bool, error) {
	state, transfer := ctx.Value(transferContextKey{}).(*transferState)
	if !item.plan.NeedsResponseBody(response.StatusCode) {
		if !transfer && response.ContentLength >= 0 && response.ContentLength <= 8192 {
			_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 8192))
		}
		return nil, false, nil
	}
	if diagnostic != nil {
		diagnostic.Body = "unreadable"
	}
	var reader io.Reader = io.LimitReader(response.Body, maxPayload+1)
	if transfer {
		if response.ContentLength > maxPayload {
			return nil, false, errUpstreamResponseLimit
		}
		if response.ContentLength > state.remaining() {
			return nil, false, errRawTooLarge
		}
		idle := time.Duration(item.plan.TransferPolicy().IdleTimeoutMS) * time.Millisecond
		timer := time.AfterFunc(idle, func() { state.abort(errTransferIdle) })
		defer timer.Stop()
		reader = &transferReader{
			reader: response.Body, timer: timer, idle: idle,
			budget: byteBudget{remaining: maxPayload, exceeded: errUpstreamResponseLimit, transfer: state},
		}
	}
	raw, err := io.ReadAll(reader)
	if err != nil {
		return nil, false, err
	}
	if len(raw) == 0 {
		if diagnostic != nil {
			diagnostic.observe(nil, false)
		}
		return nil, false, nil
	}
	if len(raw) > maxPayload || !jsonContentType(response.Header.Get("Content-Type")) {
		return nil, false, contract.ErrInvalidUpstreamResponse
	}
	decoded, err := contract.DecodeJSON(raw)
	if err != nil {
		return nil, false, contract.ErrInvalidUpstreamResponse
	}
	if diagnostic != nil {
		diagnostic.observe(decoded, true)
	}
	return decoded, true, nil
}

func invalidUpstreamResponse() contract.Result {
	return result(502, "UPSTREAM_RESPONSE_INVALID", "Upstream response does not match the API contract")
}

func result(status int, code, message string) contract.Result {
	return contract.Result{Status: status, Code: code, Message: message}
}

type circuit struct {
	threshold int
	cooldown  time.Duration
	mu        sync.Mutex
	failures  int
	openUntil time.Time
	probe     bool
	epoch     int
}

func (c *circuit) allow(now time.Time) (int, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.openUntil.IsZero() {
		if c.probe || now.Before(c.openUntil) {
			return 0, false
		}
		c.probe = true
	}
	return c.epoch, true
}

func (c *circuit) record(epoch int, now time.Time, observation circuitObservation) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if epoch != c.epoch {
		return
	}
	if observation == circuitIgnore {
		c.probe = false
		return
	}
	if observation == circuitSuccess {
		c.failures = 0
		c.openUntil = time.Time{}
		c.probe = false
		return
	}
	c.failures++
	if c.probe || c.failures >= c.threshold {
		c.openUntil = now.Add(c.cooldown)
		c.probe = false
		c.epoch++
	}
}

func (u *upstream) closeIdle() {
	u.pools.closeIdle()
	u.authMu.Lock()
	defer u.authMu.Unlock()
	for _, e := range u.tlsPools {
		e.pools.closeIdle()
	}
	u.tlsPools = nil
}
