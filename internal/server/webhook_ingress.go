package server

import (
	"context"
	"crypto/sha256"
	"net/http"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type inboundDraft struct {
	contract.InboundEndpoint
	Generation int64 `json:"generation,omitempty"`
}

type inboundView struct {
	inboundDraft
	ID                string                  `json:"id"`
	Enabled           bool                    `json:"enabled"`
	PendingChanges    bool                    `json:"pending_changes"`
	PublishedRevision string                  `json:"published_revision,omitempty"`
	Credentials       []webhookCredentialView `json:"credentials"`
}

type inboundID struct {
	ID string `json:"id"`
}

type inboundGeneration struct {
	Generation int64 `json:"generation"`
}

type inboundReceipt struct {
	EventID    string    `json:"event_id"`
	State      string    `json:"state"`
	RequestID  string    `json:"request_id"`
	RevisionID string    `json:"revision_id"`
	CreatedAt  time.Time `json:"created_at"`
	ExpiresAt  time.Time `json:"expires_at"`
	Attempts   int       `json:"attempts"`
}

func (s *service) inboundList(ctx context.Context) ([]inboundView, error) {
	rows, err := s.DB.Query(ctx, `
SELECT e.id::text,e.draft,e.enabled,e.generation,coalesce(e.published_revision::text,''),e.draft IS DISTINCT FROM r.definition,
 coalesce((SELECT jsonb_agg(jsonb_strip_nulls(jsonb_build_object('id',c.id,'state',c.state,'expires_at',c.expires_at,'created_at',c.created_at))
 ORDER BY c.created_at DESC,c.id DESC)
 FROM (SELECT id,state,expires_at,created_at FROM management.inbound_credentials WHERE endpoint_id=e.id
 ORDER BY (state='revoked'),created_at DESC,id DESC LIMIT 20) c),'[]'::jsonb)
FROM management.inbound_endpoints e LEFT JOIN management.inbound_revisions r ON r.id=e.published_revision
ORDER BY e.key`)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (inboundView, error) {
		var v inboundView
		err := row.Scan(&v.ID, &v.InboundEndpoint, &v.Enabled, &v.Generation, &v.PublishedRevision, &v.PendingChanges, &v.Credentials)
		return v, err
	})
	if err != nil {
		return nil, err
	}
	return filterResourceRows(ctx, s, "inbound:read", "inbound_endpoint", out, func(item inboundView) string { return item.ID })
}

func (s *service) listInbound(w http.ResponseWriter, r *http.Request) {
	out, err := s.inboundList(r.Context())
	s.writeBundleResult(w, r, out, 200, err)
}

func (s *service) receipts(ctx context.Context, id string) ([]inboundReceipt, error) {
	if !platform.IsUUID(id) {
		return nil, bundleInputError("Invalid endpoint")
	}
	if err := s.requireResource(ctx, "inbound:read", "inbound_endpoint", id); err != nil {
		return nil, err
	}
	rows, err := s.DB.Query(ctx, `
SELECT event_id,CASE WHEN accepted THEN 'accepted' WHEN leased_until IS NULL THEN 'failed'
 WHEN leased_until>now() THEN 'pending' ELSE 'unknown' END,request_id::text,revision_id::text,created_at,expires_at,attempts
FROM gateway.inbound_receipts WHERE endpoint_id=$1 AND expires_at>now() ORDER BY created_at DESC,event_id LIMIT 100`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[inboundReceipt])
}

func (s *service) listReceipts(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" {
		return
	}
	out, err := s.receipts(r.Context(), id)
	s.writeBundleResult(w, r, out, 200, err)
}

func lockInbound(ctx context.Context, tx pgx.Tx, scope, id string) error {
	if !platform.IsUUID(id) {
		return bundleInputError("Invalid endpoint")
	}
	if err := requireLockedResource(ctx, tx, scope, "inbound_endpoint", id); err != nil {
		return err
	}
	return tx.QueryRow(ctx, "SELECT id::text FROM management.inbound_endpoints WHERE id=$1 FOR UPDATE", id).Scan(&id)
}

func (s *service) saveInboundDraft(ctx context.Context, id string, d inboundDraft) (inboundID, error) {
	create := id == ""
	if create {
		id = platform.UUID()
	}
	if (create && d.Generation != 0) || (!create && d.Generation <= 0) {
		return inboundID{}, bundleInputError("Invalid draft generation")
	}
	if _, _, err := d.Compile(id); err != nil {
		return inboundID{}, bundleInputError(err.Error())
	}
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if err := requireLockedResource(ctx, tx, "services:read", "service", d.ServiceID); err != nil {
			return err
		}
		if create {
			if _, err := tx.Exec(ctx, `INSERT INTO management.inbound_endpoints(id,service_id,key,path,draft) VALUES($1,$2,$3,$4,$5)`, id, d.ServiceID, d.Key, d.Path, d.InboundEndpoint); err != nil {
				return err
			}
			return audit(ctx, tx, "inbound.created", id)
		}
		if err := lockInbound(ctx, tx, "inbound:write", id); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE management.inbound_endpoints SET draft=$5,generation=generation+1
 WHERE id=$1 AND service_id=$2 AND key=$3 AND path=$4 AND generation=$6`, id, d.ServiceID, d.Key, d.Path, d.InboundEndpoint, d.Generation)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return releaseFault{"Refresh the endpoint and preserve its key, path and service"}
		}
		return audit(ctx, tx, "inbound.saved", id)
	})
	return inboundID{id}, err
}

func (s *service) saveInbound(w http.ResponseWriter, r *http.Request) {
	var d inboundDraft
	var id string
	if r.Method == http.MethodPost {
		if !decode(w, r, &d.InboundEndpoint) {
			return
		}
	} else {
		if !decode(w, r, &d) {
			return
		}
		id = entityID(w, r)
		if id == "" {
			return
		}
	}
	out, err := s.saveInboundDraft(r.Context(), id, d)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if id == "" {
		platform.JSON(w, 201, out)
		return
	}
	w.WriteHeader(204)
}

func (s *service) setInboundEnabled(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	var form enabledInput
	if id == "" || !decode(w, r, &form) {
		return
	}
	if form.Enabled == nil {
		platform.Problem(w, 400, "Declare endpoint status")
		return
	}
	if s.change(w, r, func(tx pgx.Tx) error {
		ctx := r.Context()
		if err := lockInbound(ctx, tx, "inbound:write", id); err != nil {
			return err
		}
		if err := changed(tx.Exec(ctx, `UPDATE management.inbound_endpoints SET enabled=$2 WHERE id=$1`, id, *form.Enabled)); err != nil {
			return err
		}
		return audit(ctx, tx, "inbound.status", id)
	}) {
		w.WriteHeader(204)
	}
}

func (s *service) publishInboundRevision(ctx context.Context, id string, generation int64) (releaseResult, error) {
	var out releaseResult
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var base int64
		if err := tx.QueryRow(ctx, "SELECT coalesce(version_id,0) FROM gateway.active FOR UPDATE").Scan(&base); err != nil {
			return err
		}
		if err := lockInbound(ctx, tx, "inbound:publish", id); err != nil {
			return err
		}
		v := contract.InboundRevision{ID: id, Revision: platform.UUID()}
		var current int64
		var ready bool
		if err := tx.QueryRow(ctx, `SELECT draft,generation,enabled AND EXISTS(SELECT FROM management.inbound_credentials c WHERE c.endpoint_id=e.id AND state='active')
 AND EXISTS(SELECT FROM management.services u WHERE u.id=e.service_id AND u.enabled)
 FROM management.inbound_endpoints e WHERE id=$1`, id).Scan(&v.Definition, &current, &ready); err != nil {
			return err
		}
		if generation != current {
			return releaseFault{"Refresh the inbound draft before publishing"}
		}
		if !ready {
			return releaseFault{"Enable the endpoint and service and activate a signing key"}
		}
		if err := requireLockedResource(ctx, tx, "services:read", "service", v.Definition.ServiceID); err != nil {
			return err
		}
		snapshot, err := loadRelease(ctx, tx, base)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(snapshot.Services, func(u contract.Service) bool { return u.ID == v.Definition.ServiceID })
		if i < 0 {
			return releaseFault{"Publish the service first"}
		}
		if err := validateServiceCredentials(ctx, tx, snapshot.Services[i]); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO management.inbound_revisions(id,endpoint_id,definition,generation) VALUES($1,$2,$3,$4)`, v.Revision, id, v.Definition, current); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE management.inbound_endpoints SET published_revision=$2 WHERE id=$1`, id, v.Revision); err != nil {
			return err
		}
		snapshot.Inbound = slices.DeleteFunc(snapshot.Inbound, func(old contract.InboundRevision) bool { return old.ID == id })
		snapshot.Inbound = append(snapshot.Inbound, v)
		return persistReleaseKind(ctx, tx, snapshot, "Publish inbound webhook "+v.Definition.Key, "inbound", "inbound.published", id, &out)
	})
	if err == nil {
		s.notifyRelease(ctx, out)
	}
	return out, err
}

func (s *service) publishInbound(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	var in inboundGeneration
	if id == "" || !decode(w, r, &in) {
		return
	}
	out, err := s.publishInboundRevision(r.Context(), id, in.Generation)
	s.writeBundleResult(w, r, out, 200, err)
}

type webhookCredentialView struct {
	ID        string     `json:"id"`
	CreatedAt time.Time  `json:"created_at"`
	State     string     `json:"state"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

type webhookCredentialInput struct {
	Secret string `json:"secret"`
}

type webhookCredentialActivation struct {
	GraceSeconds *int `json:"grace_seconds"`
}

func (s *service) stageWebhookCredential(w http.ResponseWriter, r *http.Request) {
	endpoint := entityID(w, r)
	var form webhookCredentialInput
	if endpoint == "" || !decode(w, r, &form, 4096) {
		return
	}
	secret, err := contract.ParseStandardWebhookSecret(form.Secret)
	defer clear(secret)
	if !platform.IsUUID(endpoint) || err != nil {
		platform.Problem(w, 400, "Supply a valid Standard Webhooks whsec_ key")
		return
	}
	digest := sha256.Sum256(secret)
	credential := platform.UUID()
	sealed, err := platform.SealAuthSecret(s.masterKey, endpoint, endpoint, credential, contract.WebhookCredentialKind, secret)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if s.change(w, r, func(tx pgx.Tx) error {
		ctx := r.Context()
		if err := lockInbound(ctx, tx, "inbound:credentials", endpoint); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO management.inbound_credentials(id,endpoint_id,ciphertext,state,fingerprint) VALUES($1,$2,$3,'pending',$4)`, credential, endpoint, sealed, digest[:]); err != nil {
			return err
		}
		return audit(ctx, tx, "webhook.credential.staged", endpoint+"/"+credential)
	}) {
		platform.JSON(w, http.StatusCreated, inboundID{credential})
	}
}

func (s *service) activateWebhookCredential(w http.ResponseWriter, r *http.Request) {
	var form webhookCredentialActivation
	if !decode(w, r, &form) {
		return
	}
	if form.GraceSeconds == nil || *form.GraceSeconds < 0 || *form.GraceSeconds > 3600 {
		platform.Problem(w, 400, "Choose a rotation overlap of up to one hour")
		return
	}
	s.changeWebhookCredential(w, r, form.GraceSeconds)
}

func (s *service) revokeWebhookCredential(w http.ResponseWriter, r *http.Request) {
	if decode(w, r, &struct{}{}) {
		s.changeWebhookCredential(w, r, nil)
	}
}

func (s *service) changeWebhookCredential(w http.ResponseWriter, r *http.Request, overlap *int) {
	endpoint := entityID(w, r)
	credential := chi.URLParam(r, "credentialID")
	if endpoint == "" {
		return
	}
	if !platform.IsUUID(endpoint) || !platform.IsUUID(credential) {
		platform.Problem(w, 400, "Invalid webhook endpoint or credential")
		return
	}
	if s.change(w, r, func(tx pgx.Tx) error {
		ctx := r.Context()
		if err := lockInbound(ctx, tx, "inbound:credentials", endpoint); err != nil {
			return err
		}
		var state string
		if err := tx.QueryRow(ctx, `SELECT state FROM management.inbound_credentials WHERE endpoint_id=$1 AND id=$2`, endpoint, credential).Scan(&state); err != nil {
			return err
		}
		next := "revoked"
		if overlap != nil {
			next = "active"
			if state == next {
				return nil
			}
			if state != "pending" {
				return releaseFault{"Only a pending webhook key can be activated"}
			}
			if _, err := tx.Exec(ctx, `
UPDATE management.inbound_credentials SET state='revoked', expires_at=NULL
WHERE endpoint_id=$1 AND (state='retiring' OR (state='active' AND $2=0))`, endpoint, *overlap); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
UPDATE management.inbound_credentials SET state='retiring', expires_at=now()+$2*interval '1 second'
WHERE endpoint_id=$1 AND state='active'`, endpoint, *overlap); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE management.inbound_credentials SET state=$2,expires_at=NULL WHERE id=$1`, credential, next); err != nil {
			return err
		}
		return audit(ctx, tx, "webhook.credential."+next, endpoint+"/"+credential)
	}) {
		w.WriteHeader(http.StatusNoContent)
	}
}
