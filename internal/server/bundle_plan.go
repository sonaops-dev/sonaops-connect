package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sonaops/sonaops-connect/internal/contract"
)

type bundleImportPlan = apiChangePreview

type bundleChange struct {
	Key                    string   `json:"key"`
	Name                   string   `json:"name,omitempty"`
	Action                 string   `json:"action"`
	Method                 string   `json:"method"`
	Path                   string   `json:"path"`
	ChangedFields          []string `json:"changed_fields,omitempty"`
	OverwrittenDraftFields []string `json:"overwritten_draft_fields,omitempty"`
	ExposedFields          []string `json:"exposed_fields,omitempty"`
	Warnings               []string `json:"warnings,omitempty"`
	SourceUpstream         string   `json:"source_upstream"`
	TargetUpstream         string   `json:"target_upstream"`
	AffectedDevelopers     int64    `json:"affected_developers"`
	AffectedApplications   int64    `json:"affected_applications"`
}

type bundleGroupTarget struct {
	Key, ID, Name string
	Create        bool
}

type bundleAPITarget struct {
	Key           string
	Route         contract.Route
	DraftRevision string
	Live          bool
	Disabled      bool
	Change        bundleChange
}

type bundleTarget struct {
	VersionID int64
	Groups    []bundleGroupTarget
	APIs      []bundleAPITarget
	Snapshot  contract.Snapshot `json:"-"`
}

func (target bundleTarget) revision(planID, contentDigest string) (string, error) {
	type apiFingerprint struct {
		ID, GroupID, UpstreamID, UpstreamRevision, DraftRevision string
		Live, Disabled                                           bool
		AffectedDevelopers, AffectedApplications                 int64
	}
	apis := make([]apiFingerprint, 0, len(target.APIs))
	for _, api := range target.APIs {
		apis = append(apis, apiFingerprint{
			ID: api.Route.ID, GroupID: api.Route.GroupID, UpstreamID: api.Route.UpstreamID, UpstreamRevision: api.Route.UpstreamRevision, DraftRevision: api.DraftRevision,
			Live: api.Live, Disabled: api.Disabled, AffectedDevelopers: api.Change.AffectedDevelopers,
			AffectedApplications: api.Change.AffectedApplications,
		})
	}
	payload, err := json.Marshal(struct {
		PlanID    string
		Digest    string
		VersionID int64
		Groups    []bundleGroupTarget
		APIs      []apiFingerprint
	}{planID, contentDigest, target.VersionID, target.Groups, apis})
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(payload)
	return "sha256:" + hex.EncodeToString(digest[:]), nil
}

func bundleTargetID(planID, kind, key string) string {
	hash := sha256.Sum256([]byte(planID + "\x00" + kind + "\x00" + key))
	var id [16]byte
	copy(id[:], hash[:16])
	id[6] = id[6]&0x0f | 0x80
	id[8] = id[8]&0x3f | 0x80
	return pgtype.UUID{Bytes: id, Valid: true}.String()
}

func resolveBundleTarget(ctx context.Context, tx pgx.Tx, planID string, bundle contract.APIBundle, bindings map[string]string, versionID int64) (bundleTarget, error) {
	target := bundleTarget{VersionID: versionID}
	var err error
	target.Snapshot, err = loadRelease(ctx, tx, versionID)
	if err != nil {
		return target, err
	}
	target.Snapshot.Schemas = appendCatalog(target.Snapshot.Schemas, bundle.Schemas)
	target.Groups, err = resolveBundleGroups(ctx, tx, planID, bundle.Groups)
	if err != nil {
		return target, err
	}
	groups := make(map[string]bundleGroupTarget, len(target.Groups))
	for _, group := range target.Groups {
		groups[group.Key] = group
	}
	upstreamIDs, err := publishedBundleUpstreams(ctx, tx)
	if err != nil {
		return target, err
	}
	desired := slices.Clone(bundle.APIs)
	slices.SortFunc(desired, func(a, b contract.BundleAPI) int { return strings.Compare(a.Key, b.Key) })
	active := make(map[string]contract.Route, len(target.Snapshot.Routes))
	for _, route := range target.Snapshot.Routes {
		active[route.ID] = route
	}
	for _, item := range desired {
		targetKey := item.UpstreamKey
		if explicit, ok := bindings[item.UpstreamKey]; ok {
			targetKey = explicit
		}
		upstream, ok := upstreamIDs[targetKey]
		if !ok {
			return target, releaseFault{fmt.Sprintf("API %q requires a published, enabled target upstream %q", item.Key, targetKey)}
		}
		var upstreamRevision string
		if err := tx.QueryRow(ctx, "SELECT published_revision_id::text FROM management.upstreams WHERE id=$1", upstream).Scan(&upstreamRevision); err != nil {
			return target, err
		}
		if err := ensureSnapshotUpstream(ctx, tx, &target.Snapshot, upstream, upstreamRevision); err != nil {
			return target, err
		}
		api, err := resolveBundleAPI(ctx, tx, planID, item, groups[item.GroupKey], upstream, upstreamRevision, active, bundle.Schemas)
		if err != nil {
			return target, err
		}

		api.Change.SourceUpstream, api.Change.TargetUpstream = item.UpstreamKey, targetKey
		if api.Change.Action == "update" {
			if err := countBundleImpact(ctx, tx, api.Route.ID, &api.Change); err != nil {
				return target, err
			}
		}
		target.APIs = append(target.APIs, api)
	}
	target.Snapshot.Routes = mergeBundleRoutes(target.Snapshot.Routes, target.APIs)
	target.Snapshot.Schemas, err = contract.SchemaClosure(target.Snapshot.Routes, target.Snapshot.Schemas)
	if err != nil {
		return target, err
	}
	target.Snapshot = contract.NormalizeSnapshot(target.Snapshot)
	if err := validateReleaseRoutes(target.Snapshot.Routes, target.Snapshot.Upstreams); err != nil {
		return target, err
	}
	return target, nil
}

func resolveBundleGroups(ctx context.Context, tx pgx.Tx, planID string, groups []contract.BundleGroup) ([]bundleGroupTarget, error) {
	desired := slices.Clone(groups)
	slices.SortFunc(desired, func(a, b contract.BundleGroup) int { return strings.Compare(a.Key, b.Key) })
	result := make([]bundleGroupTarget, 0, len(desired))
	for _, group := range desired {
		target := bundleGroupTarget{Key: group.Key}
		err := tx.QueryRow(ctx, "SELECT id::text,name FROM management.api_groups WHERE key=$1 FOR SHARE", group.Key).
			Scan(&target.ID, &target.Name)
		if err == pgx.ErrNoRows {
			var conflict bool
			if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM management.api_groups WHERE name=$1)", group.Name).Scan(&conflict); err != nil {
				return nil, err
			}
			if conflict {
				return nil, releaseFault{fmt.Sprintf("Group name %q already belongs to another stable key", group.Name)}
			}
			target.ID, target.Name, target.Create = bundleTargetID(planID, "group", group.Key), group.Name, true
		} else if err != nil {
			return nil, err
		}
		result = append(result, target)
	}
	return result, nil
}

func publishedBundleUpstreams(ctx context.Context, tx pgx.Tx) (map[string]string, error) {
	rows, err := tx.Query(ctx, "SELECT id::text,identifier FROM management.upstreams WHERE published_revision_id IS NOT NULL AND enabled ORDER BY id FOR SHARE")
	if err != nil {
		return nil, err
	}
	existing, err := collectResourceKeys(rows)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for id, key := range existing {
		out[key] = id
	}
	return out, nil
}

// Include the exact immutable dependency even when a historical business
// snapshot no longer contains the latest published upstream revision.
func ensureSnapshotUpstream(ctx context.Context, tx pgx.Tx, snapshot *contract.Snapshot, id, revision string) error {
	for _, u := range snapshot.Upstreams {
		if u.ID == id && u.Revision == revision {
			return nil
		}
	}
	var upstream contract.Upstream
	var expected string
	if err := tx.QueryRow(ctx, "SELECT definition,digest FROM management.upstream_revisions WHERE upstream_id=$1 AND id=$2", id, revision).Scan(&upstream, &expected); err != nil {
		return err
	}
	if upstream.ID != id || upstream.Revision != "" {
		return releaseFault{"Upstream revision identity is invalid"}
	}
	digest, err := configDigest(upstream)
	if err != nil {
		return err
	}
	if digest != expected {
		return releaseFault{"Upstream revision digest is invalid"}
	}
	if err = upstream.Validate(); err != nil {
		return err
	}
	upstream.Revision = revision
	snapshot.Upstreams = append(snapshot.Upstreams, upstream)
	slices.SortFunc(snapshot.Upstreams, func(a, b contract.Upstream) int {
		return strings.Compare(contract.UpstreamKey(a.ID, a.Revision), contract.UpstreamKey(b.ID, b.Revision))
	})
	return nil
}

func resolveBundleAPI(ctx context.Context, tx pgx.Tx, planID string, item contract.BundleAPI, group bundleGroupTarget, upstreamID, upstreamRevision string, active map[string]contract.Route, catalog []contract.SchemaRevision) (bundleAPITarget, error) {
	route := item.Definition.Route(group.ID, upstreamID)
	route.SchemaCatalog = catalog
	route.UpstreamRevision = upstreamRevision
	route.Group = group.Name
	target := bundleAPITarget{Key: item.Key, Route: route, Live: true,
		Change: bundleChange{Warnings: rawExposureWarnings(route), Key: item.Key, Action: "create", Method: route.Method, Path: route.Path}}
	var raw []byte
	var lastBundleRevision string
	err := tx.QueryRow(ctx, "SELECT id::text,enabled,draft,last_bundle_draft_revision FROM management.apis WHERE key=$1 FOR SHARE", item.Key).
		Scan(&target.Route.ID, &target.Live, &raw, &lastBundleRevision)
	switch err {
	case pgx.ErrNoRows:
		target.Route.ID = bundleTargetID(planID, "api", item.Key)
		target.Change.ExposedFields = newlyExposedFields(nil, route.PublicResponse.Schema)
	case nil:
		if err := compareBundleAPI(&target, raw, lastBundleRevision, active); err != nil {
			return target, err
		}
	default:
		return target, err
	}
	var taken bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM management.apis WHERE method=$1 AND path=$2 AND id<>$3)`,
		route.Method, route.Path, target.Route.ID).Scan(&taken); err != nil {
		return target, err
	}
	if taken {
		return target, releaseFault{fmt.Sprintf("%s %s already belongs to another API key", route.Method, route.Path)}
	}
	return target, nil
}

func compareBundleAPI(target *bundleAPITarget, raw []byte, lastBundleRevision string, active map[string]contract.Route) error {
	var draft contract.Route
	if err := json.Unmarshal(raw, &draft); err != nil {
		return err
	}
	revision, err := draftRevision(draft)
	if err != nil {
		return err
	}
	target.DraftRevision = revision
	previous, published := active[target.Route.ID]
	target.Disabled = !target.Live
	target.Live = published || target.Live
	desired := storageRoute(target.Route)
	draftFields, err := changedRouteFields(draft, desired)
	if err != nil {
		return err
	}
	if !published {
		previous = draft
		target.Change.Warnings = append(target.Change.Warnings, "Existing API has no active contract")
	} else if len(draftFields) != 0 {
		pending, err := changedRouteFields(storageRoute(previous), draft)
		if err != nil {
			return err
		}
		if len(pending) != 0 {
			if revision != lastBundleRevision {
				return releaseFault{fmt.Sprintf("API %q has unrelated draft edits", target.Key)}
			}
			target.Change.Warnings = append(target.Change.Warnings, "Replace the draft from a previous bundle publication")
			target.Change.OverwrittenDraftFields = draftFields
		}
	}
	fields, err := changedRouteFields(storageRoute(previous), desired)
	if err != nil {
		return err
	}
	target.Change.ChangedFields = fields
	target.Change.Action = "update"
	if len(fields) == 0 && len(draftFields) == 0 && (published || target.Disabled) {
		target.Change.Action = "unchanged"
	}
	if target.Disabled {
		target.Change.Warnings = append(target.Change.Warnings, "Existing API is disabled and will stay disabled")
	}
	target.Change.ExposedFields = newlyExposedFields(previous.PublicResponse.Schema, desired.PublicResponse.Schema)
	if published && (slices.Contains(fields, "method") || slices.Contains(fields, "path") || slices.Contains(fields, "public_request") || slices.Contains(fields, "public_response")) {
		target.Change.Warnings = append(target.Change.Warnings, "Public contract has changed")
	}
	return nil
}

func countBundleImpact(ctx context.Context, tx pgx.Tx, apiID string, change *bundleChange) error {
	return tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM management.developer_api_permissions WHERE api_id=$1),
(SELECT count(*) FROM management.application_apis WHERE api_id=$1)`, apiID).
		Scan(&change.AffectedDevelopers, &change.AffectedApplications)
}

func storageRoute(route contract.Route) contract.Route {
	route.ID, route.Group = "", ""
	return route
}

func mergeBundleRoutes(current []contract.Route, targets []bundleAPITarget) []contract.Route {
	changed := make(map[string]bundleAPITarget, len(targets))
	routes := make([]contract.Route, 0, len(current)+len(targets))
	for _, target := range targets {
		if target.Change.Action != "unchanged" {
			changed[target.Route.ID] = target
		}
	}
	for _, previous := range current {
		if custom, ok := changed[previous.ID]; ok {
			if custom.Live {
				routes = append(routes, custom.Route)
			}
			delete(changed, previous.ID)
		} else {
			routes = append(routes, previous)
		}
	}
	for _, target := range targets {
		if _, ok := changed[target.Route.ID]; ok && target.Live {
			routes = append(routes, target.Route)
		}
	}
	return contract.NormalizeSnapshot(contract.Snapshot{Routes: routes}).Routes
}
