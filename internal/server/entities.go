package server

import (
	"context"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type enabledInput struct {
	Enabled *bool `json:"enabled"`
}

func (s *service) enable(w http.ResponseWriter, r *http.Request, query, subject string) {
	id := entityID(w, r)
	if id == "" {
		return
	}
	var in enabledInput
	if !decode(w, r, &in) {
		return
	}
	if in.Enabled == nil {
		platform.Problem(w, 400, "Select an account status")
		return
	}
	if s.change(w, r, func(tx pgx.Tx) error {
		if err := changed(tx.Exec(r.Context(), query, id, *in.Enabled)); err != nil {
			return err
		}
		action := subject + ".disabled"
		if *in.Enabled {
			action = subject + ".enabled"
		}
		return audit(r.Context(), tx, action, id)
	}) {
		w.WriteHeader(204)
	}
}

type group struct {
	ProductID   string `json:"product_id"`
	Product     string `json:"product"`
	ID          string `json:"id"`
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

type groupInput struct {
	ProductID   string `json:"product_id,omitempty"`
	Key         string `json:"key,omitempty"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

func (s *service) groups(w http.ResponseWriter, r *http.Request) {
	list[group](w, r, s, func(item group) string { return item.ID }, "SELECT p.id::text,p.name,g.id::text,g.key,g.name,g.description FROM management.api_groups g JOIN management.products p ON p.id=g.product_id ORDER BY p.name,g.name")
}

func (s *service) createGroup(w http.ResponseWriter, r *http.Request) { s.saveGroup(w, r, true) }

func (s *service) updateGroup(w http.ResponseWriter, r *http.Request) { s.saveGroup(w, r, false) }

func (s *service) saveGroup(w http.ResponseWriter, r *http.Request, create bool) {
	var out group
	if !create {
		out.ID = entityID(w, r)
		if out.ID == "" {
			return
		}
	}
	var in groupInput
	if !decode(w, r, &in) {
		return
	}
	name, valid := trimmed(in.Name, 120)
	if !valid || len(in.Description) > 4000 || (in.Key != "" && !contract.ResourceKey(in.Key)) {
		platform.Problem(w, 400, "Invalid group name or description")
		return
	}
	if create && !platform.IsUUID(in.ProductID) || !create && in.ProductID != "" {
		platform.Problem(w, http.StatusBadRequest, "Supply a product only when creating a group")
		return
	}
	out.Name, out.Description = name, strings.TrimSpace(in.Description)
	status := 200
	action := "group.updated"
	if create {
		status = 201
		action = "group.created"
	}
	if s.change(w, r, func(tx pgx.Tx) error {
		if create {
			if err := requireLockedResource(r.Context(), tx, "products:write", "product", in.ProductID); err != nil {
				return err
			}
			err := tx.QueryRow(r.Context(), `INSERT INTO management.api_groups(name,description,key,product_id)
VALUES ($1,$2,coalesce(nullif($3,''),'group-' || replace(gen_random_uuid()::text,'-','')),$4) RETURNING id::text,key`,
				out.Name, out.Description, in.Key, in.ProductID).Scan(&out.ID, &out.Key)
			if err != nil {
				return err
			}
		} else {
			if err := tx.QueryRow(r.Context(), "SELECT key FROM management.api_groups WHERE id=$1 FOR UPDATE", out.ID).Scan(&out.Key); err != nil {
				return err
			}
			if in.Key != "" && in.Key != out.Key {
				return releaseFault{"Stable group key cannot be changed"}
			}
			if err := changed(tx.Exec(r.Context(), "UPDATE management.api_groups SET name=$2,description=$3 WHERE id=$1", out.ID, out.Name, out.Description)); err != nil {
				return err
			}
		}
		if err := tx.QueryRow(r.Context(), `SELECT p.id::text,p.name FROM management.api_groups g
JOIN management.products p ON p.id=g.product_id WHERE g.id=$1`, out.ID).Scan(&out.ProductID, &out.Product); err != nil {
			return err
		}
		return audit(r.Context(), tx, action, out.ID)
	}) {
		platform.JSON(w, status, out)
	}
}

type application struct {
	Governance    *contract.GovernanceLimits `json:"governance"`
	ID            string                     `json:"id"`
	DeveloperID   string                     `json:"developer_id"`
	DeveloperName string                     `json:"developer_name"`
	Name          string                     `json:"name"`
	Description   string                     `json:"description"`
	Enabled       bool                       `json:"enabled"`
	Allowlist     []string                   `json:"ip_allowlist"`
	Created       time.Time                  `json:"created_at"`
	APIIDs        []string                   `json:"api_ids"`
}

type applicationInput struct {
	Governance  *contract.GovernanceLimits `json:"governance,omitempty"`
	Name        *string                    `json:"name"`
	Description *string                    `json:"description"`
	Allowlist   *[]string                  `json:"ip_allowlist"`
	Enabled     *bool                      `json:"enabled"`
	APIIDs      *[]string                  `json:"api_ids"`
}

const applicationColumns = `a.governance,a.id::text,a.developer_id::text,d.name,a.name,a.description,a.enabled,a.ip_allowlist,a.created_at,
ARRAY(SELECT api_id::text FROM management.application_apis scope WHERE scope.application_id=a.id ORDER BY api_id)`
const applicationJoins = " FROM management.applications a JOIN management.developers d ON d.id=a.developer_id"

func (s *service) applications(w http.ResponseWriter, r *http.Request) {
	a := actor(r.Context())
	list[application](w, r, s, func(item application) string { return item.ID }, "SELECT "+applicationColumns+applicationJoins+
		" WHERE ($1='' OR a.developer_id::text=$1) ORDER BY a.created_at DESC,a.id", a.DeveloperID)
}

func (s *service) createApplication(w http.ResponseWriter, r *http.Request) {
	s.saveApplication(w, r, true)
}

func (s *service) updateApplication(w http.ResponseWriter, r *http.Request) {
	s.saveApplication(w, r, false)
}

func applicationForm(in *applicationInput, create, owner bool) bool {
	if in.Name != nil {
		value, ok := trimmed(*in.Name, 120)
		if !ok {
			return false
		}
		in.Name = &value
	} else if create {
		return false
	}
	if (owner && in.Enabled != nil) || (in.Description != nil && len(*in.Description) > 4000) {
		return false
	}
	if in.APIIDs != nil && (!owner || !validAPIIDs(*in.APIIDs)) {
		return false
	}
	if in.Allowlist == nil {
		return true
	}
	if len(*in.Allowlist) > 64 {
		return false
	}
	seen := map[string]bool{}
	var list []string
	for _, entry := range *in.Allowlist {
		_, ip, err := net.ParseCIDR(strings.TrimSpace(entry))
		if err != nil {
			return false
		}
		cidr := ip.String()
		if !seen[cidr] {
			list = append(list, cidr)
			seen[cidr] = true
		}
	}
	if list == nil {
		list = []string{}
	}
	in.Allowlist = &list
	return true
}

func (s *service) saveApplication(w http.ResponseWriter, r *http.Request, create bool) {
	ctx := r.Context()
	a := actor(ctx)
	var in applicationInput
	if !decode(w, r, &in) {
		return
	}
	if !applicationForm(&in, create, a.Role == "developer") || in.Governance.Validate() != nil {
		platform.Problem(w, 400, "Invalid application name, description, permissions, or IP ranges. Use CIDR notation for IP ranges.")
		return
	}
	id := ""
	if !create {
		if id = entityID(w, r); id == "" {
			return
		}
	}
	var out application
	status := 200
	action := "application.updated"
	if create {
		status = 201
		action = "application.created"
	}
	if s.change(w, r, func(tx pgx.Tx) error {
		if a.Role == "developer" {
			if err := lockDeveloper(ctx, tx, a.DeveloperID, true); err != nil {
				return err
			}
		}
		if err := updateApplicationRow(ctx, tx, a, in, &id, create); err != nil {
			return err
		}
		if in.APIIDs != nil {
			if err := saveApplicationScope(ctx, tx, id, a.DeveloperID, *in.APIIDs); err != nil {
				return err
			}
		}
		rows, err := tx.Query(ctx, "SELECT "+applicationColumns+applicationJoins+" WHERE a.id=$1", id)
		if err != nil {
			return err
		}
		out, err = pgx.CollectOneRow(rows, pgx.RowToStructByPos[application])
		if err != nil {
			return err
		}
		return audit(ctx, tx, action, id)
	}) {
		platform.JSON(w, status, out)
	}
}

func updateApplicationRow(ctx context.Context, tx pgx.Tx, a identity, in applicationInput, id *string, create bool) error {
	if create {
		if in.Governance == nil {
			in.Governance = &contract.GovernanceLimits{}
		}
		return tx.QueryRow(ctx, `INSERT INTO management.applications(developer_id,name,description,ip_allowlist,governance)
SELECT id,$2,coalesce($3,''),coalesce($4,'{}'::text[]),coalesce($5,'{}'::jsonb) FROM management.developers WHERE id=$1 AND enabled
RETURNING id::text`, a.DeveloperID, in.Name, in.Description, in.Allowlist, in.Governance).Scan(id)
	}
	return changed(tx.Exec(ctx, `UPDATE management.applications SET name=coalesce($2,name),description=coalesce($3,description),
ip_allowlist=coalesce($4,ip_allowlist),enabled=coalesce($5,enabled),governance=coalesce($7,governance)
WHERE id=$1 AND ($6='' OR developer_id::text=$6)`, *id, in.Name, in.Description, in.Allowlist, in.Enabled, a.DeveloperID, in.Governance))
}

func saveApplicationScope(ctx context.Context, tx pgx.Tx, appID, developerID string, ids []string) error {
	var granted bool
	err := tx.QueryRow(ctx, `SELECT NOT EXISTS (
	SELECT id FROM unnest($2::text[]) AS requested(id)
	WHERE NOT EXISTS (SELECT FROM management.developer_api_permissions WHERE developer_id=$1 AND api_id=requested.id::uuid)
)`, developerID, ids).Scan(&granted)
	if err != nil {
		return err
	}
	if !granted {
		return releaseFault{"Select only APIs granted to this developer"}
	}
	var added []string
	if err := tx.QueryRow(ctx, `
SELECT ARRAY(SELECT id FROM unnest($2::text[]) AS requested(id)
  WHERE NOT EXISTS (SELECT 1 FROM management.application_apis existing
    WHERE existing.application_id=$1 AND existing.api_id=requested.id::uuid)
  ORDER BY id)`, appID, ids).Scan(&added); err != nil {
		return err
	}
	if err := checkNewAPIGrants(ctx, tx, added, ids); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "DELETE FROM management.application_apis WHERE application_id=$1 AND NOT (api_id=ANY($2::text[]::uuid[]))", appID, ids); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO management.application_apis(application_id,developer_id,api_id)
SELECT $1,$2,api_id FROM unnest($3::text[]::uuid[]) AS ids(api_id) ON CONFLICT DO NOTHING`, appID, developerID, ids)
	return err
}
