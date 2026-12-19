package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
)

type api struct {
	PublishedProductID string            `json:"published_product_id,omitempty"`
	PublishedProduct   string            `json:"published_product,omitempty"`
	PublishedGroupID   string            `json:"published_group_id,omitempty"`
	PublishedGroup     string            `json:"published_group,omitempty"`
	Service            string            `json:"service"`
	TestEvidence       *testEvidenceView `json:"test_evidence"`
	contract.Route
	Key               string `json:"key"`
	GroupKey          string `json:"group_key"`
	Revision          string `json:"revision"`
	Enabled           bool   `json:"enabled"`
	Published         bool   `json:"published"`
	Generation        int64  `json:"generation"`
	PublicationStatus string `json:"publication_status"`
	ValidationError   string `json:"validation_error,omitempty"`
}

const draftRows = `SELECT a.id::text,a.draft,g.name,a.enabled,a.key,g.key,a.draft_generation,u.name,p.id::text,p.name
FROM management.apis a JOIN management.api_groups g ON g.id=a.group_id
JOIN management.services u ON u.id=a.service_id JOIN management.products p ON p.id=g.product_id`

type apiDraftForm struct {
	contract.Route
	Key        string `json:"key,omitempty"`
	Revision   string `json:"revision,omitempty"`
	Generation int64  `json:"generation"`
}

func collectDrafts(rows pgx.Rows) ([]api, error) {
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (api, error) {
		var item api
		var id, groupName, productID, productName string
		var draft []byte
		if err := row.Scan(&id, &draft, &groupName, &item.Enabled, &item.Key, &item.GroupKey, &item.Generation, &item.Service, &productID, &productName); err != nil {
			return item, err
		}
		if err := json.Unmarshal(draft, &item.Route); err != nil {
			return item, err
		}
		item.ID, item.Group, item.ProductID, item.Product = id, groupName, productID, productName
		var err error
		item.Revision, err = draftRevision(item.Route)
		return item, err
	})
}

func (s *service) apis(w http.ResponseWriter, r *http.Request) {
	active, err := s.activeRoutes(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	activeIDs := make(map[string]contract.Route, len(active))
	for _, route := range active {
		activeIDs[route.ID] = route
	}
	rows, err := s.DB.Query(r.Context(), draftRows+" ORDER BY a.path,a.method")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	items, err := collectDrafts(rows)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if items == nil {
		items = []api{}
	}
	for i := range items {
		previous, exists := activeIDs[items[i].ID]
		evidence, err := s.latestTestEvidence(r.Context(), items[i].ID)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		items[i].TestEvidence = evidence
		items[i].Published = exists
		items[i].PublicationStatus = "draft"
		if exists {
			items[i].PublishedProductID, items[i].PublishedProduct = previous.ProductID, previous.Product
			items[i].PublishedGroupID, items[i].PublishedGroup = previous.GroupID, previous.Group
			digest, err := draftRevision(previous)
			if err != nil {
				s.fail(w, r, err)
				return
			}
			items[i].PublicationStatus = "unpublished_changes"
			if digest == items[i].Revision {
				items[i].PublicationStatus = "published"
			}
		}
		if err := validateDraft(items[i].Route); err != nil {
			items[i].ValidationError = err.Error()
		}
	}
	items, err = filterResourceRows(r.Context(), s, "apis:read", "api", items)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	platform.JSON(w, 200, items)
}

func (s *service) createAPI(w http.ResponseWriter, r *http.Request) { s.saveAPI(w, r, true) }

func (s *service) updateAPI(w http.ResponseWriter, r *http.Request) { s.saveAPI(w, r, false) }

func (s *service) enableAPI(w http.ResponseWriter, r *http.Request) {
	s.enable(w, r, "UPDATE management.apis SET enabled=$2 WHERE id=$1", "api")
}

func (s *service) saveAPI(w http.ResponseWriter, r *http.Request, create bool) {
	id := ""
	if !create {
		if id = entityID(w, r); id == "" {
			return
		}
	}
	var in apiDraftForm
	if !decode(w, r, &in) {
		return
	}
	out, err := s.persistAPIDraft(r.Context(), in.Route, id, in.Key, in.Revision, in.Generation)
	status := http.StatusOK
	if create {
		status = http.StatusCreated
	}
	s.writeBundleResult(w, r, out, status, err)
}

func validateDraft(route contract.Route) error {
	if !platform.IsUUID(route.GroupID) || !platform.IsUUID(route.ServiceID) {
		return errors.New("Invalid group or service")
	}
	return contract.Validate(route)
}

func draftRevision(route contract.Route) (string, error) {
	data, err := contract.CanonicalConfigJSON(storageRoute(route))
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

func (s *service) persistAPIDraft(ctx context.Context, route contract.Route, id, key, expectedRevision string, generation int64) (api, error) {
	var out api
	if id != "" {
		if err := s.requireResource(ctx, "apis:write", "api", id); err != nil {
			return out, err
		}
	}
	if err := s.requireResource(ctx, "apis:write", "api_group", route.GroupID); err != nil {
		return out, err
	}
	if err := s.requireResource(ctx, "apis:write", "service", route.ServiceID); err != nil {
		return out, err
	}
	route, err := s.schemaRoute(ctx, route)
	if err != nil {
		return out, err
	}
	route.Name = strings.TrimSpace(route.Name)
	if key != "" && !contract.ResourceKey(key) {
		return out, bundleInputError("Invalid stable API key")
	}
	if err := validateWorkingDraft(route); err != nil {
		return out, bundleInputError(err.Error())
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	out, err = s.persistAPIDraftTx(ctx, tx, route, id, key, expectedRevision, generation)
	if err != nil {
		return out, err
	}
	return out, tx.Commit(ctx)
}

func (s *service) persistAPIDraftTx(ctx context.Context, tx pgx.Tx, route contract.Route, id, key, expectedRevision string, generation int64) (api, error) {
	var out api
	if err := validateGroupService(ctx, tx, route.GroupID, route.ServiceID); err != nil {
		return out, err
	}
	out.Route, out.Key = storageRoute(route), key
	draft, err := json.Marshal(out.Route)
	if err != nil {
		return out, err
	}
	action := "api.created"
	if id == "" {
		out.Enabled = true
		err = tx.QueryRow(ctx, `INSERT INTO management.apis(group_id,service_id,name,method,path,draft,key)
VALUES ($1,$2,$3,$4,$5,$6,coalesce(nullif($7,''),'api-' || replace(gen_random_uuid()::text,'-',''))) RETURNING id::text,key,draft_generation`,
			route.GroupID, route.ServiceID, route.Name, route.Method, route.Path, draft, key).Scan(&out.ID, &out.Key, &out.Generation)
	} else {
		action = "api.updated"
		var currentDraft []byte
		err = tx.QueryRow(ctx, "SELECT key,draft,enabled,draft_generation FROM management.apis WHERE id=$1 FOR UPDATE", id).
			Scan(&out.Key, &currentDraft, &out.Enabled, &out.Generation)
		if err != nil {
			return out, err
		}
		if generation != out.Generation {
			return out, releaseFault{"API draft changed; reload before saving"}
		}
		if key != "" && key != out.Key {
			return out, releaseFault{"Stable API key cannot be changed"}
		}
		if expectedRevision != "" {
			var current contract.Route
			if err := json.Unmarshal(currentDraft, &current); err != nil {
				return out, err
			}
			currentRevision, err := draftRevision(current)
			if err != nil {
				return out, err
			}
			if currentRevision != expectedRevision {
				return out, releaseFault{"API draft changed; review the current draft again"}
			}
		}
		var oldRoute contract.Route
		if err := json.Unmarshal(currentDraft, &oldRoute); err != nil {
			return out, err
		}
		if oldRoute.GroupID != route.GroupID {
			if err := s.requireResource(ctx, "apis:write", "api_group", oldRoute.GroupID); err != nil {
				return out, err
			}
		}
		err = changed(tx.Exec(ctx, `UPDATE management.apis SET group_id=$2,service_id=$3,name=$4,method=$5,path=$6,draft=$7 WHERE id=$1`,
			id, route.GroupID, route.ServiceID, route.Name, route.Method, route.Path, draft))
		out.ID = id
		oldDigest, _ := draftRevision(oldRoute)
		newDigest, _ := draftRevision(out.Route)
		if oldDigest != newDigest {
			out.Generation++
		}
	}
	if err != nil {
		return out, err
	}
	if err := tx.QueryRow(ctx, `SELECT g.name,g.key,p.id::text,p.name,u.name FROM management.api_groups g
JOIN management.products p ON p.id=g.product_id JOIN management.services u ON u.id=$2 WHERE g.id=$1`,
		route.GroupID, route.ServiceID).Scan(&out.Group, &out.GroupKey, &out.ProductID, &out.Product, &out.Service); err != nil {
		return out, err
	}
	out.Revision, err = draftRevision(out.Route)
	if err != nil {
		return out, err
	}
	if id == "" {
		if err := s.grantCreatedAPI(ctx, tx, out.ID, route.GroupID, route.ServiceID); err != nil {
			return out, err
		}
	}
	if err := audit(ctx, tx, action, out.ID); err != nil {
		return out, err
	}
	return out, nil
}

func (s *service) activeRoutes(ctx context.Context) ([]contract.Route, error) {
	return activeRoutesFrom(ctx, s.DB)
}

func activeRoutesFrom(ctx context.Context, db store.DBTX) ([]contract.Route, error) {
	row, err := store.New(db).ActiveVersion(ctx)
	if err != nil {
		return nil, err
	}
	if !row.VersionID.Valid {
		return nil, nil
	}
	snapshot, err := contract.DecodeSnapshot(row.Snapshot)
	if err != nil {
		return nil, err
	}
	return expandedSchemaRoutes(snapshot.Routes)
}

func (s *service) publicRoutes(ctx context.Context, developerID string) ([]contract.PublicAPI, error) {
	return publicRoutesFrom(ctx, s.DB, developerID)
}

func publicRoutesFrom(ctx context.Context, db store.DBTX, developerID string) ([]contract.PublicAPI, error) {
	routes, err := activeRoutesFrom(ctx, db)
	if err != nil || len(routes) == 0 {
		return nil, err
	}
	apiIDs := make([]string, 0, len(routes))
	serviceIDs := make([]string, 0, len(routes))
	productIDs := make([]string, 0, len(routes))
	for _, route := range routes {
		apiIDs = append(apiIDs, route.ID)
		serviceIDs = append(serviceIDs, route.ServiceID)
		productIDs = append(productIDs, route.ProductID)
	}
	rows, err := db.Query(ctx, `SELECT route.api_id,product.name FROM unnest($1::text[],$2::text[],$4::text[]) route(api_id,service_id,product_id)
JOIN management.apis a ON a.id=route.api_id::uuid AND a.enabled AND a.consumer_retired_at IS NULL
  AND (a.consumer_sunset_at IS NULL OR a.consumer_sunset_at > now())
JOIN management.services u ON u.id=route.service_id::uuid AND u.enabled
JOIN management.products product ON product.id=route.product_id::uuid
JOIN management.developer_api_permissions p ON p.developer_id=$3 AND p.api_id=a.id
JOIN management.developers d ON d.id=p.developer_id AND d.enabled`, apiIDs, serviceIDs, developerID, productIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	eligible := make(map[string]string)
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		eligible[id] = name
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	visiblePaths := make(map[string]bool, len(eligible))
	visibleVersions := make(map[[2]string]string, len(eligible))
	for _, route := range routes {
		if eligible[route.ID] != "" && route.Method == http.MethodGet {
			visiblePaths[route.Path] = true
		}
		if v := route.ConsumerVersion; eligible[route.ID] != "" && v != nil {
			visibleVersions[[2]string{v.FamilyID, v.Version}] = route.ID
		}
	}
	out := make([]contract.PublicAPI, 0, len(eligible))
	for _, route := range routes {
		if name := eligible[route.ID]; name != "" {
			route.Product = name
			api, err := route.PublicAPI()
			if err != nil {
				return nil, err
			}
			if api.CallPolicy != nil && api.CallPolicy.Idempotency != nil {
				key := *api.CallPolicy.Idempotency
				if !visiblePaths[key.ResultPath] {
					key.ResultPath = ""
				}
				api.CallPolicy.Idempotency = &key
			}
			if v := route.ConsumerVersion; v != nil && v.ReplacementVersion != "" {
				api.ConsumerVersion.ReplacementAPIID = visibleVersions[[2]string{v.FamilyID, v.ReplacementVersion}]
			}
			out = append(out, api)
		}
	}
	return out, nil
}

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
	Deployment        deploymentView  `json:"deployment"`
	CurrentDeployment *deploymentView `json:"current_deployment,omitempty"`
	Kind              string          `json:"kind"`
	CanRestore        bool            `json:"can_restore"`
	ID                int64           `json:"id"`
	CreatedAt         time.Time       `json:"created_at"`
	ActorType         string          `json:"actor_type"`
	ActorName         string          `json:"actor_name,omitempty"`
	Note              string          `json:"note"`
	Active            bool            `json:"active"`
	Count             int             `json:"route_count"`
	ServiceCount      int             `json:"service_count"`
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

func persistReleaseKind(ctx context.Context, tx pgx.Tx, snapshot contract.Snapshot, note, kind, action, subject string, out *releaseResult) error {
	raw, err := contract.EncodeSnapshot(snapshot)
	if err != nil {
		return releaseFault{err.Error()}
	}
	if kind != "inbound" && kind != "service" && kind != "policy" {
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
	candidates := make(map[string][]contract.Route)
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
		for _, previous := range candidates[route.Method] {
			if contract.Overlaps(previous, route) {
				return releaseFault{fmt.Sprintf("APIs %s and %s have overlapping paths", route.Name, previous.Name)}
			}
		}
		candidates[route.Method] = append(candidates[route.Method], route)
	}
	return nil
}

// Working drafts are structurally bounded but need not be executable.
func validateWorkingDraft(route contract.Route) error {
	if strings.HasPrefix(route.Path, contract.WebhookPublicPathPrefix) || route.Path == "/api/webhooks" {
		return errors.New("Use an inbound endpoint for /api/webhooks")
	}
	if !contract.ValidProcessingMode(route.RequestMode) || !contract.ValidProcessingMode(route.ResponseMode) {
		return errors.New("Select both request and response processing modes")
	}
	if !platform.IsUUID(route.GroupID) || !platform.IsUUID(route.ServiceID) {
		return errors.New("Select an API group and service")
	}
	if len(route.Name) > 120 || len(route.Description) > 4000 || len(route.Path) > 2048 || len(route.ServicePath) > 2048 {
		return errors.New("API draft metadata exceeds its size limit")
	}
	raw, err := json.Marshal(route)
	if err != nil || len(raw) > 1<<20 {
		return errors.New("API draft exceeds its size limit")
	}
	return nil
}
