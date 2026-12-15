package gateway

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sonaops/sonaops-openapi/internal/contract"
	"github.com/sonaops/sonaops-openapi/internal/platform"
)

type snapshot struct {
	generation int64
	version    int64
	schema     int
	routes     map[string][]*route
}

type route struct {
	spec        contract.Route
	id          pgtype.UUID
	upstreamID  pgtype.UUID
	target      *target
	specificity int
}

func compileSnapshot(generation, version int64, raw []byte, targets map[string]*target) (*snapshot, error) {
	items, err := contract.DecodeSnapshot(raw)
	if err != nil {
		return nil, err
	}
	result := &snapshot{generation: generation, version: version, routes: map[string][]*route{}}
	if bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) {
		result.schema = contract.SnapshotSchemaVersion
	}
	shapes := map[string]bool{}
	ids := map[string]bool{}
	for _, item := range items {
		id, ok := platform.ParseUUID(item.ID)
		upstreamID, validUpstream := platform.ParseUUID(item.UpstreamID)
		if err := contract.Validate(item); err != nil || !ok || !platform.IsUUID(item.GroupID) || !validUpstream {
			return nil, errors.New("invalid route definition")
		}
		shape := contract.Shape(item)
		if shapes[shape] || ids[item.ID] {
			return nil, errors.New("duplicate route identity or path template")
		}
		t := targets[item.Target]
		if t == nil {
			return nil, fmt.Errorf("deployment target %q is unavailable", item.Target)
		}
		ids[item.ID], shapes[shape] = true, true
		specificity := strings.Count(item.Path, "/") - strings.Count(item.Path, "{")
		result.routes[item.Method] = append(result.routes[item.Method], &route{
			spec: item, id: id, upstreamID: upstreamID, target: t, specificity: specificity,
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
	return result, nil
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
