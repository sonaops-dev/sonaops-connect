package server

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type bundlePlanInput struct {
	SignedCases     *string            `json:"signed_cases,omitempty"`
	Bundle          contract.APIBundle `json:"bundle"`
	ServiceBindings map[string]string  `json:"service_bindings,omitempty"`
}

type bundlePublishInput struct {
	Revision string `json:"revision"`
	Note     string `json:"note"`
}

type bundleChangeDocument struct {
	verified       *contract.SyntheticSuite
	resolved       []bundleAPITarget // Only used while constructing the preview.
	Input          bundlePlanInput   `json:"input"`
	TargetRevision string            `json:"target_revision"`
	Name           string            `json:"name"`
	Changes        []bundleChange    `json:"changes"`
}

// Add display names from the immutable import document to the response.
// These fields do not participate in the review fingerprint.
func (bundle *bundleChangeDocument) labelChanges(changes []bundleChange) {
	names := make(map[string]string, len(bundle.Input.Bundle.APIs))
	for _, api := range bundle.Input.Bundle.APIs {
		names[api.Key] = api.Definition.Name
	}
	for i := range changes {
		changes[i].Name = names[changes[i].Key]
	}
}

func (s *service) planBundleImport(ctx context.Context, in bundlePlanInput) (bundleImportPlan, error) {
	var out bundleImportPlan
	if err := in.Bundle.Validate(); err != nil {
		return out, bundleInputError(err.Error())
	}
	verified, err := s.verifySource(in)
	if err != nil {
		return out, err
	}
	digest, err := in.Bundle.ContentDigest()
	if err != nil {
		return out, bundleInputError(err.Error())
	}
	if err = validateBundleBindings(in.Bundle, in.ServiceBindings); err != nil {
		return out, err
	}
	if in.ServiceBindings == nil {
		in.ServiceBindings = map[string]string{}
	}
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	var base int64
	if err = tx.QueryRow(ctx, "SELECT coalesce(version_id,0) FROM gateway.active FOR SHARE").Scan(&base); err != nil {
		return out, err
	}
	id := platform.UUID()
	target, err := resolveBundleTarget(ctx, tx, id, in, base, "bundles:import")
	if err != nil {
		return out, err
	}
	revision, err := target.revision(id, digest)
	if err != nil {
		return out, err
	}
	meta := &bundleChangeDocument{verified: verified, resolved: target.APIs, Input: in, TargetRevision: revision, Name: in.Bundle.Name, Changes: []bundleChange{}}
	for _, item := range target.APIs {
		meta.Changes = append(meta.Changes, item.Change)
	}
	out, err = s.createAPIChangeSet(ctx, tx, id, base, target.Snapshot, nil, "bundle", meta, 0, nil)
	if err != nil {
		var conflict releaseFault
		if errors.As(err, &conflict) {
			var report bundleReport
			report.add(in.Bundle.Name, "/apis", "INVALID_CANDIDATE", "checkRelease")
			return bundleImportPlan{}, report.failure()
		}
		return out, err
	}
	meta.labelChanges(out.Changes)
	return out, tx.Commit(ctx)
}

func validateBundleBindings(bundle contract.APIBundle, bindings map[string]string) error {
	dependencies := map[string]bool{}
	for _, item := range bundle.APIs {
		dependencies[item.ServiceKey] = true
	}
	for source, target := range bindings {
		if !dependencies[source] || !contract.ServiceIdentifier(target) {
			return bundleInputError(fmt.Sprintf("Invalid target service binding for %q", source))
		}
	}
	return nil
}

func recheckBundle(ctx context.Context, tx pgx.Tx, meta *bundleChangeDocument, id string, base int64, scope string) (bundleTarget, error) {
	digest, err := meta.Input.Bundle.ContentDigest()
	if err != nil {
		return bundleTarget{}, err
	}
	target, err := resolveBundleTarget(ctx, tx, id, meta.Input, base, scope)
	if err != nil {
		var report *bundleReport
		if errors.As(err, &report) {
			return bundleTarget{}, releaseFault{"Target dependencies changed. Preview again"}
		}
		return bundleTarget{}, err
	}
	revision, err := target.revision(id, digest)
	if err != nil {
		return bundleTarget{}, err
	}
	if revision != meta.TargetRevision {
		return bundleTarget{}, releaseFault{"The target API or dependencies changed; preview the import again"}
	}
	return target, nil
}

func (s *service) prepareBundleCommit(ctx context.Context, tx pgx.Tx, meta *bundleChangeDocument, id string, base int64) ([]apiSelection, error) {
	if _, err := s.verifySource(meta.Input); err != nil {
		return nil, err
	}
	target, err := recheckBundle(ctx, tx, meta, id, base, "releases:publish")
	if err != nil {
		return nil, err
	}
	if _, err = writeBundleConfiguration(ctx, tx, target); err != nil {
		return nil, err
	}
	selections := make([]apiSelection, 0, len(target.APIs))
	for _, item := range target.APIs {
		if item.Change.Action == "create" {
			if err = s.grantCreatedAPI(ctx, tx, item.Route.ID, item.Route.GroupID, item.Route.ServiceID); err != nil {
				return nil, err
			}
		}
		route := item.Route
		hash, err := draftRevision(route)
		if err != nil {
			return nil, err
		}
		var revisionID string
		err = tx.QueryRow(ctx, "SELECT id::text FROM management.api_revisions WHERE api_id=$1 AND digest=$2 AND compiler_digest=$3", route.ID, hash, contract.CompilerDigest()).Scan(&revisionID)
		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, `INSERT INTO management.api_revisions(api_id,draft_generation,digest,definition,compiler_digest,actor_id)
 SELECT id,draft_generation,$2,$3,$4,$5 FROM management.apis WHERE id=$1 RETURNING id::text`, route.ID, hash, storageRoute(route), contract.CompilerDigest(), actor(ctx).ID).Scan(&revisionID)
		}
		if err != nil {
			return nil, err
		}
		selections = append(selections, apiSelection{APIID: route.ID, RevisionID: revisionID, Route: route})
	}
	return selections, nil
}

func (s *service) publishBundleChangeSet(ctx context.Context, id string, in bundlePublishInput) (releaseResult, error) {
	return s.commitAPIChanges(ctx, id, in)
}

func (s *service) getAPIChangeSet(ctx context.Context, id string) (apiChangePreview, error) {
	var out apiChangePreview
	if !platform.IsUUID(id) {
		return out, pgx.ErrNoRows
	}
	if err := s.requireResource(ctx, "releases:read", "change_set", id); err != nil {
		return out, err
	}
	var doc apiChangeDocument
	err := s.DB.QueryRow(ctx, `SELECT preview,status,coalesce(published_version_id,0) FROM management.change_sets WHERE id=$1 AND (status='published' OR expires_at>now())`, id).Scan(&doc, &out.Status, &out.PublishedVersionID)
	status, published := out.Status, out.PublishedVersionID
	out = doc.Preview
	out.Status, out.PublishedVersionID = status, published
	if doc.Bundle != nil {
		doc.Bundle.labelChanges(out.Changes)
	}
	return out, err
}

type changeSetSummary struct {
	ID                 string    `json:"id"`
	Kind               string    `json:"kind"`
	Name               string    `json:"name,omitempty"`
	Status             string    `json:"status"`
	BaseVersionID      int64     `json:"base_version_id"`
	ExpiresAt          time.Time `json:"expires_at"`
	PublishedVersionID int64     `json:"published_version_id,omitempty"`
}

type changeSetPage struct {
	Rows  []changeSetSummary `json:"rows"`
	Total int64              `json:"total"`
}

const visibleChangeSets = ` FROM management.change_sets changes
WHERE (changes.status='published' OR changes.expires_at>now())
  AND ($5='' OR changes.preview->>'kind'=$5)
  AND ($1::boolean OR changes.actor_id=$2::uuid OR EXISTS(
    SELECT 1 FROM management.resource_permissions p
    WHERE p.actor_type=$3 AND p.actor_key=$4 AND p.scope='releases:read'
      AND p.resource_kind='change_set' AND p.resource_id=changes.id))`

func (s *service) listAPIChangeSets(ctx context.Context, kind string, page, size int) (changeSetPage, error) {
	out := changeSetPage{Rows: []changeSetSummary{}}
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	current := actor(ctx)
	args := []any{current.Role == "admin", current.ID, managementAccess(ctx).ActorType(), current.ID, kind}
	if err := tx.QueryRow(ctx, "SELECT count(*)"+visibleChangeSets, args...).Scan(&out.Total); err != nil {
		return out, err
	}
	offset := int64(page-1) * int64(size)
	if offset >= out.Total {
		return out, tx.Commit(ctx)
	}
	rows, err := tx.Query(ctx, `SELECT changes.id::text, changes.preview->>'kind',
  coalesce(changes.preview->'preview'->>'name',''), changes.status,
  coalesce(changes.base_version_id,0), changes.expires_at, coalesce(changes.published_version_id,0)`+
		visibleChangeSets+" ORDER BY changes.created_at DESC, changes.id DESC LIMIT $6 OFFSET $7",
		append(args, size, offset)...)
	if err != nil {
		return out, err
	}
	out.Rows, err = pgx.CollectRows(rows, pgx.RowToStructByPos[changeSetSummary])
	if err != nil {
		return out, err
	}
	return out, tx.Commit(ctx)
}

func writeBundleConfiguration(ctx context.Context, tx pgx.Tx, target bundleTarget) (bool, error) {
	for _, schema := range target.Snapshot.Schemas {
		var id string
		err := tx.QueryRow(ctx, `SELECT id::text
FROM management.schemas
WHERE key=$1`, schema.Key).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			id = platform.UUID()
			if _, err = tx.Exec(ctx, `INSERT INTO management.schemas(id,key,name,definition)
VALUES($1,$2,$2,$3)`, id, schema.Key, schema.Definition); err != nil {
				return false, err
			}
		} else if err != nil {
			return false, err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO management.schema_revisions(schema_id,revision,definition,actor_id)
VALUES($1,$2,$3,$4)
ON CONFLICT DO NOTHING`, id, schema.Revision, schema.Definition, actor(ctx).ID); err != nil {
			return false, err
		}
	}
	for _, group := range target.Groups {
		if group.Create {
			if _, err := tx.Exec(ctx, "INSERT INTO management.api_groups(id,key,name,description,product_id) VALUES ($1,$2,$3,$4,$5)", group.ID, group.Key, group.Name, group.Description, group.ProductID); err != nil {
				return false, err
			}
		}
	}
	hasChanges := false
	for _, item := range target.APIs {
		if item.Change.Action == "unchanged" {
			continue
		}
		hasChanges = true
		route := item.Route
		if err := checkAPIPath(ctx, tx, route, route.ID); err != nil {
			return false, err
		}
		draft, err := draftDefinition(route)
		if err != nil {
			return false, err
		}
		revision, err := draftRevision(route)
		if err != nil {
			return false, err
		}
		if item.Change.Action == "create" {
			_, err = tx.Exec(ctx, `INSERT INTO management.apis(id,key,group_id,service_id,name,description,method,path,draft_definition,enabled,last_bundle_draft_revision)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,true,$10)`, route.ID, item.Key, route.GroupID, route.ServiceID, route.Name, route.Description, route.Method, route.Path, draft, revision)
		} else {
			err = changed(tx.Exec(ctx, `UPDATE management.apis SET group_id=$2,service_id=$3,name=$4,description=$5,method=$6,path=$7,draft_definition=$8,last_bundle_draft_revision=$9 WHERE id=$1`,
				route.ID, route.GroupID, route.ServiceID, route.Name, route.Description, route.Method, route.Path, draft, revision))
		}
		if err != nil {
			return false, err
		}
		if err := audit(ctx, tx, fmt.Sprintf("api.bundle.%s", item.Change.Action), route.ID); err != nil {
			return false, err
		}
	}
	return hasChanges, nil
}
