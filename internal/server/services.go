package server

import (
	"context"
	"encoding/base64"
	"net/http"

	"slices"

	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type serviceView struct {
	OwnerProductID   string   `json:"owner_product_id"`
	OwnerProduct     string   `json:"owner_product"`
	SharedProductIDs []string `json:"shared_product_ids"`
	DraftGeneration  int64    `json:"draft_generation"`
	PendingChanges   bool     `json:"pending_changes"`
	CanApply         bool     `json:"can_apply"`
	Name             string   `json:"name"`
	Description      string   `json:"description"`
	contract.Service
	Deployment          *serviceDeploymentView `json:"deployment,omitempty"`
	Enabled             bool                   `json:"enabled"`
	Published           bool                   `json:"published"`
	PublishedConfig     *contract.Service      `json:"published_config"`
	ReferencedAPIs      serviceReferences      `json:"referenced_apis"`
	ActiveCredentialID  string                 `json:"active_credential_id,omitempty"`
	HasActiveCredential bool                   `json:"has_active_credential"`
	PendingCredentialID string                 `json:"pending_credential_id,omitempty"`
}

type serviceReferenceStatus string

const (
	serviceReferencePublished     serviceReferenceStatus = "published"
	serviceReferenceUnpublished   serviceReferenceStatus = "unpublished"
	serviceReferencePendingAttach serviceReferenceStatus = "pending_attach"
	serviceReferencePendingSwitch serviceReferenceStatus = "pending_switch"
)

func (status serviceReferenceStatus) publishedHere() bool {
	return status == serviceReferencePublished || status == serviceReferencePendingSwitch
}

type serviceReference struct {
	ID          string                 `json:"id"`
	Name        string                 `json:"name"`
	Method      string                 `json:"method"`
	Path        string                 `json:"path"`
	ServicePath string                 `json:"service_path"`
	Status      serviceReferenceStatus `json:"status"`
}

type serviceReferences []serviceReference

type serviceRegistration struct {
	ID         string            `json:"id"`
	Identifier string            `json:"identifier"`
	Credential *issuedServiceKey `json:"credential,omitempty"`
}

func (s *service) services(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	items, err := readServices(ctx, tx, "")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		s.fail(w, r, err)
		return
	}
	items, err = filterResourceRows(ctx, s, "services:read", "service", items, func(item serviceView) string { return item.ID })
	if err == nil {
		err = s.decorateServiceAccess(ctx, items)
	}
	if err == nil {
		err = s.attachServiceDeployments(ctx, items)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	platform.JSON(w, 200, items)
}

func (s *service) decorateServiceAccess(ctx context.Context, items []serviceView) error {
	if actor(ctx).Role == "admin" {
		for i := range items {
			items[i].CanApply = true
		}
		return nil
	}
	visibleProducts := map[string]bool{}
	var err error
	if hasManagementScopes(ctx, "products:read") {
		visibleProducts, err = s.allowedResourceIDs(ctx, "products:read", "product")
		if err != nil {
			return err
		}
	}
	for i := range items {
		if !visibleProducts[items[i].OwnerProductID] {
			items[i].OwnerProduct = ""
		}
		items[i].SharedProductIDs = slices.DeleteFunc(items[i].SharedProductIDs, func(id string) bool {
			return !visibleProducts[id]
		})
	}
	var readableAPIs, applicableAPIs, applicableServices map[string]bool
	if hasManagementScopes(ctx, "apis:read") {
		readableAPIs, err = s.allowedResourceIDs(ctx, "apis:read", "api")
		if err != nil {
			return err
		}
	}
	if hasManagementScopes(ctx, "services:apply") {
		applicableServices, err = s.allowedResourceIDs(ctx, "services:apply", "service")
		if err != nil {
			return err
		}
		if len(applicableServices) > 0 && len(readableAPIs) > 0 {
			applicableAPIs, err = s.allowedResourceIDs(ctx, "services:apply", "api")
			if err != nil {
				return err
			}
		}
	}
	for i := range items {
		items[i].CanApply = applicableServices[items[i].ID]
		refs := items[i].ReferencedAPIs
		items[i].ReferencedAPIs = refs[:0]
		for _, ref := range refs {
			if ref.Status.publishedHere() && (!readableAPIs[ref.ID] || !applicableAPIs[ref.ID]) {
				items[i].CanApply = false
			}
			if readableAPIs[ref.ID] {
				items[i].ReferencedAPIs = append(items[i].ReferencedAPIs, ref)
			}
		}
	}
	return nil
}

func (s *service) getService(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" {
		return
	}
	out, err := s.readService(r.Context(), id)
	s.writeBundleResult(w, r, out, http.StatusOK, err)
}

func (s *service) readService(ctx context.Context, id string) (serviceView, error) {
	var out serviceView
	if err := s.requireResource(ctx, "services:read", "service", id); err != nil {
		return out, err
	}
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	items, err := readServices(ctx, tx, id)
	if err != nil {
		return out, err
	}
	if len(items) == 0 {
		return out, pgx.ErrNoRows
	}
	if err = tx.Commit(ctx); err != nil {
		return out, err
	}
	err = s.decorateServiceAccess(ctx, items)
	if err == nil {
		err = s.attachServiceDeployments(ctx, items)
	}
	return items[0], err
}

func (s *service) attachServiceDeployments(ctx context.Context, items []serviceView) error {
	ids := make([]string, 0, len(items))
	for _, item := range items {
		if item.Published {
			ids = append(ids, item.ID)
		}
	}
	deployments, err := s.readServiceDeployments(ctx, ids)
	if err != nil {
		return err
	}
	for i := range items {
		if deployment, ok := deployments[items[i].ID]; ok {
			items[i].Deployment = &deployment
		}
	}
	return nil
}

func readServices(ctx context.Context, tx pgx.Tx, id string) ([]serviceView, error) {
	var releaseID int64
	if err := tx.QueryRow(ctx, "SELECT coalesce(version_id,0) FROM gateway.active").Scan(&releaseID); err != nil {
		return nil, err
	}
	snapshot, err := loadRelease(ctx, tx, releaseID)
	if err != nil {
		return nil, err
	}
	refs, err := readServiceReferences(ctx, tx, snapshot.Routes)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT u.draft, u.name, u.description, u.enabled, u.draft_generation,
  u.draft IS DISTINCT FROM (SELECT definition FROM management.service_revisions WHERE id=u.published_revision_id),
  coalesce((SELECT k.id::text FROM management.service_credentials k WHERE k.service_id=u.id AND k.state='active'),''),
  coalesce((SELECT k.id::text FROM management.service_credentials k WHERE k.service_id=u.id AND k.state='pending'),''),
  coalesce((SELECT r.definition || jsonb_build_object('revision',r.id::text) FROM management.service_revisions r WHERE r.id=u.published_revision_id),'null'::jsonb)
 , p.id::text, p.name,
 ARRAY(SELECT r.product_id::text FROM management.product_service_references r WHERE r.service_id=u.id ORDER BY r.product_id)
FROM management.services u JOIN management.products p ON p.id=u.owner_product_id WHERE nullif($1,'')::uuid IS NULL OR u.id=nullif($1,'')::uuid ORDER BY u.name`, id)
	if err != nil {
		return nil, err
	}
	items := make([]serviceView, 0)
	return pgx.AppendRows(items, rows, func(row pgx.CollectableRow) (serviceView, error) {
		var item serviceView
		err := row.Scan(&item.Service, &item.Name, &item.Description, &item.Enabled, &item.DraftGeneration, &item.PendingChanges, &item.ActiveCredentialID, &item.PendingCredentialID, &item.PublishedConfig, &item.OwnerProductID, &item.OwnerProduct, &item.SharedProductIDs)
		item.HasActiveCredential = item.ActiveCredentialID != ""
		item.Published = item.PublishedConfig != nil
		item.ReferencedAPIs = refs[item.ID]
		if item.ReferencedAPIs == nil {
			item.ReferencedAPIs = serviceReferences{}
		}
		return item, err
	})
}

func readServiceReferences(ctx context.Context, tx pgx.Tx, published []contract.Route) (map[string]serviceReferences, error) {
	rows, err := tx.Query(ctx, `SELECT service_id::text,id::text,name,method,path,
  coalesce(draft_definition->>'service_path','') FROM management.apis`)
	if err != nil {
		return nil, err
	}
	publishedByID := make(map[string]contract.Route, len(published))
	for _, route := range published {
		publishedByID[route.ID] = route
	}
	refs := make(map[string]serviceReferences)
	addPublished := func(route contract.Route, status serviceReferenceStatus) {
		refs[route.ServiceID] = append(refs[route.ServiceID], serviceReference{
			ID: route.ID, Name: route.Name, Method: route.Method, Path: route.Path,
			ServicePath: route.ServicePath, Status: status,
		})
	}
	defer rows.Close()
	for rows.Next() {
		var serviceID string
		var draft serviceReference
		if err := rows.Scan(&serviceID, &draft.ID, &draft.Name, &draft.Method, &draft.Path, &draft.ServicePath); err != nil {
			return nil, err
		}
		live, hasPublished := publishedByID[draft.ID]
		delete(publishedByID, draft.ID)
		switch {
		case !hasPublished:
			draft.Status = serviceReferenceUnpublished
		case live.ServiceID == serviceID:
			addPublished(live, serviceReferencePublished)
			continue
		default:
			addPublished(live, serviceReferencePendingSwitch)
			draft.Status = serviceReferencePendingAttach
		}
		refs[serviceID] = append(refs[serviceID], draft)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, route := range publishedByID {
		addPublished(route, serviceReferencePublished)
	}
	for _, references := range refs {
		slices.SortFunc(references, func(a, b serviceReference) int {
			if order := strings.Compare(a.Name, b.Name); order != 0 {
				return order
			}
			return strings.Compare(a.ID, b.ID)
		})
	}
	return refs, nil
}

func (s *service) updateService(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	var input serviceInput
	if id == "" || !decode(w, r, &input) {
		return
	}
	out, err := s.saveServiceConfiguration(r.Context(), id, input)
	s.writeBundleResult(w, r, out, http.StatusOK, err)
}

func (s *service) saveServiceConfiguration(ctx context.Context, id string, input serviceInput) (contract.Service, error) {
	if input.OwnerProductID != "" {
		return contract.Service{}, bundleInputError("Service ownership is set at registration")
	}
	in := input.spec()
	in.ID = id
	name, description, err := input.metadata()
	if err != nil {
		return in, err
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return in, err
	}
	defer tx.Rollback(ctx)
	if err = requireResourceWith(ctx, tx.QueryRow, "services:write", "service", id); err != nil {
		return in, err
	}
	var generation int64
	var previousName, previousDescription string
	if err = tx.QueryRow(ctx, "SELECT identifier,draft_generation,name,description FROM management.services WHERE id=$1 FOR UPDATE", id).
		Scan(&in.Identifier, &generation, &previousName, &previousDescription); err != nil {
		return in, err
	}
	if input.Generation != generation {
		return in, releaseFault{"The service configuration changed; reload before editing"}
	}
	if identifier := strings.TrimSpace(input.Identifier); identifier != "" && identifier != in.Identifier {
		return in, releaseFault{"Service identifiers are immutable"}
	}
	if err = in.Validate(); err != nil {
		return in, bundleInputError(err.Error())
	}
	var nextGeneration int64
	if err = tx.QueryRow(ctx, "UPDATE management.services SET name=$2,description=$3,draft=$4 WHERE id=$1 RETURNING draft_generation",
		id, name, description, in).Scan(&nextGeneration); err != nil {
		return in, err
	}
	if name != previousName || description != previousDescription {
		if err = audit(ctx, tx, "service.metadata_updated", id); err != nil {
			return in, err
		}
	}
	if nextGeneration != generation {
		if err = audit(ctx, tx, "service.configuration_updated", id); err != nil {
			return in, err
		}
	}
	return in, tx.Commit(ctx)
}

func (s *service) enableService(w http.ResponseWriter, r *http.Request) {
	s.enable(w, r, "UPDATE management.services SET enabled=$2 WHERE id=$1", "service")
}

type serviceInput struct {
	OwnerProductID     string                         `json:"owner_product_id,omitempty"`
	Generation         int64                          `json:"generation,omitempty"`
	Authentication     contract.ServiceAuthentication `json:"authentication"`
	CallerIdentity     contract.CallerIdentity        `json:"caller_identity"`
	ClientTLS          *contract.ClientTLS            `json:"client_tls,omitempty"`
	Governance         *contract.GovernanceLimits     `json:"governance,omitempty"`
	Identifier         string                         `json:"identifier,omitempty"`
	Name               string                         `json:"name"`
	Scheme             string                         `json:"scheme" jsonschema:"Shared node protocol, http or https"`
	Nodes              []contract.ServiceNode         `json:"nodes" jsonschema:"1 to 32 unique host and port pairs, with at least one primary"`
	Balance            string                         `json:"balance" jsonschema:"weighted_round_robin or least_connections"`
	HealthIntervalMS   int                            `json:"health_interval_ms" jsonschema:"Probe interval, 1000 to 300000 ms"`
	HealthTimeoutMS    int                            `json:"health_timeout_ms" jsonschema:"Probe timeout, 100 to 10000 ms and no longer than the interval"`
	UnhealthyThreshold int                            `json:"unhealthy_threshold" jsonschema:"Consecutive failures before ejection, 1 to 100"`
	HealthyThreshold   int                            `json:"healthy_threshold" jsonschema:"Consecutive successful probes before recovery, 1 to 100"`
	Description        string                         `json:"description"`
	AllowCIDRs         []string                       `json:"allow_cidrs"`
	HealthPath         string                         `json:"health_path"`
	BreakerFailures    int                            `json:"breaker_failures"`
	BreakerCooldownMS  int                            `json:"breaker_cooldown_ms"`
}

func (in serviceInput) metadata() (string, string, error) {
	name, description := strings.TrimSpace(in.Name), strings.TrimSpace(in.Description)
	if name == "" || len(name) > 120 || len(description) > 4000 {
		return "", "", bundleInputError("Enter a service name up to 120 bytes and description up to 4,000 bytes")
	}
	return name, description, nil
}

func (in serviceInput) spec() contract.Service {
	cidrs := in.AllowCIDRs
	if cidrs == nil {
		cidrs = []string{}
	}
	governance := in.Governance
	if governance != nil && *governance == (contract.GovernanceLimits{}) {
		governance = nil
	}
	return contract.Service{
		Authentication: in.Authentication, CallerIdentity: in.CallerIdentity, ClientTLS: in.ClientTLS, Governance: governance,
		Scheme:             in.Scheme,
		Nodes:              in.Nodes,
		Balance:            in.Balance,
		HealthIntervalMS:   in.HealthIntervalMS,
		HealthTimeoutMS:    in.HealthTimeoutMS,
		UnhealthyThreshold: in.UnhealthyThreshold,
		HealthyThreshold:   in.HealthyThreshold,
		AllowCIDRs:         cidrs, HealthPath: strings.TrimSpace(in.HealthPath),
		BreakerFailures: in.BreakerFailures, BreakerCooldownMS: in.BreakerCooldownMS,
	}
}

type issuedServiceKey struct {
	ID     string `json:"id"`
	Secret string `json:"secret"`
}

func (s *service) createService(w http.ResponseWriter, r *http.Request) {
	var input serviceInput
	if !decode(w, r, &input) {
		return
	}
	in := input.spec()
	if !platform.IsUUID(input.OwnerProductID) {
		platform.Problem(w, http.StatusBadRequest, "Select the product that owns this service")
		return
	}
	if input.Generation != 0 {
		platform.Problem(w, http.StatusBadRequest, "New service generation must be zero")
		return
	}
	name, description, err := input.metadata()
	if err != nil {
		platform.Problem(w, http.StatusBadRequest, err.Error())
		return
	}
	if in.CallerIdentity.Type == "signed_jwt" && actor(r.Context()).Role != "admin" && !hasManagementScopes(r.Context(), "credentials:rotate") {
		platform.Problem(w, http.StatusForbidden, "Creating caller signing credentials requires credentials:rotate")
		return
	}
	in.ID = platform.UUID()
	in.Identifier = strings.TrimSpace(input.Identifier)
	if in.Identifier == "" {
		in.Identifier = "service-" + in.ID
	}
	if err := in.Validate(); err != nil {
		platform.Problem(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx := r.Context()
	var credential *issuedServiceKey
	if !s.change(w, r, func(tx pgx.Tx) error {
		if err := requireLockedResource(ctx, tx, "products:write", "product", input.OwnerProductID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO management.services(id,name,identifier,description,draft,owner_product_id) VALUES($1,$2,$3,$4,$5,$6)",
			in.ID, name, in.Identifier, description, in, input.OwnerProductID); err != nil {
			return err
		}
		if err := audit(ctx, tx, "service.created", in.ID); err != nil {
			return err
		}
		if in.CallerIdentity.Type == "signed_jwt" {
			value, err := s.stageServiceKey(ctx, tx, in.ID)
			credential = &value
			return err
		}
		return nil
	}) {
		return
	}
	platform.JSON(w, http.StatusCreated, serviceRegistration{in.ID, in.Identifier, credential})
}

func loadServiceDraft(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, id string, lock bool) (contract.Service, error) {
	var service contract.Service
	query := "SELECT draft FROM management.services WHERE id=$1"
	if lock {
		query += " FOR UPDATE"
	}
	err := q.QueryRow(ctx, query, id).Scan(&service)
	return service, err
}

type serviceHistoryRecord struct {
	ActorName string           `json:"actor_name,omitempty"`
	ID        int64            `json:"id"`
	CreatedAt time.Time        `json:"created_at"`
	Note      string           `json:"note"`
	Current   bool             `json:"current"`
	Config    contract.Service `json:"config"`
}

func (s *service) serviceHistory(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" {
		return
	}
	out, err := s.readServiceHistory(r.Context(), id)
	s.writeBundleResult(w, r, out, http.StatusOK, err)
}

func (s *service) readServiceHistory(ctx context.Context, id string) ([]serviceHistoryRecord, error) {
	if err := s.requireResource(ctx, "services:read", "service", id); err != nil {
		return nil, err
	}
	rows, err := s.DB.Query(ctx, `SELECT
 CASE WHEN $2::boolean OR (v.actor=$3 AND v.actor_type=$4) THEN v.actor_name ELSE '' END,
 v.id,v.created_at,v.note,
 a.release_id=max(a.release_id) OVER (),r.definition
 FROM management.service_applications a JOIN gateway.versions v ON v.id=a.release_id
 JOIN management.service_revisions r ON r.id=a.config_id
 WHERE a.service_id=$1 ORDER BY v.id DESC LIMIT 100`, id, actor(ctx).Role == "admin", actor(ctx).ID, managementAccess(ctx).ActorType())
	if err != nil {
		return nil, err
	}
	return pgx.AppendRows([]serviceHistoryRecord{}, rows, pgx.RowToStructByPos[serviceHistoryRecord])
}

func (s *service) createServiceCredential(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" || !decode(w, r, &struct{}{}) {
		return
	}
	ctx := r.Context()
	var key issuedServiceKey
	if s.change(w, r, func(tx pgx.Tx) error {
		if _, err := loadServiceDraft(ctx, tx, id, true); err != nil {
			return err
		}
		var err error
		key, err = s.stageServiceKey(ctx, tx, id)
		return err
	}) {
		platform.JSON(w, 201, key)
	}
}

func (s *service) stageServiceKey(ctx context.Context, tx pgx.Tx, id string) (issuedServiceKey, error) {
	keyID := platform.UUID()
	key := platform.GenerateServiceKey()
	defer clear(key)
	ciphertext, err := platform.SealServiceKey(s.masterKey, id, keyID, key)
	if err != nil {
		return issuedServiceKey{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO management.service_credentials(id,service_id,ciphertext,state)
VALUES($1,$2,$3,'pending')`, keyID, id, ciphertext); err != nil {
		return issuedServiceKey{}, err
	}
	if err := audit(ctx, tx, "service.credential_staged", id+"/"+keyID); err != nil {
		return issuedServiceKey{}, err
	}
	return issuedServiceKey{keyID, base64.RawURLEncoding.EncodeToString(key)}, nil
}

func (s *service) activateServiceCredential(w http.ResponseWriter, r *http.Request) {
	s.changeServiceCredential(w, r, true)
}

func (s *service) discardServiceCredential(w http.ResponseWriter, r *http.Request) {
	s.changeServiceCredential(w, r, false)
}

func (s *service) changeServiceCredential(w http.ResponseWriter, r *http.Request, activate bool) {
	id := entityID(w, r)
	if id == "" {
		return
	}
	keyID := chi.URLParam(r, "credentialID")
	if !platform.IsUUID(keyID) {
		platform.Problem(w, 404, "Record not found")
		return
	}
	if !decode(w, r, &struct{}{}) {
		return
	}
	state, action := "revoked", "service.credential_discarded"
	if activate {
		state, action = "active", "service.credential_activated"
	}
	ctx := r.Context()
	if s.change(w, r, func(tx pgx.Tx) error {
		if _, err := loadServiceDraft(ctx, tx, id, true); err != nil {
			return err
		}
		var currentState string
		if err := tx.QueryRow(ctx, "SELECT state FROM management.service_credentials WHERE service_id=$1 AND id=$2", id, keyID).
			Scan(&currentState); err != nil {
			return err
		}
		if currentState == state {
			return nil
		}
		if currentState != "pending" {
			return releaseFault{"Only a staged signing key can be activated or discarded"}
		}
		if activate {
			if _, err := tx.Exec(ctx, "UPDATE management.service_credentials SET state='revoked' WHERE service_id=$1 AND state='active'", id); err != nil {
				return err
			}
		}
		if err := changed(tx.Exec(ctx, "UPDATE management.service_credentials SET state=$3 WHERE service_id=$1 AND id=$2 AND state='pending'", id, keyID, state)); err != nil {
			return err
		}
		return audit(ctx, tx, action, id+"/"+keyID)
	}) {
		w.WriteHeader(204)
	}
}
