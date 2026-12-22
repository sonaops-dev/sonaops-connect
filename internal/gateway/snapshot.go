package gateway

import (
	"context"
	"errors"
	"fmt"
	"net/http"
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
	routes     contract.RouteIndex[*route]
	inbound    contract.RouteIndex[*route]
	sockets    map[string]*route
	services   map[string]*service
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
	serviceID             pgtype.UUID
	service               *service
	plan                  *contract.Plan
	taskDependencies      []pgtype.UUID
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
		services: map[string]*service{},
	}
	complete := false
	defer func() {
		if !complete {
			result.retire()
		}
	}()
	for _, spec := range contents.Services {
		service, err := newService(spec, policy, contents.Policy)
		if err != nil {
			return nil, fmt.Errorf("service validation failed: %w", err)
		}
		result.services[spec.ID] = service
	}
	taskDependencies := contract.TaskDependencies(contents.Routes)
	for _, resolved := range routes {
		item := resolved.Route
		id, ok := platform.ParseUUID(item.ID)
		serviceID, validService := platform.ParseUUID(item.ServiceID)
		if !ok || !validService {
			return nil, errors.New("invalid route or service identity")
		}
		service := result.services[item.ServiceID]
		if service == nil {
			return nil, errors.New("route references an unavailable service")
		}
		if err := contract.ValidateRouteService(item, service.spec); err != nil {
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
		if err := result.addRoute(&route{
			inbound: resolved.Inbound, declaredTimeoutMS: declaredTimeout, declaredRatePerMinute: declaredRate, spec: item, id: id, serviceID: serviceID, service: service, plan: resolved.Plan,
			taskDependencies: required,
		}); err != nil {
			return nil, err
		}
	}
	complete = true
	return result, nil
}

func (s *snapshot) addRoute(item *route) error {
	if item.inbound != nil {
		return s.inbound.AddInbound(item.spec.Method, item.spec.Path, item)
	}
	if err := s.routes.Add(item.spec.Method, item.spec.Path, item); err != nil {
		return err
	}
	if item.plan != nil && item.plan.IsWebSocket() {
		if s.sockets == nil {
			s.sockets = make(map[string]*route)
		}
		s.sockets[item.spec.ID] = item
	}
	return nil
}

// A circuit belongs to one immutable service configuration and its resolved
// settings. Keep sharing its observations across a snapshot handoff without
// sharing transports or auth clients, which have their own snapshot lifetime.
func (s *snapshot) inheritCircuits(previous *snapshot) {
	if previous == nil {
		return
	}
	for id, candidate := range s.services {
		prior := previous.services[id]
		if prior != nil && prior.spec.Revision == candidate.spec.Revision &&
			prior.spec.BreakerFailures == candidate.spec.BreakerFailures &&
			prior.spec.BreakerCooldownMS == candidate.spec.BreakerCooldownMS {
			candidate.pool = prior.pool
		}
	}
}

func (s *snapshot) match(r *http.Request) (*route, map[string]string) {
	if strings.HasPrefix(r.URL.Path, contract.WebhookPublicPathPrefix) {
		item, fields, _ := s.inbound.MatchInbound(r)
		return item, fields
	}
	item, fields, _ := s.routes.Match(r)
	return item, fields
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
		for _, service := range s.services {
			service.closeIdle()
		}
	}
}

func (r *route) governanceSpec() contract.Route {
	spec := r.spec
	spec.TimeoutMS = r.declaredTimeoutMS
	spec.RatePerMinute = r.declaredRatePerMinute
	return spec
}
