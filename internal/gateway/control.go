package gateway

import (
	"context"
	"crypto/subtle"
	"crypto/tls"
	"errors"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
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

type nodeResult struct {
	Host string `json:"host"`
	Port int    `json:"port"`
	probeStatus
}
type probeResult struct {
	probeStatus
	Results []nodeResult `json:"results,omitempty"`
}
type probeStatus struct {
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
	if r.Method != http.MethodPost || r.URL.Path != "/internal/upstreams/probe" {
		http.NotFound(w, r)
		return
	}
	var spec contract.Upstream
	if err := platform.ReadJSON(w, r, &spec, 128<<10); err != nil || spec.Validate() != nil {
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
	defaults := contract.DefaultRuntimePolicy()
	if release := s.release.Load(); release != nil {
		defaults = release.policy
	}
	upstream, err := newUpstream(spec, s.egress, defaults)
	if err != nil {
		platform.JSON(w, http.StatusOK, probeStatus{Code: "egress_denied"})
		return
	}
	defer upstream.closeIdle()
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	platform.JSON(w, http.StatusOK, s.probeAll(ctx, upstream))
}

func (s *Service) probeAuth(ctx context.Context, u *upstream, requestID string) (*outboundAuth, error) {
	spec := u.spec
	if spec.HealthPath == "" && spec.Authentication.Type == "signed_identity" && spec.ClientTLS == nil {
		return nil, nil
	}
	item := &route{spec: contract.Route{ID: platform.UUID(), UpstreamID: spec.ID}, upstream: u}
	item.upstreamID, _ = platform.ParseUUID(spec.ID)
	token, err := s.identityFor(ctx, item, contract.Invocation{APIID: item.spec.ID, RequestID: requestID}, platform.UUID())()
	if err != nil {
		return nil, err
	}
	return s.resolveBackendAuth(ctx, item, token)
}

func (s *Service) probeAll(ctx context.Context, u *upstream) probeResult {
	start := time.Now()
	result := probeResult{Results: make([]nodeResult, len(u.pool.nodes))}
	var wg sync.WaitGroup
	for i, node := range u.pool.nodes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			port, _ := strconv.Atoi(node.origin.Port())
			var status probeStatus
			select {
			case <-ctx.Done():
				status.Code = "timeout"
			case s.healthSlots <- struct{}{}:
				status = s.probeNode(ctx, u, node)
				<-s.healthSlots
			}
			result.Results[i] = nodeResult{Host: node.origin.Hostname(), Port: port, probeStatus: status}
		}()
	}
	wg.Wait()
	result.probeStatus = result.Results[0].probeStatus
	for _, r := range result.Results {
		if r.Code != "ok" {
			result.probeStatus = r.probeStatus
			break
		}
	}
	result.LatencyMS = time.Since(start).Milliseconds()
	return result
}

func (s *Service) probeNode(parent context.Context, u *upstream, node *backendNode) probeStatus {
	start := time.Now()
	ctx, cancel := context.WithTimeout(parent, time.Duration(u.spec.HealthTimeoutMS)*time.Millisecond)
	defer cancel()
	requestID := platform.UUID()
	auth, err := s.probeAuth(ctx, u, requestID)
	if err != nil {
		return probeStatus{Code: "credential_unavailable", LatencyMS: time.Since(start).Milliseconds()}
	}
	destination := node.origin
	destination.Path = u.spec.HealthPath
	if destination.Path == "" {
		destination.Path = "/"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, destination.String(), nil)
	if err != nil {
		return probeStatus{Code: "egress_denied"}
	}
	req.Header.Set("X-Request-ID", requestID)
	item := &route{upstream: u, auth: auth}
	if auth != nil {
		item.applyBackendAuth(req, auth.identity)
	}
	response, err := item.outboundClient().Do(req)
	result := probeStatus{Code: "ok", LatencyMS: time.Since(start).Milliseconds()}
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
	if response.StatusCode >= 500 || u.spec.HealthPath != "" && (response.StatusCode < 200 || response.StatusCode >= 300) {
		result.Code = "unexpected_status"
	}
	return result
}

func instanceID() string { return platform.UUID() }
