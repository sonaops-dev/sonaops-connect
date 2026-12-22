package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
)

type api struct {
	PublishedVersion   *contract.ConsumerVersion `json:"consumer_version,omitempty"`
	PublishedProductID string                    `json:"published_product_id,omitempty"`
	PublishedProduct   string                    `json:"published_product,omitempty"`
	PublishedGroupID   string                    `json:"published_group_id,omitempty"`
	PublishedGroup     string                    `json:"published_group,omitempty"`
	Service            string                    `json:"service"`
	TestEvidence       *testEvidenceView         `json:"test_evidence"`
	contract.Route
	Key               string                        `json:"key"`
	GroupKey          string                        `json:"group_key"`
	Revision          string                        `json:"revision"`
	Enabled           bool                          `json:"enabled"`
	Published         bool                          `json:"published"`
	Generation        int64                         `json:"generation"`
	PublicationStatus contract.APIPublicationStatus `json:"publication_status"`
	ValidationError   string                        `json:"validation_error,omitempty"`
}

const draftRows = `SELECT a.id::text,management.api_definition(a),g.name,a.enabled,a.key,g.key,a.draft_generation,u.name,p.id::text,p.name
FROM management.apis a JOIN management.api_groups g ON g.id=a.group_id
JOIN management.services u ON u.id=a.service_id JOIN management.products p ON p.id=g.product_id`

type apiDraftForm struct {
	contract.Route
	Key        string `json:"key,omitempty"`
	Revision   string `json:"revision,omitempty"`
	Generation int64  `json:"generation"`
}

func collectDrafts(rows pgx.Rows) ([]api, error) {
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (api, error) {
		var item api
		var id, groupName, productID, productName string
		var draft []byte
		if err := row.Scan(&id, &draft, &groupName, &item.Enabled, &item.Key, &item.GroupKey, &item.Generation, &item.Service, &productID, &productName); err != nil {
			return item, err
		}
		if err := json.Unmarshal(draft, &item.Route); err != nil {
			return item, err
		}
		item.ID, item.Group, item.ProductID, item.Product = id, groupName, productID, productName
		var err error
		item.Revision, err = draftRevision(item.Route)
		return item, err
	})
}

func (s *service) createAPI(w http.ResponseWriter, r *http.Request) { s.saveAPI(w, r, true) }

func (s *service) updateAPI(w http.ResponseWriter, r *http.Request) { s.saveAPI(w, r, false) }

func (s *service) enableAPI(w http.ResponseWriter, r *http.Request) {
	s.enable(w, r, "UPDATE management.apis SET enabled=$2 WHERE id=$1 AND (NOT $2 OR consumer_retired_at IS NULL)", "api")
}

func (s *service) saveAPI(w http.ResponseWriter, r *http.Request, create bool) {
	id := ""
	if !create {
		if id = entityID(w, r); id == "" {
			return
		}
	}
	var in apiDraftForm
	if create {
		var form apiCreateForm
		if !decode(w, r, &form) {
			return
		}
		if form.CopySource != nil {
			out, err := s.createAPICopy(r.Context(), form)
			var problem apiCopyProblem
			if errors.As(err, &problem) {
				platform.ProblemCode(w, problem.status, problem.code, problem.message)
				return
			}
			s.writeBundleResult(w, r, out, http.StatusCreated, err)
			return
		}
		in = form.apiDraftForm
	} else if !decode(w, r, &in) {
		return
	}
	out, err := s.persistBusinessAPIDraft(r.Context(), in.Route, id, in.Key, in.Revision, in.Generation)
	status := http.StatusOK
	if create {
		status = http.StatusCreated
	}
	s.writeBundleResult(w, r, out, status, err)
}

func validateDraft(route contract.Route) error {
	if !platform.IsUUID(route.GroupID) || !platform.IsUUID(route.ServiceID) {
		return errors.New("Invalid group or service")
	}
	return contract.Validate(route)
}

// Split editable metadata from the nested contract before saving a working draft.
func draftDefinition(route contract.Route) (map[string]json.RawMessage, error) {
	var definition map[string]json.RawMessage
	raw, err := json.Marshal(storageRoute(route))
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &definition); err != nil {
		return nil, err
	}
	for _, key := range []string{"name", "description", "method", "path", "group_id", "service_id"} {
		delete(definition, key)
	}
	return definition, nil
}

func draftRevision(route contract.Route) (string, error) {
	data, err := contract.CanonicalConfigJSON(storageRoute(route))
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

const initialAPIMajor = "v1"
const businessPathInputHelp = "Business path without a leading slash or API version, for example orders/{id}. Responses return the full public path."

var apiPathConflict = releaseFault{"The API business path overlaps an existing route for this method"}

// All route writes take the publication lock before checking draft and live
// path reservations. Read committed writers then see the preceding commit.
func lockAPIPaths(ctx context.Context, tx pgx.Tx) (int64, error) {
	var versionID int64
	err := tx.QueryRow(ctx, "SELECT coalesce(version_id,0) FROM gateway.active FOR UPDATE").Scan(&versionID)
	return versionID, err
}

func checkAPIPath(ctx context.Context, tx pgx.Tx, route contract.Route, excludeID string) error {
	rows, err := tx.Query(ctx, `SELECT path FROM management.apis
WHERE method=$1 AND id IS DISTINCT FROM nullif($2,'')::uuid
UNION
SELECT public_definition->>'path' FROM management.release_api_catalog
WHERE version_id=(SELECT version_id FROM gateway.active)
  AND public_definition->>'method'=$1 AND api_id IS DISTINCT FROM nullif($2,'')::uuid`, route.Method, excludeID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		existing := contract.Route{Method: route.Method}
		if err := rows.Scan(&existing.Path); err != nil {
			return err
		}
		if contract.Overlaps(existing, route) {
			return apiPathConflict
		}
	}
	return rows.Err()
}

func routeAtVersion(route contract.Route, version string) (contract.Route, error) {
	path, err := contract.BuildBusinessAPIPath(version, route.Path)
	if err != nil {
		return route, bundleInputError("Enter an API business path without a leading slash or version prefix")
	}
	route.Path = path
	return route, nil
}

func (s *service) persistBusinessAPIDraft(ctx context.Context, route contract.Route, id, key, expectedRevision string, generation int64) (api, error) {
	version := initialAPIMajor
	if id != "" {
		if err := s.requireResource(ctx, "apis:write", "api", id); err != nil {
			return api{}, err
		}
		var currentPath string
		if err := s.DB.QueryRow(ctx, "SELECT path FROM management.apis WHERE id=$1", id).Scan(&currentPath); err != nil {
			return api{}, err
		}
		var err error
		version, _, err = contract.ParseBusinessAPIPath(currentPath)
		if err != nil {
			return api{}, err
		}
	}
	canonical, err := routeAtVersion(route, version)
	if err != nil {
		return api{}, err
	}
	return s.persistAPIDraft(ctx, canonical, id, key, expectedRevision, generation)
}

func (s *service) persistAPIDraft(ctx context.Context, route contract.Route, id, key, expectedRevision string, generation int64) (api, error) {
	return s.persistAPIDraftWithSource(ctx, route, id, key, expectedRevision, generation, nil)
}

func (s *service) persistAPIDraftWithSource(ctx context.Context, route contract.Route, id, key, expectedRevision string, generation int64, source *apiCopySelection) (api, error) {
	var out api
	if id != "" {
		if err := s.requireResource(ctx, "apis:write", "api", id); err != nil {
			return out, err
		}
	}
	if err := s.requireResource(ctx, "apis:write", "api_group", route.GroupID); err != nil {
		return out, err
	}
	if err := s.requireResource(ctx, "apis:write", "service", route.ServiceID); err != nil {
		return out, err
	}
	route.Name = strings.TrimSpace(route.Name)
	route.Description = strings.TrimSpace(route.Description)
	if key != "" && !contract.ResourceKey(key) {
		return out, bundleInputError("Invalid stable API key")
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	releaseID, err := lockAPIPaths(ctx, tx)
	if err != nil {
		return out, err
	}
	if source != nil {
		if err := validateAPICopy(ctx, tx, releaseID, &route, *source); err != nil {
			return out, err
		}
	}
	if err := validateWorkingDraft(route); err != nil {
		var metadata metadataFieldError
		if errors.As(err, &metadata) {
			return out, err
		}
		return out, bundleInputError(err.Error())
	}
	if id != "" {
		if err := requireLockedResource(ctx, tx, "apis:write", "api", id); err != nil {
			return out, err
		}
	}
	if err := requireLockedResource(ctx, tx, "apis:write", "api_group", route.GroupID); err != nil {
		return out, err
	}
	if err := requireLockedResource(ctx, tx, "apis:write", "service", route.ServiceID); err != nil {
		return out, err
	}
	route, err = schemaRouteWith(ctx, tx, route)
	if err != nil {
		var denied *pgconn.PgError
		if source != nil && errors.As(err, &denied) && denied.Code == "42501" {
			return out, apiCopyProblem{http.StatusForbidden, "API_COPY_SCHEMA_UNAVAILABLE", "You cannot use one or more shared Schemas in this draft"}
		}
		return out, err
	}
	if source != nil && slices.ContainsFunc(route.SchemaCatalog, func(revision contract.SchemaRevision) bool {
		return copySchemaHasValues(revision.Definition)
	}) {
		return out, apiCopyProblem{http.StatusBadRequest, "API_COPY_SCHEMA_REVIEW_REQUIRED", "Replace shared Schema references that contain defaults, enumerations or descriptions"}
	}
	out, err = s.persistAPIDraftTx(ctx, tx, route, id, key, expectedRevision, generation)
	if err != nil {
		if source != nil && errors.Is(err, apiPathConflict) {
			return out, apiCopyProblem{http.StatusConflict, "API_COPY_PATH_CONFLICT", err.Error()}
		}
		return out, err
	}
	return out, tx.Commit(ctx)
}

func (s *service) persistAPIDraftTx(ctx context.Context, tx pgx.Tx, route contract.Route, id, key, expectedRevision string, generation int64) (api, error) {
	var out api
	version, _, err := contract.ParseBusinessAPIPath(route.Path)
	if err != nil {
		return out, bundleInputError(err.Error())
	}
	if err := validateGroupService(ctx, tx, route.GroupID, route.ServiceID); err != nil {
		return out, err
	}
	if err := checkAPIPath(ctx, tx, route, id); err != nil {
		return out, err
	}
	out.Route, out.Key = storageRoute(route), key
	draft, err := draftDefinition(out.Route)
	if err != nil {
		return out, err
	}
	action := "api.created"
	if id == "" {
		if version != initialAPIMajor {
			return out, bundleInputError("An API draft must start at v1")
		}
		out.Enabled = true
		out.PublicationStatus = contract.APIDraft
		err = tx.QueryRow(ctx, `INSERT INTO management.apis(group_id,service_id,name,description,method,path,draft_definition,key)
VALUES ($1,$2,$3,$4,$5,$6,$7,coalesce(nullif($8,''),'api-' || replace(gen_random_uuid()::text,'-',''))) RETURNING id::text,key,draft_generation`,
			route.GroupID, route.ServiceID, route.Name, route.Description, route.Method, route.Path, draft, key).Scan(&out.ID, &out.Key, &out.Generation)
	} else {
		action = "api.updated"
		var currentDraft []byte
		var retired bool
		err = tx.QueryRow(ctx, `SELECT key,management.api_definition(a),enabled,draft_generation,consumer_retired_at IS NOT NULL
FROM management.apis a WHERE id=$1 FOR UPDATE`, id).
			Scan(&out.Key, &currentDraft, &out.Enabled, &out.Generation, &retired)
		if err != nil {
			return out, err
		}
		if retired {
			return out, releaseFault{"A retired API cannot be edited"}
		}
		if generation != out.Generation {
			return out, releaseFault{"API draft changed; reload before saving"}
		}
		if key != "" && key != out.Key {
			return out, releaseFault{"Stable API key cannot be changed"}
		}
		if expectedRevision != "" {
			var current contract.Route
			if err := json.Unmarshal(currentDraft, &current); err != nil {
				return out, err
			}
			currentRevision, err := draftRevision(current)
			if err != nil {
				return out, err
			}
			if currentRevision != expectedRevision {
				return out, releaseFault{"API draft changed; review the current draft again"}
			}
		}
		var oldRoute contract.Route
		if err := json.Unmarshal(currentDraft, &oldRoute); err != nil {
			return out, err
		}
		currentVersion, _, parseErr := contract.ParseBusinessAPIPath(oldRoute.Path)
		if parseErr != nil {
			return out, parseErr
		}
		if version != currentVersion {
			return out, bundleInputError("An API draft cannot change its assigned public version")
		}
		if oldRoute.GroupID != route.GroupID {
			if err := requireLockedResource(ctx, tx, "apis:write", "api_group", oldRoute.GroupID); err != nil {
				return out, err
			}
		}
		err = tx.QueryRow(ctx, `UPDATE management.apis SET group_id=$2,service_id=$3,name=$4,description=$5,method=$6,path=$7,draft_definition=$8
WHERE id=$1 RETURNING draft_generation`, id, route.GroupID, route.ServiceID,
			route.Name, route.Description, route.Method, route.Path, draft).Scan(&out.Generation)
		out.ID = id
	}
	if err != nil {
		return out, err
	}
	if err := tx.QueryRow(ctx, `SELECT g.name,g.key,p.id::text,p.name,u.name FROM management.api_groups g
JOIN management.products p ON p.id=g.product_id JOIN management.services u ON u.id=$2 WHERE g.id=$1`,
		route.GroupID, route.ServiceID).Scan(&out.Group, &out.GroupKey, &out.ProductID, &out.Product, &out.Service); err != nil {
		return out, err
	}
	out.Revision, err = draftRevision(out.Route)
	if err != nil {
		return out, err
	}
	if id == "" {
		if err := s.grantCreatedAPI(ctx, tx, out.ID, route.GroupID, route.ServiceID); err != nil {
			return out, err
		}
	} else if err := readAPIPublication(ctx, tx, &out, false); err != nil {
		return out, err
	}
	if err := audit(ctx, tx, action, out.ID); err != nil {
		return out, err
	}
	return out, nil
}

// Working drafts are structurally bounded but need not be executable.
func validateWorkingDraft(route contract.Route) error {
	if route.ConsumerVersion != nil {
		return errors.New("API versions are assigned during publication; use the lifecycle action to change state")
	}
	if _, _, err := contract.ParseBusinessAPIPath(route.Path); err != nil {
		return err
	}
	if !contract.ValidProcessingMode(route.RequestMode) || !contract.ValidProcessingMode(route.ResponseMode) {
		return errors.New("Select both request and response processing modes")
	}
	if !platform.IsUUID(route.GroupID) || !platform.IsUUID(route.ServiceID) {
		return errors.New("Select an API group and service")
	}
	if err := contract.ValidateDisplayMetadata(route.Name, route.Description, contract.ResourceDescriptionLimit, false); err != nil {
		return err
	}
	if len(route.Path) > 2048 || len(route.ServicePath) > 2048 {
		return errors.New("API draft metadata exceeds its size limit")
	}
	raw, err := json.Marshal(route)
	if err != nil || len(raw) > 1<<20 {
		return errors.New("API draft exceeds its size limit")
	}
	return nil
}

func (s *service) apiDraft(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" {
		return
	}
	item, err := s.readAPIDraft(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	platform.JSON(w, http.StatusOK, item)
}

func (s *service) readAPIDraft(ctx context.Context, id string) (api, error) {
	var item api
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return item, err
	}
	defer tx.Rollback(ctx)
	if err := requireResourceWith(ctx, tx.QueryRow, "apis:read", "api", id); err != nil {
		return item, err
	}
	rows, err := tx.Query(ctx, draftRows+" WHERE a.id=$1", id)
	if err != nil {
		return item, err
	}
	drafts, err := collectDrafts(rows)
	if err != nil {
		return item, err
	}
	if len(drafts) != 1 {
		return item, pgx.ErrNoRows
	}
	item = drafts[0]
	if err := readAPIPublication(ctx, tx, &item, true); err != nil {
		return item, err
	}
	item.TestEvidence, err = readTestEvidence(ctx, tx, id, "")
	if err != nil {
		return item, err
	}
	item.Route.SchemaCatalog, err = loadSchemaCatalog(ctx, tx, item.Route)
	if err == nil {
		err = validateDraft(item.Route)
	} else {
		var invalid bundleInputError
		if !errors.As(err, &invalid) {
			return item, err
		}
	}
	if err != nil {
		item.ValidationError = err.Error()
	}
	return item, tx.Commit(ctx)
}

func readAPIPublication(ctx context.Context, db store.DBTX, item *api, includeLabels bool) error {
	apiID, ok := platform.ParseUUID(item.ID)
	if !ok {
		return errors.New("Invalid API ID")
	}
	publication, err := store.New(db).GetAPIPublication(ctx, apiID)
	if err != nil {
		return err
	}
	item.Published, item.PublicationStatus = publication.Published, contract.APIPublicationStatus(publication.PublicationStatus)
	if err := json.Unmarshal(publication.ConsumerVersion, &item.PublishedVersion); err != nil {
		return err
	}
	if !item.PublicationStatus.Valid() {
		return errors.New("Invalid API publication status")
	}
	if includeLabels {
		item.PublishedProductID, item.PublishedProduct = publication.PublishedProductID, publication.PublishedProductName
		item.PublishedGroupID, item.PublishedGroup = publication.PublishedGroupID, publication.PublishedGroupName
	}
	return nil
}
