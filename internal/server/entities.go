package server

import (
	"context"
	"net"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-openapi/internal/platform"
)

type developer struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Email         string    `json:"email"`
	Kind          string    `json:"kind"`
	Enabled       bool      `json:"enabled"`
	InvitePending bool      `json:"invite_pending"`
	CreatedAt     time.Time `json:"created_at"`
}

type developerInput struct {
	Name  string `json:"name"`
	Email string `json:"email"`
	Kind  string `json:"kind"`
}

func (s *service) developers(w http.ResponseWriter, r *http.Request) {
	list[developer](w, r, s, "SELECT id::text,name,email,kind,enabled,invite_digest IS NOT NULL,created_at FROM management.developers ORDER BY created_at DESC")
}

func (s *service) createDeveloper(w http.ResponseWriter, r *http.Request) {
	var in developerInput
	if !decode(w, r, &in) {
		return
	}
	name, valid := trimmed(in.Name, 120)
	email := strings.ToLower(strings.TrimSpace(in.Email))
	address, err := mail.ParseAddress(email)
	if !valid || err != nil || address.Address != email || len(email) > 254 ||
		(in.Kind != "individual" && in.Kind != "organization") {
		platform.Problem(w, 400, "Invalid developer name, email, or type")
		return
	}
	token := platform.Secret()
	out := developer{Name: name, Email: email, Kind: in.Kind, Enabled: true, InvitePending: true}
	if s.change(w, r, func(tx pgx.Tx) error {
		err := tx.QueryRow(r.Context(), `INSERT INTO management.developers(name,email,kind,invite_digest,invite_expires)
VALUES($1,$2,$3,$4,now()+interval '24 hours') RETURNING id::text,created_at`,
			name, email, in.Kind, platform.Digest(token)).Scan(&out.ID, &out.CreatedAt)
		if err != nil {
			return err
		}
		return audit(r.Context(), tx, "developer.created", out.ID)
	}) {
		platform.JSON(w, 201, struct {
			developer
			Invite string `json:"invite_token"`
		}{out, token})
	}
}

type enabledInput struct {
	Enabled *bool `json:"enabled"`
}

func (s *service) updateDeveloper(w http.ResponseWriter, r *http.Request) {
	s.enable(w, r, "UPDATE management.developers SET enabled=$2 WHERE id=$1", "developer")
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

func (s *service) reissueInvite(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" {
		return
	}
	token := platform.Secret()
	if s.change(w, r, func(tx pgx.Tx) error {
		err := changed(tx.Exec(r.Context(), `UPDATE management.developers SET invite_digest=$2,invite_expires=now()+interval '24 hours'
WHERE id=$1 AND enabled AND invite_digest IS NOT NULL`, id, platform.Digest(token)))
		if err != nil {
			return err
		}
		return audit(r.Context(), tx, "developer.invite.reissued", id)
	}) {
		platform.JSON(w, 200, map[string]string{"invite_token": token})
	}
}

type group struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

type groupInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

func (s *service) groups(w http.ResponseWriter, r *http.Request) {
	list[group](w, r, s, "SELECT id::text,name,description FROM management.api_groups ORDER BY name")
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
	if !valid || len(in.Description) > 4000 {
		platform.Problem(w, 400, "Invalid group name or description")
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
			err := tx.QueryRow(r.Context(), "INSERT INTO management.api_groups(name,description) VALUES($1,$2) RETURNING id::text",
				out.Name, out.Description).Scan(&out.ID)
			if err != nil {
				return err
			}
		} else if err := changed(tx.Exec(r.Context(), "UPDATE management.api_groups SET name=$2,description=$3 WHERE id=$1",
			out.ID, out.Name, out.Description)); err != nil {
			return err
		}
		return audit(r.Context(), tx, action, out.ID)
	}) {
		platform.JSON(w, status, out)
	}
}

type upstream struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Target  string `json:"target"`
	Enabled bool   `json:"enabled"`
}

func (s *service) upstreams(w http.ResponseWriter, r *http.Request) {
	list[upstream](w, r, s, "SELECT id::text,name,target,enabled FROM management.upstreams ORDER BY name")
}

func (s *service) createUpstream(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name   string `json:"name"`
		Target string `json:"target"`
	}
	if !decode(w, r, &in) {
		return
	}
	name, valid := trimmed(in.Name, 120)
	if !valid || !s.targets[in.Target] {
		platform.Problem(w, 400, "Enter a name and select an upstream defined in the deployment")
		return
	}
	out := upstream{Name: name, Target: in.Target, Enabled: true}
	if s.change(w, r, func(tx pgx.Tx) error {
		err := tx.QueryRow(r.Context(), "INSERT INTO management.upstreams(name,target) VALUES($1,$2) RETURNING id::text",
			out.Name, out.Target).Scan(&out.ID)
		if err != nil {
			return err
		}
		return audit(r.Context(), tx, "upstream.created", out.ID)
	}) {
		platform.JSON(w, 201, out)
	}
}

func (s *service) updateUpstream(w http.ResponseWriter, r *http.Request) {
	s.enable(w, r, "UPDATE management.upstreams SET enabled=$2 WHERE id=$1", "upstream")
}

type application struct {
	ID            string    `json:"id"`
	DeveloperID   string    `json:"developer_id"`
	DeveloperName string    `json:"developer_name"`
	Name          string    `json:"name"`
	Description   string    `json:"description"`
	Enabled       bool      `json:"enabled"`
	Allowlist     []string  `json:"ip_allowlist"`
	Created       time.Time `json:"created_at"`
}

type applicationInput struct {
	Name        *string   `json:"name"`
	Description *string   `json:"description"`
	Allowlist   *[]string `json:"ip_allowlist"`
	Enabled     *bool     `json:"enabled"`
}

const applicationColumns = "a.id::text,a.developer_id::text,d.name,a.name,a.description,a.enabled,a.ip_allowlist,a.created_at"

func (s *service) applications(w http.ResponseWriter, r *http.Request) {
	a := actor(r.Context())
	list[application](w, r, s, "SELECT "+applicationColumns+` FROM management.applications a
JOIN management.developers d ON d.id=a.developer_id
WHERE ($1='' OR a.developer_id::text=$1) ORDER BY a.created_at DESC`, a.DeveloperID)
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
	if !applicationForm(&in, create, a.Role == "developer") {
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
		if err := updateApplicationRow(ctx, tx, a, in, &id, create); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, "SELECT "+applicationColumns+` FROM management.applications a
JOIN management.developers d ON d.id=a.developer_id WHERE a.id=$1`, id).
			Scan(&out.ID, &out.DeveloperID, &out.DeveloperName, &out.Name, &out.Description, &out.Enabled, &out.Allowlist, &out.Created)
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
		return tx.QueryRow(ctx, `INSERT INTO management.applications(developer_id,name,description,ip_allowlist)
SELECT id,$2,coalesce($3,''),coalesce($4,'{}'::text[]) FROM management.developers WHERE id=$1 AND enabled
RETURNING id::text`, a.DeveloperID, in.Name, in.Description, in.Allowlist).Scan(id)
	}
	return changed(tx.Exec(ctx, `UPDATE management.applications SET name=coalesce($2,name),description=coalesce($3,description),
ip_allowlist=coalesce($4,ip_allowlist),enabled=coalesce($5,enabled)
WHERE id=$1 AND ($6='' OR developer_id::text=$6)`, *id, in.Name, in.Description, in.Allowlist, in.Enabled, a.DeveloperID))
}
