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
	"github.com/sonaops/sonaops-openapi/internal/contract"
	"github.com/sonaops/sonaops-openapi/internal/platform"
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
	spec    contract.Upstream
	origin  url.URL
	http    *http.Client
	breaker circuit
}

func newUpstream(spec contract.Upstream, policy egressPolicy, defaults contract.RuntimePolicy) (*upstream, error) {
	if err := spec.Validate(); err != nil {
		return nil, err
	}
	cidrs, err := policy.upstreamCIDRs(spec)
	if err != nil {
		return nil, err
	}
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
		spec: spec, origin: origin, http: client,
		breaker: circuit{threshold: spec.BreakerFailures, cooldown: time.Duration(spec.BreakerCooldownMS) * time.Millisecond},
	}, nil
}

type upstreamIdentity struct {
	DeveloperID string `json:"developer_id"`
	APIID       string `json:"api_id"`
	RequestID   string `json:"request_id"`
	jwt.RegisteredClaims
}

func (t *upstream) authorize(req *http.Request, client contract.ApplicationClaims, apiID, requestID string, key signingKey) error {
	now := time.Now().UTC()
	identity := upstreamIdentity{
		DeveloperID: client.DeveloperID, APIID: apiID, RequestID: requestID,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer: "sonaops-gateway", Subject: client.Subject, Audience: jwt.ClaimStrings{t.spec.Identifier},
			ID: platform.UUID(), IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(30 * time.Second)),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, identity)
	token.Header["typ"] = "sonaops-upstream+jwt"
	token.Header["kid"] = key.id
	signed, err := token.SignedString(key.secret)
	if err == nil {
		req.Header.Set("Authorization", "Bearer "+signed)
		req.Header.Set("X-Request-ID", requestID)
	}
	return err
}

type upstreamResult struct {
	status  int
	code    string
	message string
	data    any
}

func (item *route) send(parent context.Context, mapped mappedRequest, claims contract.ApplicationClaims, requestID string, key signingKey) upstreamResult {
	t := item.upstream
	epoch, admitted := t.breaker.allow(time.Now())
	if !admitted {
		return upstreamResult{503, "UPSTREAM_UNAVAILABLE", "Upstream temporarily unavailable", nil}
	}
	failure := false
	defer func() { t.breaker.record(epoch, time.Now(), failure) }()

	ctx, cancel := context.WithTimeout(parent, time.Duration(min(item.spec.TimeoutMS, t.spec.TimeoutMS))*time.Millisecond)
	defer cancel()
	destination := t.origin
	segments := strings.Split(item.spec.UpstreamPath, "/")
	for i, segment := range segments {
		if strings.HasPrefix(segment, "{") {
			segments[i] = mapped.path[segment[1:len(segment)-1]]
		}
	}
	destination.Path = strings.Join(segments, "/")
	destination.RawQuery = mapped.query.Encode()

	var body io.Reader
	if len(mapped.body) != 0 {
		raw, err := json.Marshal(mapped.body)
		if err != nil {
			return upstreamResult{500, "INTERNAL_ERROR", "Internal server error", nil}
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, item.spec.UpstreamMethod, destination.String(), body)
	if err != nil || t.authorize(req, claims, item.spec.ID, requestID, key) != nil {
		return upstreamResult{500, "INTERNAL_ERROR", "Internal server error", nil}
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	response, err := t.http.Do(req)
	if err != nil {
		failure = parent.Err() == nil
		return upstreamFailure(ctx.Err(), err)
	}
	defer response.Body.Close()
	failure = response.StatusCode >= 500
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		for _, rule := range item.spec.Errors {
			if rule.UpstreamStatus == response.StatusCode {
				return upstreamResult{rule.Status, rule.Code, rule.Message, nil}
			}
		}
		return upstreamResult{502, "UPSTREAM_ERROR", "Upstream returned an unexpected status", nil}
	}
	if response.StatusCode == http.StatusNoContent || response.StatusCode == http.StatusResetContent {
		return upstreamResult{200, "OK", "Success", map[string]any{}}
	}
	if len(item.spec.Response) == 0 {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 8192))
		return upstreamResult{response.StatusCode, "OK", "Success", map[string]any{}}
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxPayload+1))
	if err != nil {
		failure = parent.Err() == nil
		return upstreamFailure(ctx.Err(), err)
	}
	if len(raw) > maxPayload || !jsonContentType(response.Header.Get("Content-Type")) {
		failure = true
		return upstreamResult{502, "INVALID_UPSTREAM_RESPONSE", "Invalid upstream response", nil}
	}
	object, err := jsonObject(raw)
	if err != nil {
		failure = true
		return upstreamResult{502, "INVALID_UPSTREAM_RESPONSE", "Invalid upstream response", nil}
	}
	return upstreamResult{response.StatusCode, "OK", "Success", selectResponse(object, item.spec.Response)}
}

func upstreamFailure(ctxErr, err error) upstreamResult {
	var netErr net.Error
	if errors.Is(ctxErr, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()) {
		return upstreamResult{504, "UPSTREAM_TIMEOUT", "Upstream request timed out", nil}
	}
	return upstreamResult{502, "UPSTREAM_ERROR", "Upstream request failed", nil}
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
