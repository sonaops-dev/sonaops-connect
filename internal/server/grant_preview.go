package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type grantPreviewInput struct {
	APIIDs []string `json:"api_ids"`
}
type grantPreview struct {
	APIIDs               []string  `json:"api_ids"`
	Added                []string  `json:"added"`
	Removed              []string  `json:"removed"`
	AffectedApplications []string  `json:"affected_applications"`
	Generation           int64     `json:"generation"`
	Revision             string    `json:"revision"`
	ExpiresAt            time.Time `json:"expires_at"`
}

func buildGrantPreview(ctx context.Context, tx pgx.Tx, id string, ids []string, expires time.Time) (grantPreview, error) {
	p := grantPreview{APIIDs: slices.Clone(ids), Added: []string{}, Removed: []string{}, AffectedApplications: []string{}, ExpiresAt: expires}
	slices.Sort(p.APIIDs)
	var current []string
	if err := tx.QueryRow(ctx, `SELECT grant_generation,
 ARRAY(SELECT api_id::text FROM management.developer_api_permissions WHERE developer_id=$1 ORDER BY api_id)
 FROM management.developers WHERE id=$1`, id).Scan(&p.Generation, &current); err != nil {
		return p, err
	}
	var count int
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM management.apis WHERE id=ANY($1::uuid[])", ids).Scan(&count); err != nil {
		return p, err
	}
	if count != len(ids) {
		return p, bundleInputError("Unknown API IDs")
	}
	for _, api := range ids {
		if !slices.Contains(current, api) {
			p.Added = append(p.Added, api)
		}
	}
	for _, api := range current {
		if !slices.Contains(ids, api) {
			p.Removed = append(p.Removed, api)
		}
	}
	slices.Sort(p.Added)
	slices.Sort(p.Removed)
	if err := checkNewTaskGrants(ctx, tx, p.Added, p.APIIDs); err != nil {
		return p, err
	}
	err := tx.QueryRow(ctx, `SELECT ARRAY(SELECT DISTINCT application_id::text FROM management.application_apis
 WHERE developer_id=$1 AND api_id=ANY($2::uuid[]) ORDER BY application_id::text)`, id, p.Removed).Scan(&p.AffectedApplications)
	if err != nil {
		return p, err
	}
	p.Revision, err = configDigest(struct {
		Actor, Developer string
		Preview          grantPreview
	}{actor(ctx).ID, id, p})
	return p, err
}
func (s *service) previewDeveloperAPIs(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" {
		return
	}
	var in grantPreviewInput
	if !decode(w, r, &in) {
		return
	}
	if in.APIIDs == nil || !validAPIIDs(in.APIIDs) {
		platform.Problem(w, 400, "Select explicit API IDs")
		return
	}
	tx, err := s.DB.Begin(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	if err = lockDeveloper(r.Context(), tx, id, false); err != nil {
		s.fail(w, r, err)
		return
	}
	expires := time.Now().UTC().Add(10 * time.Minute).Truncate(time.Microsecond)
	p, err := buildGrantPreview(r.Context(), tx, id, in.APIIDs, expires)
	if err == nil {
		for _, api := range append(slices.Clone(p.APIIDs), p.Removed...) {
			if err = s.requireResource(r.Context(), "grants:write", "api", api); err != nil {
				break
			}
		}
	}
	if err == nil {
		_, err = tx.Exec(r.Context(), `INSERT INTO management.grant_previews(revision,actor,developer_id,generation,preview,expires_at)
 VALUES($1,$2,$3,$4,$5,$6)`, p.Revision, actor(r.Context()).ID, id, p.Generation, p, expires)
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		s.writeBundleResult(w, r, nil, 0, err)
		return
	}
	platform.JSON(w, 201, p)
}
func (s *service) verifyGrantPreview(ctx context.Context, tx pgx.Tx, id string, in developerGrantForm) error {
	if in.Generation < 1 || in.Revision == "" {
		return bundleInputError("Review an API grant preview before saving")
	}
	var raw []byte
	var expires time.Time
	var used bool
	err := tx.QueryRow(ctx, `SELECT preview,expires_at,used_at IS NOT NULL FROM management.grant_previews
 WHERE revision=$1 AND developer_id=$2 AND actor=$3 FOR UPDATE`, in.Revision, id, actor(ctx).ID).Scan(&raw, &expires, &used)
	if errors.Is(err, pgx.ErrNoRows) {
		return releaseFault{"Grant preview was not found"}
	}
	if err != nil {
		return err
	}
	if used || !time.Now().Before(expires) {
		return releaseFault{"Grant preview expired or was already used"}
	}
	var reviewed grantPreview
	if err = json.Unmarshal(raw, &reviewed); err != nil {
		return err
	}
	current, err := buildGrantPreview(ctx, tx, id, *in.APIIDs, expires)
	if err == nil {
		for _, api := range append(slices.Clone(current.APIIDs), current.Removed...) {
			if err = s.requireResource(ctx, "grants:write", "api", api); err != nil {
				break
			}
		}
	}
	if err != nil {
		return err
	}
	if current.Generation != in.Generation || current.Revision != in.Revision || !in.ExpiresAt.Equal(expires) {
		return releaseFault{"Grant selection or applications changed; review the grants again"}
	}
	_, err = tx.Exec(ctx, "UPDATE management.grant_previews SET used_at=now() WHERE revision=$1", in.Revision)
	return err
}
