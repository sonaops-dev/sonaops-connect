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
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type api struct {
	Upstream     string            `json:"upstream"`
	TestEvidence *testEvidenceView `json:"test_evidence"`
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

const draftRows = `SELECT a.id::text,a.draft,g.name,a.enabled,a.key,g.key,a.draft_generation,u.name
FROM management.apis a JOIN management.api_groups g ON g.id=a.group_id
JOIN management.upstreams u ON u.id=a.upstream_id`

type apiDraftForm struct {
	contract.Route
	Key        string `json:"key,omitempty"`
	Revision   string `json:"revision,omitempty"`
	Generation int64  `json:"generation"`
}

func collectDrafts(rows pgx.Rows) ([]api, error) {
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (api, error) {
		var item api
		var id, groupName string
		var draft []byte
		if err := row.Scan(&id, &draft, &groupName, &item.Enabled, &item.Key, &item.GroupKey, &item.Generation, &item.Upstream); err != nil {
			return item, err
		}
		if err := json.Unmarshal(draft, &item.Route); err != nil {
			return item, err
		}
		item.ID, item.Group = id, groupName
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
	if !platform.IsUUID(route.GroupID) || !platform.IsUUID(route.UpstreamID) {
		return errors.New("Invalid group or upstream")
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
	if err := s.requireResource(ctx, "apis:write", "upstream", route.UpstreamID); err != nil {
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
	var err error
	out.Route, out.Key = storageRoute(route), key
	draft, err := json.Marshal(out.Route)
	if err != nil {
		return out, err
	}
	action := "api.created"
	if id == "" {
		out.Enabled = true
		err = tx.QueryRow(ctx, `INSERT INTO management.apis(group_id,upstream_id,name,method,path,draft,key)
VALUES ($1,$2,$3,$4,$5,$6,coalesce(nullif($7,''),'api-' || replace(gen_random_uuid()::text,'-',''))) RETURNING id::text,key,draft_generation`,
			route.GroupID, route.UpstreamID, route.Name, route.Method, route.Path, draft, key).Scan(&out.ID, &out.Key, &out.Generation)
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
		err = changed(tx.Exec(ctx, `UPDATE management.apis SET group_id=$2,upstream_id=$3,name=$4,method=$5,path=$6,draft=$7 WHERE id=$1`,
			id, route.GroupID, route.UpstreamID, route.Name, route.Method, route.Path, draft))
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
	if err := tx.QueryRow(ctx, "SELECT name,key FROM management.api_groups WHERE id=$1", route.GroupID).Scan(&out.Group, &out.GroupKey); err != nil {
		return out, err
	}
	out.Revision, err = draftRevision(out.Route)
	if err != nil {
		return out, err
	}
	if id == "" {
		if err := s.grantCreatedAPI(ctx, tx, out.ID, route.GroupID, route.UpstreamID); err != nil {
			return out, err
		}
	}
	if err := audit(ctx, tx, action, out.ID); err != nil {
		return out, err
	}
	return out, nil
}

func (s *service) activeRoutes(ctx context.Context) ([]contract.Route, error) {
	row, err := s.store.ActiveVersion(ctx)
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
	routes, err := s.activeRoutes(ctx)
	if err != nil || len(routes) == 0 {
		return nil, err
	}
	apiIDs := make([]string, 0, len(routes))
	upstreamIDs := make([]string, 0, len(routes))
	for _, route := range routes {
		apiIDs = append(apiIDs, route.ID)
		upstreamIDs = append(upstreamIDs, route.UpstreamID)
	}
	rows, err := s.DB.Query(ctx, `SELECT route.api_id FROM unnest($1::text[],$2::text[]) route(api_id,upstream_id)
JOIN management.apis a ON a.id=route.api_id::uuid AND a.enabled AND a.consumer_retired_at IS NULL
  AND (a.consumer_sunset_at IS NULL OR a.consumer_sunset_at > now())
JOIN management.upstreams u ON u.id=route.upstream_id::uuid AND u.enabled
JOIN management.developer_api_permissions p ON p.developer_id=$3 AND p.api_id=a.id
JOIN management.developers d ON d.id=p.developer_id AND d.enabled`, apiIDs, upstreamIDs, developerID)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	eligible := make(map[string]bool, len(ids))
	for _, id := range ids {
		eligible[id] = true
	}
	visiblePaths := make(map[string]bool, len(ids))
	visibleVersions := make(map[[2]string]string, len(ids))
	for _, route := range routes {
		if eligible[route.ID] && route.Method == http.MethodGet {
			visiblePaths[route.Path] = true
		}
		if v := route.ConsumerVersion; eligible[route.ID] && v != nil {
			visibleVersions[[2]string{v.FamilyID, v.Version}] = route.ID
		}
	}
	out := make([]contract.PublicAPI, 0, len(ids))
	for _, route := range routes {
		if eligible[route.ID] && route.InboundWebhook == nil {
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
	Deployment    deploymentView `json:"deployment"`
	ID            int64          `json:"id"`
	CreatedAt     time.Time      `json:"created_at"`
	Actor         string         `json:"actor"`
	Note          string         `json:"note"`
	Active        bool           `json:"active"`
	Count         int            `json:"route_count"`
	UpstreamCount int            `json:"upstream_count"`
}

func (s *service) versions(w http.ResponseWriter, r *http.Request) {
	rows, err := s.DB.Query(r.Context(), `SELECT v.id,v.created_at,v.actor::text,v.note,coalesce(v.id=a.version_id,false),
jsonb_array_length(v.snapshot->'payload'->'routes'),jsonb_array_length(v.snapshot->'payload'->'upstreams')
FROM gateway.versions v CROSS JOIN gateway.active a ORDER BY v.id DESC LIMIT 100`)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (version, error) {
		var item version
		err := row.Scan(&item.ID, &item.CreatedAt, &item.Actor, &item.Note, &item.Active, &item.Count, &item.UpstreamCount)
		return item, err
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if items == nil {
		items = []version{}
	}
	for i := range items {
		items[i].Deployment, err = s.releaseDeployment(r.Context(), items[i].ID)
		if err != nil {
			s.fail(w, r, err)
			return
		}
	}
	platform.JSON(w, 200, items)
}

type releaseInput struct {
	Note      string `json:"note"`
	VersionID int64  `json:"version_id,omitempty"`
}

type releaseResult struct {
	VersionID  int64 `json:"version_id"`
	Generation int64 `json:"generation"`
}

type releaseFault struct{ string }

func (f releaseFault) Error() string { return f.string }

func (s *service) publishUpstream(w http.ResponseWriter, r *http.Request) {
	s.upstreamRelease(w, r, false)
}

func (s *service) rollbackUpstream(w http.ResponseWriter, r *http.Request) {
	s.upstreamRelease(w, r, true)
}

func (s *service) upstreamRelease(w http.ResponseWriter, r *http.Request, rollback bool) {
	if id := entityID(w, r); id != "" {
		s.release(w, r, id, rollback, 0)
	}
}

func (s *service) release(w http.ResponseWriter, r *http.Request, upstreamID string, rollback bool, versionID int64) {
	var in releaseInput
	if !decode(w, r, &in) {
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	if len(in.Note) > 500 {
		platform.Problem(w, 400, "Release notes are too long")
		return
	}
	if upstreamID != "" && rollback {
		versionID = in.VersionID
	}
	if rollback && versionID < 1 {
		platform.Problem(w, 400, "Select a release to restore")
		return
	}
	ctx := r.Context()
	result, err := s.setRelease(ctx, upstreamID, versionID, in.Note)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.notifyRelease(ctx, result)
	platform.JSON(w, 200, result)
}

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

func (s *service) setRelease(ctx context.Context, upstreamID string, rollbackID int64, note string) (releaseResult, error) {
	var out releaseResult
	if !platform.IsUUID(upstreamID) {
		return out, bundleInputError("Select an upstream resource")
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	var currentID int64
	if err = tx.QueryRow(ctx, "SELECT coalesce(version_id,0) FROM gateway.active FOR UPDATE").Scan(&currentID); err != nil {
		return out, err
	}
	snapshot, err := loadRelease(ctx, tx, currentID)
	if err != nil {
		return out, err
	}
	if err = s.replaceUpstream(ctx, tx, &snapshot, upstreamID, rollbackID); err != nil {
		return out, err
	}
	action := "upstream.published"
	if rollbackID > 0 {
		action = "upstream.rolled_back"
	}
	if err = validateReleaseRoutes(snapshot.Routes, snapshot.Upstreams); err != nil {
		return out, err
	}
	if err = persistRelease(ctx, tx, snapshot, note, action, upstreamID, &out); err != nil {
		return out, err
	}
	return out, tx.Commit(ctx)
}

func persistRelease(ctx context.Context, tx pgx.Tx, snapshot contract.Snapshot, note, action, subject string, out *releaseResult) error {
	raw, err := contract.EncodeSnapshot(snapshot)
	if err != nil {
		return releaseFault{err.Error()}
	}
	if err := saveConsumerLifecycle(ctx, tx, snapshot.Routes); err != nil {
		return err
	}
	if err := tx.QueryRow(ctx, "INSERT INTO gateway.versions(snapshot,actor,note) VALUES($1,$2,$3) RETURNING id", raw, actor(ctx).ID, note).
		Scan(&out.VersionID); err != nil {
		return err
	}
	if err := tx.QueryRow(ctx, "UPDATE gateway.active SET version_id=$1,generation=generation+1 RETURNING generation", out.VersionID).
		Scan(&out.Generation); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO gateway.release_targets(version_id,instance_id,required_generation,deadline)
SELECT $1,instance_id,$2,now()+interval '30 seconds' FROM gateway.instances WHERE last_seen_at>now()-interval '15 seconds'`, out.VersionID, out.Generation); err != nil {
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

func validateReleaseRoutes(routes []contract.Route, upstreams []contract.Upstream) error {
	if err := contract.ValidateTaskFamilies(routes); err != nil {
		return releaseFault{err.Error()}
	}
	if len(routes) > 2000 {
		return releaseFault{"A release can contain up to 2,000 APIs"}
	}
	published := make(map[string]bool, len(upstreams))
	targets := make(map[string]contract.Upstream, len(upstreams))
	for _, upstream := range upstreams {
		published[contract.UpstreamKey(upstream.ID, upstream.Revision)] = true
		targets[contract.UpstreamKey(upstream.ID, upstream.Revision)] = upstream
	}
	candidates := make(map[string][]contract.Route)
	for _, route := range routes {
		if err := validateDraft(route); err != nil {
			return releaseFault{fmt.Sprintf("API %s uses an invalid route", route.Name)}
		}
		if !published[contract.UpstreamKey(route.UpstreamID, route.UpstreamRevision)] {
			return releaseFault{fmt.Sprintf("Publish the upstream for API %s first", route.Name)}
		}
		if err := contract.ValidateRouteUpstream(route, targets[contract.UpstreamKey(route.UpstreamID, route.UpstreamRevision)]); err != nil {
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

func (s *service) replaceUpstream(ctx context.Context, tx pgx.Tx, snapshot *contract.Snapshot, id string, rollbackID int64) error {
	upstream, err := loadUpstreamDraft(ctx, tx, id, true)
	if err != nil {
		return err
	}
	if rollbackID > 0 {
		previous, err := loadRelease(ctx, tx, rollbackID)
		if err != nil {
			return err
		}
		idx := slices.IndexFunc(previous.Upstreams, func(item contract.Upstream) bool { return item.ID == id })
		if idx < 0 {
			return releaseFault{"This release has no configuration for the upstream"}
		}
		upstream = previous.Upstreams[idx]
	}
	if err := validateUpstreamCredentials(ctx, tx, upstream); err != nil {
		return err
	}

	if err := s.validateUpstreamPolicy(ctx, upstream); err != nil {
		return err
	}
	upstream.Revision = ""
	digest, err := configDigest(upstream)
	if err != nil {
		return err
	}
	var revisionID string
	err = tx.QueryRow(ctx, "SELECT id::text FROM management.upstream_revisions WHERE upstream_id=$1 AND digest=$2", id, digest).Scan(&revisionID)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `INSERT INTO management.upstream_revisions(upstream_id,draft_generation,digest,definition,actor_id)
SELECT id,draft_generation,$2,$3,$4 FROM management.upstreams WHERE id=$1 RETURNING id::text`, id, digest, upstream, actor(ctx).ID).Scan(&revisionID)
	}
	if err != nil {
		return err
	}
	upstream.Revision = revisionID
	if _, err := tx.Exec(ctx, "UPDATE management.upstreams SET published_revision_id=$2 WHERE id=$1", id, revisionID); err != nil {
		return err
	}
	idx := slices.IndexFunc(snapshot.Upstreams, func(item contract.Upstream) bool { return item.ID == id && item.Revision == upstream.Revision })
	if idx >= 0 {
		snapshot.Upstreams[idx] = upstream
	} else {
		snapshot.Upstreams = append(snapshot.Upstreams, upstream)
		slices.SortFunc(snapshot.Upstreams, func(a, b contract.Upstream) int { return strings.Compare(a.ID, b.ID) })
	}
	return nil
}

// Working drafts are structurally bounded but need not be executable.
func validateWorkingDraft(route contract.Route) error {
	if !platform.IsUUID(route.GroupID) || !platform.IsUUID(route.UpstreamID) {
		return errors.New("Select an API group and upstream")
	}
	if len(route.Name) > 120 || len(route.Description) > 4000 || len(route.Path) > 2048 || len(route.UpstreamPath) > 2048 {
		return errors.New("API draft metadata exceeds its size limit")
	}
	raw, err := json.Marshal(route)
	if err != nil || len(raw) > 1<<20 {
		return errors.New("API draft exceeds its size limit")
	}
	return nil
}
