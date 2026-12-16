package server

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type webhookProfileInput struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

type webhookProfileView struct {
	ID       string                  `json:"id"`
	Key      string                  `json:"key"`
	Name     string                  `json:"name"`
	Enabled  bool                    `json:"enabled"`
	Versions []webhookCredentialView `json:"versions"`
}

type webhookCredentialView struct {
	ID        string     `json:"id"`
	State     string     `json:"state"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

type webhookCredentialInput struct {
	Secret string `json:"secret"`
}

type webhookCredentialActivation struct {
	OverlapSeconds int `json:"overlap_seconds"`
}

func (s *service) listWebhookProfiles(w http.ResponseWriter, r *http.Request) {
	upstream := entityID(w, r)
	if upstream == "" {
		return
	}
	rows, err := s.DB.Query(r.Context(), `
SELECT p.id::text, p.key, p.name, p.enabled, coalesce((
 SELECT jsonb_agg(jsonb_strip_nulls(jsonb_build_object('id',c.id,'state',c.state,'expires_at',c.expires_at))
 ORDER BY c.created_at DESC, c.id DESC) FROM (
  SELECT id,state,expires_at,created_at FROM management.webhook_credentials
  WHERE profile_id=p.id ORDER BY created_at DESC,id DESC LIMIT 20
 ) c
), '[]'::jsonb)
FROM management.webhook_profiles p WHERE p.upstream_id=$1 ORDER BY p.key LIMIT 200`, upstream)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	profiles, err := pgx.CollectRows(rows, pgx.RowToStructByPos[webhookProfileView])
	if err != nil {
		s.fail(w, r, err)
		return
	}
	platform.JSON(w, http.StatusOK, append([]webhookProfileView{}, profiles...))
}

func (s *service) createWebhookProfile(w http.ResponseWriter, r *http.Request) {
	upstream := entityID(w, r)
	var form webhookProfileInput
	if upstream == "" || !decode(w, r, &form) {
		return
	}
	name, ok := trimmed(form.Name, 120)
	if !ok || !contract.ResourceKey(form.Key) {
		platform.Problem(w, 400, "Enter a webhook profile name and stable key")
		return
	}
	out := webhookProfileView{ID: platform.UUID(), Key: form.Key, Name: name, Enabled: true, Versions: []webhookCredentialView{}}
	if s.change(w, r, func(tx pgx.Tx) error {
		ctx := r.Context()
		if _, err := tx.Exec(ctx, `
INSERT INTO management.webhook_profiles(id,upstream_id,key,name) VALUES($1,$2,$3,$4)`, out.ID, upstream, out.Key, out.Name); err != nil {
			return err
		}
		return audit(ctx, tx, "webhook.profile.created", upstream+"/"+out.ID)
	}) {
		platform.JSON(w, http.StatusCreated, out)
	}
}

func (s *service) setWebhookProfileEnabled(w http.ResponseWriter, r *http.Request) {
	upstream, profile := entityID(w, r), chi.URLParam(r, "profileID")
	var form enabledInput
	if upstream == "" || !decode(w, r, &form) {
		return
	}
	if !platform.IsUUID(profile) || form.Enabled == nil {
		platform.Problem(w, 400, "Select a webhook profile and declare its status")
		return
	}
	if s.change(w, r, func(tx pgx.Tx) error {
		ctx := r.Context()
		if err := changed(tx.Exec(ctx, `UPDATE management.webhook_profiles SET enabled=$3 WHERE id=$1 AND upstream_id=$2`, profile, upstream, *form.Enabled)); err != nil {
			return err
		}
		return audit(ctx, tx, "webhook.profile.status", upstream+"/"+profile)
	}) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *service) stageWebhookCredential(w http.ResponseWriter, r *http.Request) {
	upstream, profile := entityID(w, r), chi.URLParam(r, "profileID")
	var form webhookCredentialInput
	if upstream == "" || !decode(w, r, &form, 4096) {
		return
	}
	secret, err := contract.ParseStandardWebhookSecret(form.Secret)
	defer clear(secret)
	if !platform.IsUUID(profile) || err != nil {
		platform.Problem(w, 400, "Supply a valid Standard Webhooks whsec_ key")
		return
	}
	credential := platform.UUID()
	sealed, err := platform.SealAuthSecret(s.masterKey, upstream, profile, credential, contract.WebhookCredentialKind, secret)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if s.change(w, r, func(tx pgx.Tx) error {
		ctx := r.Context()
		if err := lockWebhookProfile(ctx, tx, upstream, profile); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO management.webhook_credentials(id,profile_id,ciphertext,state) VALUES($1,$2,$3,'pending')`, credential, profile, sealed); err != nil {
			return err
		}
		return audit(ctx, tx, "webhook.credential.staged", profile+"/"+credential)
	}) {
		platform.JSON(w, http.StatusCreated, webhookCredentialView{ID: credential, State: "pending"})
	}
}

func lockWebhookProfile(ctx context.Context, tx pgx.Tx, upstream, profile string) error {
	var id string
	return tx.QueryRow(ctx, `SELECT id::text FROM management.webhook_profiles WHERE id=$1 AND upstream_id=$2 FOR UPDATE`, profile, upstream).Scan(&id)
}

func (s *service) activateWebhookCredential(w http.ResponseWriter, r *http.Request) {
	var form webhookCredentialActivation
	if !decode(w, r, &form) {
		return
	}
	if form.OverlapSeconds < 0 || form.OverlapSeconds > 3600 {
		platform.Problem(w, 400, "Choose a rotation overlap of up to one hour")
		return
	}
	s.changeWebhookCredential(w, r, &form.OverlapSeconds)
}

func (s *service) revokeWebhookCredential(w http.ResponseWriter, r *http.Request) {
	if decode(w, r, &struct{}{}) {
		s.changeWebhookCredential(w, r, nil)
	}
}

func (s *service) changeWebhookCredential(w http.ResponseWriter, r *http.Request, overlap *int) {
	upstream := entityID(w, r)
	profile, credential := chi.URLParam(r, "profileID"), chi.URLParam(r, "credentialID")
	if upstream == "" {
		return
	}
	if !platform.IsUUID(profile) || !platform.IsUUID(credential) {
		platform.Problem(w, 400, "Invalid webhook profile or credential")
		return
	}
	if s.change(w, r, func(tx pgx.Tx) error {
		ctx := r.Context()
		if err := lockWebhookProfile(ctx, tx, upstream, profile); err != nil {
			return err
		}
		var state string
		if err := tx.QueryRow(ctx, `SELECT state FROM management.webhook_credentials WHERE profile_id=$1 AND id=$2`, profile, credential).Scan(&state); err != nil {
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
UPDATE management.webhook_credentials SET state='revoked', expires_at=NULL
WHERE profile_id=$1 AND (state='retiring' OR (state='active' AND $2=0))`, profile, *overlap); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
UPDATE management.webhook_credentials SET state='retiring', expires_at=now()+$2*interval '1 second'
WHERE profile_id=$1 AND state='active'`, profile, *overlap); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE management.webhook_credentials SET state=$2,expires_at=NULL WHERE id=$1`, credential, next); err != nil {
			return err
		}
		return audit(ctx, tx, "webhook.credential."+next, profile+"/"+credential)
	}) {
		w.WriteHeader(http.StatusNoContent)
	}
}
