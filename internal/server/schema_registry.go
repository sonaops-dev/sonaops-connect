package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sonaops/sonaops-connect/internal/contract"
)

type sharedSchemaView struct {
	ID                string          `json:"id"`
	Key               string          `json:"key"`
	Name              string          `json:"name"`
	Description       string          `json:"description"`
	Generation        int64           `json:"generation"`
	Definition        contract.Schema `json:"definition"`
	PublishedRevision *string         `json:"published_revision"`
}

type sharedSchemaInput struct {
	Key         string          `json:"key,omitempty"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Generation  int64           `json:"generation,omitempty"`
	Definition  contract.Schema `json:"definition"`
}

func loadSchemaCatalog(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, routes ...contract.Route) ([]contract.SchemaRevision, error) {
	pending, err := contract.RouteSchemaReferences(routes)
	if err != nil {
		return nil, err
	}
	known := map[string]contract.SchemaRevision{}
	for _, route := range routes {
		for _, v := range route.SchemaCatalog {
			known[v.Key+"@"+v.Revision] = v
		}
	}
	seen := map[string]bool{}
	out := []contract.SchemaRevision{}
	total := 0
	for len(pending) > 0 {
		ref := pending[0]
		pending = pending[1:]
		identity := ref.Key + "@" + ref.Revision
		if seen[identity] {
			continue
		}
		if len(seen) >= 256 {
			return nil, bundleInputError("schema dependency count exceeds budget")
		}
		seen[identity] = true
		var raw json.RawMessage
		if v, ok := known[identity]; ok {
			raw, _ = json.Marshal(v.Definition)
		} else {
			rows, e := q.Query(ctx, `SELECT r.definition
FROM management.schema_revisions r
JOIN management.schemas s ON s.id=r.schema_id
WHERE s.key=$1
  AND r.revision=$2`, ref.Key, ref.Revision)
			if e != nil {
				return nil, e
			}
			if !rows.Next() {
				rows.Close()
				return nil, bundleInputError("missing immutable schema revision " + identity)
			}
			e = rows.Scan(&raw)
			rows.Close()
			if e != nil {
				return nil, e
			}
		}
		total += len(raw)
		if total > 4<<20 {
			return nil, bundleInputError("schema dependency bytes exceed budget")
		}
		var definition contract.Schema
		if e := contract.DecodeDocument(raw, &definition); e != nil {
			return nil, e
		}
		out = append(out, contract.SchemaRevision{Key: ref.Key, Revision: ref.Revision, Definition: definition})
		more, e := contract.RouteSchemaReferences([]contract.Route{{PublicRequest: contract.RequestSpec{Body: &definition}}})
		if e != nil {
			return nil, e
		}
		pending = append(pending, more...)
	}
	return out, nil
}

func (s *service) schemaRoute(ctx context.Context, route contract.Route) (contract.Route, error) {
	return schemaRouteWith(ctx, s.DB, route)
}

func schemaRouteWith(ctx context.Context, db interface {
	resourceReader
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, route contract.Route) (contract.Route, error) {
	catalog, err := loadSchemaCatalog(ctx, db, route)
	if err != nil {
		return route, err
	}
	route.SchemaCatalog = catalog
	for _, dependency := range catalog {
		if _, err = contract.ResolveSchemas(dependency.Definition, catalog); err != nil {
			return route, err
		}
		var id string
		if err = db.QueryRow(ctx, `SELECT id::text
FROM management.schemas
WHERE key=$1`, dependency.Key).Scan(&id); err != nil {
			return route, err
		}
		if actor(ctx).Role != "admin" && !hasManagementScopes(ctx, "schemas:read") {
			return route, &pgconn.PgError{Code: "42501", Message: "schemas:read permission is required"}
		}
		if err = requireResourceWith(ctx, db.QueryRow, "schemas:read", "schema", id); err != nil {
			return route, err
		}
	}
	return route, nil
}

func (s *service) schemas(w http.ResponseWriter, r *http.Request) {
	out, err := s.listSharedSchemas(r.Context())
	s.writeBundleResult(w, r, out, 200, err)
}

func (s *service) listSharedSchemas(ctx context.Context) ([]sharedSchemaView, error) {
	if err := requireSchemaScope(ctx, "schemas:read"); err != nil {
		return nil, err
	}
	rows, err := s.DB.Query(ctx, `SELECT id::text,key,name,description,generation,definition,published_revision
FROM management.schemas
ORDER BY key`)
	if err != nil {
		return nil, err
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[sharedSchemaView])
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []sharedSchemaView{}
	}
	return filterResourceRows(ctx, s, "schemas:read", "schema", items, func(item sharedSchemaView) string { return item.ID })
}

func (s *service) validateSharedSchema(ctx context.Context, in sharedSchemaInput) error {
	if err := contract.ValidateDisplayMetadata(in.Name, in.Description, contract.ResourceDescriptionLimit, true); err != nil {
		return err
	}
	route, err := s.schemaRoute(ctx, contract.Route{PublicRequest: contract.RequestSpec{Body: &in.Definition}})
	catalog := route.SchemaCatalog
	if err != nil {
		return err
	}
	_, err = contract.ResolveSchemas(in.Definition, catalog)
	if err != nil {
		return bundleInputError(err.Error())
	}
	return nil
}

func (s *service) createSchema(w http.ResponseWriter, r *http.Request) {
	var in sharedSchemaInput
	if !decode(w, r, &in) {
		return
	}
	out, err := s.createSharedSchema(r.Context(), in)
	s.writeBundleResult(w, r, out, 201, err)
}

func (s *service) updateSchema(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" {
		return
	}
	var in sharedSchemaInput
	if !decode(w, r, &in) {
		return
	}
	out, err := s.updateSharedSchema(r.Context(), id, in)
	s.writeBundleResult(w, r, out, 200, err)
}

func (s *service) publishSchema(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" {
		return
	}
	var in struct {
		Generation int64 `json:"generation"`
	}
	if !decode(w, r, &in) {
		return
	}
	out, err := s.publishSharedSchema(r.Context(), id, in.Generation)
	s.writeBundleResult(w, r, out, 200, err)
}

func (s *service) createSharedSchema(ctx context.Context, in sharedSchemaInput) (sharedSchemaView, error) {
	if err := requireSchemaScope(ctx, "schemas:write"); err != nil {
		return sharedSchemaView{}, err
	}
	var out sharedSchemaView
	if !contract.ResourceKey(in.Key) || in.Generation != 0 {
		return out, bundleInputError("Supply a stable schema key")
	}
	in.Name, in.Description = strings.TrimSpace(in.Name), strings.TrimSpace(in.Description)
	if err := s.validateSharedSchema(ctx, in); err != nil {
		return out, err
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	err = tx.QueryRow(ctx, `INSERT INTO management.schemas(key,name,description,definition)
VALUES($1,$2,$3,$4)
RETURNING id::text,key,name,description,generation,definition,published_revision`, in.Key, in.Name, in.Description, in.Definition).Scan(&out.ID, &out.Key, &out.Name, &out.Description, &out.Generation, &out.Definition, &out.PublishedRevision)
	if err != nil {
		return out, err
	}
	if actor(ctx).Role != "admin" {
		for _, scope := range []string{"schemas:read", "schemas:write", "schemas:publish"} {
			if hasManagementScopes(ctx, scope) {
				if _, err = tx.Exec(ctx, `INSERT INTO management.resource_permissions(actor_type,actor_key,scope,resource_kind,resource_id,granted_by)
VALUES($1,$2,$3,'schema',$4,$5)`, managementAccess(ctx).ActorType(), actor(ctx).ID, scope, out.ID, actor(ctx).ID); err != nil {
					return out, err
				}
			}
		}
	}
	if err = audit(ctx, tx, "schema.created", out.ID); err != nil {
		return out, err
	}
	return out, tx.Commit(ctx)
}

func (s *service) updateSharedSchema(ctx context.Context, id string, in sharedSchemaInput) (sharedSchemaView, error) {
	if err := requireSchemaScope(ctx, "schemas:write"); err != nil {
		return sharedSchemaView{}, err
	}
	var out sharedSchemaView
	if err := s.requireResource(ctx, "schemas:write", "schema", id); err != nil {
		return out, err
	}
	if in.Key != "" || in.Generation < 1 {
		return out, bundleInputError("Supply the current generation; schema key is immutable")
	}
	in.Name, in.Description = strings.TrimSpace(in.Name), strings.TrimSpace(in.Description)
	if err := s.validateSharedSchema(ctx, in); err != nil {
		return out, err
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	err = tx.QueryRow(ctx, `UPDATE management.schemas
SET name=$2,description=$3,definition=$4,generation=generation+1
WHERE id=$1
  AND generation=$5
RETURNING id::text,key,name,description,generation,definition,published_revision`, id, in.Name, in.Description, in.Definition, in.Generation).Scan(&out.ID, &out.Key, &out.Name, &out.Description, &out.Generation, &out.Definition, &out.PublishedRevision)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, releaseFault{"Schema draft changed; reload before saving"}
	}
	if err != nil {
		return out, err
	}
	if err = audit(ctx, tx, "schema.updated", id); err != nil {
		return out, err
	}
	return out, tx.Commit(ctx)
}

func (s *service) publishSharedSchema(ctx context.Context, id string, expected int64) (contract.SchemaRevision, error) {
	if err := requireSchemaScope(ctx, "schemas:publish"); err != nil {
		return contract.SchemaRevision{}, err
	}
	var out contract.SchemaRevision
	if err := s.requireResource(ctx, "schemas:publish", "schema", id); err != nil {
		return out, err
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	var generation int64
	if err = tx.QueryRow(ctx, `SELECT key,generation,definition
FROM management.schemas
WHERE id=$1 FOR UPDATE`, id).Scan(&out.Key, &generation, &out.Definition); err != nil {
		return out, err
	}
	if generation != expected {
		return out, releaseFault{"Schema draft changed; reload before publishing"}
	}
	catalog, err := loadSchemaCatalog(ctx, tx, contract.Route{PublicRequest: contract.RequestSpec{Body: &out.Definition}})
	if err != nil {
		return out, err
	}
	if _, err = contract.ResolveSchemas(out.Definition, catalog); err != nil {
		return out, bundleInputError(err.Error())
	}
	if _, err = s.schemaRoute(ctx, contract.Route{PublicRequest: contract.RequestSpec{Body: &out.Definition}}); err != nil {
		return out, err
	}
	out.Revision, err = contract.SchemaRevisionDigest(out.Definition)
	if err != nil {
		return out, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO management.schema_revisions(schema_id,revision,definition,actor_id)
VALUES($1,$2,$3,$4)
ON CONFLICT DO NOTHING`, id, out.Revision, out.Definition, actor(ctx).ID); err != nil {
		return out, err
	}
	if _, err = tx.Exec(ctx, `UPDATE management.schemas
SET published_revision=$2
WHERE id=$1`, id, out.Revision); err != nil {
		return out, err
	}
	if err = audit(ctx, tx, "schema.published", id); err != nil {
		return out, err
	}
	return out, tx.Commit(ctx)
}

func (s *service) schemaVersions(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" {
		return
	}
	out, err := s.sharedSchemaVersions(r.Context(), id)
	s.writeBundleResult(w, r, out, 200, err)
}

func (s *service) sharedSchemaVersions(ctx context.Context, id string) ([]contract.SchemaRevision, error) {
	if err := requireSchemaScope(ctx, "schemas:read"); err != nil {
		return nil, err
	}
	if err := s.requireResource(ctx, "schemas:read", "schema", id); err != nil {
		return nil, err
	}
	rows, err := s.DB.Query(ctx, `SELECT s.key,r.revision,r.definition
FROM management.schema_revisions r
JOIN management.schemas s ON s.id=r.schema_id
WHERE s.id=$1
ORDER BY r.created_at DESC`, id)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[contract.SchemaRevision])
	if out == nil {
		out = []contract.SchemaRevision{}
	}
	return out, err
}

func (s *service) schemaImpact(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" {
		return
	}
	out, err := s.sharedSchemaImpact(r.Context(), id)
	s.writeBundleResult(w, r, out, 200, err)
}

type schemaDependentAPI struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type schemaImpactView struct {
	APIs       []schemaDependentAPI `json:"apis"`
	SchemaKeys []string             `json:"schema_keys"`
}

func (s *service) sharedSchemaImpact(ctx context.Context, id string) (schemaImpactView, error) {
	out := schemaImpactView{APIs: []schemaDependentAPI{}, SchemaKeys: []string{}}
	if err := requireSchemaScope(ctx, "schemas:read"); err != nil {
		return out, err
	}
	if err := s.requireResource(ctx, "schemas:read", "schema", id); err != nil {
		return out, err
	}
	identity := actor(ctx)
	rows, err := s.DB.Query(ctx, `
WITH RECURSIVE dependencies(key) AS (
    SELECT key
    FROM management.schemas
    WHERE id = $1
    UNION
    SELECT s.key
    FROM management.schemas s
    JOIN dependencies d ON jsonb_path_exists(
        s.definition,
        '$.**.reference ? (@.key == $key)',
        jsonb_build_object('key', d.key)
    )
)
SELECT 'api', a.id::text, a.name
FROM management.apis a
WHERE ($2 OR ($3 AND EXISTS (
    SELECT 1 FROM management.resource_permissions permissions
    WHERE permissions.actor_type = $4 AND permissions.actor_key = $5
      AND permissions.scope = 'apis:read' AND permissions.resource_kind = 'api' AND permissions.resource_id = a.id
))) AND EXISTS (
    SELECT 1
    FROM dependencies d
    WHERE jsonb_path_exists(
        a.draft_definition,
        '$.**.reference ? (@.key == $key)',
        jsonb_build_object('key', d.key)
    )
)
UNION
SELECT 'schema', s.id::text, s.key
FROM management.schemas s
JOIN dependencies d ON s.key = d.key
WHERE s.id <> $1 AND ($2 OR EXISTS (
    SELECT 1 FROM management.resource_permissions permissions
    WHERE permissions.actor_type = $4 AND permissions.actor_key = $5
      AND permissions.scope = 'schemas:read' AND permissions.resource_kind = 'schema' AND permissions.resource_id = s.id
))
ORDER BY 1, 3, 2`, id, identity.Role == "admin", hasManagementScopes(ctx, "apis:read"), managementAccess(ctx).ActorType(), identity.ID)
	if err != nil {
		return out, err
	}
	type item struct{ Kind, ID, Label string }
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[item])
	if err != nil {
		return out, err
	}
	for _, v := range items {
		if v.Kind == "schema" {
			out.SchemaKeys = append(out.SchemaKeys, v.Label)
		} else {
			out.APIs = append(out.APIs, schemaDependentAPI{ID: v.ID, Name: v.Label})
		}
	}
	return out, nil
}

func appendCatalog(a, b []contract.SchemaRevision) []contract.SchemaRevision {
	out := append([]contract.SchemaRevision{}, a...)
	seen := map[string]bool{}
	for _, v := range a {
		seen[v.Key+"@"+v.Revision] = true
	}
	for _, v := range b {
		if !seen[v.Key+"@"+v.Revision] {
			out = append(out, v)
			seen[v.Key+"@"+v.Revision] = true
		}
	}
	return out
}

func expandedSchemaRoutes(routes []contract.Route) ([]contract.Route, error) {
	out := make([]contract.Route, 0, len(routes))
	for _, r := range routes {
		x, e := contract.ResolveRouteSchemas(r, r.SchemaCatalog)
		if e != nil {
			return nil, e
		}
		out = append(out, x)
	}
	return out, nil
}

func requireSchemaScope(ctx context.Context, scope string) error {
	if actor(ctx).Role != "admin" && !hasManagementScopes(ctx, scope) {
		return &pgconn.PgError{Code: "42501", Message: "Insufficient schema operation permission"}
	}
	return nil
}
