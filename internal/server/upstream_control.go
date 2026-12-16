package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"

	"github.com/jackc/pgx/v5"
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

func (s *service) validateUpstreamPolicy(ctx context.Context, upstream contract.Upstream) error {
	status, err := s.request(ctx, http.MethodPost, "/internal/upstreams/validate", &upstream, nil)
	if err != nil {
		return err
	}
	switch status {
	case http.StatusNoContent:
		return nil
	case http.StatusUnprocessableEntity:
		return releaseFault{"The upstream is protected or its address could not be verified"}
	default:
		return errors.New("gateway upstream validation unavailable")
	}
}

type upstreamProbe struct {
	Code      string `json:"code"`
	LatencyMS int64  `json:"latency_ms"`
	Status    int    `json:"status,omitempty"`
}

func (s *service) testUpstream(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" || !decode(w, r, &struct{}{}) {
		return
	}
	ctx := r.Context()
	upstream, err := loadUpstreamDraft(ctx, s.DB, id, false)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var result upstreamProbe
	status, err := s.request(ctx, http.MethodPost, "/internal/upstreams/probe", &upstream, &result)
	if err != nil || status != http.StatusOK {
		platform.Problem(w, 503, "Gateway connection test is unavailable")
		return
	}
	// The Gateway reports a fixed code rather than the target URL, response
	// body, headers or raw transport error.
	switch result.Code {
	case "ok", "egress_denied", "dns_failed", "timeout", "connection_failed", "tls_failed", "unexpected_status", "credential_unavailable":
	default:
		platform.Problem(w, 503, "Gateway connection test returned an invalid result")
		return
	}
	if s.change(w, r, func(tx pgx.Tx) error {
		return audit(ctx, tx, "upstream.tested", id+"/"+result.Code)
	}) {
		platform.JSON(w, 200, result)
	}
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
