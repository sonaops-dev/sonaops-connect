package server

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sonaops/sonaops-connect/internal/contract"
)

const maxBundleDiagnostics = 100

type bundleReport struct {
	Code        string                      `json:"code"`
	Message     string                      `json:"message"`
	Diagnostics []contract.BundleDiagnostic `json:"diagnostics"`
	Truncated   bool                        `json:"truncated"`
}

func (r *bundleReport) Error() string { return r.Message }

func (r *bundleReport) add(key, path, code, action string) {
	severity := "error"
	if code == "NOT_CHECKED" {
		severity = "info"
	}
	r.Diagnostics = append(r.Diagnostics, contract.BundleDiagnostic{Code: code, Severity: severity, ResourceKey: key, Path: path, Action: action})
}

func (r *bundleReport) failure() error {
	if len(r.Diagnostics) == 0 {
		return nil
	}
	r.Code = "BUNDLE_UNRESOLVED"
	r.Message = "Resolve the bundle dependencies and preview again"
	slices.SortFunc(r.Diagnostics, func(a, b contract.BundleDiagnostic) int {
		return cmp.Or(strings.Compare(a.ResourceKey, b.ResourceKey), strings.Compare(a.Path, b.Path), strings.Compare(a.Code, b.Code))
	})
	r.Diagnostics = slices.Compact(r.Diagnostics)
	if len(r.Diagnostics) > maxBundleDiagnostics {
		r.Diagnostics = r.Diagnostics[:maxBundleDiagnostics]
		r.Truncated = true
	}
	return r
}

// Missing and inaccessible references have the same public representation.
// Unexpected storage errors abort the transaction instead of looking like denials.
func bundleAllowed(ctx context.Context, tx pgx.Tx, scope, kind, id string) (bool, error) {
	if id == "" {
		return false, nil
	}
	err := requireLockedResource(ctx, tx, scope, kind, id)
	var denied *pgconn.PgError
	if errors.As(err, &denied) && denied.Code == "42501" {
		return false, nil
	}
	return err == nil, err
}

type bundleSchemaTarget struct {
	Key      string `json:"key"`
	Revision string `json:"revision"`
	Action   string `json:"action"`
}
type schemaState struct {
	ID         string
	Generation int64
	Target     bundleSchemaTarget
}

func inspectBundleSchemas(ctx context.Context, tx pgx.Tx, schemas []contract.SchemaRevision, report *bundleReport) (map[string]schemaState, error) {
	states := map[string]schemaState{}
	for _, schema := range schemas {
		ref := schema.Key + "@" + schema.Revision
		state := schemaState{Target: bundleSchemaTarget{Key: schema.Key, Revision: schema.Revision, Action: "reuse"}}
		var exists bool
		err := tx.QueryRow(ctx, `SELECT s.id::text,s.generation,EXISTS(SELECT 1 FROM management.schema_revisions r
 WHERE r.schema_id=s.id AND r.revision=$2) FROM management.schemas s WHERE s.key=$1 FOR SHARE`, schema.Key, schema.Revision).Scan(&state.ID, &state.Generation, &exists)
		if err == pgx.ErrNoRows {
			if actor(ctx).Role != "admin" {
				report.add(schema.Key, "/schemas/"+ref, "SCHEMA_UNAVAILABLE", "resolveSchema")
				continue
			}
			state.Target.Action = "create"
		} else if err != nil {
			return nil, err
		} else {
			allowed, err := bundleAllowed(ctx, tx, "schemas:read", "schema", state.ID)
			if err != nil {
				return nil, err
			}
			if allowed && !exists {
				allowed, err = bundleAllowed(ctx, tx, "schemas:publish", "schema", state.ID)
				if err != nil {
					return nil, err
				}
				state.Target.Action = "publish"
			}
			if !allowed {
				report.add(schema.Key, "/schemas/"+ref, "SCHEMA_UNAVAILABLE", "resolveSchema")
				continue
			}
		}
		states[ref] = state
	}
	return states, nil
}

func inspectBundleProducts(ctx context.Context, tx pgx.Tx, desired []contract.BundleProduct, report *bundleReport) (map[string]product, error) {
	result := make(map[string]product, len(desired))
	for _, item := range desired {
		target := product{Key: item.Key}
		err := tx.QueryRow(ctx, "SELECT id::text,name FROM management.products WHERE key=$1 FOR SHARE", item.Key).Scan(&target.ID, &target.Name)
		if err != nil && err != pgx.ErrNoRows {
			return nil, err
		}
		if err == nil && actor(ctx).Role != "admin" {
			allowed, checkErr := bundleAllowed(ctx, tx, "products:read", "product", target.ID)
			if checkErr != nil {
				return nil, checkErr
			}
			if !hasManagementScopes(ctx, "products:read") || !allowed {
				err = pgx.ErrNoRows
			}
		}
		if err == pgx.ErrNoRows {
			report.add(item.Key, "/products/key", "PRODUCT_UNAVAILABLE", "resolveProduct")
			continue
		}
		result[item.Key] = target
	}
	return result, nil
}

func inspectBundleGroups(ctx context.Context, tx pgx.Tx, planID, scope string, groups []contract.BundleGroup, products map[string]product, report *bundleReport) ([]bundleGroupTarget, error) {
	desired := slices.Clone(groups)
	slices.SortFunc(desired, func(a, b contract.BundleGroup) int { return strings.Compare(a.Key, b.Key) })
	result := make([]bundleGroupTarget, 0, len(groups))
	for _, g := range desired {
		owner, found := products[g.ProductKey]
		if !found {
			continue
		}
		target := bundleGroupTarget{Key: g.Key, ProductID: owner.ID, Product: owner.Name}
		var existingProduct string
		err := tx.QueryRow(ctx, "SELECT id::text,name,product_id::text FROM management.api_groups WHERE key=$1 FOR SHARE", g.Key).
			Scan(&target.ID, &target.Name, &existingProduct)
		if err == pgx.ErrNoRows && actor(ctx).Role == "admin" {
			var conflict bool
			if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM management.api_groups WHERE name=$1 AND product_id=$2)", g.Name, owner.ID).Scan(&conflict); err != nil {
				return nil, err
			}
			if conflict {
				report.add(g.Key, "/groups/name", "GROUP_NAME_CONFLICT", "renameGroup")
				continue
			}
			target.ID, target.Name, target.Description, target.Create = bundleTargetID(planID, "group", g.Key), g.Name, g.Description, true
		} else if err != nil && err != pgx.ErrNoRows {
			return nil, err
		} else {
			allowed, err := bundleAllowed(ctx, tx, scope, "api_group", target.ID)
			if err != nil {
				return nil, err
			}
			if !allowed {
				report.add(g.Key, "/groups/key", "GROUP_UNAVAILABLE", "resolveGroup")
				continue
			}
			if existingProduct != owner.ID {
				report.add(g.Key, "/groups/product_key", "GROUP_PRODUCT_MISMATCH", "resolveGroup")
				continue
			}
		}
		result = append(result, target)
	}
	return result, nil
}

func inspectBundleRoutes(merged []contract.Route, apis []bundleAPITarget, report *bundleReport) {
	for _, api := range apis {
		if !api.Live || api.Change.Action == "unchanged" {
			continue
		}
		for _, other := range merged {
			if other.ID != api.Route.ID && other.Method == api.Route.Method && contract.Overlaps(other, api.Route) {
				report.add(api.Key, "/definition/path", "ROUTE_CONFLICT", "changeRoute")
				break
			}
		}
	}
}

func (bundle *bundleChangeDocument) publicConflicts(comparison releaseComparison) error {
	keys := map[string]string{}
	for _, api := range bundle.resolved {
		keys[api.Route.ID] = api.Key
	}
	var report bundleReport
	for _, change := range comparison.Changed {
		key, ok := keys[change.ID]
		if !ok {
			continue
		}
		for _, finding := range change.Compatibility.Changes {
			switch finding.Classification {
			case contract.PublicBreaking, contract.PublicUnknown:
				report.add(key, "/definition"+finding.Path, "PUBLIC_CONTRACT_CONFLICT", "versionAPI")
			}
		}
	}
	return report.failure()
}
