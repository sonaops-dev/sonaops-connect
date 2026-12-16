package server

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type upstreamView struct {
	contract.Upstream
	Enabled             bool                `json:"enabled"`
	Published           bool                `json:"published"`
	PublishedConfig     *contract.Upstream  `json:"published_config"`
	ReferencedAPIs      []upstreamReference `json:"referenced_apis"`
	ActiveCredentialID  string              `json:"active_credential_id,omitempty"`
	HasActiveCredential bool                `json:"has_active_credential"`
	PendingCredentialID string              `json:"pending_credential_id,omitempty"`
}

type upstreamReference struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Published bool   `json:"published"`
	Draft     bool   `json:"draft"`
}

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
	items, err := readUpstreams(ctx, tx)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		s.fail(w, r, err)
		return
	}
	items, err = filterResourceRows(ctx, s, "upstreams:read", "upstream", items)
	if err == nil && actor(ctx).Role != "admin" {
		var allowed map[string]bool
		allowed, err = s.allowedResourceIDs(ctx, "apis:read", "api")
		if err == nil {
			for i := range items {
				filtered := []upstreamReference{}
				for _, ref := range items[i].ReferencedAPIs {
					if allowed[ref.ID] {
						filtered = append(filtered, ref)
					}
				}
				items[i].ReferencedAPIs = filtered
			}
		}
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	platform.JSON(w, 200, items)
}

func readUpstreams(ctx context.Context, tx pgx.Tx) ([]upstreamView, error) {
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
	rows, err := tx.Query(ctx, `SELECT u.draft, u.enabled,
  coalesce((SELECT k.id::text FROM management.upstream_credentials k WHERE k.upstream_id=u.id AND k.state='active'),''),
  coalesce((SELECT k.id::text FROM management.upstream_credentials k WHERE k.upstream_id=u.id AND k.state='pending'),''),
  coalesce((SELECT r.definition || jsonb_build_object('revision',r.id::text) FROM management.upstream_revisions r WHERE r.id=u.published_revision_id),'null'::jsonb)
FROM management.upstreams u ORDER BY u.name`)
	if err != nil {
		return nil, err
	}
	items := make([]upstreamView, 0)
	return pgx.AppendRows(items, rows, func(row pgx.CollectableRow) (upstreamView, error) {
		var item upstreamView
		err := row.Scan(&item.Upstream, &item.Enabled, &item.ActiveCredentialID, &item.PendingCredentialID, &item.PublishedConfig)
		item.HasActiveCredential = item.ActiveCredentialID != ""
		item.Published = item.PublishedConfig != nil
		item.ReferencedAPIs = refs[item.ID]
		if item.ReferencedAPIs == nil {
			item.ReferencedAPIs = []upstreamReference{}
		}
		return item, err
	})
}

func readUpstreamReferences(ctx context.Context, tx pgx.Tx, published []contract.Route) (map[string][]upstreamReference, error) {
	rows, err := tx.Query(ctx, "SELECT upstream_id::text,id::text,name FROM management.apis ORDER BY name,id")
	if err != nil {
		return nil, err
	}
	publishedIDs := make(map[[2]string]bool, len(published))
	for _, route := range published {
		publishedIDs[[2]string{route.UpstreamID, route.ID}] = true
	}
	refs := make(map[string][]upstreamReference)
	defer rows.Close()
	for rows.Next() {
		var upstreamID string
		var item upstreamReference
		if err := rows.Scan(&upstreamID, &item.ID, &item.Name); err != nil {
			return nil, err
		}
		key := [2]string{upstreamID, item.ID}
		item.Published = publishedIDs[key]
		item.Draft = true
		refs[upstreamID] = append(refs[upstreamID], item)
		delete(publishedIDs, key)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, route := range published {
		if publishedIDs[[2]string{route.UpstreamID, route.ID}] {
			refs[route.UpstreamID] = append(refs[route.UpstreamID], upstreamReference{
				ID: route.ID, Name: route.Name, Published: true,
			})
		}
	}
	return refs, nil
}

func (s *service) createUpstream(w http.ResponseWriter, r *http.Request) { s.saveUpstream(w, r, true) }

func (s *service) updateUpstream(w http.ResponseWriter, r *http.Request) { s.saveUpstream(w, r, false) }

func (s *service) enableUpstream(w http.ResponseWriter, r *http.Request) {
	s.enable(w, r, "UPDATE management.upstreams SET enabled=$2 WHERE id=$1", "upstream")
}

type upstreamInput struct {
	Authentication    contract.UpstreamAuthentication `json:"authentication"`
	CallerIdentity    contract.CallerIdentity         `json:"caller_identity"`
	ClientTLS         *contract.ClientTLS             `json:"client_tls,omitempty"`
	Governance        *contract.GovernanceLimits      `json:"governance,omitempty"`
	Identifier        string                          `json:"identifier,omitempty"`
	Name              string                          `json:"name"`
	Address           string                          `json:"address"`
	Description       string                          `json:"description"`
	AllowCIDRs        []string                        `json:"allow_cidrs"`
	TimeoutMS         int                             `json:"timeout_ms"`
	HealthPath        string                          `json:"health_path"`
	BreakerFailures   int                             `json:"breaker_failures"`
	BreakerCooldownMS int                             `json:"breaker_cooldown_ms"`
}

func (in upstreamInput) spec() (contract.Upstream, bool) {
	value := strings.TrimSpace(in.Address)
	if len(value) > 1024 || strings.Contains(value, "#") || in.Governance.Validate() != nil {
		return contract.Upstream{}, false
	}
	address, err := url.Parse(value)
	if err != nil || address.Hostname() == "" || address.User != nil ||
		(address.Path != "" && address.Path != "/") || address.RawPath != "" ||
		address.RawQuery != "" || address.ForceQuery {
		return contract.Upstream{}, false
	}
	port := 80
	if address.Scheme == "https" {
		port = 443
	}
	if rawPort := address.Port(); rawPort != "" {
		port, err = strconv.Atoi(rawPort)
		if err != nil {
			return contract.Upstream{}, false
		}
	} else if strings.HasSuffix(address.Host, ":") {
		return contract.Upstream{}, false
	}
	cidrs := in.AllowCIDRs
	if cidrs == nil {
		cidrs = []string{}
	}
	return contract.Upstream{
		Authentication: in.Authentication, CallerIdentity: in.CallerIdentity, ClientTLS: in.ClientTLS, Governance: in.Governance, Name: strings.TrimSpace(in.Name), Description: strings.TrimSpace(in.Description),
		Scheme: address.Scheme, Host: strings.ToLower(address.Hostname()), Port: port,
		AllowCIDRs: cidrs, TimeoutMS: in.TimeoutMS, HealthPath: strings.TrimSpace(in.HealthPath),
		BreakerFailures: in.BreakerFailures, BreakerCooldownMS: in.BreakerCooldownMS,
	}, true
}

type issuedUpstreamKey struct {
	ID     string `json:"id"`
	Secret string `json:"secret"`
}

func (s *service) saveUpstream(w http.ResponseWriter, r *http.Request, create bool) {
	var input upstreamInput
	if !decode(w, r, &input) {
		return
	}
	in, ok := input.spec()
	if !ok {
		platform.Problem(w, 400, "Enter an HTTP or HTTPS service address with a host and optional port")
		return
	}
	if create && in.CallerIdentity.Type == "signed_jwt" && actor(r.Context()).Role != "admin" && !hasManagementScopes(r.Context(), "credentials:rotate") {
		platform.Problem(w, 403, "Creating caller signing credentials requires credentials:rotate")
		return
	}
	input.Identifier = strings.TrimSpace(input.Identifier)
	if create {
		in.ID = platform.UUID()
		in.Identifier = input.Identifier
		if in.Identifier == "" {
			in.Identifier = "upstream-" + in.ID
		}
		if err := in.Validate(); err != nil {
			platform.Problem(w, 400, err.Error())
			return
		}
	} else if in.ID = entityID(w, r); in.ID == "" {
		return
	}
	ctx := r.Context()
	var credential *issuedUpstreamKey
	if !s.change(w, r, func(tx pgx.Tx) error {
		if create {
			if _, err := tx.Exec(ctx, "INSERT INTO management.upstreams(id,name,identifier,description,draft) VALUES($1,$2,$3,$4,$5)",
				in.ID, in.Name, in.Identifier, in.Description, in); err != nil {
				return err
			}
			if err := audit(ctx, tx, "upstream.created", in.ID); err != nil {
				return err
			}
			var err error
			if in.CallerIdentity.Type == "signed_jwt" {
				value, e := s.stageUpstreamKey(ctx, tx, in.ID)
				err = e
				credential = &value
			}
			return err
		}
		if err := tx.QueryRow(ctx, "SELECT identifier FROM management.upstreams WHERE id=$1 FOR UPDATE", in.ID).Scan(&in.Identifier); err != nil {
			return err
		}
		if input.Identifier != "" && input.Identifier != in.Identifier {
			return releaseFault{"Upstream identifiers are immutable"}
		}
		if err := in.Validate(); err != nil {
			return bundleInputError(err.Error())
		}
		if err := changed(tx.Exec(ctx, "UPDATE management.upstreams SET name=$2,description=$3,draft=$4 WHERE id=$1",
			in.ID, in.Name, in.Description, in)); err != nil {
			return err
		}
		return audit(ctx, tx, "upstream.updated", in.ID)
	}) {
		return
	}
	if create {
		platform.JSON(w, 201, upstreamRegistration{in.ID, in.Identifier, credential})
		return
	}
	platform.JSON(w, 200, in)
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

type upstreamVersion struct {
	ID        int64             `json:"id"`
	CreatedAt time.Time         `json:"created_at"`
	Note      string            `json:"note"`
	Active    bool              `json:"active"`
	Config    contract.Upstream `json:"config"`
}

func (s *service) upstreamVersions(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" {
		return
	}
	list[upstreamVersion](w, r, s, `WITH configs AS (
  SELECT v.id, v.created_at, v.note, u.config, lag(u.config) OVER (ORDER BY v.id) AS previous
  FROM gateway.versions v
  CROSS JOIN LATERAL (
    SELECT item AS config FROM jsonb_array_elements(
      CASE WHEN jsonb_typeof(v.snapshot->'payload'->'upstreams')='array' THEN v.snapshot->'payload'->'upstreams' ELSE '[]'::jsonb END
    ) item WHERE item->>'id'=$1
  ) u
)
SELECT v.id, v.created_at, v.note, coalesce(v.id=a.version_id,false), v.config
FROM configs v CROSS JOIN gateway.active a
WHERE v.config IS DISTINCT FROM v.previous OR v.id=a.version_id
ORDER BY v.id DESC LIMIT 100`, id)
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
