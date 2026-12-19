package server

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
)

type grantSelector struct {
	ProductIDs    []string `json:"product_ids,omitempty"`
	GroupIDs      []string `json:"group_ids,omitempty"`
	APIIDs        []string `json:"api_ids,omitempty"`
	ExcludeAPIIDs []string `json:"exclude_api_ids,omitempty"`
}

type grantPreviewInput struct {
	Add    *grantSelector `json:"add,omitempty"`
	Remove *grantSelector `json:"remove,omitempty"`
}

type grantPreview struct {
	Added                []string  `json:"added"`
	Removed              []string  `json:"removed"`
	AffectedApplications []string  `json:"affected_applications"`
	Generation           int64     `json:"generation"`
	Revision             string    `json:"revision"`
	ExpiresAt            time.Time `json:"expires_at"`
}

type storedGrantPreview struct {
	Input   grantPreviewInput `json:"input"`
	Preview grantPreview      `json:"preview"`
}

func (in grantPreviewInput) valid() bool {
	if in.Add == nil && in.Remove == nil {
		return false
	}
	for _, selection := range []*grantSelector{in.Add, in.Remove} {
		if selection == nil {
			continue
		}
		if len(selection.ProductIDs)+len(selection.GroupIDs)+len(selection.APIIDs) == 0 ||
			!validAPIIDs(selection.ProductIDs) || !validAPIIDs(selection.GroupIDs) ||
			!validAPIIDs(selection.APIIDs) || !validAPIIDs(selection.ExcludeAPIIDs) {
			return false
		}
	}
	return true
}

func expandGrantSelector(ctx context.Context, tx pgx.Tx, selection *grantSelector, version int64, onlyAvailable bool) (map[string]bool, error) {
	ids := make(map[string]bool)
	if selection == nil {
		return ids, nil
	}
	if err := authorizeGrantSelectors(ctx, tx, "products:read", "product", "management.products", selection.ProductIDs); err != nil {
		return nil, err
	}
	if err := authorizeGrantSelectors(ctx, tx, "api-groups:read", "api_group", "management.api_groups", selection.GroupIDs); err != nil {
		return nil, err
	}
	for _, id := range selection.APIIDs {
		ids[id] = true
	}
	if len(selection.ProductIDs)+len(selection.GroupIDs) != 0 {
		q := store.New(tx)
		var members []string
		var err error
		if onlyAvailable {
			members, err = q.ListGrantableAPIs(ctx, store.ListGrantableAPIsParams{
				VersionID: version, ProductIds: selection.ProductIDs, GroupIds: selection.GroupIDs,
			})
		} else {
			members, err = q.ListReleasedGrantMembers(ctx, store.ListReleasedGrantMembersParams{
				VersionID: version, ProductIds: selection.ProductIDs, GroupIds: selection.GroupIDs,
			})
		}
		if err != nil {
			return nil, err
		}
		for _, id := range members {
			ids[id] = true
		}
	}
	for _, id := range selection.ExcludeAPIIDs {
		delete(ids, id)
	}
	if err := requireLockedResources(ctx, tx, "grants:write", "api", slices.Collect(maps.Keys(ids))); err != nil {
		return nil, err
	}
	return ids, nil
}

func authorizeGrantSelectors(ctx context.Context, tx pgx.Tx, scope, kind, table string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	if err := requireLockedResources(ctx, tx, scope, kind, ids); err != nil {
		return err
	}
	var count int
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM "+table+" WHERE id=ANY($1::uuid[])", ids).Scan(&count); err != nil {
		return err
	}
	if count != len(ids) {
		return bundleInputError("A selected product or API group is unavailable")
	}
	return nil
}

func requireLockedResources(ctx context.Context, tx pgx.Tx, scope, kind string, ids []string) error {
	if len(ids) == 0 || actor(ctx).Role == "admin" {
		return nil
	}
	denied := &pgconn.PgError{Code: "42501"}
	if !hasManagementScopes(ctx, scope) {
		return denied
	}
	tag, err := tx.Exec(ctx, `SELECT resource_id FROM management.resource_permissions
WHERE actor_type=$1 AND actor_key=$2 AND scope=$3 AND resource_kind=$4
  AND resource_id=ANY($5::uuid[])
ORDER BY resource_id FOR SHARE`, managementAccess(ctx).ActorType(), actor(ctx).ID, scope, kind, ids)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != int64(len(ids)) {
		return denied
	}
	return nil
}

func buildGrantPreview(ctx context.Context, tx pgx.Tx, id string, in grantPreviewInput, expires time.Time) (grantPreview, error) {
	p := grantPreview{Added: []string{}, Removed: []string{}, AffectedApplications: []string{}, ExpiresAt: expires}
	var current []string
	if err := tx.QueryRow(ctx, `SELECT grant_generation,
 ARRAY(SELECT api_id::text FROM management.developer_api_permissions WHERE developer_id=$1 ORDER BY api_id)
 FROM management.developers WHERE id=$1`, id).Scan(&p.Generation, &current); err != nil {
		return p, err
	}
	version, err := store.New(tx).LockActiveGrantRelease(ctx)
	if err != nil {
		return p, err
	}
	add, err := expandGrantSelector(ctx, tx, in.Add, version, true)
	if err != nil {
		return p, err
	}
	remove, err := expandGrantSelector(ctx, tx, in.Remove, version, false)
	if err != nil {
		return p, err
	}
	granted := make(map[string]bool, len(current))
	for _, apiID := range current {
		granted[apiID] = true
	}
	for _, apiID := range slices.Sorted(maps.Keys(add)) {
		if remove[apiID] {
			return p, bundleInputError("An API cannot be both added and removed")
		}
		if !granted[apiID] {
			p.Added = append(p.Added, apiID)
			granted[apiID] = true
		}
	}
	for _, apiID := range slices.Sorted(maps.Keys(remove)) {
		if granted[apiID] {
			p.Removed = append(p.Removed, apiID)
			delete(granted, apiID)
		}
	}
	if err := validateGrantAdditions(ctx, tx, version, p.Added, slices.Sorted(maps.Keys(granted))); err != nil {
		return p, err
	}
	access := managementAccess(ctx)
	var assignments []string
	err = tx.QueryRow(ctx, `SELECT
 ARRAY(SELECT application_id::text || '/' || api_id::text FROM management.application_apis
   WHERE developer_id=$1 AND api_id=ANY($2::uuid[]) ORDER BY application_id,api_id),
 ARRAY(SELECT DISTINCT application_id::text FROM management.application_apis app
   WHERE developer_id=$1 AND api_id=ANY($2::uuid[])
   AND ($3 OR ($4 AND EXISTS(SELECT 1 FROM management.resource_permissions rp WHERE rp.actor_type=$5
     AND rp.actor_key=$6 AND rp.scope='applications:read' AND rp.resource_kind='application' AND rp.resource_id=app.application_id)))
   ORDER BY application_id::text)`, id, p.Removed, actor(ctx).Role == "admin", hasManagementScopes(ctx, "applications:read"),
		access.ActorType(), actor(ctx).ID).Scan(&assignments, &p.AffectedApplications)
	if err != nil {
		return p, err
	}
	p.Revision, err = configDigest(struct {
		Actor, ActorType, Developer string
		Version                     int64
		Input                       grantPreviewInput
		Preview                     grantPreview
		Assignments                 []string
	}{actor(ctx).ID, access.ActorType(), id, version, in, p, assignments})
	return p, err
}

func validateGrantAdditions(ctx context.Context, tx pgx.Tx, version int64, added, final []string) error {
	if len(added) == 0 {
		return nil
	}
	available, err := store.New(tx).ListGrantableAPIs(ctx, store.ListGrantableAPIsParams{
		VersionID: version, ApiIds: added,
	})
	if err != nil {
		return err
	}
	if len(available) != len(added) {
		return releaseFault{"New grants require published and currently available APIs"}
	}
	return validatePublishedGrantRequirements(ctx, tx, version, added, final)
}

func (s *service) previewDeveloperAPIs(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	var in grantPreviewInput
	if id == "" || !decode(w, r, &in) {
		return
	}
	out, err := s.planDeveloperGrants(r.Context(), id, in)
	s.writeBundleResult(w, r, out, http.StatusCreated, err)
}

func (s *service) planDeveloperGrants(ctx context.Context, id string, in grantPreviewInput) (grantPreview, error) {
	if !platform.IsUUID(id) || !in.valid() {
		return grantPreview{}, bundleInputError("Select products, API groups, or individual APIs to add or remove")
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return grantPreview{}, err
	}
	defer tx.Rollback(ctx)
	if err = requireLockedResource(ctx, tx, "grants:write", "developer", id); err != nil {
		return grantPreview{}, err
	}
	if err = lockDeveloper(ctx, tx, id, false); err != nil {
		return grantPreview{}, err
	}
	expires := time.Now().UTC().Add(10 * time.Minute).Truncate(time.Microsecond)
	preview, err := buildGrantPreview(ctx, tx, id, in, expires)
	if err != nil {
		return grantPreview{}, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO management.grant_previews(revision,actor,developer_id,generation,preview,expires_at)
VALUES($1,$2,$3,$4,$5,$6)`, preview.Revision, actor(ctx).ID, id, preview.Generation, storedGrantPreview{in, preview}, expires)
	if err != nil {
		return grantPreview{}, err
	}
	return preview, tx.Commit(ctx)
}

func (s *service) verifyGrantPreview(ctx context.Context, tx pgx.Tx, id string, in developerGrantForm) (grantPreview, error) {
	if len(in.Revision) != 71 || !strings.HasPrefix(in.Revision, "sha256:") {
		return grantPreview{}, bundleInputError("Review an API grant preview before saving")
	}
	var reviewed storedGrantPreview
	var expires time.Time
	var used bool
	err := tx.QueryRow(ctx, `SELECT preview,expires_at,used_at IS NOT NULL FROM management.grant_previews
WHERE revision=$1 AND developer_id=$2 AND actor=$3 FOR UPDATE`, in.Revision, id, actor(ctx).ID).Scan(&reviewed, &expires, &used)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && (used || !time.Now().Before(expires)) {
		return grantPreview{}, releaseFault{"Grant preview is unavailable, expired or already used"}
	}
	if err != nil {
		return grantPreview{}, err
	}
	current, err := buildGrantPreview(ctx, tx, id, reviewed.Input, expires)
	if err != nil {
		return grantPreview{}, err
	}
	if current.Revision != in.Revision {
		return grantPreview{}, releaseFault{"The published catalog, grant selection, or applications changed. Review the grants again"}
	}
	_, err = tx.Exec(ctx, "UPDATE management.grant_previews SET used_at=now() WHERE revision=$1", in.Revision)
	return current, err
}
