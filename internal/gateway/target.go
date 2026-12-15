package gateway

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/sonaops/sonaops-openapi/internal/contract"
	"github.com/sonaops/sonaops-openapi/internal/platform"
)

type targetConfig struct {
	URL         string   `json:"url"`
	IdentityKey string   `json:"identity_key"`
	CIDRs       []string `json:"cidrs"`
}

type target struct {
	name    string
	origin  url.URL
	key     []byte
	http    *http.Client
	breaker circuit
}

func readTargets(path string) (map[string]*target, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, errors.New("could not open upstream configuration")
	}
	defer file.Close()
	decoder := json.NewDecoder(io.LimitReader(file, 1<<20))
	decoder.DisallowUnknownFields()
	var definitions map[string]targetConfig
	if err := decoder.Decode(&definitions); err != nil || definitions == nil || !errors.Is(decoder.Decode(new(any)), io.EOF) {
		return nil, errors.New("invalid upstream configuration")
	}
	result := map[string]*target{}
	usedKeys := map[[32]byte]bool{}
	for name, config := range definitions {
		if !contract.Identifier(name) {
			return nil, errors.New("invalid deployment target name")
		}
		t, err := makeTarget(name, config)
		if err != nil {
			return nil, fmt.Errorf("deployment target %q: %w", name, err)
		}
		fingerprint := sha256.Sum256(t.key)
		if usedKeys[fingerprint] {
			return nil, errors.New("deployment targets must use distinct identity keys")
		}
		result[name], usedKeys[fingerprint] = t, true
	}
	return result, nil
}

func makeTarget(name string, config targetConfig) (*target, error) {
	origin, err := url.Parse(config.URL)
	if err != nil || !httpOrigin(origin) {
		return nil, errors.New("url must be an HTTP(S) origin")
	}
	key, err := base64.RawURLEncoding.DecodeString(config.IdentityKey)
	if err != nil || len(key) < 32 || len(key) > 128 {
		return nil, errors.New("identity key must be 32-128 base64url-encoded bytes")
	}
	cidrs := make([]netip.Prefix, 0, len(config.CIDRs))
	for _, value := range config.CIDRs {
		p, err := netip.ParsePrefix(value)
		if err != nil || p.Bits() < 1 || p.Addr().Is4In6() {
			return nil, errors.New("invalid egress CIDR")
		}
		cidrs = append(cidrs, p)
	}
	if len(cidrs) == 0 {
		return nil, errors.New("an egress CIDR is required")
	}
	dialer := &net.Dialer{Timeout: 3 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil || !strings.EqualFold(host, origin.Hostname()) {
				return nil, errors.New("unexpected upstream authority")
			}
			addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
			if err != nil {
				return nil, err
			}
			for _, address := range addresses {
				for _, prefix := range cidrs {
					if eligibleAddress(address, prefix) {
						conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(address.String(), port))
						if err == nil {
							return conn, nil
						}
						if ctx.Err() != nil {
							return nil, ctx.Err()
						}
						break
					}
				}
			}
			return nil, errors.New("upstream address unavailable or outside permitted networks")
		},
		ForceAttemptHTTP2: true, IdleConnTimeout: 60 * time.Second, MaxIdleConns: 32,
		MaxIdleConnsPerHost: 16, MaxConnsPerHost: 64, TLSHandshakeTimeout: 3 * time.Second,
		MaxResponseHeaderBytes: 32 << 10,
	}
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	return &target{name: name, origin: *origin, key: key, http: client}, nil
}

func httpOrigin(u *url.URL) bool {
	return u != nil && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "" &&
		u.User == nil && u.Opaque == "" && (u.Path == "" || u.Path == "/") &&
		u.RawPath == "" && !u.ForceQuery && u.RawQuery == "" && u.Fragment == ""
}

func eligibleAddress(a netip.Addr, p netip.Prefix) bool {
	a = a.Unmap()
	return a.IsValid() && !a.IsUnspecified() && !a.IsMulticast() && !a.IsLinkLocalUnicast() && p.Contains(a)
}

type upstreamIdentity struct {
	DeveloperID string `json:"developer_id"`
	APIID       string `json:"api_id"`
	RequestID   string `json:"request_id"`
	jwt.RegisteredClaims
}

func (t *target) authorize(req *http.Request, client contract.ApplicationClaims, apiID, requestID string) error {
	now := time.Now().UTC()
	identity := upstreamIdentity{
		DeveloperID: client.DeveloperID, APIID: apiID, RequestID: requestID,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer: "sonaops-gateway", Subject: client.Subject, Audience: jwt.ClaimStrings{t.name},
			ID: platform.UUID(), IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(30 * time.Second)),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, identity)
	token.Header["typ"] = "sonaops-upstream+jwt"
	signed, err := token.SignedString(t.key)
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

func (item *route) send(parent context.Context, mapped mappedRequest, claims contract.ApplicationClaims, requestID string) upstreamResult {
	t := item.target
	epoch, admitted := t.breaker.allow(time.Now())
	if !admitted {
		return upstreamResult{503, "UPSTREAM_UNAVAILABLE", "Upstream temporarily unavailable", nil}
	}
	failure := false
	defer func() { t.breaker.record(epoch, time.Now(), failure) }()

	ctx, cancel := context.WithTimeout(parent, time.Duration(item.spec.TimeoutMS)*time.Millisecond)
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
	if err != nil || t.authorize(req, claims, item.spec.ID, requestID) != nil {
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
	if c.probe || c.failures >= 5 {
		c.openUntil = now.Add(15 * time.Second)
		c.probe = false
		c.epoch++
	}
}
