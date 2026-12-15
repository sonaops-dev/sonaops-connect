package server

import (
	"context"
	"encoding/base64"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-openapi/internal/contract"
	"github.com/sonaops/sonaops-openapi/internal/platform"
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
	published := make(map[string]*contract.Upstream, len(snapshot.Upstreams))
	for i := range snapshot.Upstreams {
		item := &snapshot.Upstreams[i]
		published[item.ID] = item
	}
	refs, err := readUpstreamReferences(ctx, tx, snapshot.Routes)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT u.draft, u.enabled,
  coalesce((SELECT k.id::text FROM management.upstream_credentials k WHERE k.upstream_id=u.id AND k.state='active'),''),
  coalesce((SELECT k.id::text FROM management.upstream_credentials k WHERE k.upstream_id=u.id AND k.state='pending'),'')
FROM management.upstreams u ORDER BY u.name`)
	if err != nil {
		return nil, err
	}
	items := make([]upstreamView, 0)
	return pgx.AppendRows(items, rows, func(row pgx.CollectableRow) (upstreamView, error) {
		var item upstreamView
		err := row.Scan(&item.Upstream, &item.Enabled, &item.ActiveCredentialID, &item.PendingCredentialID)
		item.HasActiveCredential = item.ActiveCredentialID != ""
		item.PublishedConfig = published[item.ID]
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

func (s *service) saveUpstream(w http.ResponseWriter, r *http.Request, create bool) {
	var in contract.Upstream
	if !decode(w, r, &in) {
		return
	}
	if in.ID != "" {
		platform.Problem(w, 400, "The upstream ID is assigned by the platform")
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	in.Host = strings.ToLower(strings.TrimSpace(in.Host))
	if in.AllowCIDRs == nil {
		in.AllowCIDRs = []string{}
	}
	if err := in.Validate(); err != nil {
		platform.Problem(w, 400, err.Error())
		return
	}
	status, action := 200, "upstream.updated"
	if create {
		in.ID = platform.UUID()
		status, action = 201, "upstream.created"
	} else if in.ID = entityID(w, r); in.ID == "" {
		return
	}
	ctx := r.Context()
	if s.change(w, r, func(tx pgx.Tx) error {
		if create {
			if _, err := tx.Exec(ctx, "INSERT INTO management.upstreams(id,name,identifier,description,draft) VALUES($1,$2,$3,$4,$5)",
				in.ID, in.Name, in.Identifier, in.Description, in); err != nil {
				return err
			}
		} else {
			old, err := loadUpstreamDraft(ctx, tx, in.ID, true)
			if err != nil {
				return err
			}
			if old.Identifier != in.Identifier {
				return releaseFault{"The upstream identifier cannot be changed"}
			}
			if err := changed(tx.Exec(ctx, "UPDATE management.upstreams SET name=$2,description=$3,draft=$4 WHERE id=$1",
				in.ID, in.Name, in.Description, in)); err != nil {
				return err
			}
		}
		return audit(ctx, tx, action, in.ID)
	}) {
		platform.JSON(w, status, in)
	}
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
	keyID := platform.UUID()
	key := platform.GenerateUpstreamKey()
	defer clear(key)
	ciphertext, err := platform.SealUpstreamKey(s.masterKey, id, keyID, key)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	ctx := r.Context()
	if s.change(w, r, func(tx pgx.Tx) error {
		if _, err := loadUpstreamDraft(ctx, tx, id, true); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO management.upstream_credentials(id,upstream_id,ciphertext,state)
VALUES($1,$2,$3,'pending')`, keyID, id, ciphertext); err != nil {
			return err
		}
		return audit(ctx, tx, "upstream.credential_staged", id+"/"+keyID)
	}) {
		platform.JSON(w, 201, map[string]string{"id": keyID, "secret": base64.RawURLEncoding.EncodeToString(key)})
	}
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
