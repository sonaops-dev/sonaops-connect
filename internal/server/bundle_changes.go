package server

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-openapi/internal/contract"
	"github.com/sonaops/sonaops-openapi/internal/platform"
)

const bundlePlanTTL = 24 * time.Hour

type bundlePlanInput struct {
	Bundle           contract.APIBundle `json:"bundle"`
	UpstreamBindings map[string]string  `json:"upstream_bindings,omitempty"`
}

type bundlePublishInput struct {
	Revision string `json:"revision"`
	Note     string `json:"note"`
}

type bundlePlanRecord struct {
	Plan             bundleImportPlan
	Bundle           contract.APIBundle
	UpstreamBindings map[string]string
	Generation       int64
	Expired          bool
}

func (s *service) planBundleImport(ctx context.Context, in bundlePlanInput) (bundleImportPlan, error) {
	var plan bundleImportPlan
	if err := in.Bundle.Validate(); err != nil {
		return plan, bundleInputError(err.Error())
	}
	contentDigest, err := in.Bundle.ContentDigest()
	if err != nil {
		return plan, bundleInputError(err.Error())
	}
	if err := validateBundleBindings(in.Bundle, in.UpstreamBindings); err != nil {
		return plan, err
	}
	if in.UpstreamBindings == nil {
		in.UpstreamBindings = map[string]string{}
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return plan, err
	}
	defer tx.Rollback(ctx)
	var versionID int64
	if err := tx.QueryRow(ctx, "SELECT coalesce(version_id,0) FROM gateway.active FOR SHARE").Scan(&versionID); err != nil {
		return plan, err
	}
	id := platform.UUID()
	target, err := resolveBundleTarget(ctx, tx, id, in.Bundle, in.UpstreamBindings, versionID)
	if err != nil {
		return plan, err
	}
	revision, err := target.revision(id, contentDigest)
	if err != nil {
		return plan, err
	}
	plan = bundleImportPlan{ID: id, Name: in.Bundle.Name, Revision: revision, Status: "planned",
		BaseVersionID: versionID, ExpiresAt: time.Now().UTC().Add(bundlePlanTTL).Truncate(time.Microsecond)}
	for _, item := range target.APIs {
		plan.Changes = append(plan.Changes, item.Change)
	}
	_, err = tx.Exec(ctx, `INSERT INTO management.bundle_change_sets(id,actor_id,revision,bundle,upstream_bindings,preview,status,expires_at)
VALUES ($1,$2,$3,$4,$5,$6,'planned',$7)`, plan.ID, actor(ctx).ID, plan.Revision, in.Bundle, in.UpstreamBindings, plan, plan.ExpiresAt)
	if err != nil {
		return plan, err
	}
	return plan, tx.Commit(ctx)
}

func validateBundleBindings(bundle contract.APIBundle, bindings map[string]string) error {
	dependencies := make(map[string]bool, len(bundle.APIs))
	for _, item := range bundle.APIs {
		dependencies[item.UpstreamKey] = true
	}
	for source, target := range bindings {
		if !dependencies[source] || !contract.UpstreamIdentifier(target) {
			return bundleInputError(fmt.Sprintf("Invalid target upstream binding for %q", source))
		}
	}
	return nil
}

func readBundlePlan(ctx context.Context, tx pgx.Tx, id string) (bundlePlanRecord, error) {
	var record bundlePlanRecord
	query := `SELECT preview,revision,bundle,upstream_bindings,status,coalesce(published_version_id,0),
coalesce(published_generation,0),expires_at <= now() FROM management.bundle_change_sets WHERE id=$1 FOR UPDATE`
	var status, revision string
	var publishedVersionID int64
	err := tx.QueryRow(ctx, query, id).Scan(&record.Plan, &revision, &record.Bundle, &record.UpstreamBindings, &status, &publishedVersionID, &record.Generation, &record.Expired)
	if err != nil {
		return record, err
	}
	record.Plan.Status, record.Plan.Revision = status, revision
	record.Plan.PublishedVersionID = publishedVersionID
	return record, nil
}

func (s *service) getBundleChangeSet(ctx context.Context, id string) (bundleImportPlan, error) {
	var plan bundleImportPlan
	if !platform.IsUUID(id) {
		return plan, pgx.ErrNoRows
	}
	var status string
	var versionID int64
	err := s.DB.QueryRow(ctx, `SELECT preview,status,coalesce(published_version_id,0)
FROM management.bundle_change_sets WHERE id=$1 AND (status='published' OR expires_at > now())`, id).
		Scan(&plan, &status, &versionID)
	plan.Status, plan.PublishedVersionID = status, versionID
	return plan, err
}

func (s *service) listBundleChangeSets(ctx context.Context) ([]bundleImportPlan, error) {
	rows, err := s.DB.Query(ctx, `SELECT preview,status,coalesce(published_version_id,0)
FROM management.bundle_change_sets
WHERE status='published' OR expires_at > now()
ORDER BY created_at DESC,id DESC LIMIT 50`)
	if err != nil {
		return nil, err
	}
	plans, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (bundleImportPlan, error) {
		var plan bundleImportPlan
		var status string
		var versionID int64
		err := row.Scan(&plan, &status, &versionID)
		plan.Status, plan.PublishedVersionID = status, versionID
		return plan, err
	})
	if plans == nil {
		plans = []bundleImportPlan{}
	}
	return plans, err
}

func (s *service) publishBundleChangeSet(ctx context.Context, id string, in bundlePublishInput) (releaseResult, error) {
	var out releaseResult
	if !platform.IsUUID(id) {
		return out, pgx.ErrNoRows
	}
	in.Note = strings.TrimSpace(in.Note)
	if in.Revision == "" || len(in.Note) > 500 {
		return out, bundleInputError("Supply the reviewed revision and a release note up to 500 bytes")
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	record, err := readBundlePlan(ctx, tx, id)
	if err != nil {
		return out, err
	}
	if record.Plan.Revision != in.Revision {
		return out, releaseFault{"The revision does not match the reviewed change set"}
	}
	if record.Plan.Status == "published" {
		return releaseResult{VersionID: record.Plan.PublishedVersionID, Generation: record.Generation}, tx.Commit(ctx)
	}
	if record.Plan.Status != "planned" || record.Expired {
		return out, releaseFault{"Import preview expired; create a new preview"}
	}
	contentDigest, err := record.Bundle.ContentDigest()
	if err != nil {
		return out, err
	}
	target, err := s.checkBundleTarget(ctx, tx, record, contentDigest)
	if err != nil {
		return out, err
	}
	changed, err := writeBundleConfiguration(ctx, tx, target)
	if err != nil {
		return out, err
	}
	if changed {
		if err := persistRelease(ctx, tx, target.Snapshot, in.Note, "bundle.published", id+"/"+contentDigest, &out); err != nil {
			return out, err
		}
	} else {
		if err := tx.QueryRow(ctx, "SELECT version_id,generation FROM gateway.active").Scan(&out.VersionID, &out.Generation); err != nil {
			return out, err
		}
		if err := audit(ctx, tx, "bundle.unchanged", id+"/"+contentDigest); err != nil {
			return out, err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE management.bundle_change_sets SET status='published',published_version_id=$2,published_generation=$3 WHERE id=$1`, id, out.VersionID, out.Generation); err != nil {
		return out, err
	}
	if err := tx.Commit(ctx); err != nil {
		return out, err
	}
	if changed {
		s.notifyRelease(ctx, out)
	}
	return out, nil
}

func (s *service) checkBundleTarget(ctx context.Context, tx pgx.Tx, record bundlePlanRecord, contentDigest string) (bundleTarget, error) {
	var empty bundleTarget
	var versionID int64
	if err := tx.QueryRow(ctx, "SELECT coalesce(version_id,0) FROM gateway.active FOR UPDATE").Scan(&versionID); err != nil {
		return empty, err
	}
	if versionID != record.Plan.BaseVersionID {
		return empty, releaseFault{"The active release changed; preview the bundle again"}
	}
	target, err := resolveBundleTarget(ctx, tx, record.Plan.ID, record.Bundle, record.UpstreamBindings, versionID)
	if err != nil {
		return empty, err
	}
	revision, err := target.revision(record.Plan.ID, contentDigest)
	if err != nil {
		return empty, err
	}
	if revision != record.Plan.Revision {
		return empty, releaseFault{"The target API or its dependencies changed; preview the bundle again"}
	}
	return target, nil
}

func writeBundleConfiguration(ctx context.Context, tx pgx.Tx, target bundleTarget) (bool, error) {
	for _, group := range target.Groups {
		if group.Create {
			if _, err := tx.Exec(ctx, "INSERT INTO management.api_groups(id,key,name) VALUES ($1,$2,$3)", group.ID, group.Key, group.Name); err != nil {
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
		draft, err := contract.CanonicalConfigJSON(storageRoute(route))
		if err != nil {
			return false, err
		}
		revision, err := draftRevision(route)
		if err != nil {
			return false, err
		}
		if item.Change.Action == "create" {
			_, err = tx.Exec(ctx, `INSERT INTO management.apis(id,key,group_id,upstream_id,name,method,path,draft,enabled,last_bundle_draft_revision)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,true,$9)`, route.ID, item.Key, route.GroupID, route.UpstreamID, route.Name, route.Method, route.Path, draft, revision)
		} else {
			err = changed(tx.Exec(ctx, `UPDATE management.apis SET group_id=$2,upstream_id=$3,name=$4,method=$5,path=$6,draft=$7,last_bundle_draft_revision=$8 WHERE id=$1`,
				route.ID, route.GroupID, route.UpstreamID, route.Name, route.Method, route.Path, draft, revision))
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

func pruneBundleState(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `DELETE FROM management.bundle_change_sets WHERE id IN (
SELECT id FROM management.bundle_change_sets WHERE (status<>'published' AND expires_at<=now())
OR (status='published' AND expires_at<now()-interval '90 days')
ORDER BY expires_at LIMIT 1000)`)
	return err
}
