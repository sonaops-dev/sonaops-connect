package server

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type authProfileView struct {
	ID             string     `json:"id"`
	Kind           string     `json:"kind"`
	Name           string     `json:"name"`
	Enabled        bool       `json:"enabled"`
	Active         string     `json:"active_credential_id"`
	Pending        string     `json:"pending_credential_id"`
	ActiveExpires  *time.Time `json:"active_expires_at"`
	PendingExpires *time.Time `json:"pending_expires_at"`
}

func (s *service) authProfiles(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" {
		return
	}
	rows, e := s.DB.Query(r.Context(), `SELECT p.id::text, p.kind, p.name, p.enabled,
  coalesce((SELECT id::text FROM management.service_auth_credentials c
    WHERE c.profile_id = p.id AND state = 'active'), ''),
  coalesce((SELECT id::text FROM management.service_auth_credentials c
    WHERE c.profile_id = p.id AND state = 'pending'), ''),
  (SELECT expires_at FROM management.service_auth_credentials WHERE profile_id=p.id AND state='active'),
  (SELECT expires_at FROM management.service_auth_credentials WHERE profile_id=p.id AND state='pending')
FROM management.service_auth_profiles p
WHERE service_id = $1
ORDER BY p.created_at, p.id`, id)
	if e != nil {
		s.fail(w, r, e)
		return
	}
	items, e := pgx.CollectRows(rows, pgx.RowToStructByPos[authProfileView])
	if e != nil {
		s.fail(w, r, e)
		return
	}
	if items == nil {
		items = []authProfileView{}
	}
	platform.JSON(w, 200, items)
}

func (s *service) createAuthProfile(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" {
		return
	}
	var f struct {
		Kind string `json:"kind"`
		Name string `json:"name"`
	}
	if !decode(w, r, &f) {
		return
	}
	f.Name = strings.TrimSpace(f.Name)
	if writeMetadataError(w, contract.ValidateDisplayMetadata(f.Name, "", 0, true)) {
		return
	}
	if !slices.Contains([]string{"basic", "bearer", "api_key", "oauth2_client_credentials", "client_certificate"}, f.Kind) {
		platform.Problem(w, 400, "Invalid profile kind")
		return
	}
	key := platform.UUID()
	if s.change(w, r, func(tx pgx.Tx) error {
		if _, e := tx.Exec(r.Context(), "INSERT INTO management.service_auth_profiles(id,service_id,kind,name) VALUES($1,$2,$3,$4)", key, id, f.Kind, f.Name); e != nil {
			return e
		}
		return audit(r.Context(), tx, "service.auth_profile.created", id+"/"+key)
	}) {
		platform.JSON(w, 201, authProfileView{ID: key, Kind: f.Kind, Name: f.Name, Enabled: true})
	}
}

func (s *service) stageAuthCredential(w http.ResponseWriter, r *http.Request) {
	up := entityID(w, r)
	p := chi.URLParam(r, "profileID")
	if up == "" {
		return
	}
	if !platform.IsUUID(p) {
		platform.Problem(w, 400, "Invalid profile")
		return
	}
	var f struct {
		Secret contract.AuthSecret `json:"secret"`
	}
	if !decode(w, r, &f, 65536) {
		return
	}
	id := platform.UUID()
	if s.change(w, r, func(tx pgx.Tx) error {
		var k string
		if e := tx.QueryRow(r.Context(), "SELECT kind FROM management.service_auth_profiles WHERE id=$1 AND service_id=$2 FOR UPDATE", p, up).Scan(&k); e != nil {
			return e
		}
		if e := f.Secret.Validate(k); e != nil {
			return bundleInputError(e.Error())
		}
		raw, e := json.Marshal(f.Secret)
		if e != nil {
			return e
		}
		defer clear(raw)
		var expires *time.Time
		if k == "client_certificate" {
			cert, _ := f.Secret.Certificate()
			expires = &cert.Leaf.NotAfter
		}
		sealed, e := platform.SealAuthSecret(s.masterKey, up, p, id, k, raw)
		if e != nil {
			return e
		}
		if _, e = tx.Exec(r.Context(), `INSERT INTO management.service_auth_credentials
  (id, profile_id, ciphertext, state, expires_at)
VALUES ($1, $2, $3, 'pending', $4)`, id, p, sealed, expires); e != nil {
			return e
		}
		return audit(r.Context(), tx, "service.auth_credential.staged", up+"/"+p+"/"+id)
	}) {
		platform.JSON(w, 201, map[string]string{"id": id})
	}
}

func (s *service) activateAuthCredential(w http.ResponseWriter, r *http.Request) {
	s.changeAuthCredential(w, r, true)
}

func (s *service) revokeAuthCredential(w http.ResponseWriter, r *http.Request) {
	s.changeAuthCredential(w, r, false)
}

func (s *service) changeAuthCredential(w http.ResponseWriter, r *http.Request, activate bool) {
	up := entityID(w, r)
	p, c := chi.URLParam(r, "profileID"), chi.URLParam(r, "credentialID")
	if up == "" {
		return
	}
	if !platform.IsUUID(p) || !platform.IsUUID(c) {
		platform.Problem(w, 400, "Invalid credential profile or version")
		return
	}
	if !decode(w, r, &struct{}{}) {
		return
	}
	if s.change(w, r, func(tx pgx.Tx) error {
		var lock string
		if e := tx.QueryRow(r.Context(), "SELECT id::text FROM management.service_auth_profiles WHERE id=$1 AND service_id=$2 FOR UPDATE", p, up).Scan(&lock); e != nil {
			return e
		}
		var state string
		if e := tx.QueryRow(r.Context(), "SELECT state FROM management.service_auth_credentials WHERE id=$1 AND profile_id=$2 FOR UPDATE", c, p).Scan(&state); e != nil {
			return e
		}
		next := "revoked"
		if activate {
			next = "active"
			if state == next {
				return nil
			}
			if state != "pending" {
				return releaseFault{"Only a pending credential may be activated"}
			}
		}
		if activate {
			if _, e := tx.Exec(r.Context(), "UPDATE management.service_auth_credentials SET state='revoked' WHERE profile_id=$1 AND state='active'", p); e != nil {
				return e
			}
		}
		if _, e := tx.Exec(r.Context(), "UPDATE management.service_auth_credentials SET state=$2 WHERE id=$1", c, next); e != nil {
			return e
		}
		return audit(r.Context(), tx, "service.auth_credential."+next, up+"/"+p+"/"+c)
	}) {
		w.WriteHeader(204)
	}
}

func (s *service) updateAuthProfile(w http.ResponseWriter, r *http.Request) {
	up := entityID(w, r)
	id := chi.URLParam(r, "profileID")
	if up == "" {
		return
	}
	if !platform.IsUUID(id) {
		platform.Problem(w, 400, "Invalid credential profile")
		return
	}
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Enabled == nil {
		platform.Problem(w, 400, "Declare enabled")
		return
	}
	if s.change(w, r, func(tx pgx.Tx) error {
		if err := changed(tx.Exec(r.Context(), "UPDATE management.service_auth_profiles SET enabled=$3 WHERE id=$1 AND service_id=$2", id, up, *in.Enabled)); err != nil {
			return err
		}
		return audit(r.Context(), tx, "service.auth_profile.status", up+"/"+id)
	}) {
		w.WriteHeader(204)
	}
}
