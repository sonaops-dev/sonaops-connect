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

type upstreamView struct {
	DraftGeneration int64  `json:"draft_generation"`
	PendingChanges  bool   `json:"pending_changes"`
	CanApply        bool   `json:"can_apply"`
	Name            string `json:"name"`
	Description     string `json:"description"`
	contract.Upstream
	Deployment          *upstreamDeploymentView `json:"deployment,omitempty"`
	Enabled             bool                    `json:"enabled"`
	Published           bool                    `json:"published"`
	PublishedConfig     *contract.Upstream      `json:"published_config"`
	ReferencedAPIs      upstreamReferences      `json:"referenced_apis"`
	ActiveCredentialID  string                  `json:"active_credential_id,omitempty"`
	HasActiveCredential bool                    `json:"has_active_credential"`
	PendingCredentialID string                  `json:"pending_credential_id,omitempty"`
}

type upstreamReferenceStatus string

const (
	upstreamReferencePublished     upstreamReferenceStatus = "published"
	upstreamReferenceUnpublished   upstreamReferenceStatus = "unpublished"
	upstreamReferencePendingAttach upstreamReferenceStatus = "pending_attach"
	upstreamReferencePendingSwitch upstreamReferenceStatus = "pending_switch"
)

func (status upstreamReferenceStatus) publishedHere() bool {
	return status == upstreamReferencePublished || status == upstreamReferencePendingSwitch
}

type upstreamReference struct {
	ID           string                  `json:"id"`
	Name         string                  `json:"name"`
	Method       string                  `json:"method"`
	Path         string                  `json:"path"`
	UpstreamPath string                  `json:"upstream_path"`
	Status       upstreamReferenceStatus `json:"status"`
}

type upstreamReferences []upstreamReference

type upstreamRegistration struct {
	ID         string             `json:"id"`
	Identifier string             `json:"identifier"`
	Credential *issuedUpstreamKey `json:"credential,omitempty"`
}

func (s *service) upstreams(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	items, err := readUpstreams(ctx, tx, "")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		s.fail(w, r, err)
		return
	}
	items, err = filterResourceRows(ctx, s, "upstreams:read", "upstream", items)
	if err == nil {
		err = s.decorateUpstreamAccess(ctx, items)
	}
	if err == nil {
		err = s.attachUpstreamDeployments(ctx, items)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	platform.JSON(w, 200, items)
}

func (s *service) decorateUpstreamAccess(ctx context.Context, items []upstreamView) error {
	if actor(ctx).Role == "admin" {
		for i := range items {
			items[i].CanApply = true
		}
		return nil
	}
	var readableAPIs, applicableAPIs, applicableUpstreams map[string]bool
	var err error
	if hasManagementScopes(ctx, "apis:read") {
		readableAPIs, err = s.allowedResourceIDs(ctx, "apis:read", "api")
		if err != nil {
			return err
		}
	}
	if hasManagementScopes(ctx, "upstreams:apply") {
		applicableUpstreams, err = s.allowedResourceIDs(ctx, "upstreams:apply", "upstream")
		if err != nil {
			return err
		}
		if len(applicableUpstreams) > 0 && len(readableAPIs) > 0 {
			applicableAPIs, err = s.allowedResourceIDs(ctx, "upstreams:apply", "api")
			if err != nil {
				return err
			}
		}
	}
	for i := range items {
		items[i].CanApply = applicableUpstreams[items[i].ID]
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

func (s *service) getUpstream(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" {
		return
	}
	out, err := s.readUpstream(r.Context(), id)
	s.writeBundleResult(w, r, out, http.StatusOK, err)
}

func (s *service) readUpstream(ctx context.Context, id string) (upstreamView, error) {
	var out upstreamView
	if err := s.requireResource(ctx, "upstreams:read", "upstream", id); err != nil {
		return out, err
	}
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	items, err := readUpstreams(ctx, tx, id)
	if err != nil {
		return out, err
	}
	if len(items) == 0 {
		return out, pgx.ErrNoRows
	}
	if err = tx.Commit(ctx); err != nil {
		return out, err
	}
	err = s.decorateUpstreamAccess(ctx, items)
	if err == nil {
		err = s.attachUpstreamDeployments(ctx, items)
	}
	return items[0], err
}

func (s *service) attachUpstreamDeployments(ctx context.Context, items []upstreamView) error {
	ids := make([]string, 0, len(items))
	for _, item := range items {
		if item.Published {
			ids = append(ids, item.ID)
		}
	}
	deployments, err := s.readUpstreamDeployments(ctx, ids)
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

func readUpstreams(ctx context.Context, tx pgx.Tx, id string) ([]upstreamView, error) {
	var releaseID int64
	if err := tx.QueryRow(ctx, "SELECT coalesce(version_id,0) FROM gateway.active").Scan(&releaseID); err != nil {
		return nil, err
	}
	snapshot, err := loadRelease(ctx, tx, releaseID)
	if err != nil {
		return nil, err
	}
	refs, err := readUpstreamReferences(ctx, tx, snapshot.Routes)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT u.draft, u.name, u.description, u.enabled, u.draft_generation,
  u.draft IS DISTINCT FROM (SELECT definition FROM management.upstream_revisions WHERE id=u.published_revision_id),
  coalesce((SELECT k.id::text FROM management.upstream_credentials k WHERE k.upstream_id=u.id AND k.state='active'),''),
  coalesce((SELECT k.id::text FROM management.upstream_credentials k WHERE k.upstream_id=u.id AND k.state='pending'),''),
  coalesce((SELECT r.definition || jsonb_build_object('revision',r.id::text) FROM management.upstream_revisions r WHERE r.id=u.published_revision_id),'null'::jsonb)
FROM management.upstreams u WHERE nullif($1,'')::uuid IS NULL OR u.id=nullif($1,'')::uuid ORDER BY u.name`, id)
	if err != nil {
		return nil, err
	}
	items := make([]upstreamView, 0)
	return pgx.AppendRows(items, rows, func(row pgx.CollectableRow) (upstreamView, error) {
		var item upstreamView
		err := row.Scan(&item.Upstream, &item.Name, &item.Description, &item.Enabled, &item.DraftGeneration, &item.PendingChanges, &item.ActiveCredentialID, &item.PendingCredentialID, &item.PublishedConfig)
		item.HasActiveCredential = item.ActiveCredentialID != ""
		item.Published = item.PublishedConfig != nil
		item.ReferencedAPIs = refs[item.ID]
		if item.ReferencedAPIs == nil {
			item.ReferencedAPIs = upstreamReferences{}
		}
		return item, err
	})
}

func readUpstreamReferences(ctx context.Context, tx pgx.Tx, published []contract.Route) (map[string]upstreamReferences, error) {
	rows, err := tx.Query(ctx, `SELECT upstream_id::text,id::text,name,method,path,
  coalesce(draft->>'upstream_path','') FROM management.apis`)
	if err != nil {
		return nil, err
	}
	publishedByID := make(map[string]contract.Route, len(published))
	for _, route := range published {
		publishedByID[route.ID] = route
	}
	refs := make(map[string]upstreamReferences)
	addPublished := func(route contract.Route, status upstreamReferenceStatus) {
		refs[route.UpstreamID] = append(refs[route.UpstreamID], upstreamReference{
			ID: route.ID, Name: route.Name, Method: route.Method, Path: route.Path,
			UpstreamPath: route.UpstreamPath, Status: status,
		})
	}
	defer rows.Close()
	for rows.Next() {
		var upstreamID string
		var draft upstreamReference
		if err := rows.Scan(&upstreamID, &draft.ID, &draft.Name, &draft.Method, &draft.Path, &draft.UpstreamPath); err != nil {
			return nil, err
		}
		live, hasPublished := publishedByID[draft.ID]
		delete(publishedByID, draft.ID)
		switch {
		case !hasPublished:
			draft.Status = upstreamReferenceUnpublished
		case live.UpstreamID == upstreamID:
			addPublished(live, upstreamReferencePublished)
			continue
		default:
			addPublished(live, upstreamReferencePendingSwitch)
			draft.Status = upstreamReferencePendingAttach
		}
		refs[upstreamID] = append(refs[upstreamID], draft)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, route := range publishedByID {
		addPublished(route, upstreamReferencePublished)
	}
	for _, references := range refs {
		slices.SortFunc(references, func(a, b upstreamReference) int {
			if order := strings.Compare(a.Name, b.Name); order != 0 {
				return order
			}
			return strings.Compare(a.ID, b.ID)
		})
	}
	return refs, nil
}

func (s *service) updateUpstream(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	var input upstreamInput
	if id == "" || !decode(w, r, &input) {
		return
	}
	out, err := s.saveUpstreamConfiguration(r.Context(), id, input)
	s.writeBundleResult(w, r, out, http.StatusOK, err)
}

func (s *service) saveUpstreamConfiguration(ctx context.Context, id string, input upstreamInput) (contract.Upstream, error) {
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
	if err = requireResourceWith(ctx, tx.QueryRow, "upstreams:write", "upstream", id); err != nil {
		return in, err
	}
	var generation int64
	var previousName, previousDescription string
	if err = tx.QueryRow(ctx, "SELECT identifier,draft_generation,name,description FROM management.upstreams WHERE id=$1 FOR UPDATE", id).
		Scan(&in.Identifier, &generation, &previousName, &previousDescription); err != nil {
		return in, err
	}
	if input.Generation != generation {
		return in, releaseFault{"The upstream configuration changed; reload before editing"}
	}
	if identifier := strings.TrimSpace(input.Identifier); identifier != "" && identifier != in.Identifier {
		return in, releaseFault{"Upstream identifiers are immutable"}
	}
	if err = in.Validate(); err != nil {
		return in, bundleInputError(err.Error())
	}
	var nextGeneration int64
	if err = tx.QueryRow(ctx, "UPDATE management.upstreams SET name=$2,description=$3,draft=$4 WHERE id=$1 RETURNING draft_generation",
		id, name, description, in).Scan(&nextGeneration); err != nil {
		return in, err
	}
	if name != previousName || description != previousDescription {
		if err = audit(ctx, tx, "upstream.metadata_updated", id); err != nil {
			return in, err
		}
	}
	if nextGeneration != generation {
		if err = audit(ctx, tx, "upstream.configuration_updated", id); err != nil {
			return in, err
		}
	}
	return in, tx.Commit(ctx)
}

func (s *service) enableUpstream(w http.ResponseWriter, r *http.Request) {
	s.enable(w, r, "UPDATE management.upstreams SET enabled=$2 WHERE id=$1", "upstream")
}

type upstreamInput struct {
	Generation         int64                           `json:"generation,omitempty"`
	Authentication     contract.UpstreamAuthentication `json:"authentication"`
	CallerIdentity     contract.CallerIdentity         `json:"caller_identity"`
	ClientTLS          *contract.ClientTLS             `json:"client_tls,omitempty"`
	Governance         *contract.GovernanceLimits      `json:"governance,omitempty"`
	Identifier         string                          `json:"identifier,omitempty"`
	Name               string                          `json:"name"`
	Scheme             string                          `json:"scheme" jsonschema:"Shared node protocol, http or https"`
	Nodes              []contract.UpstreamNode         `json:"nodes" jsonschema:"1 to 32 unique host and port pairs, with at least one primary"`
	Balance            string                          `json:"balance" jsonschema:"weighted_round_robin or least_connections"`
	HealthIntervalMS   int                             `json:"health_interval_ms" jsonschema:"Probe interval, 1000 to 300000 ms"`
	HealthTimeoutMS    int                             `json:"health_timeout_ms" jsonschema:"Probe timeout, 100 to 10000 ms and no longer than the interval"`
	UnhealthyThreshold int                             `json:"unhealthy_threshold" jsonschema:"Consecutive failures before ejection, 1 to 100"`
	HealthyThreshold   int                             `json:"healthy_threshold" jsonschema:"Consecutive successful probes before recovery, 1 to 100"`
	Description        string                          `json:"description"`
	AllowCIDRs         []string                        `json:"allow_cidrs"`
	HealthPath         string                          `json:"health_path"`
	BreakerFailures    int                             `json:"breaker_failures"`
	BreakerCooldownMS  int                             `json:"breaker_cooldown_ms"`
}

func (in upstreamInput) metadata() (string, string, error) {
	name, description := strings.TrimSpace(in.Name), strings.TrimSpace(in.Description)
	if name == "" || len(name) > 120 || len(description) > 4000 {
		return "", "", bundleInputError("Enter an upstream name up to 120 bytes and description up to 4,000 bytes")
	}
	return name, description, nil
}

func (in upstreamInput) spec() contract.Upstream {
	cidrs := in.AllowCIDRs
	if cidrs == nil {
		cidrs = []string{}
	}
	governance := in.Governance
	if governance != nil && *governance == (contract.GovernanceLimits{}) {
		governance = nil
	}
	return contract.Upstream{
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

type issuedUpstreamKey struct {
	ID     string `json:"id"`
	Secret string `json:"secret"`
}

func (s *service) createUpstream(w http.ResponseWriter, r *http.Request) {
	var input upstreamInput
	if !decode(w, r, &input) {
		return
	}
	in := input.spec()
	if input.Generation != 0 {
		platform.Problem(w, http.StatusBadRequest, "New upstream generation must be zero")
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
		in.Identifier = "upstream-" + in.ID
	}
	if err := in.Validate(); err != nil {
		platform.Problem(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx := r.Context()
	var credential *issuedUpstreamKey
	if !s.change(w, r, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "INSERT INTO management.upstreams(id,name,identifier,description,draft) VALUES($1,$2,$3,$4,$5)",
			in.ID, name, in.Identifier, description, in); err != nil {
			return err
		}
		if err := audit(ctx, tx, "upstream.created", in.ID); err != nil {
			return err
		}
		if in.CallerIdentity.Type == "signed_jwt" {
			value, err := s.stageUpstreamKey(ctx, tx, in.ID)
			credential = &value
			return err
		}
		return nil
	}) {
		return
	}
	platform.JSON(w, http.StatusCreated, upstreamRegistration{in.ID, in.Identifier, credential})
}

func loadUpstreamDraft(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, id string, lock bool) (contract.Upstream, error) {
	var upstream contract.Upstream
	query := "SELECT draft FROM management.upstreams WHERE id=$1"
	if lock {
		query += " FOR UPDATE"
	}
	err := q.QueryRow(ctx, query, id).Scan(&upstream)
	return upstream, err
}

type upstreamHistoryRecord struct {
	ActorName string            `json:"actor_name,omitempty"`
	ID        int64             `json:"id"`
	CreatedAt time.Time         `json:"created_at"`
	Note      string            `json:"note"`
	Current   bool              `json:"current"`
	Config    contract.Upstream `json:"config"`
}

func (s *service) upstreamHistory(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" {
		return
	}
	out, err := s.readUpstreamHistory(r.Context(), id)
	s.writeBundleResult(w, r, out, http.StatusOK, err)
}

func (s *service) readUpstreamHistory(ctx context.Context, id string) ([]upstreamHistoryRecord, error) {
	if err := s.requireResource(ctx, "upstreams:read", "upstream", id); err != nil {
		return nil, err
	}
	rows, err := s.DB.Query(ctx, `SELECT
 CASE WHEN $2::boolean OR (v.actor=$3 AND v.actor_type=$4) THEN v.actor_name ELSE '' END,
 v.id,v.created_at,v.note,
 a.release_id=max(a.release_id) OVER (),r.definition
 FROM management.upstream_applications a JOIN gateway.versions v ON v.id=a.release_id
 JOIN management.upstream_revisions r ON r.id=a.config_id
 WHERE a.upstream_id=$1 ORDER BY v.id DESC LIMIT 100`, id, actor(ctx).Role == "admin", actor(ctx).ID, managementAccess(ctx).ActorType())
	if err != nil {
		return nil, err
	}
	return pgx.AppendRows([]upstreamHistoryRecord{}, rows, pgx.RowToStructByPos[upstreamHistoryRecord])
}

func (s *service) createUpstreamCredential(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" || !decode(w, r, &struct{}{}) {
		return
	}
	ctx := r.Context()
	var key issuedUpstreamKey
	if s.change(w, r, func(tx pgx.Tx) error {
		if _, err := loadUpstreamDraft(ctx, tx, id, true); err != nil {
			return err
		}
		var err error
		key, err = s.stageUpstreamKey(ctx, tx, id)
		return err
	}) {
		platform.JSON(w, 201, key)
	}
}

func (s *service) stageUpstreamKey(ctx context.Context, tx pgx.Tx, id string) (issuedUpstreamKey, error) {
	keyID := platform.UUID()
	key := platform.GenerateUpstreamKey()
	defer clear(key)
	ciphertext, err := platform.SealUpstreamKey(s.masterKey, id, keyID, key)
	if err != nil {
		return issuedUpstreamKey{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO management.upstream_credentials(id,upstream_id,ciphertext,state)
VALUES($1,$2,$3,'pending')`, keyID, id, ciphertext); err != nil {
		return issuedUpstreamKey{}, err
	}
	if err := audit(ctx, tx, "upstream.credential_staged", id+"/"+keyID); err != nil {
		return issuedUpstreamKey{}, err
	}
	return issuedUpstreamKey{keyID, base64.RawURLEncoding.EncodeToString(key)}, nil
}

func (s *service) activateUpstreamCredential(w http.ResponseWriter, r *http.Request) {
	s.changeUpstreamCredential(w, r, true)
}

func (s *service) discardUpstreamCredential(w http.ResponseWriter, r *http.Request) {
	s.changeUpstreamCredential(w, r, false)
}

func (s *service) changeUpstreamCredential(w http.ResponseWriter, r *http.Request, activate bool) {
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
	state, action := "revoked", "upstream.credential_discarded"
	if activate {
		state, action = "active", "upstream.credential_activated"
	}
	ctx := r.Context()
	if s.change(w, r, func(tx pgx.Tx) error {
		if _, err := loadUpstreamDraft(ctx, tx, id, true); err != nil {
			return err
		}
		var currentState string
		if err := tx.QueryRow(ctx, "SELECT state FROM management.upstream_credentials WHERE upstream_id=$1 AND id=$2", id, keyID).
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
			if _, err := tx.Exec(ctx, "UPDATE management.upstream_credentials SET state='revoked' WHERE upstream_id=$1 AND state='active'", id); err != nil {
				return err
			}
		}
		if err := changed(tx.Exec(ctx, "UPDATE management.upstream_credentials SET state=$3 WHERE upstream_id=$1 AND id=$2 AND state='pending'", id, keyID, state)); err != nil {
			return err
		}
		return audit(ctx, tx, action, id+"/"+keyID)
	}) {
		w.WriteHeader(204)
	}
}
