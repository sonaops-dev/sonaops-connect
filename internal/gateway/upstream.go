package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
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
	authMu            sync.Mutex
	tlsPools          []tlsPoolEntry
	declaredTimeoutMS int
	spec              contract.Upstream
	origin            url.URL
	http              *http.Client
	breaker           circuit
}

func newUpstream(spec contract.Upstream, policy egressPolicy, defaults contract.RuntimePolicy) (*upstream, error) {
	if err := spec.Validate(); err != nil {
		return nil, err
	}
	cidrs, err := policy.upstreamCIDRs(spec)
	if err != nil {
		return nil, err
	}
	declaredTimeout := spec.TimeoutMS
	if spec.TimeoutMS == 0 {
		spec.TimeoutMS = defaults.DefaultTimeoutMS
	}
	if spec.BreakerFailures == 0 {
		spec.BreakerFailures = defaults.DefaultBreakerFailures
	}
	if spec.BreakerCooldownMS == 0 {
		spec.BreakerCooldownMS = defaults.DefaultBreakerCooldownMS
	}
	origin := url.URL{Scheme: spec.Scheme, Host: net.JoinHostPort(spec.Host, strconv.Itoa(spec.Port))}
	client := &http.Client{
		Transport:     policy.transport(origin, cidrs),
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return &upstream{
		declaredTimeoutMS: declaredTimeout, spec: spec, origin: origin, http: client,
		breaker: circuit{threshold: spec.BreakerFailures, cooldown: time.Duration(spec.BreakerCooldownMS) * time.Millisecond},
	}, nil
}

type upstreamIdentity struct {
	DeveloperID string `json:"developer_id,omitempty"`
	APIID       string `json:"api_id"`
	RequestID   string `json:"request_id"`
	Test        bool   `json:"test,omitempty"`
	jwt.RegisteredClaims
}

func (t *upstream) signIdentity(subject, developerID, apiID, requestID string, test bool, key signingKey) (string, error) {
	now := time.Now().UTC()
	identity := upstreamIdentity{
		DeveloperID: developerID, APIID: apiID, RequestID: requestID, Test: test,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer: "sonaops-gateway", Subject: subject, Audience: jwt.ClaimStrings{t.spec.Identifier},
			ID: platform.UUID(), IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(30 * time.Second)),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, identity)
	token.Header["typ"] = "sonaops-upstream+jwt"
	if test {
		token.Header["typ"] = "sonaops-upstream-test+jwt"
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
				invocation.RequestID, testActor != "", signingKey{id: keyID, secret: secret})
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
	return item.sendWithDiagnostics(parent, mapped, requestID, token, nil)
}

func (item *route) sendWithDiagnostics(parent context.Context, mapped contract.BuiltRequest, requestID, token string, diagnostic *upstreamDiagnostic) contract.Result {
	t := item.upstream
	epoch, admitted := t.breaker.allow(time.Now())
	if !admitted {
		return result(503, "UPSTREAM_UNAVAILABLE", "Upstream temporarily unavailable")
	}
	failure := false
	defer func() { t.breaker.record(epoch, time.Now(), failure) }()

	duration := time.Duration(item.spec.TimeoutMS) * time.Millisecond
	if item.plan.IsTransfer() {
		duration = time.Duration(item.plan.TransferPolicy().MaxDurationMS) * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(parent, duration)
	defer cancel()
	destination := t.origin
	path, valid := item.destinationPath(mapped.Path)
	if !valid {
		return result(500, "INTERNAL_ERROR", "Invalid outbound request path")
	}
	destination.Path = path
	destination.RawQuery = mapped.Query.Encode()
	if len(destination.RawQuery) > maxQuery {
		return result(500, "INTERNAL_ERROR", "Invalid outbound request query")
	}

	var body io.Reader
	if mapped.Raw != nil {
		body = mapped.Raw.Reader
	}
	if mapped.HasBody {
		raw, err := json.Marshal(mapped.Body)
		if err != nil || len(raw) > maxPayload {
			return result(500, "INTERNAL_ERROR", "Invalid outbound request body")
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, item.spec.UpstreamMethod, destination.String(), body)
	if err != nil {
		return result(500, "INTERNAL_ERROR", "Invalid outbound request")
	}
	for name, values := range mapped.Headers {
		if businessHeader(name) {
			for _, value := range values {
				req.Header.Add(name, value)
			}
		}
	}
	item.applyBackendAuth(req, token)
	req.Header.Set("X-Request-ID", requestID)
	req.Header.Set("Accept", "application/json")
	if mapped.IdempotencyKey != "" {
		req.Header.Set("Idempotency-Key", mapped.IdempotencyKey)
		req.Header.Set("X-Sonaops-Request-Digest", mapped.RequestDigest)
	}
	if mapped.HasBody {
		req.Header.Set("Content-Type", "application/json")
	}
	if mapped.Raw != nil {
		req.Header.Set("Content-Type", mapped.Raw.ContentType)
		req.ContentLength = mapped.Raw.Length
		req.GetBody = nil
	}

	req, wrote := attachWriteTrace(req)
	var stopHeaders func() bool
	if item.plan.IsTransfer() {
		stopHeaders = responseHeaderTimeout(ctx, mapped, time.Duration(item.spec.TimeoutMS)*time.Millisecond, cancel)
		defer stopHeaders()
	}
	response, err := retryCall(ctx, item, req)
	if stopHeaders != nil {
		stopHeaders()
	}
	if err != nil {
		failure = parent.Err() == nil
		if uncertainWrite(item) && !wrote.Load() {
			return result(503, "UPSTREAM_UNAVAILABLE", "Upstream request was not sent")
		}
		if uncertainWrite(item) {
			return result(504, "OUTCOME_UNKNOWN", "Upstream write result is unknown; query with the same idempotency key before retrying")
		}
		return upstreamFailure(ctx.Err(), err)
	}
	defer response.Body.Close()
	if item.plan.IsTransfer() {
		if state, ok := ctx.Value(transferContextKey{}).(*transferState); ok {
			idle := time.Duration(item.plan.TransferPolicy().IdleTimeoutMS) * time.Millisecond
			timer := time.AfterFunc(idle, func() { state.cancel(errTransferIdle) })
			defer timer.Stop()
			response.Body = &transferReadCloser{Reader: &transferReader{reader: response.Body, state: state, timer: timer, idle: idle, remaining: maxPayload}, Closer: response.Body}
		}
	}
	failure = response.StatusCode >= 500
	if diagnostic != nil {
		diagnostic.Status, diagnostic.Body = response.StatusCode, "not inspected"
	}
	var decoded any
	var hasBody bool
	if item.plan.NeedsResponseBody(response.StatusCode) {
		if diagnostic != nil {
			diagnostic.Body = "unreadable"
		}
		raw, err := io.ReadAll(io.LimitReader(response.Body, maxPayload+1))
		if err != nil {
			failure = parent.Err() == nil
			if uncertainWrite(item) {
				return result(504, "OUTCOME_UNKNOWN", "Upstream write result is unknown; query with the same idempotency key before retrying")
			}
			return upstreamFailure(ctx.Err(), err)
		}
		hasBody = len(raw) != 0
		if hasBody {
			if len(raw) > maxPayload || !jsonContentType(response.Header.Get("Content-Type")) {
				failure = true
				return invalidUpstreamResponse()
			}
			decoded, err = contract.DecodeJSON(raw)
			if err != nil {
				failure = true
				return invalidUpstreamResponse()
			}
		}
		if diagnostic != nil {
			diagnostic.observe(decoded, hasBody)
		}
	} else {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 8192))
	}
	public := item.plan.RespondWithBudget(response.StatusCode, decoded, hasBody, item.evaluation)
	public.Data = item.redactBackend(public.Data, token)
	if public.Code == "OK" && item.plan.ValidatePublicData(public.Data) != nil {
		failure = true
		return invalidUpstreamResponse()
	}
	if public.Code == "UPSTREAM_RESPONSE_INVALID" {
		failure = true
	}
	return public
}

func invalidUpstreamResponse() contract.Result {
	return result(502, "UPSTREAM_RESPONSE_INVALID", "Upstream response does not match the API contract")
}

func result(status int, code, message string) contract.Result {
	return contract.Result{Status: status, Code: code, Message: message}
}

func upstreamFailure(ctxErr, err error) contract.Result {
	var netErr net.Error
	if errors.Is(ctxErr, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()) {
		return result(504, "UPSTREAM_TIMEOUT", "Upstream request timed out")
	}
	return result(502, "UPSTREAM_ERROR", "Upstream request failed")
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

func (c *circuit) record(epoch int, now time.Time, failure bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if epoch != c.epoch {
		return
	}
	if !failure {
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

func (t *upstream) governanceSpec() contract.Upstream {
	spec := t.spec
	spec.TimeoutMS = t.declaredTimeoutMS
	return spec
}

func (u *upstream) closeAuthClients() {
	u.authMu.Lock()
	defer u.authMu.Unlock()
	for _, e := range u.tlsPools {
		e.client.CloseIdleConnections()
	}
	u.tlsPools = nil
}
