package gateway

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"golang.org/x/sync/singleflight"
)

type outboundAuth struct {
	identityVersion         string
	header, value, identity string
	secrets                 []string
	client                  *http.Client
	versions                map[string]string
	service                 *Service
	upstreamID              string
}

type tlsPoolEntry struct {
	version string
	pools   outboundPools
}

type oauthCacheEntry struct {
	token   string
	expires time.Time
}

type backendAuthState struct {
	secrets map[string]contract.AuthSecret
	flights singleflight.Group
	slots   chan struct{}
	mu      sync.Mutex
	oauth   map[string]oauthCacheEntry
}

func (s *Service) loadBackendCredential(ctx context.Context, u, p, kind string) (string, contract.AuthSecret, error) {
	var id, k string
	var sealed []byte
	var secret contract.AuthSecret
	limited, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if e := s.resources.DB.QueryRow(limited, "SELECT id::text,kind FROM gateway.backend_credential($1,$2)", u, p).Scan(&id, &k); e != nil || k != kind {
		return "", secret, errUpstreamAuthUnavailable
	}
	key := u + "/" + p + "/" + id + "/" + kind
	s.backendAuth.mu.Lock()
	cached, ok := s.backendAuth.secrets[key]
	s.backendAuth.mu.Unlock()
	if ok {
		if kind == "client_certificate" {
			if _, e := cached.Certificate(); e != nil {
				return "", secret, errUpstreamAuthUnavailable
			}
		}
		return id, cached, nil
	}
	if e := s.resources.DB.QueryRow(limited, "SELECT id::text,kind,ciphertext FROM gateway.backend_credential($1,$2)", u, p).Scan(&id, &k, &sealed); e != nil || k != kind {
		return "", secret, errUpstreamAuthUnavailable
	}
	key = u + "/" + p + "/" + id + "/" + kind
	raw, e := platform.OpenAuthSecret(s.masterKey, u, p, id, k, sealed)
	if e != nil {
		return "", secret, errUpstreamAuthUnavailable
	}
	defer clear(raw)
	if contract.DecodeDocument(raw, &secret) != nil || secret.Validate(k) != nil {
		return "", secret, errUpstreamAuthUnavailable
	}
	s.backendAuth.mu.Lock()
	if s.backendAuth.secrets == nil {
		s.backendAuth.secrets = map[string]contract.AuthSecret{}
	}
	if len(s.backendAuth.secrets) >= 64 {
		for k := range s.backendAuth.secrets {
			delete(s.backendAuth.secrets, k)
			break
		}
	}
	s.backendAuth.secrets[key] = secret
	s.backendAuth.mu.Unlock()
	return id, secret, nil
}

func (s *Service) resolveBackendAuth(ctx context.Context, item *route, identity string) (*outboundAuth, error) {
	a := item.upstream.spec.Authentication
	out := &outboundAuth{
		identityVersion: item.identityCredentialID,
		identity:        identity,
		client:          item.upstream.pools.client(item.plan),
		versions:        map[string]string{},
		service:         s,
		upstreamID:      item.spec.UpstreamID,
	}
	if identity != "" {
		out.secrets = append(out.secrets, identity)
	}
	if t := item.upstream.spec.ClientTLS; t != nil {
		v, secret, e := s.loadBackendCredential(ctx, item.spec.UpstreamID, t.ProfileID, "client_certificate")
		if e != nil {
			return nil, e
		}
		out.versions[t.ProfileID] = v
		pools, e := item.upstream.poolsForCertificate(v, secret)
		if e != nil {
			return nil, errUpstreamAuthUnavailable
		}
		out.client = pools.client(item.plan)
	}
	item.auth = out
	if a.Type == "none" {
		return out, nil
	}
	if a.Type == "signed_identity" {
		out.header = "Authorization"
		out.value = "Bearer " + identity
		out.secrets = append(out.secrets, out.value)
		return out, nil
	}
	v, secret, e := s.loadBackendCredential(ctx, item.spec.UpstreamID, a.ProfileID, a.Type)
	if e != nil {
		return nil, e
	}
	out.versions[a.ProfileID] = v
	switch a.Type {
	case "basic":
		out.header = "Authorization"
		encoded := base64.StdEncoding.EncodeToString([]byte(secret.Username + ":" + secret.Password))
		out.value = "Basic " + encoded
		out.secrets = append(out.secrets, secret.Username, secret.Password, encoded)
	case "bearer":
		out.header = "Authorization"
		out.value = "Bearer " + secret.Token
		out.secrets = append(out.secrets, secret.Token)
	case "api_key":
		out.header = a.Header
		out.value = secret.Value
		out.secrets = append(out.secrets, secret.Value)
	case "oauth2_client_credentials":
		token, e := s.backendAccessToken(ctx, item, a, v, secret)
		if e != nil {
			return nil, e
		}
		out.header = "Authorization"
		out.value = "Bearer " + token
		out.secrets = append(out.secrets, secret.ClientID, secret.ClientSecret, token)
	default:
		return nil, errUpstreamAuthUnavailable
	}
	out.secrets = append(out.secrets, out.value)
	return out, nil
}

func (u *upstream) poolsForCertificate(version string, secret contract.AuthSecret) (outboundPools, error) {
	u.authMu.Lock()
	defer u.authMu.Unlock()
	for _, entry := range u.tlsPools {
		if entry.version == version {
			return entry.pools, nil
		}
	}
	cert, e := secret.Certificate()
	if e != nil {
		return outboundPools{}, e
	}
	transport := u.pools.short.Transport.(*http.Transport).Clone()
	transport.TLSClientConfig = transport.TLSClientConfig.Clone()
	transport.TLSClientConfig.Certificates = []tls.Certificate{cert}
	if secret.CAPEM != "" {
		pool, e := x509.SystemCertPool()
		if e != nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM([]byte(secret.CAPEM)) {
			return outboundPools{}, errors.New("invalid CA")
		}
		transport.TLSClientConfig.RootCAs = pool
	}
	pools := newOutboundPools(transport, u.pools.continuous.Transport.(*http.Transport).MaxConnsPerHost)
	for _, entry := range u.tlsPools {
		entry.pools.closeIdle()
	}
	if len(u.tlsPools) >= 2 {
		u.tlsPools = u.tlsPools[1:]
	}
	u.tlsPools = append(u.tlsPools, tlsPoolEntry{version, pools})
	return pools, nil
}

func (item *route) applyBackendAuth(req *http.Request, token string) {
	req.Header.Del("Authorization")
	req.Header.Del("X-Sonaops-Identity")
	if item.auth == nil {
		if item.upstream.spec.Authentication.Type == "signed_identity" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		return
	}
	if item.auth.identity != "" && item.upstream.spec.Authentication.Type != "signed_identity" {
		req.Header.Set("X-Sonaops-Identity", item.auth.identity)
	}
	if item.auth.header != "" {
		req.Header.Set(item.auth.header, item.auth.value)
	}
}

func (item *route) outboundClient() *http.Client {
	if item.auth != nil {
		return item.auth.client
	}
	return item.upstream.pools.client(item.plan)
}

func (item *route) redactBackend(value any, token string) any {
	value = redactValue(value, token)
	if item.auth != nil {
		for _, secret := range item.auth.secrets {
			if secret != "" {
				value = redactValue(value, secret)
			}
		}
	}
	return value
}

func (a *outboundAuth) check(ctx context.Context) error {
	limited, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	ctx = limited
	if a.identityVersion != "" {
		var id string
		err := a.service.resources.DB.QueryRow(ctx, "SELECT id::text FROM gateway.upstream_credential($1)", a.upstreamID).Scan(&id)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return errTransferAuthorizationLost
			}
			return errors.Join(errLiveDependency, err)
		}
		if id != a.identityVersion {
			return errTransferAuthorizationLost
		}
	}
	for profile, version := range a.versions {
		var id string
		e := a.service.resources.DB.QueryRow(ctx, "SELECT id::text FROM gateway.backend_credential($1,$2)", a.upstreamID, profile).Scan(&id)
		if e != nil {
			if errors.Is(e, pgx.ErrNoRows) {
				return errTransferAuthorizationLost
			}
			return errors.Join(errLiveDependency, e)
		}
		if id != version {
			return errTransferAuthorizationLost
		}
	}
	return nil
}

func (s *Service) backendAccessToken(ctx context.Context, item *route, a contract.UpstreamAuthentication, version string, secret contract.AuthSecret) (string, error) {
	key := a.ProfileID + "/" + version + "/" + a.TokenEndpoint + "/" + a.ClientAuthentication + "/" + strings.Join(a.Scopes, " ") + tlsCacheKey(item)
	result := s.backendAuth.flights.DoChan(key, func() (any, error) {
		s.backendAuth.mu.Lock()
		if s.backendAuth.slots == nil {
			s.backendAuth.slots = make(chan struct{}, 8)
		}
		slots := s.backendAuth.slots
		s.backendAuth.mu.Unlock()
		limited, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		case <-limited.Done():
			return "", errUpstreamAuthUnavailable
		}
		return s.fetchBackendAccessToken(limited, item, a, version, secret)
	})
	select {
	case <-ctx.Done():
		return "", errUpstreamAuthUnavailable
	case r := <-result:
		if r.Err != nil {
			return "", r.Err
		}
		return r.Val.(string), nil
	}
}

func (s *Service) fetchBackendAccessToken(ctx context.Context, item *route, a contract.UpstreamAuthentication, version string, secret contract.AuthSecret) (token string, result error) {
	fetched := false
	defer func() {
		if fetched {
			outcome := 0
			if result != nil {
				outcome = 1
			}
			s.metrics.requests.oauthFetches[outcome].Add(1)
		}
	}()
	key := a.ProfileID + "/" + version + "/" + a.TokenEndpoint + "/" + a.ClientAuthentication + "/" + strings.Join(a.Scopes, " ") + tlsCacheKey(item)
	s.backendAuth.mu.Lock()
	if entry, ok := s.backendAuth.oauth[key]; ok && time.Now().Before(entry.expires) {
		s.backendAuth.mu.Unlock()
		s.metrics.requests.oauthCacheHits.Add(1)
		return entry.token, nil
	}
	s.backendAuth.mu.Unlock()
	fetched = true
	endpoint, e := url.Parse(a.TokenEndpoint)
	if e != nil {
		return "", errUpstreamAuthUnavailable
	}
	spec := contract.Upstream{Scheme: endpoint.Scheme, Host: endpoint.Hostname(), Port: 443, AllowCIDRs: a.TokenAllowCIDRs}
	if endpoint.Port() != "" {
		port, e := strconv.Atoi(endpoint.Port())
		if e != nil {
			return "", errUpstreamAuthUnavailable
		}
		spec.Port = port
	}
	cidrs, e := s.egress.upstreamCIDRs(spec)
	if e != nil {
		return "", errUpstreamAuthUnavailable
	}
	transport := s.egress.transport(*endpoint, cidrs)
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	// Reuse only the explicit TLS trust/certificate, not the business dial policy.
	if item.upstream.spec.ClientTLS != nil {
		_, tlsSecret, e := s.loadBackendCredential(ctx, item.spec.UpstreamID, item.upstream.spec.ClientTLS.ProfileID, "client_certificate")
		if e != nil {
			return "", e
		}
		cert, e := tlsSecret.Certificate()
		if e != nil {
			return "", errUpstreamAuthUnavailable
		}
		transport.TLSClientConfig.Certificates = []tls.Certificate{cert}
		if tlsSecret.CAPEM != "" {
			pool, _ := x509.SystemCertPool()
			if pool == nil {
				pool = x509.NewCertPool()
			}
			pool.AppendCertsFromPEM([]byte(tlsSecret.CAPEM))
			transport.TLSClientConfig.RootCAs = pool
		}
	}
	form := url.Values{"grant_type": {"client_credentials"}}
	if len(a.Scopes) > 0 {
		form.Set("scope", strings.Join(a.Scopes, " "))
	}
	if a.ClientAuthentication == "client_secret_post" {
		form.Set("client_id", secret.ClientID)
		form.Set("client_secret", secret.ClientSecret)
	}
	limited, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, e := http.NewRequestWithContext(limited, "POST", endpoint.String(), strings.NewReader(form.Encode()))
	if e != nil {
		return "", errUpstreamAuthUnavailable
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	if a.ClientAuthentication == "client_secret_basic" {
		req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(secret.OAuthBasic())))
	}
	response, e := client.Do(req)
	if e != nil {
		return "", errUpstreamAuthUnavailable
	}
	defer response.Body.Close()
	raw, e := io.ReadAll(io.LimitReader(response.Body, 32769))
	if e != nil || len(raw) > 32768 || response.StatusCode != 200 || !jsonContentType(response.Header.Get("Content-Type")) {
		return "", errUpstreamAuthUnavailable
	}
	if _, e := contract.DecodeJSON(raw); e != nil {
		return "", errUpstreamAuthUnavailable
	}
	var data struct {
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if json.Unmarshal(raw, &data) != nil || !strings.EqualFold(data.TokenType, "Bearer") || data.ExpiresIn < 1 || data.ExpiresIn > 86400 || !contract.ValidBearerToken(data.AccessToken) {
		return "", errUpstreamAuthUnavailable
	}
	ttl := min(time.Duration(data.ExpiresIn)*time.Second, 5*time.Minute)
	ttl -= min(ttl/10, 10*time.Second)
	s.backendAuth.mu.Lock()
	if s.backendAuth.oauth == nil {
		s.backendAuth.oauth = map[string]oauthCacheEntry{}
	}
	if len(s.backendAuth.oauth) >= 256 {
		for k, v := range s.backendAuth.oauth {
			if !time.Now().Before(v.expires) {
				delete(s.backendAuth.oauth, k)
			}
		}
		if len(s.backendAuth.oauth) >= 256 {
			for k := range s.backendAuth.oauth {
				delete(s.backendAuth.oauth, k)
				break
			}
		}
	}
	s.backendAuth.oauth[key] = oauthCacheEntry{data.AccessToken, time.Now().Add(ttl)}
	s.backendAuth.mu.Unlock()
	return data.AccessToken, nil
}

func tlsCacheKey(item *route) string {
	if item.auth == nil || item.upstream.spec.ClientTLS == nil {
		return ""
	}
	p := item.upstream.spec.ClientTLS.ProfileID
	return "/tls/" + p + "/" + item.auth.versions[p]
}

func (s *Service) prepareBackendAuth(ctx context.Context, item *route, identity string) (result error) {
	defer func() {
		for i, kind := range backendAuthenticationKinds {
			if kind == item.upstream.spec.Authentication.Type {
				outcome := 0
				if result != nil {
					outcome = 1
				}
				s.metrics.requests.authentication[i][outcome].Add(1)
				break
			}
		}
	}()
	auth, err := s.resolveBackendAuth(ctx, item, identity)
	if err != nil {
		return errUpstreamAuthUnavailable
	}
	item.auth = auth
	return nil
}
