package server

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

const (
	productNameMax        = 120
	productDescriptionMax = 4000
)

type product struct {
	Generation  int64  `json:"generation"`
	ID          string `json:"id"`
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

type productInput struct {
	Generation             int64
	Key, Name, Description string
}

type productCreateInput struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

type productUpdateInput struct {
	Generation  int64  `json:"generation"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

func (p productCreateInput) command() productInput {
	return productInput{Key: p.Key, Name: p.Name, Description: p.Description}
}

func (p productUpdateInput) command() productInput {
	return productInput{Generation: p.Generation, Name: p.Name, Description: p.Description}
}

type productFieldError struct {
	Field   string `json:"field"`
	Code    string `json:"code"`
	Message string `json:"message"`
	Limit   int    `json:"limit,omitempty"`
}

func (e productFieldError) Error() string { return e.Message }

func validateProductInput(id string, in productInput) (product, error) {
	out := product{ID: id, Key: in.Key, Name: strings.TrimSpace(in.Name), Description: strings.TrimSpace(in.Description)}
	switch {
	case out.Name == "":
		return out, productFieldError{Field: "name", Code: "FIELD_REQUIRED", Message: "Product name is required"}
	case utf8.RuneCountInString(out.Name) > productNameMax:
		return out, productFieldError{Field: "name", Code: "FIELD_TOO_LONG", Message: "Product name exceeds 120 characters", Limit: productNameMax}
	case utf8.RuneCountInString(out.Description) > productDescriptionMax:
		return out, productFieldError{Field: "description", Code: "FIELD_TOO_LONG", Message: "Product description exceeds 4000 characters", Limit: productDescriptionMax}
	case id == "" && !contract.ResourceKey(in.Key) || id != "" && in.Key != "":
		return out, productFieldError{Field: "key", Code: "PRODUCT_KEY_INVALID", Message: "Supply a valid product key only when creating a product"}
	case id == "" && in.Generation != 0 || id != "" && in.Generation < 1:
		return out, productFieldError{Field: "generation", Code: "PRODUCT_GENERATION_INVALID", Message: "Supply the current edit generation when updating a product"}
	default:
		return out, nil
	}
}

func (s *service) listProducts(ctx context.Context) ([]product, error) {
	rows, err := s.DB.Query(ctx, "SELECT generation,id::text,key,name,description FROM management.products ORDER BY name,id")
	if err != nil {
		return nil, err
	}
	items, err := pgx.AppendRows([]product{}, rows, pgx.RowToStructByPos[product])
	if err != nil {
		return nil, err
	}
	return filterResourceRows(ctx, s, "products:read", "product", items, func(item product) string { return item.ID })
}

func (s *service) products(w http.ResponseWriter, r *http.Request) {
	out, err := s.listProducts(r.Context())
	s.writeBundleResult(w, r, out, http.StatusOK, err)
}

func (s *service) readProduct(ctx context.Context, id string) (product, error) {
	var out product
	if !platform.IsUUID(id) {
		return out, bundleInputError("Supply a valid product ID")
	}
	if err := s.requireResource(ctx, "products:read", "product", id); err != nil {
		return out, err
	}
	err := s.DB.QueryRow(ctx, "SELECT id::text,key,name,description,generation FROM management.products WHERE id=$1", id).
		Scan(&out.ID, &out.Key, &out.Name, &out.Description, &out.Generation)
	return out, err
}

func (s *service) getProduct(w http.ResponseWriter, r *http.Request) {
	if id := entityID(w, r); id != "" {
		out, err := s.readProduct(r.Context(), id)
		s.writeBundleResult(w, r, out, http.StatusOK, err)
	}
}

func (s *service) createProduct(w http.ResponseWriter, r *http.Request) {
	var in productCreateInput
	if decode(w, r, &in) {
		s.saveProductHTTP(w, r, "", in.command())
	}
}

func (s *service) updateProduct(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	var in productUpdateInput
	if id != "" && decode(w, r, &in) {
		s.saveProductHTTP(w, r, id, in.command())
	}
}

func (s *service) saveProductHTTP(w http.ResponseWriter, r *http.Request, id string, in productInput) {
	out, err := s.saveProduct(r.Context(), id, in)
	var field productFieldError
	if errors.As(err, &field) {
		platform.JSON(w, http.StatusBadRequest, field)
		return
	}
	status := http.StatusOK
	if id == "" {
		status = http.StatusCreated
	}
	s.writeBundleResult(w, r, out, status, err)
}

func (s *service) saveProduct(ctx context.Context, id string, in productInput) (product, error) {
	out, err := validateProductInput(id, in)
	if err != nil {
		return out, err
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	action := "product.created"
	if id == "" {
		if actor(ctx).Role != "admin" {
			return out, &pgconn.PgError{Code: "42501", Message: "Administrator required to create products"}
		}
		err = tx.QueryRow(ctx, `INSERT INTO management.products(key,name,description)
VALUES ($1,$2,$3) RETURNING id::text,generation`, out.Key, out.Name, out.Description).Scan(&out.ID, &out.Generation)
	} else {
		action = "product.updated"
		if err := requireLockedResource(ctx, tx, "products:write", "product", id); err != nil {
			return out, err
		}
		var generation int64
		if err := tx.QueryRow(ctx, "SELECT generation FROM management.products WHERE id=$1 FOR UPDATE", id).Scan(&generation); err != nil {
			return out, err
		}
		if generation != in.Generation {
			return out, releaseFault{"Product changed; reload before saving"}
		}
		err = tx.QueryRow(ctx, `UPDATE management.products SET name=$2,description=$3,generation=generation+1
WHERE id=$1 RETURNING key,generation`, id, out.Name, out.Description).Scan(&out.Key, &out.Generation)
	}
	if err != nil {
		return out, err
	}
	if err := audit(ctx, tx, action, out.ID); err != nil {
		return out, err
	}
	return out, tx.Commit(ctx)
}

func (s *service) deleteProductHTTP(w http.ResponseWriter, r *http.Request) {
	if id := entityID(w, r); id != "" {
		s.writeBundleResult(w, r, nil, http.StatusNoContent, s.deleteProduct(r.Context(), id))
	}
}

func (s *service) deleteProduct(ctx context.Context, id string) error {
	if !platform.IsUUID(id) {
		return bundleInputError("Supply a valid product ID")
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := requireLockedResource(ctx, tx, "products:write", "product", id); err != nil {
		return err
	}
	if err := changed(tx.Exec(ctx, "DELETE FROM management.products WHERE id=$1", id)); err != nil {
		var related *pgconn.PgError
		if errors.As(err, &related) && related.Code == "23503" {
			return releaseFault{"This product still has API groups, services, or shared references"}
		}
		return err
	}
	if _, err := tx.Exec(ctx, "DELETE FROM management.resource_permissions WHERE resource_kind='product' AND resource_id=$1", id); err != nil {
		return err
	}
	if err := audit(ctx, tx, "product.deleted", id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

type productService struct {
	ID             string `json:"id"`
	Identifier     string `json:"identifier"`
	Name           string `json:"name"`
	Owned          bool   `json:"owned"`
	OwnerProductID string `json:"owner_product_id"`
}

func (s *service) productServicesHTTP(w http.ResponseWriter, r *http.Request) {
	if id := entityID(w, r); id != "" {
		out, err := s.productServices(r.Context(), id)
		s.writeBundleResult(w, r, out, http.StatusOK, err)
	}
}

func (s *service) productServices(ctx context.Context, id string) ([]productService, error) {
	if _, err := s.readProduct(ctx, id); err != nil {
		return nil, err
	}
	if actor(ctx).Role != "admin" && !hasManagementScopes(ctx, "services:read") {
		return nil, &pgconn.PgError{Code: "42501"}
	}
	rows, err := s.DB.Query(ctx, `SELECT s.id::text,s.identifier,s.name,s.owner_product_id=p.id,s.owner_product_id::text
FROM management.products p
JOIN management.services s ON s.owner_product_id=p.id OR EXISTS(
  SELECT 1 FROM management.product_service_references r WHERE r.product_id=p.id AND r.service_id=s.id)
WHERE p.id=$1 ORDER BY s.name,s.id`, id)
	if err != nil {
		return nil, err
	}
	items, err := pgx.AppendRows([]productService{}, rows, pgx.RowToStructByPos[productService])
	if err != nil {
		return nil, err
	}
	return filterResourceRows(ctx, s, "services:read", "service", items, func(item productService) string { return item.ID })
}

func (s *service) setProductServiceHTTP(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" {
		return
	}
	serviceID := chi.URLParam(r, "serviceID")
	if !platform.IsUUID(serviceID) {
		platform.Problem(w, http.StatusNotFound, "Service not found")
		return
	}
	err := s.setProductService(r.Context(), id, serviceID, r.Method == http.MethodPut)
	s.writeBundleResult(w, r, nil, http.StatusNoContent, err)
}

func (s *service) setProductService(ctx context.Context, productID, serviceID string, share bool) error {
	if !platform.IsUUID(productID) || !platform.IsUUID(serviceID) {
		return bundleInputError("Supply a valid product and service ID")
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err = requireLockedResource(ctx, tx, "services:read", "service", serviceID); err != nil {
		return err
	}
	if err = requireLockedResource(ctx, tx, "products:share", "product", productID); err != nil {
		return err
	}
	var owner string
	if err = tx.QueryRow(ctx, "SELECT owner_product_id::text FROM management.services WHERE id=$1", serviceID).Scan(&owner); err != nil {
		return err
	}
	if owner == productID {
		return bundleInputError("The product already owns this service")
	}
	if err = requireLockedResource(ctx, tx, "products:share", "product", owner); err != nil {
		return err
	}
	action := "product.service_shared"
	var result pgconn.CommandTag
	if share {
		result, err = tx.Exec(ctx, `INSERT INTO management.product_service_references(product_id,service_id)
VALUES ($1,$2) ON CONFLICT DO NOTHING`, productID, serviceID)
	} else {
		action = "product.service_unshared"
		if _, err = tx.Exec(ctx, "SELECT version_id FROM gateway.active FOR UPDATE"); err != nil {
			return err
		}
		result, err = tx.Exec(ctx, "DELETE FROM management.product_service_references WHERE product_id=$1 AND service_id=$2", productID, serviceID)
		var related *pgconn.PgError
		if errors.As(err, &related) && (related.Code == "23503" || related.Code == "23514") {
			return releaseFault{"The service is still used by an API in this product"}
		}
	}
	if err != nil {
		return err
	}
	if result.RowsAffected() != 0 {
		if err = audit(ctx, tx, action, productID+"/"+serviceID); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func productUsesService(ctx context.Context, db resourceReader, productID, serviceID string) (bool, error) {
	var allowed bool
	err := db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM management.services s WHERE s.id=$2
AND (s.owner_product_id=$1 OR EXISTS(
  SELECT 1 FROM management.product_service_references r WHERE r.service_id=s.id AND r.product_id=$1)))`,
		productID, serviceID).Scan(&allowed)
	return allowed, err
}

func validateGroupService(ctx context.Context, tx resourceReader, groupID, serviceID string) error {
	var productID string
	err := tx.QueryRow(ctx, "SELECT product_id::text FROM management.api_groups WHERE id=$1", groupID).Scan(&productID)
	if err != nil {
		return err
	}
	allowed, err := productUsesService(ctx, tx, productID, serviceID)
	if err != nil {
		return err
	}
	if !allowed {
		return releaseFault{"The selected product cannot use this service"}
	}
	return nil
}

func validatePublishedServiceMembership(ctx context.Context, tx pgx.Tx, routes []contract.Route) error {
	groupIDs, productIDs, serviceIDs := []string{}, []string{}, []string{}
	for _, route := range routes {
		groupIDs = append(groupIDs, route.GroupID)
		productIDs = append(productIDs, route.ProductID)
		serviceIDs = append(serviceIDs, route.ServiceID)
	}
	var invalid bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(
 SELECT 1 FROM unnest($1::uuid[],$2::uuid[],$3::uuid[]) t(group_id,product_id,service_id)
 WHERE NOT EXISTS (SELECT 1 FROM management.api_groups g JOIN management.services s ON s.id=t.service_id
   WHERE g.id=t.group_id AND g.product_id=t.product_id AND (s.owner_product_id=t.product_id OR EXISTS(
     SELECT 1 FROM management.product_service_references r WHERE r.product_id=t.product_id AND r.service_id=t.service_id
   )))
)`, groupIDs, productIDs, serviceIDs).Scan(&invalid)
	if err != nil {
		return err
	}
	if invalid {
		return releaseFault{"A release API has an invalid product or service association"}
	}
	return nil
}
