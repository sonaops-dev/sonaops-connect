package gateway

import (
	"context"
	"crypto/subtle"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type controlStatus struct {
	SnapshotDigest      string `json:"snapshot_digest"`
	InstanceID          string `json:"instance_id"`
	ReleaseID           int64  `json:"release_id"`
	Generation          int64  `json:"generation"`
	SchemaVersion       int    `json:"schema_version"`
	AttemptedGeneration int64  `json:"attempted_generation"`
	Error               string `json:"error,omitempty"`
}

type probeResult struct {
	Code      string `json:"code"`
	LatencyMS int64  `json:"latency_ms"`
	Status    int    `json:"status,omitempty"`
}

func (s *Service) serveControl(w http.ResponseWriter, r *http.Request) {
	provided, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil || !s.controlCIDR.Contains(peer.Addr().Unmap()) ||
		!bearer || s.controlToken == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(s.controlToken)) != 1 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodPost && r.URL.Path == "/internal/apis/test/stream" {
		s.testAPIStream(w, r)
		return
	}
	if r.Method == http.MethodPost && r.URL.Path == "/internal/apis/test" {
		s.testAPI(w, r)
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == "/internal/upstreams/status" {
		s.releaseMu.Lock()
		status := s.status
		s.releaseMu.Unlock()
		platform.JSON(w, http.StatusOK, status)
		return
	}
	if r.Method != http.MethodPost || (r.URL.Path != "/internal/upstreams/probe" && r.URL.Path != "/internal/upstreams/validate") {
		http.NotFound(w, r)
		return
	}
	var spec contract.Upstream
	if err := platform.ReadJSON(w, r, &spec, 16<<10); err != nil || spec.Validate() != nil {
		platform.Problem(w, http.StatusBadRequest, "Invalid upstream specification")
		return
	}
	select {
	case s.probes <- struct{}{}:
		defer func() { <-s.probes }()
	default:
		platform.Problem(w, http.StatusTooManyRequests, "Gateway probe capacity is busy")
		return
	}
	if r.URL.Path == "/internal/upstreams/validate" {
		if spec.Authentication.Type == "oauth2_client_credentials" {
			endpoint, _ := url.Parse(spec.Authentication.TokenEndpoint)
			authSpec := spec
			authSpec.Host = endpoint.Hostname()
			authSpec.AllowCIDRs = spec.Authentication.TokenAllowCIDRs
			cidrs, err := s.egress.upstreamCIDRs(authSpec)
			if err == nil {
				ctx, cancel := context.WithTimeout(r.Context(), upstreamDialTimeout)
				_, err = s.egress.resolve(ctx, net.DefaultResolver, authSpec.Host, cidrs)
				cancel()
			}
			if err != nil {
				platform.Problem(w, http.StatusUnprocessableEntity, "OAuth token endpoint is unavailable or restricted")
				return
			}
		}

		cidrs, err := s.egress.upstreamCIDRs(spec)
		if err == nil {
			ctx, cancel := context.WithTimeout(r.Context(), upstreamDialTimeout)
			_, err = s.egress.resolve(ctx, net.DefaultResolver, spec.Host, cidrs)
			cancel()
		}
		if err != nil {
			if errors.Is(err, errResolve) {
				platform.Problem(w, http.StatusUnprocessableEntity, "Gateway could not resolve the destination")
			} else {
				platform.Problem(w, http.StatusUnprocessableEntity, "Destination is restricted by Gateway network protection")
			}
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	defaults := contract.DefaultRuntimePolicy()
	if release := s.release.Load(); release != nil {
		defaults = release.policy
	}
	upstream, err := newUpstream(spec, s.egress, defaults)
	if err != nil {
		platform.JSON(w, http.StatusOK, probeResult{Code: "egress_denied"})
		return
	}
	defer upstream.http.CloseIdleConnections()
	defer upstream.closeAuthClients()
	var auth *outboundAuth
	if spec.HealthPath != "" || spec.Authentication.Type != "signed_identity" {
		item := &route{spec: contract.Route{ID: platform.UUID(), UpstreamID: spec.ID}, upstream: upstream}
		item.upstreamID, _ = platform.ParseUUID(spec.ID)
		identity := s.identityFor(r.Context(), item, contract.Invocation{APIID: item.spec.ID, RequestID: platform.RequestID(r)}, platform.UUID())
		token, err := identity()
		if err == nil {
			err = s.prepareBackendAuth(r.Context(), item, token)
		}
		if err != nil {
			platform.JSON(w, 200, probeResult{Code: "credential_unavailable"})
			return
		}
		auth = item.auth
	}
	platform.JSON(w, http.StatusOK, probeWithAuth(r.Context(), upstream, auth))
}

func probe(parent context.Context, u *upstream) probeResult { return probeWithAuth(parent, u, nil) }

func probeWithAuth(parent context.Context, u *upstream, auth *outboundAuth) probeResult {
	start := time.Now()
	timeout := min(5*time.Second, time.Duration(u.spec.TimeoutMS)*time.Millisecond)
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	destination := u.origin
	destination.Path = u.spec.HealthPath
	if destination.Path == "" {
		destination.Path = "/"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, destination.String(), nil)
	if err != nil {
		return probeResult{Code: "egress_denied"}
	}
	item := &route{upstream: u, auth: auth}
	if auth != nil {
		item.applyBackendAuth(req, auth.identity)
	}
	response, err := item.outboundClient().Do(req)
	result := probeResult{Code: "ok", LatencyMS: time.Since(start).Milliseconds()}
	if err != nil {
		var certErr *tls.CertificateVerificationError
		switch {
		case errors.Is(err, errEgressDenied):
			result.Code = "egress_denied"
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			result.Code = "timeout"
		case errors.Is(err, errResolve):
			result.Code = "dns_failed"
		case errors.As(err, &certErr):
			result.Code = "tls_failed"
		default:
			result.Code = "connection_failed"
		}
		return result
	}
	_ = response.Body.Close()
	result.Status = response.StatusCode
	if u.spec.HealthPath != "" && (response.StatusCode < 200 || response.StatusCode >= 300) {
		result.Code = "unexpected_status"
	}
	return result
}

func instanceID() string { return platform.UUID() }
