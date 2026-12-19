package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func (s *service) catalog(w http.ResponseWriter, r *http.Request) {
	routes, err := s.publicRoutes(r.Context(), actor(r.Context()).DeveloperID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if routes == nil {
		routes = []contract.PublicAPI{}
	}
	platform.JSON(w, 200, routes)
}

type version struct {
	Deployment        deploymentView       `json:"deployment"`
	CurrentDeployment *deploymentView      `json:"current_deployment,omitempty"`
	Kind              contract.ReleaseKind `json:"kind"`
	CanRestore        bool                 `json:"can_restore"`
	ID                int64                `json:"id"`
	CreatedAt         time.Time            `json:"created_at"`
	ActorType         string               `json:"actor_type"`
	ActorName         string               `json:"actor_name,omitempty"`
	Note              string               `json:"note"`
	Active            bool                 `json:"active"`
	Count             int                  `json:"route_count"`
	ServiceCount      int                  `json:"service_count"`
}

func (s *service) versions(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT v.id,v.created_at,v.actor_type,
 CASE WHEN $1::boolean OR (v.actor=$2 AND v.actor_type=$3) THEN v.actor_name ELSE '' END,
 v.note,coalesce(v.id=a.version_id,false),
jsonb_array_length(v.snapshot->'payload'->'routes'),jsonb_array_length(v.snapshot->'payload'->'services'),
 v.kind, (v.snapshot->'payload'->'routes') IS DISTINCT FROM (active_version.snapshot->'payload'->'routes')
FROM gateway.versions v CROSS JOIN gateway.active a JOIN gateway.versions active_version ON active_version.id=a.version_id
ORDER BY v.id DESC LIMIT 100`, actor(ctx).Role == "admin", actor(ctx).ID, managementAccess(ctx).ActorType())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (version, error) {
		var item version
		err := row.Scan(&item.ID, &item.CreatedAt, &item.ActorType, &item.ActorName, &item.Note, &item.Active, &item.Count, &item.ServiceCount, &item.Kind, &item.CanRestore)
		return item, err
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if items == nil {
		items = []version{}
	}
	ids := make([]int64, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	deployments, err := readReleaseDeployments(ctx, tx, ids)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for i := range items {
		items[i].Deployment = deployments[items[i].ID]
		if items[i].Active {
			current, err := readCurrentReleaseDeployment(ctx, tx, items[i].ID)
			if err != nil {
				s.fail(w, r, err)
				return
			}
			items[i].CurrentDeployment = &current
		}
	}
	if err := tx.Commit(ctx); err != nil {
		s.fail(w, r, err)
		return
	}
	platform.JSON(w, 200, items)
}

type releaseResult struct {
	VersionID  int64 `json:"version_id"`
	Generation int64 `json:"generation"`
}

type releaseFault struct{ string }

func (f releaseFault) Error() string { return f.string }

func (s *service) notifyRelease(ctx context.Context, result releaseResult) {
	notifyCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if err := s.Redis.Publish(notifyCtx, contract.VersionChannel, result.Generation).Err(); err != nil {
		slog.Warn("release notification failed and will be reconciled by polling", "generation", result.Generation, "error", err)
	}
}

func loadRelease(ctx context.Context, tx pgx.Tx, id int64) (contract.Snapshot, error) {
	if id == 0 {
		return contract.NormalizeSnapshot(contract.Snapshot{Policy: contract.DefaultRuntimePolicy()}), nil
	}
	var raw []byte
	if err := tx.QueryRow(ctx, "SELECT snapshot FROM gateway.versions WHERE id=$1", id).Scan(&raw); err != nil {
		return contract.Snapshot{}, err
	}
	return contract.DecodeSnapshot(raw)
}

func persistReleaseKind(ctx context.Context, tx pgx.Tx, snapshot contract.Snapshot, note string, kind contract.ReleaseKind, action, subject string, out *releaseResult) error {
	return persistRelease(ctx, tx, snapshot, note, kind, action, subject, 0, out)
}

func persistRelease(ctx context.Context, tx pgx.Tx, snapshot contract.Snapshot, note string, kind contract.ReleaseKind, action, subject string, catalogSource int64, out *releaseResult) error {
	if !kind.Valid() {
		return errors.New("invalid release kind")
	}
	if (kind == contract.ReleaseRollback) != (catalogSource > 0) {
		return errors.New("historical catalog source required for API rollback")
	}
	raw, err := contract.EncodeSnapshot(snapshot)
	if err != nil {
		return releaseFault{err.Error()}
	}
	if kind != contract.ReleaseInbound && kind != contract.ReleaseService && kind != contract.ReleasePolicy {
		if err := saveConsumerLifecycle(ctx, tx, snapshot.Routes); err != nil {
			return err
		}
	}
	publisher := actor(ctx)
	access := managementAccess(ctx)
	name := publisher.Email
	switch access.ActorType() {
	case "management_client":
		if err := tx.QueryRow(ctx, "SELECT name FROM management.clients WHERE id=$1", publisher.ID).Scan(&name); err != nil {
			return err
		}
	case "external_operator":
		name = access.OperatorSubject
	}
	if err := tx.QueryRow(ctx, `INSERT INTO gateway.versions(snapshot,kind,actor,actor_type,actor_name,note)
 VALUES($1,$2,$3,$4,$5,$6) RETURNING id`, raw, kind, publisher.ID, access.ActorType(), name, note).
		Scan(&out.VersionID); err != nil {
		return err
	}
	if err := storeReleaseCatalog(ctx, tx, out.VersionID, catalogSource, snapshot); err != nil {
		return err
	}
	if err := tx.QueryRow(ctx, "UPDATE gateway.active SET version_id=$1,generation=generation+1 RETURNING generation", out.VersionID).
		Scan(&out.Generation); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO gateway.release_targets(version_id,instance_id,instance_name,required_generation,deadline,observed_generation,observed_digest,observed_at)
SELECT $1,instance_id,instance_name,$2,clock_timestamp()+interval '30 seconds',loaded_generation,snapshot_digest,last_seen_at
FROM gateway.instances WHERE stopped_at IS NULL AND last_seen_at>clock_timestamp()-interval '15 seconds'`, out.VersionID, out.Generation); err != nil {
		return err
	}
	if subject == "" {
		subject = strconv.FormatInt(out.VersionID, 10)
	} else {
		subject += "/" + strconv.FormatInt(out.VersionID, 10)
	}
	if err := audit(ctx, tx, action, subject); err != nil {
		return err
	}
	return nil
}

func validateReleaseRoutes(routes []contract.Route, services []contract.Service) error {
	if err := contract.ValidateTaskFamilies(routes); err != nil {
		return releaseFault{err.Error()}
	}
	if len(routes) > 2000 {
		return releaseFault{"A release can contain up to 2,000 APIs"}
	}
	published := make(map[string]bool, len(services))
	targets := make(map[string]contract.Service, len(services))
	for _, service := range services {
		published[service.ID] = true
		targets[service.ID] = service
	}
	var index contract.RouteIndex[struct{}]
	names := make(map[[2]string]string, len(routes))
	for _, route := range routes {
		if err := validateDraft(route); err != nil {
			return releaseFault{fmt.Sprintf("API %s uses an invalid route", route.Name)}
		}
		if !published[route.ServiceID] {
			return releaseFault{fmt.Sprintf("Publish the service for API %s first", route.Name)}
		}
		if err := contract.ValidateRouteService(route, targets[route.ServiceID]); err != nil {
			return releaseFault{err.Error()}
		}
		if err := index.Add(route.Method, route.Path, struct{}{}); err != nil {
			var conflict *contract.RouteConflict
			if errors.As(err, &conflict) {
				previous := names[[2]string{route.Method, conflict.Path}]
				return releaseFault{fmt.Sprintf("APIs %s and %s have overlapping paths", route.Name, previous)}
			}
			return releaseFault{err.Error()}
		}
		names[[2]string{route.Method, route.Path}] = route.Name
	}
	return nil
}
