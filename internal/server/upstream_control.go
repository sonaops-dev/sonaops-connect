package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"

	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type upstreamControl struct {
	masterKey []byte
	controlClient
}

func loadUpstreamControl() upstreamControl {
	master, err := platform.ReadUpstreamMasterKey(platform.Required("UPSTREAM_MASTER_KEY_FILE"))
	if err != nil {
		slog.Error("upstream master key configuration failed", "error", err)
		os.Exit(1)
	}
	return upstreamControl{
		masterKey:     master,
		controlClient: loadControlClient("GATEWAY_CONTROL_URL", "UPSTREAM_CONTROL_TOKEN_FILE"),
	}
}

type upstreamProbe struct {
	Kind      string `json:"kind"`
	Code      string `json:"code"`
	LatencyMS int64  `json:"latency_ms"`
	Status    int    `json:"status,omitempty"`
}

func (s *service) testUpstream(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" || !decode(w, r, &struct{}{}) {
		return
	}
	out, err := s.testUpstreamConnection(r.Context(), id)
	s.writeBundleResult(w, r, out, http.StatusOK, err)
}

func (s *service) testUpstreamConnection(ctx context.Context, id string) (upstreamProbe, error) {
	var result upstreamProbe
	if err := s.requireResource(ctx, "upstreams:test", "upstream", id); err != nil {
		return result, err
	}
	change, _, err := readUpstreamChange(ctx, s.DB, id, false)
	if err != nil {
		return result, err
	}
	before, err := upstreamConnectionProof(ctx, s.DB, change.Proposed)
	if err != nil {
		return result, err
	}
	result, err = s.probeUpstreamConfiguration(ctx, change.Proposed)
	if err != nil {
		return result, err
	}
	current, _, err := readUpstreamChange(ctx, s.DB, id, false)
	if err != nil {
		return result, err
	}
	after, err := upstreamConnectionProof(ctx, s.DB, current.Proposed)
	if err != nil {
		return result, err
	}
	if before != after {
		return result, releaseFault{"The connection settings or active credentials changed during the test"}
	}
	return result, s.writeManagementAudit(ctx, "upstream.tested", id+"/"+result.Code)
}

func (s *service) probeUpstreamConfiguration(ctx context.Context, upstream contract.Upstream) (upstreamProbe, error) {
	var result upstreamProbe
	status, err := s.request(ctx, http.MethodPost, "/internal/upstreams/probe", &upstream, &result)
	if err != nil || status != http.StatusOK {
		return result, errors.New("gateway connection check is unavailable")
	}
	switch result.Code {
	case "ok", "egress_denied", "dns_failed", "timeout", "connection_failed", "tls_failed", "unexpected_status", "credential_unavailable":
	default:
		return result, errors.New("gateway connection check returned an invalid result")
	}
	result.Kind = "reachability"
	if upstream.HealthPath != "" {
		result.Kind = "health"
	}
	return result, nil
}

type gatewayStatusView struct {
	InstanceID          string `json:"instance_id"`
	ReleaseID           int64  `json:"release_id"`
	Generation          int64  `json:"generation"`
	DesiredGeneration   int64  `json:"desired_generation"`
	SchemaVersion       int    `json:"schema_version"`
	AttemptedGeneration int64  `json:"attempted_generation"`
	Error               string `json:"error,omitempty"`
}

func (s *service) gatewayStatus(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var result gatewayStatusView
	status, err := s.request(ctx, http.MethodGet, "/internal/upstreams/status", nil, &result)
	if err != nil || status != http.StatusOK {
		platform.Problem(w, 503, "Gateway status is unavailable")
		return
	}
	if err := s.DB.QueryRow(ctx, "SELECT generation FROM gateway.active").Scan(&result.DesiredGeneration); err != nil {
		s.fail(w, r, err)
		return
	}
	platform.JSON(w, 200, result)
}
