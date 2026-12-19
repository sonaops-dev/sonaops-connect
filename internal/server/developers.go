package server

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
)

type developer struct {
	GrantGeneration       int64      `json:"grant_generation"`
	ID                    string     `json:"id"`
	Name                  string     `json:"name"`
	Email                 string     `json:"email"`
	Kind                  string     `json:"kind"`
	Contact               string     `json:"contact"`
	Phone                 string     `json:"phone"`
	Note                  string     `json:"note"`
	Enabled               bool       `json:"enabled"`
	AccountEnabled        bool       `json:"account_enabled"`
	MustChangePassword    bool       `json:"must_change_password"`
	TemporaryPasswordEnds *time.Time `json:"temporary_password_expires_at,omitempty"`
	CreatedAt             time.Time  `json:"created_at"`
	APIIDs                []string   `json:"api_ids"`
	ApplicationCount      int64      `json:"application_count"`
}

const developerRows = `SELECT d.grant_generation,d.id::text,d.name,a.email,d.kind,d.contact,d.phone,d.note,d.enabled,a.enabled,
a.must_change_password,a.temporary_password_expires_at,d.created_at,
ARRAY(SELECT p.api_id::text FROM management.developer_api_permissions p WHERE p.developer_id=d.id
 AND ($1::boolean OR EXISTS(SELECT 1 FROM management.resource_permissions r
  WHERE r.actor_type=$2 AND r.actor_key=$3 AND r.resource_kind='api' AND r.resource_id=p.api_id
  AND ((r.scope='apis:read' AND $4::boolean) OR (r.scope='grants:write' AND $5::boolean))))
 ORDER BY p.api_id),
(SELECT count(*) FROM management.applications app WHERE app.developer_id=d.id
 AND ($1::boolean OR ($6::boolean AND EXISTS(SELECT 1 FROM management.resource_permissions r
  WHERE r.actor_type=$2 AND r.actor_key=$3 AND r.resource_kind='application' AND r.resource_id=app.id AND r.scope='applications:read'))))
FROM management.developers d JOIN auth.developer_accounts a ON a.developer_id=d.id`

type developerDetailsResponse struct {
	developer
	Applications []application `json:"applications"`
}

type developerGrantForm struct {
	Revision string `json:"revision"`
}

type developerAccountForm struct {
	Action  string  `json:"action"`
	Email   *string `json:"email,omitempty"`
	Enabled *bool   `json:"enabled,omitempty"`
}

func developerVisibilityArgs(ctx context.Context) []any {
	return []any{actor(ctx).Role == "admin", managementAccess(ctx).ActorType(), actor(ctx).ID,
		hasManagementScopes(ctx, "apis:read"), hasManagementScopes(ctx, "grants:write"), hasManagementScopes(ctx, "applications:read")}
}

func (s *service) developers(w http.ResponseWriter, r *http.Request) {
	list[developer](w, r, s, func(item developer) string { return item.ID }, developerRows+" ORDER BY d.created_at DESC,d.id", developerVisibilityArgs(r.Context())...)
}

func (s *service) developerDetails(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" {
		return
	}
	ctx := r.Context()
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, developerRows+" WHERE d.id=$7", append(developerVisibilityArgs(ctx), id)...)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	record, err := pgx.CollectOneRow(rows, pgx.RowToStructByPos[developer])
	if err != nil {
		s.fail(w, r, err)
		return
	}
	rows, err = tx.Query(ctx, "SELECT "+applicationColumns+applicationJoins+" WHERE a.developer_id=$1 ORDER BY a.created_at DESC,a.id", id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	applications, err := pgx.AppendRows([]application{}, rows, pgx.RowToStructByPos[application])
	if err == nil {
		applications, err = filterResourceRows(ctx, s, "applications:read", "application", applications, func(item application) string { return item.ID })
	}
	if err == nil && actor(ctx).Role != "admin" {
		if !hasManagementScopes(ctx, "applications:read") {
			applications = []application{}
		}
		for i := range applications {
			applications[i].APIIDs = slices.DeleteFunc(applications[i].APIIDs, func(id string) bool {
				return !slices.Contains(record.APIIDs, id)
			})
		}
		record.ApplicationCount = int64(len(applications))
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	platform.JSON(w, 200, developerDetailsResponse{record, applications})
}

type developerProfile struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Contact string `json:"contact"`
	Phone   string `json:"phone"`
	Note    string `json:"note"`
}

func (profile *developerProfile) normalize() {
	profile.Name = strings.TrimSpace(profile.Name)
	profile.Contact = strings.TrimSpace(profile.Contact)
	profile.Phone = strings.TrimSpace(profile.Phone)
	profile.Note = strings.TrimSpace(profile.Note)
}

func (s *service) updateDeveloper(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" {
		return
	}
	var in developerProfile
	if !decode(w, r, &in) {
		return
	}
	in.normalize()
	if writeMetadataError(w, contract.ValidateDeveloperMetadata(in.Name, in.Note)) {
		return
	}
	if !contract.ValidDeveloperIdentity(in.Name, in.Kind, in.Note) ||
		utf8.RuneCountInString(in.Contact) > 120 || utf8.RuneCountInString(in.Phone) > 40 {
		platform.Problem(w, 400, "Invalid developer profile")
		return
	}
	ctx := r.Context()
	if s.change(w, r, func(tx pgx.Tx) error {
		if err := changed(tx.Exec(ctx, "UPDATE management.developers SET name=$2,kind=$3,contact=$4,phone=$5,note=$6 WHERE id=$1",
			id, in.Name, in.Kind, in.Contact, in.Phone, in.Note)); err != nil {
			return err
		}
		return audit(ctx, tx, "developer.updated", id)
	}) {
		w.WriteHeader(204)
	}
}

func (s *service) enableDeveloper(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	var in enabledInput
	if id == "" || !decode(w, r, &in) {
		return
	}
	if in.Enabled == nil {
		platform.Problem(w, 400, "Select a developer status")
		return
	}
	ctx := r.Context()
	var found bool
	if err := s.DB.QueryRow(ctx, "SELECT management.set_developer_enabled($1,$2,$3,$4::jsonb)", id, *in.Enabled, actor(ctx).ID, managementAccess(ctx)).Scan(&found); err != nil {
		s.fail(w, r, err)
		return
	}
	if !found {
		platform.Problem(w, 404, "Developer not found")
		return
	}
	w.WriteHeader(204)
}

func validAPIIDs(ids []string) bool {
	if len(ids) > 2000 {
		return false
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if !platform.IsUUID(id) || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

func lockDeveloper(ctx context.Context, tx pgx.Tx, id string, requireEnabled bool) error {
	var enabled bool
	if err := tx.QueryRow(ctx, "SELECT enabled FROM management.developers WHERE id=$1 FOR UPDATE", id).Scan(&enabled); err != nil {
		return err
	}
	if requireEnabled && !enabled {
		return pgx.ErrNoRows
	}
	return nil
}

func (s *service) setDeveloperAPIs(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	var in developerGrantForm
	if id == "" || !decode(w, r, &in) {
		return
	}
	err := s.commitDeveloperGrants(r.Context(), id, in)
	s.writeBundleResult(w, r, nil, http.StatusNoContent, err)
}

func (s *service) commitDeveloperGrants(ctx context.Context, id string, in developerGrantForm) error {
	if !platform.IsUUID(id) {
		return bundleInputError("Supply a valid developer ID")
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err = requireLockedResource(ctx, tx, "grants:write", "developer", id); err != nil {
		return err
	}
	if err = lockDeveloper(ctx, tx, id, false); err != nil {
		return err
	}
	preview, err := s.verifyGrantPreview(ctx, tx, id, in)
	if err != nil {
		return err
	}
	access := managementAccess(ctx)
	if _, err := tx.Exec(ctx, `WITH revoked AS (
  DELETE FROM management.developer_api_permissions
  WHERE developer_id=$1 AND api_id=ANY($2::uuid[])
  RETURNING api_id
)
INSERT INTO audit.events(actor,action,subject,actor_type,credential_id,request_id,operator_issuer,operator_subject,oauth_client_id)
SELECT $3::uuid::text,'developer.api_revoked',$1::uuid::text || '/' || api_id::text,$4,
       NULLIF($5,'')::uuid,NULLIF($6,'')::uuid,NULLIF($7,''),NULLIF($8,''),NULLIF($9,'') FROM revoked`, id, preview.Removed, actor(ctx).ID,
		access.ActorType(), access.CredentialID, access.RequestID, access.OperatorIssuer, access.OperatorSubject, access.OAuthClientID); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `WITH granted AS (
  INSERT INTO management.developer_api_permissions(developer_id,api_id,granted_by)
  SELECT $1, api_id, $3 FROM unnest($2::uuid[]) AS ids(api_id)
  RETURNING api_id
)
INSERT INTO audit.events(actor,action,subject,actor_type,credential_id,request_id,operator_issuer,operator_subject,oauth_client_id)
SELECT $3::uuid::text,'developer.api_granted',$1::uuid::text || '/' || api_id::text,$4,
       NULLIF($5,'')::uuid,NULLIF($6,'')::uuid,NULLIF($7,''),NULLIF($8,''),NULLIF($9,'') FROM granted`, id, preview.Added, actor(ctx).ID,
		access.ActorType(), access.CredentialID, access.RequestID, access.OperatorIssuer, access.OperatorSubject, access.OAuthClientID)
	if err != nil {
		return err
	}
	if len(preview.Added)+len(preview.Removed) != 0 {
		if _, err = tx.Exec(ctx, "UPDATE management.developers SET grant_generation=grant_generation+1 WHERE id=$1", id); err != nil {
			return err
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	platform.NotifyAccessChanged(ctx, s.Redis)
	return nil
}

func (s *service) createDeveloper(w http.ResponseWriter, r *http.Request) {
	var in contract.DeveloperCreate
	if !decode(w, r, &in) {
		return
	}
	in.Name, in.Note = strings.TrimSpace(in.Name), strings.TrimSpace(in.Note)
	if writeMetadataError(w, contract.ValidateDeveloperMetadata(in.Name, in.Note)) {
		return
	}

	if !validAPIIDs(in.APIIDs) {
		platform.Problem(w, 400, "Select valid API IDs")
		return
	}
	ctx := r.Context()
	access := managementAccess(ctx)
	if len(in.APIIDs) > 0 && actor(ctx).Role != "admin" && !hasManagementScopes(ctx, "grants:write") {
		platform.Problem(w, 403, "Initial API authorization requires grants:write")
		return
	}
	for _, apiID := range in.APIIDs {
		if err := s.requireResource(ctx, "grants:write", "api", apiID); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	if len(in.APIIDs) > 0 {
		tx, err := s.DB.Begin(ctx)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		defer tx.Rollback(ctx)
		// Hold the active release lock until Auth finishes writing the
		// account and its initial grants in its own transaction.
		version, err := store.New(tx).LockActiveGrantRelease(ctx)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if err := validateGrantAdditions(ctx, tx, version, in.APIIDs, in.APIIDs); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	s.developerControl(w, r, "/internal/developers", contract.DeveloperProvisionRequest{
		DeveloperCreate: in, ActorID: actor(ctx).ID, Access: &access,
	}, 201)
}

func (s *service) manageDeveloperAccount(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	var in struct {
		Action  string  `json:"action"`
		Email   *string `json:"email,omitempty"`
		Enabled *bool   `json:"enabled,omitempty"`
	}
	if id == "" || !decode(w, r, &in) {
		return
	}
	expected := 204
	switch in.Action {
	case "reset_password":
		expected = 200
	case "revoke_sessions", "set_enabled", "set_email":
	default:
		platform.Problem(w, 400, "Select an account action")
		return
	}
	if (in.Action == "set_enabled") != (in.Enabled != nil) ||
		(in.Action == "set_email") != (in.Email != nil) {
		platform.Problem(w, 400, "Invalid account action")
		return
	}
	access := managementAccess(r.Context())
	controlInput := contract.DeveloperAccountAction{
		Action: in.Action, Enabled: in.Enabled, ActorID: actor(r.Context()).ID, Access: &access,
	}
	if in.Email != nil {
		controlInput.Email = *in.Email
	}
	s.developerControl(w, r, "/internal/developers/"+id+"/account", controlInput, expected)
}

func (s *service) developerControl(w http.ResponseWriter, r *http.Request, path string, input any, expected int) {
	var out contract.DeveloperProvisionResult
	status, err := s.identityControl.request(r.Context(), http.MethodPost, path, input, &out)
	switch {
	case err != nil:
		platform.ProblemCode(w, 503, "IDENTITY_UNAVAILABLE", "Identity service is temporarily unavailable")
	case status == expected:
		if status == 204 {
			w.WriteHeader(status)
		} else if !platform.IsUUID(out.ID) || out.InitialPassword == "" || out.Email == "" || out.ExpiresAt.IsZero() {
			platform.ProblemCode(w, 503, "IDENTITY_UNAVAILABLE", "Identity service returned an incomplete credential")
		} else {
			platform.JSON(w, status, out)
		}
	case status == 400:
		platform.ProblemCode(w, 400, "DEVELOPER_INPUT_INVALID", "Invalid developer profile or account action")
	case status == 403:
		platform.Problem(w, 403, "Access denied")
	case status == 404:
		platform.Problem(w, 404, "Developer account not found")
	case status == 409:
		platform.ProblemCode(w, 409, "DEVELOPER_ACCOUNT_CONFLICT", "Developer account conflicts with an existing record")
	case status == 429:
		platform.Problem(w, 429, "Too many account requests")
	default:
		platform.ProblemCode(w, 503, "IDENTITY_UNAVAILABLE", "Identity service is temporarily unavailable")
	}
}
