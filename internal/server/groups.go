package server

import (
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type group struct {
	ProductID   string `json:"product_id"`
	Product     string `json:"product"`
	ID          string `json:"id"`
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Generation  int64  `json:"generation"`
}

type groupCreateInput struct {
	ProductID   string `json:"product_id"`
	Key         string `json:"key,omitempty"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

type groupUpdateInput struct {
	Generation  int64  `json:"generation"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

func (s *service) groups(w http.ResponseWriter, r *http.Request) {
	list(w, r, s, func(item group) string { return item.ID },
		`SELECT p.id::text,p.name,g.id::text,g.key,g.name,g.description,g.generation
FROM management.api_groups g JOIN management.products p ON p.id=g.product_id ORDER BY p.name,g.name`)
}

func (s *service) createGroup(w http.ResponseWriter, r *http.Request) {
	var in groupCreateInput
	if !decode(w, r, &in) {
		return
	}
	if !platform.IsUUID(in.ProductID) {
		writeMetadataError(w, metadataFieldError{Field: "product_id", Code: "FIELD_REQUIRED", Message: "Choose a product"})
		return
	}
	if in.Key != "" && !contract.ResourceKey(in.Key) {
		writeMetadataError(w, metadataFieldError{Field: "key", Code: "RESOURCE_KEY_INVALID", Message: "Supply a valid group key"})
		return
	}
	name, description, err := validateResourceMetadata(in.Name, in.Description)
	if err != nil {
		writeMetadataError(w, err)
		return
	}
	out := group{ProductID: in.ProductID, Name: name, Description: description}
	ctx := r.Context()
	if s.change(w, r, func(tx pgx.Tx) error {
		if err := requireLockedResource(ctx, tx, "products:write", "product", in.ProductID); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `INSERT INTO management.api_groups(name,description,key,product_id)
VALUES ($1,$2,coalesce(nullif($3,''),'group-' || replace(gen_random_uuid()::text,'-','')),$4)
RETURNING id::text,key,generation,(SELECT name FROM management.products WHERE id=$4)`,
			name, description, in.Key, in.ProductID).Scan(&out.ID, &out.Key, &out.Generation, &out.Product)
		if err != nil {
			return err
		}
		return audit(ctx, tx, "group.created", out.ID)
	}) {
		platform.JSON(w, http.StatusCreated, out)
	}
}

func (s *service) updateGroup(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	var in groupUpdateInput
	if id == "" || !decode(w, r, &in) {
		return
	}
	if in.Generation < 1 {
		writeMetadataError(w, metadataFieldError{Field: "generation", Code: "FIELD_REQUIRED", Message: "Supply the current edit generation"})
		return
	}
	name, description, err := validateResourceMetadata(in.Name, in.Description)
	if err != nil {
		writeMetadataError(w, err)
		return
	}
	out := group{ID: id, Name: name, Description: description}
	ctx := r.Context()
	if s.change(w, r, func(tx pgx.Tx) error {
		if err := requireLockedResource(ctx, tx, "api-groups:write", "api_group", id); err != nil {
			return err
		}
		var generation int64
		if err := tx.QueryRow(ctx, "SELECT generation FROM management.api_groups WHERE id=$1 FOR UPDATE", id).Scan(&generation); err != nil {
			return err
		}
		if generation != in.Generation {
			return releaseFault{"API group changed; reload before saving"}
		}
		err := tx.QueryRow(ctx, `UPDATE management.api_groups g
SET name=$2,description=$3,generation=g.generation+1 FROM management.products p
WHERE g.id=$1 AND p.id=g.product_id RETURNING g.key,g.generation,p.id::text,p.name`,
			id, name, description).Scan(&out.Key, &out.Generation, &out.ProductID, &out.Product)
		if err != nil {
			return err
		}
		return audit(ctx, tx, "group.updated", id)
	}) {
		platform.JSON(w, http.StatusOK, out)
	}
}
