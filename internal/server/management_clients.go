package server

import (
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type managementClientForm struct {
	Name              string   `json:"name"`
	Description       string   `json:"description"`
	Enabled           bool     `json:"enabled"`
	AllowREST         bool     `json:"allow_rest"`
	AllowMCP          bool     `json:"allow_mcp"`
	Scopes            []string `json:"scopes"`
	AllowedCIDRs      []string `json:"allowed_cidrs"`
	RequestsPerMinute int      `json:"requests_per_minute"`
}

type managementClientInfo struct {
	ID       string `json:"id"`
	ClientID string `json:"client_id"`
	managementClientForm
	CreatedAt time.Time `json:"created_at"`
}

const managementClientColumns = `id::text, 'mgmt_' || id::text, name, description, enabled, allow_rest,
allow_mcp, scopes, allowed_cidrs, requests_per_minute, created_at`

func (s *service) managementScopeCatalog(w http.ResponseWriter, r *http.Request) {
	platform.JSON(w, http.StatusOK, contract.ManagementScopes())
}

func (s *service) managementClients(w http.ResponseWriter, r *http.Request) {
	list[managementClientInfo](w, r, s, nil, `SELECT `+managementClientColumns+` FROM management.clients ORDER BY name,id`)
}

func readManagementClient(w http.ResponseWriter, r *http.Request, creating bool) (managementClientForm, bool) {
	var input managementClientForm
	if !decode(w, r, &input, 16<<10) {
		return input, false
	}
	input.Name, input.Description = strings.TrimSpace(input.Name), strings.TrimSpace(input.Description)
	if creating && input.RequestsPerMinute == 0 {
		input.RequestsPerMinute = contract.ManagementDefaultRequestLimit
	}
	if writeMetadataError(w, contract.ValidateDisplayMetadata(input.Name, input.Description, contract.ManagementClientDescriptionLimit, true)) {
		return input, false
	}
	if !(input.AllowMCP || input.AllowREST) || !contract.ValidManagementScopes(input.Scopes) ||
		input.RequestsPerMinute < 1 || input.RequestsPerMinute > 60000 ||
		len(input.AllowedCIDRs) > 32 {
		platform.Problem(w, http.StatusBadRequest, "Invalid management application settings")
		return input, false
	}
	if input.AllowedCIDRs == nil {
		input.AllowedCIDRs = []string{}
	}
	for i, value := range input.AllowedCIDRs {
		cidr, err := netip.ParsePrefix(value)
		if err != nil || cidr != cidr.Masked() || cidr.Addr().Is4In6() || cidr.Bits() == 0 {
			platform.Problem(w, http.StatusBadRequest, "Invalid management source CIDR")
			return input, false
		}
		input.AllowedCIDRs[i] = cidr.String()
	}
	slices.Sort(input.AllowedCIDRs)
	input.AllowedCIDRs = slices.Compact(input.AllowedCIDRs)
	slices.Sort(input.Scopes)
	return input, true
}

func (s *service) createManagementClient(w http.ResponseWriter, r *http.Request) {
	input, ok := readManagementClient(w, r, true)
	if !ok {
		return
	}
	ctx := r.Context()
	output := managementClientInfo{managementClientForm: input}
	if s.change(w, r, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `INSERT INTO management.clients
(name,description,enabled,allow_rest,allow_mcp,scopes,allowed_cidrs,requests_per_minute)
VALUES($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id::text,created_at`,
			input.Name, input.Description, input.Enabled, input.AllowREST, input.AllowMCP, input.Scopes,
			input.AllowedCIDRs, input.RequestsPerMinute).Scan(&output.ID, &output.CreatedAt)
		if err != nil {
			return err
		}
		return audit(ctx, tx, "management.client.created", output.ID)
	}) {
		output.ClientID = contract.ManagementClientPrefix + output.ID
		platform.JSON(w, http.StatusCreated, output)
	}
}

func (s *service) updateManagementClient(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" {
		return
	}
	input, ok := readManagementClient(w, r, false)
	if !ok {
		return
	}
	ctx := r.Context()
	output := managementClientInfo{ID: id, ClientID: contract.ManagementClientPrefix + id, managementClientForm: input}
	if s.change(w, r, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `UPDATE management.clients SET name=$2,description=$3,enabled=$4,allow_rest=$5,allow_mcp=$6,
scopes=$7,allowed_cidrs=$8,requests_per_minute=$9,
policy_version=policy_version+CASE WHEN ROW(enabled,allow_rest,allow_mcp,scopes,allowed_cidrs)
  IS DISTINCT FROM ROW($4::bool,$5::bool,$6::bool,$7::text[],$8::text[]) THEN 1 ELSE 0 END
WHERE id=$1 RETURNING created_at`, id, input.Name, input.Description, input.Enabled, input.AllowREST, input.AllowMCP, input.Scopes,
			input.AllowedCIDRs, input.RequestsPerMinute).Scan(&output.CreatedAt)
		if err != nil {
			return err
		}
		return audit(ctx, tx, "management.client.updated", id)
	}) {
		platform.JSON(w, http.StatusOK, output)
	}
}

type managementCredentialInfo struct {
	ID         string     `json:"id"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  time.Time  `json:"expires_at"`
	RevokedAt  *time.Time `json:"revoked_at"`
	LastIssued *time.Time `json:"last_issued_at"`
}

func (s *service) managementCredentials(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" {
		return
	}
	list[managementCredentialInfo](w, r, s, nil, `SELECT id::text,created_at,expires_at,revoked_at,last_issued_at
FROM auth.management_credentials WHERE client_id=$1 ORDER BY created_at DESC,id LIMIT 50`, id)
}

func (s *service) createManagementCredential(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	var input struct {
		ExpiresInDays int `json:"expires_in_days"`
	}
	if id == "" || !decode(w, r, &input, 2048) {
		return
	}
	if input.ExpiresInDays == 0 {
		input.ExpiresInDays = 180
	}
	if input.ExpiresInDays < 1 || input.ExpiresInDays > 365 {
		platform.Problem(w, http.StatusBadRequest, "Credential lifetime must be between 1 and 365 days")
		return
	}

	ctx := r.Context()
	secret := platform.Secret()
	expiresAt := time.Now().UTC().AddDate(0, 0, input.ExpiresInDays).Truncate(time.Second)
	var credentialID string
	if s.change(w, r, func(tx pgx.Tx) error {
		var lockedID string
		if err := tx.QueryRow(ctx, "SELECT id::text FROM management.clients WHERE id=$1 FOR UPDATE", id).Scan(&lockedID); err != nil {
			return err
		}
		var active int
		err := tx.QueryRow(ctx, `SELECT count(*) FROM auth.management_credentials
WHERE client_id=$1 AND revoked_at IS NULL AND expires_at>now()`, id).Scan(&active)
		if err != nil {
			return err
		}
		if active >= 2 {
			return releaseFault{"Up to two credentials can be active. Revoke an existing credential first."}
		}
		err = tx.QueryRow(ctx, `INSERT INTO auth.management_credentials(client_id,digest,expires_at)
VALUES($1,$2,$3) RETURNING id::text`, id, platform.Digest(secret), expiresAt).Scan(&credentialID)
		if err != nil {
			return err
		}
		return audit(ctx, tx, "management.credential.created", id+"/"+credentialID)
	}) {
		platform.JSON(w, http.StatusCreated, map[string]any{
			"credential_id": credentialID, "client_id": contract.ManagementClientPrefix + id,
			"client_secret": secret, "expires_at": expiresAt,
		})
	}
}

func (s *service) revokeManagementCredential(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" {
		return
	}
	credentialID := chi.URLParam(r, "credentialID")
	if !platform.IsUUID(credentialID) {
		platform.Problem(w, http.StatusNotFound, "Credential not found")
		return
	}
	ctx := r.Context()
	if s.change(w, r, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE auth.management_credentials SET revoked_at=now()
WHERE id=$1 AND client_id=$2 AND revoked_at IS NULL`, credentialID, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			var exists bool
			if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM auth.management_credentials WHERE id=$1 AND client_id=$2)", credentialID, id).Scan(&exists); err != nil {
				return err
			}
			if !exists {
				return pgx.ErrNoRows
			}
			return nil
		}
		return audit(ctx, tx, "management.credential.revoked", id+"/"+credentialID)
	}) {
		w.WriteHeader(http.StatusNoContent)
	}
}
