package server

import (
	"errors"
	"net/http"

	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

// Only accept the numeric inputs needed by ResolveGovernance. An incomplete
// API can inspect its limits without sending bindings, fixtures or credentials.
type apiLimitInput struct {
	ServiceID    string                     `json:"service_id"`
	TimeoutMS     int                        `json:"timeout_ms"`
	RatePerMinute int                        `json:"rate_per_minute"`
	Governance    *contract.GovernanceLimits `json:"governance,omitempty"`
	Stream        *struct {
		MaxBytes      int64 `json:"max_bytes"`
		MaxDurationMS int   `json:"max_duration_ms"`
	} `json:"stream,omitempty"`
}

type apiLimitPreview struct {
	DefaultTimeoutMS     int                          `json:"default_timeout_ms"`
	DefaultRatePerMinute int                          `json:"default_rate_per_minute"`
	Effective            contract.EffectiveGovernance `json:"effective"`
}

func (in apiLimitInput) resolve(policy contract.RuntimePolicy, limits *contract.GovernanceLimits) (apiLimitPreview, error) {
	out := apiLimitPreview{DefaultTimeoutMS: policy.DefaultTimeoutMS, DefaultRatePerMinute: policy.DefaultRatePerMinute}
	if in.RatePerMinute > 60000 {
		return out, errors.New("API rate must not exceed 60000 requests per minute")
	}
	route := contract.Route{TimeoutMS: in.TimeoutMS, RatePerMinute: in.RatePerMinute, Governance: in.Governance}
	if stream := in.Stream; stream != nil {
		if stream.MaxBytes < 1 || stream.MaxDurationMS < 100 {
			return out, errors.New("Invalid stream limits")
		}
		// The gateway applies the same two stream caps to SSE, NDJSON and WebSocket.
		route.StreamPolicy = &contract.StreamPolicy{MaxBytes: stream.MaxBytes, MaxDurationMS: stream.MaxDurationMS}
	}
	effective, err := contract.ResolveGovernance(policy, contract.Service{Governance: limits}, route, nil)
	out.Effective = effective
	return out, err
}

func (s *service) previewAPILimits(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var in apiLimitInput
	if !decode(w, r, &in, 8192) {
		return
	}
	if !platform.IsUUID(in.ServiceID) {
		platform.Problem(w, 400, "Select a valid service")
		return
	}
	ctx := r.Context()
	if err := s.requireResource(ctx, "apis:write", "service", in.ServiceID); err != nil {
		s.fail(w, r, err)
		return
	}
	// Read the published revision and active policy at one point in time.
	var policy contract.RuntimePolicy
	var limits *contract.GovernanceLimits
	err := s.DB.QueryRow(ctx, `SELECT p.policy, rev.definition->'governance'
FROM management.services u
JOIN management.service_revisions rev ON rev.id=u.published_revision_id
CROSS JOIN auth.active_operating_policy p
WHERE u.id=$1 AND p.policy IS NOT NULL`, in.ServiceID).Scan(&policy, &limits)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out, err := in.resolve(policy, limits)
	if err != nil {
		platform.Problem(w, 422, err.Error())
		return
	}
	platform.JSON(w, 200, out)
}
