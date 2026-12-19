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

type serviceControl struct {
	masterKey []byte
	controlClient
}

func loadServiceControl() serviceControl {
	master, err := platform.ReadServiceMasterKey(platform.Required("SERVICE_MASTER_KEY_FILE"))
	if err != nil {
		slog.Error("service master key configuration failed", "error", err)
		os.Exit(1)
	}
	return serviceControl{
		masterKey:     master,
		controlClient: loadControlClient("GATEWAY_CONTROL_URL", "SERVICE_CONTROL_TOKEN_FILE"),
	}
}

type serviceNodeProbe struct {
	Host      string `json:"host"`
	Port      int    `json:"port"`
	Code      string `json:"code"`
	LatencyMS int64  `json:"latency_ms"`
	Status    int    `json:"status,omitempty"`
}

type serviceProbe struct {
	Results   []serviceNodeProbe `json:"results"`
	Kind      string              `json:"kind"`
	Code      string              `json:"code"`
	LatencyMS int64               `json:"latency_ms"`
	Status    int                 `json:"status,omitempty"`
}

func (s *service) testService(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" || !decode(w, r, &struct{}{}) {
		return
	}
	out, err := s.testServiceConnection(r.Context(), id)
	s.writeBundleResult(w, r, out, http.StatusOK, err)
}

func (s *service) testServiceConnection(ctx context.Context, id string) (serviceProbe, error) {
	var result serviceProbe
	if err := s.requireResource(ctx, "services:test", "service", id); err != nil {
		return result, err
	}
	change, _, err := readServiceChange(ctx, s.DB, id, false)
	if err != nil {
		return result, err
	}
	before, err := serviceConnectionProof(ctx, s.DB, change.Proposed)
	if err != nil {
		return result, err
	}
	result, err = s.probeServiceConfiguration(ctx, change.Proposed)
	if err != nil {
		return result, err
	}
	current, _, err := readServiceChange(ctx, s.DB, id, false)
	if err != nil {
		return result, err
	}
	after, err := serviceConnectionProof(ctx, s.DB, current.Proposed)
	if err != nil {
		return result, err
	}
	if before != after {
		return result, releaseFault{"The connection settings or active credentials changed during the test"}
	}
	if err := s.requireResource(ctx, "services:read", "service", id); err != nil {
		result.Results = []serviceNodeProbe{}
	}
	return result, s.writeManagementAudit(ctx, "service.tested", id+"/"+result.Code)
}

func (s *service) probeServiceConfiguration(ctx context.Context, service contract.Service) (serviceProbe, error) {
	var result serviceProbe
	status, err := s.requestWithLimit(ctx, http.MethodPost, "/internal/services/probe", &service, &result, 16<<10)
	if err != nil || status != http.StatusOK {
		return result, errors.New("gateway connection check is unavailable")
	}
	if !result.valid(service.Nodes) {
		return serviceProbe{}, errors.New("gateway connection check returned an invalid result")
	}
	if result.Results == nil {
		result.Results = []serviceNodeProbe{}
	}
	result.Kind = "reachability"
	if service.HealthPath != "" {
		result.Kind = "health"
	}
	return result, nil
}

func validProbeCode(code string) bool {
	switch code {
	case "ok", "egress_denied", "dns_failed", "timeout", "connection_failed", "tls_failed", "unexpected_status", "credential_unavailable":
		return true
	default:
		return false
	}
}

// A positive aggregate must cover exactly the active pool in configuration order.
func (p serviceProbe) valid(nodes []contract.ServiceNode) bool {
	if !validProbeCode(p.Code) {
		return false
	}
	if len(p.Results) == 0 {
		return p.Code != "ok"
	}
	index := 0
	passed := true
	for _, node := range nodes {
		if node.Role == "disabled" {
			continue
		}
		if index == len(p.Results) {
			return false
		}
		result := p.Results[index]
		if node.Host != result.Host || node.Port != result.Port || !validProbeCode(result.Code) {
			return false
		}
		passed = passed && result.Code == "ok"
		index++
	}
	return index == len(p.Results) && passed == (p.Code == "ok")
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
	status, err := s.request(ctx, http.MethodGet, "/internal/services/status", nil, &result)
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
