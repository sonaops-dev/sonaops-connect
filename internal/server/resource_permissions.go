package server

import (
	"context"
	"net/http"
	"reflect"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type resourcePermission struct {
	Scope string `json:"scope"`
	Kind  string `json:"resource_kind"`
	ID    string `json:"resource_id"`
}

type resourcePermissionForm struct {
	ActorType   string               `json:"actor_type"`
	ActorKey    string               `json:"actor_key"`
	Permissions []resourcePermission `json:"permissions"`
}

func resourceKind(path string) string {
	switch strings.Split(strings.TrimPrefix(path, "/"), "/")[0] {
	case "event-types":
		return "event_type"
	case "schemas":
		return "schema"
	case "apis":
		return "api"
	case "services":
		return "service"
	case "products":
		return "product"
	case "api-groups":
		return "api_group"
	case "developers":
		return "developer"
	case "applications":
		return "application"
	case "change-sets":
		return "change_set"
	}
	return ""
}

func (s *service) requireResource(ctx context.Context, scope, kind, id string) error {
	return requireResourceWith(ctx, func(ctx context.Context, query string, args ...any) pgx.Row {
		return s.DB.QueryRow(ctx, query, args...)
	}, scope, kind, id)
}

type resourceReader interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func requireLockedResource(ctx context.Context, tx pgx.Tx, scope, kind, id string) error {
	if actor(ctx).Role == "admin" {
		return nil
	}
	denied := &pgconn.PgError{Code: "42501"}
	if !hasManagementScopes(ctx, scope) {
		return denied
	}
	tag, err := tx.Exec(ctx, `SELECT resource_id FROM management.resource_permissions
 WHERE actor_type=$1 AND actor_key=$2 AND scope=$3 AND resource_kind=$4 AND resource_id=$5 FOR SHARE`,
		managementAccess(ctx).ActorType(), actor(ctx).ID, scope, kind, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return denied
	}
	return nil
}

func requireResourceWith(ctx context.Context, queryRow func(context.Context, string, ...any) pgx.Row, scope, kind, id string) error {
	if actor(ctx).Role == "admin" {
		return nil
	}
	if !platform.IsUUID(id) {
		return &pgconn.PgError{Code: "42501", Message: "Resource access denied"}
	}
	var allowed bool
	if kind == "change_set" {
		err := queryRow(ctx, `SELECT EXISTS(SELECT 1 FROM management.change_sets WHERE id=$1 AND actor_id=$2)`, id, actor(ctx).ID).Scan(&allowed)
		if err != nil {
			return err
		}
		if allowed {
			return nil
		}
	}
	err := queryRow(ctx, `SELECT EXISTS(SELECT 1 FROM management.resource_permissions
 WHERE actor_type=$1 AND actor_key=$2 AND scope=$3 AND resource_kind=$4 AND resource_id=$5)`,
		managementAccess(ctx).ActorType(), actor(ctx).ID, scope, kind, id).Scan(&allowed)
	if err != nil {
		return err
	}
	if !allowed {
		return &pgconn.PgError{Code: "42501", Message: "Resource access denied"}
	}
	return nil
}

func (s *service) resourceMiddleware(scope, path string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := chi.URLParam(r, "id")
			kind := resourceKind(path)
			if kind != "" && id != "" {
				if err := s.requireResource(r.Context(), scope, kind, id); err != nil {
					s.fail(w, r, err)
					return
				}
			}
			r = r.WithContext(context.WithValue(r.Context(), resourceContextKey{}, resourcePermission{Scope: scope, Kind: kind}))
			next.ServeHTTP(w, r)
		})
	}
}

func (s *service) setResourcePermissions(w http.ResponseWriter, r *http.Request) {
	if actor(r.Context()).Role != "admin" {
		platform.Problem(w, 403, "Administrator required")
		return
	}
	var in resourcePermissionForm
	if !decode(w, r, &in) {
		return
	}
	if (in.ActorType != "operator_account" && in.ActorType != "management_client" && in.ActorType != "external_operator") || !platform.IsUUID(in.ActorKey) || in.Permissions == nil || len(in.Permissions) > 5000 {
		platform.Problem(w, 400, "Supply an actor and explicit resource permissions")
		return
	}
	tables := map[string]string{
		"product": "management.products", "schema": "management.schemas", "api": "management.apis", "api_group": "management.api_groups",
		"service": "management.services", "developer": "management.developers",
		"application": "management.applications", "change_set": "management.change_sets",
		"event_type": "management.event_types", "inbound_endpoint": "management.inbound_endpoints",
	}
	seen := map[resourcePermission]bool{}
	for _, p := range in.Permissions {
		if tables[p.Kind] == "" || !platform.IsUUID(p.ID) || !contract.ValidManagementScopes([]string{p.Scope}) || seen[p] {
			platform.Problem(w, 400, "Invalid or duplicate resource permission")
			return
		}
		seen[p] = true
	}
	ctx := r.Context()
	if s.change(w, r, func(tx pgx.Tx) error {
		if in.ActorType == "operator_account" {
			var exists bool
			if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM management.operator_accounts WHERE id=$1)", in.ActorKey).Scan(&exists); err != nil {
				return err
			}
			if !exists {
				return bundleInputError("Unknown operator account")
			}
		}
		if _, err := tx.Exec(ctx, "DELETE FROM management.resource_permissions WHERE actor_type=$1 AND actor_key=$2", in.ActorType, in.ActorKey); err != nil {
			return err
		}
		for _, p := range in.Permissions {
			var exists bool
			if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM "+tables[p.Kind]+" WHERE id=$1)", p.ID).Scan(&exists); err != nil {
				return err
			}
			if !exists {
				return bundleInputError("Unknown permission resource")
			}
			if _, err := tx.Exec(ctx, `INSERT INTO management.resource_permissions(actor_type,actor_key,scope,resource_kind,resource_id,granted_by)
 VALUES($1,$2,$3,$4,$5,$6)`, in.ActorType, in.ActorKey, p.Scope, p.Kind, p.ID, actor(ctx).ID); err != nil {
				return err
			}
		}
		return audit(ctx, tx, "management.resource_permissions.updated", in.ActorType+"/"+in.ActorKey)
	}) {
		w.WriteHeader(204)
	}
}

type resourceContextKey struct{}

func filterResourceRows[T any](ctx context.Context, s *service, scope, kind string, items []T) ([]T, error) {
	if actor(ctx).Role == "admin" || kind == "" {
		return items, nil
	}
	allowed, err := s.allowedResourceIDs(ctx, scope, kind)
	if err != nil {
		return nil, err
	}
	out := make([]T, 0)
	for _, item := range items {
		value := reflect.ValueOf(item)
		if value.Kind() == reflect.Pointer {
			value = value.Elem()
		}
		field := value.FieldByName("ID")
		if field.IsValid() && field.Kind() == reflect.String && allowed[field.String()] {
			out = append(out, item)
		}
	}
	return out, nil
}

// Newly created API rights are the intersection of the actor's group and
// service grants, further bounded by current operation scopes.
func (s *service) grantCreatedAPI(ctx context.Context, tx pgx.Tx, apiID, groupID, serviceID string) error {
	if actor(ctx).Role == "admin" {
		return nil
	}
	access := managementAccess(ctx)
	_, err := tx.Exec(ctx, `INSERT INTO management.resource_permissions(actor_type,actor_key,scope,resource_kind,resource_id,granted_by)
 SELECT p.actor_type,p.actor_key,p.scope,'api',$1::uuid,$2::text::uuid
 FROM management.resource_permissions p
 WHERE p.actor_type=$3 AND p.actor_key=$2::text AND p.resource_kind='api_group' AND p.resource_id=$4
 AND p.scope=ANY($6::text[])
 AND EXISTS(SELECT 1 FROM management.resource_permissions u WHERE u.actor_type=p.actor_type AND u.actor_key=p.actor_key
  AND u.scope=p.scope AND u.resource_kind='service' AND u.resource_id=$5)
 ON CONFLICT DO NOTHING`, apiID, actor(ctx).ID, access.ActorType(), groupID, serviceID, access.Scopes)
	return err
}

func (s *service) allowedResourceIDs(ctx context.Context, scope, kind string) (map[string]bool, error) {
	rows, err := s.DB.Query(ctx, "SELECT resource_id::text FROM management.resource_permissions WHERE actor_type=$1 AND actor_key=$2 AND scope=$3 AND resource_kind=$4", managementAccess(ctx).ActorType(), actor(ctx).ID, scope, kind)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}
