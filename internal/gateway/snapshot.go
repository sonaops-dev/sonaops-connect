package gateway

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type snapshot struct {
	streams    atomic.Int64
	policy     contract.RuntimePolicy
	generation int64
	version    int64
	schema     int
	routes     map[string][]*route
	upstreams  map[string]*upstream
	mu         sync.Mutex
	retired    bool
	stopHealth context.CancelFunc
	inUse      int
}

type route struct {
	inbound               *contract.InboundRevision
	media                 responseMedia
	identityCredentialID  string
	auth                  *outboundAuth
	metrics               *metrics
	release               *snapshot
	evaluation            *contract.EvaluationBudget
	declaredTimeoutMS     int
	declaredRatePerMinute int
	governance            contract.GovernanceLimits
	spec                  contract.Route
	id                    pgtype.UUID
	upstreamID            pgtype.UUID
	upstream              *upstream
	plan                  *contract.Plan
	taskDependencies      []pgtype.UUID
	specificity           int
}

func compileSnapshot(generation, version int64, raw []byte, policy egressPolicy) (*snapshot, error) {
	contents := contract.Snapshot{Policy: contract.DefaultRuntimePolicy()}
	var routes []contract.SnapshotRoute
	if generation == 0 && version == 0 && len(raw) == 0 {
		// The singleton has no release until the first publication.
	} else {
		if generation < 1 || version < 1 {
			return nil, errors.New("invalid release identity")
		}
		var err error
		contents, routes, err = contract.DecodeCompiledSnapshot(raw)
		if err != nil {
			return nil, err
		}
	}
	result := &snapshot{
		generation: generation, version: version, schema: contract.SnapshotSchemaVersion, policy: contents.Policy,
		routes: map[string][]*route{}, upstreams: map[string]*upstream{},
	}
	complete := false
	defer func() {
		if !complete {
			result.retire()
		}
	}()
	for _, spec := range contents.Upstreams {
		upstream, err := newUpstream(spec, policy, contents.Policy)
		if err != nil {
			return nil, fmt.Errorf("upstream validation failed: %w", err)
		}
		result.upstreams[spec.ID] = upstream
	}
	taskDependencies := contract.TaskDependencies(contents.Routes)
	for _, resolved := range routes {
		item := resolved.Route
		id, ok := platform.ParseUUID(item.ID)
		upstreamID, validUpstream := platform.ParseUUID(item.UpstreamID)
		if !ok || !validUpstream {
			return nil, errors.New("invalid route or upstream identity")
		}
		upstream := result.upstreams[item.UpstreamID]
		if upstream == nil {
			return nil, errors.New("route references an unavailable upstream")
		}
		if err := contract.ValidateRouteUpstream(item, upstream.spec); err != nil {
			return nil, err
		}
		declaredTimeout, declaredRate := item.TimeoutMS, item.RatePerMinute
		if item.TimeoutMS == 0 {
			item.TimeoutMS = contents.Policy.DefaultTimeoutMS
		}
		if item.RatePerMinute == 0 {
			item.RatePerMinute = contents.Policy.DefaultRatePerMinute
		}
		var required []pgtype.UUID
		for _, dependency := range taskDependencies[item.ID] {
			dependencyID, ok := platform.ParseUUID(dependency)
			if !ok {
				return nil, errors.New("task references an invalid dependency identity")
			}
			required = append(required, dependencyID)
		}
		specificity := strings.Count(item.Path, "/") - strings.Count(item.Path, "{")
		result.routes[item.Method] = append(result.routes[item.Method], &route{
			inbound: resolved.Inbound, declaredTimeoutMS: declaredTimeout, declaredRatePerMinute: declaredRate, spec: item, id: id, upstreamID: upstreamID, upstream: upstream, plan: resolved.Plan, specificity: specificity,
			taskDependencies: required,
		})
	}
	for _, routes := range result.routes {
		slices.SortFunc(routes, func(a, b *route) int {
			if a.specificity != b.specificity {
				return b.specificity - a.specificity
			}
			return strings.Compare(a.spec.Path, b.spec.Path)
		})
	}
	complete = true
	return result, nil
}

// A circuit belongs to one immutable upstream configuration and its resolved
// settings. Keep sharing its observations across a snapshot handoff without
// sharing transports or auth clients, which have their own snapshot lifetime.
func (s *snapshot) inheritCircuits(previous *snapshot) {
	if previous == nil {
		return
	}
	for id, candidate := range s.upstreams {
		prior := previous.upstreams[id]
		if prior != nil && prior.spec.Revision == candidate.spec.Revision &&
			prior.spec.BreakerFailures == candidate.spec.BreakerFailures &&
			prior.spec.BreakerCooldownMS == candidate.spec.BreakerCooldownMS {
			candidate.pool = prior.pool
		}
	}
}

func (s *snapshot) match(r *http.Request) (*route, map[string]string) {
	for _, item := range s.routes[r.Method] {
		fields, ok := contract.Match(item.spec, r)
		if ok {
			return item, fields
		}
	}
	return nil, nil
}

// Retire and acquire serialize the handoff. Requests that already acquired an
// earlier snapshot can finish before its transports are closed.
func (s *snapshot) acquire() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.retired {
		return false
	}
	s.inUse++
	return true
}

func (s *snapshot) release() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.inUse--
	s.closeIfIdle()
}

func (s *snapshot) retire() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.retired = true
	if s.stopHealth != nil {
		s.stopHealth()
	}
	s.closeIfIdle()
}

func (s *snapshot) closeIfIdle() {
	if s.retired && s.inUse == 0 {
		for _, upstream := range s.upstreams {
			upstream.closeIdle()
		}
	}
}

func (r *route) governanceSpec() contract.Route {
	spec := r.spec
	spec.TimeoutMS = r.declaredTimeoutMS
	spec.RatePerMinute = r.declaredRatePerMinute
	return spec
}
