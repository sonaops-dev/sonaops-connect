package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sonaops/sonaops-connect/internal/contract"
)

type bundleImportPlan = apiChangePreview

type bundleChange struct {
	ServiceRevision        string               `json:"service_revision"`
	Schemas                []bundleSchemaTarget `json:"schemas"`
	Key                    string               `json:"key"`
	Name                   string               `json:"name,omitempty"`
	Action                 string               `json:"action"`
	Method                 string               `json:"method"`
	Path                   string               `json:"path"`
	ChangedFields          []string             `json:"changed_fields,omitempty"`
	OverwrittenDraftFields []string             `json:"overwritten_draft_fields,omitempty"`
	ExposedFields          []string             `json:"exposed_fields,omitempty"`
	Warnings               []string             `json:"warnings,omitempty"`
	SourceService          string               `json:"source_service"`
	TargetService          string               `json:"target_service"`
	AffectedDevelopers     int64                `json:"affected_developers"`
	AffectedApplications   int64                `json:"affected_applications"`
}

type bundleGroupTarget struct {
	Key, ID, Name, Description, ProductID, Product string
	Create                                         bool
}

type bundleAPITarget struct {
	Generation    int64
	Grants        string
	Key           string
	Route         contract.Route
	DraftRevision string
	Live          bool
	Disabled      bool
	Change        bundleChange
}

type bundleTarget struct {
	Schemas   map[string]schemaState
	VersionID int64
	Groups    []bundleGroupTarget
	APIs      []bundleAPITarget
	Snapshot  contract.Snapshot `json:"-"`
}

func (target bundleTarget) revision(planID, contentDigest string) (string, error) {
	type apiFingerprint struct {
		Generation                               int64
		Grants, ServiceRevision                  string
		ID, GroupID, ServiceID, DraftRevision    string
		Live, Disabled                           bool
		AffectedDevelopers, AffectedApplications int64
	}
	apis := make([]apiFingerprint, 0, len(target.APIs))
	for _, api := range target.APIs {
		apis = append(apis, apiFingerprint{
			Generation: api.Generation, Grants: api.Grants, ServiceRevision: api.Change.ServiceRevision,
			ID: api.Route.ID, GroupID: api.Route.GroupID, ServiceID: api.Route.ServiceID, DraftRevision: api.DraftRevision,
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
		Schemas   map[string]schemaState
	}{planID, contentDigest, target.VersionID, target.Groups, apis, target.Schemas})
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

func resolveBundleTarget(ctx context.Context, tx pgx.Tx, planID string, in bundlePlanInput, versionID int64, scope string) (bundleTarget, error) {
	bundle := in.Bundle
	target := bundleTarget{VersionID: versionID}
	var report bundleReport
	var err error
	target.Snapshot, err = loadRelease(ctx, tx, versionID)
	if err != nil {
		return target, err
	}
	products, err := inspectBundleProducts(ctx, tx, bundle.Products, &report)
	if err != nil {
		return target, err
	}
	target.Groups, err = inspectBundleGroups(ctx, tx, planID, scope, bundle.Groups, products, &report)
	if err != nil {
		return target, err
	}
	groups := map[string]bundleGroupTarget{}
	for _, g := range target.Groups {
		groups[g.Key] = g
	}
	target.Schemas, err = inspectBundleSchemas(ctx, tx, bundle.Schemas, &report)
	if err != nil {
		return target, err
	}
	active := map[string]contract.Route{}
	families := map[string][]string{}
	for _, r := range target.Snapshot.Routes {
		active[r.ID] = r
		family := r.ConsumerVersion.FamilyID
		families[family] = append(families[family], r.ID)
	}
	services := map[string]contract.Service{}
	for _, u := range target.Snapshot.Services {
		services[u.Identifier] = u
	}
	desired := slices.Clone(bundle.APIs)
	slices.SortFunc(desired, func(a, b contract.BundleAPI) int { return strings.Compare(a.Key, b.Key) })
	resolved := map[string]bool{}
	familyAccess := map[string]bool{}
	for _, item := range desired {
		key := item.ServiceKey
		if binding, ok := in.ServiceBindings[key]; ok {
			key = binding
		}
		u := services[key]
		if _, seen := resolved[key]; !seen {
			allowed, err := bundleAllowed(ctx, tx, scope, "service", u.ID)
			if err != nil {
				return target, err
			}
			if allowed {
				var revision string
				err = tx.QueryRow(ctx, "SELECT published_revision_id::text FROM management.services WHERE id=$1 AND enabled AND published_revision_id IS NOT NULL FOR SHARE", u.ID).Scan(&revision)
				if err != nil && err != pgx.ErrNoRows {
					return target, err
				}
				allowed = err == nil && revision == u.Revision
			}
			resolved[key] = allowed
		}
		group, found := groups[item.GroupKey]
		if !resolved[key] {
			report.add(key, "/service_bindings", "SERVICE_UNAVAILABLE", "bindService")
		}
		route := item.Definition.Route(group.ID, u.ID)
		closure, err := contract.SchemaClosure([]contract.Route{route}, bundle.Schemas)
		if err != nil {
			return target, err
		}
		schemas := []bundleSchemaTarget{}
		for _, v := range closure {
			if state, ok := target.Schemas[v.Key+"@"+v.Revision]; ok {
				schemas = append(schemas, state.Target)
			}
		}
		if found && resolved[key] {
			permitted, err := productUsesService(ctx, tx, group.ProductID, u.ID)
			if err != nil {
				return target, err
			}
			if !permitted {
				report.add(item.Key, "/service_key", "SERVICE_NOT_AVAILABLE_FOR_PRODUCT", "shareService")
				continue
			}
		}
		if !found || !resolved[key] || len(closure) != len(schemas) {
			report.add(item.Key, "/definition", "NOT_CHECKED", "fixDependencies")
			continue
		}
		api, err := resolveBundleAPI(ctx, tx, planID, item, group, u.ID, active, bundle.Schemas, scope, &report)
		if err != nil {
			return target, err
		}
		if api.Route.ID == "" {
			continue
		}
		family := api.Route.ConsumerVersion.FamilyID
		previous, published := active[api.Route.ID]
		if !published || previous.ConsumerVersion.FamilyID != family {
			allowed, checked := familyAccess[family]
			if !checked {
				allowed, err = bundleFamilyAllowed(ctx, tx, scope, families[family])
				if err != nil {
					return target, err
				}
				familyAccess[family] = allowed
			}
			if !allowed {
				report.add(item.Key, "/definition/consumer_version/family_id", "API_UNAVAILABLE", "resolveAPI")
				continue
			}
		}
		api.Change.SourceService, api.Change.TargetService = item.ServiceKey, key
		api.Change.ServiceRevision = u.Revision
		api.Change.Schemas = schemas
		if err = contract.ValidateRouteService(api.Route, u); err != nil {
			report.add(item.Key, "/service_key", "SERVICE_INCOMPATIBLE", "checkMapping")
		}
		target.APIs = append(target.APIs, api)
	}
	target.Snapshot.Routes = mergeBundleRoutes(target.Snapshot.Routes, target.APIs)
	inspectBundleRoutes(target.Snapshot.Routes, target.APIs, &report)
	if err = report.failure(); err != nil {
		return target, err
	}
	for i := range target.APIs {
		api := &target.APIs[i]
		if api.Change.Action == "update" {
			if err = inspectBundleImpact(ctx, tx, api); err != nil {
				return target, err
			}
		}
	}
	target.Snapshot.Schemas, err = contract.SchemaClosure(target.Snapshot.Routes, appendCatalog(target.Snapshot.Schemas, bundle.Schemas))
	if err != nil {
		return target, err
	}
	target.Snapshot = contract.NormalizeSnapshot(target.Snapshot)
	if _, err = contract.EncodeSnapshot(target.Snapshot); err != nil {
		report.add(bundle.Name, "/apis", "INVALID_CANDIDATE", "checkRelease")
		return target, report.failure()
	}
	return target, nil
}

// Destinations without an installed family can bootstrap it. Adding a version
// to an installed family also requires access to one of its published APIs.
func bundleFamilyAllowed(ctx context.Context, tx pgx.Tx, scope string, members []string) (bool, error) {
	for _, id := range members {
		allowed, err := bundleAllowed(ctx, tx, scope, "api", id)
		if allowed || err != nil {
			return allowed, err
		}
	}
	return len(members) == 0, nil
}

func resolveBundleAPI(ctx context.Context, tx pgx.Tx, planID string, item contract.BundleAPI, group bundleGroupTarget, serviceID string, active map[string]contract.Route, catalog []contract.SchemaRevision, scope string, report *bundleReport) (bundleAPITarget, error) {
	route := item.Definition.Route(group.ID, serviceID)
	route.SchemaCatalog = catalog
	route.Group, route.ProductID, route.Product = group.Name, group.ProductID, group.Product
	target := bundleAPITarget{Key: item.Key, Route: route, Live: true,
		Change: bundleChange{Warnings: rawExposureWarnings(route), Key: item.Key, Action: "create", Method: route.Method, Path: route.Path}}
	var raw []byte
	var lastBundleRevision string
	err := tx.QueryRow(ctx, "SELECT id::text,enabled,management.api_definition(a),last_bundle_draft_revision,draft_generation FROM management.apis a WHERE key=$1 FOR UPDATE", item.Key).
		Scan(&target.Route.ID, &target.Live, &raw, &lastBundleRevision, &target.Generation)
	switch err {
	case pgx.ErrNoRows:
		target.Route.ID = bundleTargetID(planID, "api", item.Key)
		target.Change.ExposedFields = newlyExposedFields(nil, route.PublicResponse.Schema)
	case nil:
		allowed, err := bundleAllowed(ctx, tx, scope, "api", target.Route.ID)
		if err != nil {
			return target, err
		}
		if !allowed {
			report.add(item.Key, "/key", "API_UNAVAILABLE", "resolveAPI")
			return bundleAPITarget{}, nil
		}
		if err := compareBundleAPI(&target, raw, lastBundleRevision, active, report); err != nil {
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
		report.add(item.Key, "/definition/path", "ROUTE_CONFLICT", "changeRoute")
	}
	return target, nil
}

func compareBundleAPI(target *bundleAPITarget, raw []byte, lastBundleRevision string, active map[string]contract.Route, report *bundleReport) error {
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
	if published {
		current, imported := previous.ConsumerVersion, target.Route.ConsumerVersion
		if current.FamilyID != imported.FamilyID || current.Version != imported.Version {
			report.add(target.Key, "/definition/consumer_version", "VERSION_IDENTITY_CONFLICT", "publishIndependentVersion")
			return nil
		}
		target.Route.ConsumerVersion = current
	}
	target.Disabled = !target.Live
	target.Live = published || target.Live
	desired := storageRoute(target.Route)
	draftFields, err := changedRouteFields(draft, desired)
	if err != nil {
		return err
	}
	hasPendingDraft := !published
	if !published {
		previous = draft
		target.Change.Warnings = append(target.Change.Warnings, "Existing API has no active contract")
	} else if len(draftFields) > 0 {
		pending, err := changedRouteFields(storageRoute(previous), draft)
		if err != nil {
			return err
		}
		hasPendingDraft = len(pending) > 0
	}
	if hasPendingDraft && len(draftFields) > 0 {
		if revision != lastBundleRevision {
			for _, field := range draftFields {
				report.add(target.Key, "/draft/"+field, "DRAFT_CONFLICT", "resolveDraft")
			}
			return nil
		}
		target.Change.Warnings = append(target.Change.Warnings, "Replace the draft from a previous bundle publication")
		target.Change.OverwrittenDraftFields = draftFields
	}
	fields, err := changedRouteFields(storageRoute(previous), desired)
	if err != nil {
		return err
	}
	if target.Route.ConsumerVersion.State == contract.ConsumerRetired && (len(fields) != 0 || len(draftFields) != 0) {
		report.add(target.Key, "/definition", "API_VERSION_RETIRED", "publishIndependentVersion")
		return nil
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
	if published && (slices.Contains(fields, "method") || slices.Contains(fields, "path") || slices.Contains(fields, "request_mode") || slices.Contains(fields, "response_mode") || slices.Contains(fields, "outcome") || slices.Contains(fields, "public_request") || slices.Contains(fields, "public_response")) {
		target.Change.Warnings = append(target.Change.Warnings, "Public contract has changed")
	}
	return nil
}

// Bind the actual grant sets so replacing one application with another
// invalidates the preview even when both counts are unchanged.
func inspectBundleImpact(ctx context.Context, tx pgx.Tx, api *bundleAPITarget) error {
	var developers, apps []string
	err := tx.QueryRow(ctx, `SELECT ARRAY(SELECT developer_id::text FROM management.developer_api_permissions WHERE api_id=$1 ORDER BY developer_id FOR SHARE),
 ARRAY(SELECT application_id::text FROM management.application_apis WHERE api_id=$1 ORDER BY application_id FOR SHARE)`, api.Route.ID).Scan(&developers, &apps)
	if err != nil {
		return err
	}
	api.Change.AffectedDevelopers = int64(len(developers))
	api.Change.AffectedApplications = int64(len(apps))
	api.Grants, err = configDigest([][]string{developers, apps})
	return err
}

func storageRoute(route contract.Route) contract.Route {
	route.ID, route.Group, route.ProductID, route.Product = "", "", "", ""
	route.ConsumerVersion = nil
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
