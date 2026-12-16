package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type apiSelection struct {
	APIID      string         `json:"api_id"`
	RevisionID string         `json:"revision_id"`
	Route      contract.Route `json:"route"`
}
type apiChangePreview struct {
	releaseComparison
	ID        string    `json:"id"`
	Revision  string    `json:"revision"`
	ExpiresAt time.Time `json:"expires_at"`
}
type apiChangeDocument struct {
	Snapshot contract.Snapshot `json:"snapshot"`
	Preview  apiChangePreview  `json:"preview"`
}

func configDigest(value any) (string, error) {
	raw, err := contract.CanonicalConfigJSON(value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}
func (s *service) planAPIChanges(w http.ResponseWriter, r *http.Request) {
	var in struct {
		APIIDs []string `json:"api_ids"`
	}
	if !decode(w, r, &in) {
		return
	}
	out, err := s.planSelectedAPIs(r.Context(), in.APIIDs)
	s.writeBundleResult(w, r, out, http.StatusCreated, err)
}
func mergeSelectedAPIs(current []contract.Route, selections []apiSelection) []contract.Route {
	byID := map[string]contract.Route{}
	for _, item := range current {
		byID[item.ID] = item
	}
	for _, item := range selections {
		byID[item.APIID] = item.Route
	}
	out := make([]contract.Route, 0, len(byID))
	for _, item := range byID {
		out = append(out, item)
	}
	slices.SortFunc(out, func(a, b contract.Route) int {
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
	return out
}
func (s *service) planSelectedAPIs(ctx context.Context, ids []string) (apiChangePreview, error) {
	var out apiChangePreview
	if len(ids) == 0 || len(ids) > 2000 {
		return out, bundleInputError("Select between one and 2000 APIs")
	}
	ids = slices.Clone(ids)
	slices.Sort(ids)
	ids = slices.Compact(ids)
	for _, id := range ids {
		if !platform.IsUUID(id) {
			return out, bundleInputError("Invalid API selection")
		}
	}
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	var versionID int64
	if err = tx.QueryRow(ctx, "SELECT coalesce(version_id,0) FROM gateway.active FOR SHARE").Scan(&versionID); err != nil {
		return out, err
	}
	snapshot, err := loadRelease(ctx, tx, versionID)
	if err != nil {
		return out, err
	}
	rows, err := tx.Query(ctx, draftRows+" WHERE a.id=ANY($1::uuid[]) AND a.enabled AND u.enabled ORDER BY a.id FOR SHARE OF a,u", ids)
	if err != nil {
		return out, err
	}
	drafts, err := collectDrafts(rows)
	if err != nil {
		return out, err
	}
	if len(drafts) != len(ids) {
		return out, bundleInputError("Every selected API and upstream must be enabled")
	}
	selections := make([]apiSelection, 0, len(drafts))
	compilerDigest := contract.CompilerDigest()
	for _, draft := range drafts {
		route := draft.Route
		if err = validateDraft(route); err != nil {
			return out, bundleInputError(err.Error())
		}

		if route.UpstreamRevision == "" {
			return out, bundleInputError("Publish and select an upstream revision first")
		}
		digest, err := draftRevision(route)
		if err != nil {
			return out, err
		}
		var revisionID string
		err = tx.QueryRow(ctx, "SELECT id::text FROM management.api_revisions WHERE api_id=$1 AND digest=$2 AND compiler_digest=$3", draft.ID, digest, compilerDigest).Scan(&revisionID)
		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, `INSERT INTO management.api_revisions(api_id,draft_generation,digest,definition,compiler_digest,actor_id)
VALUES($1,$2,$3,$4,$5,$6) RETURNING id::text`, draft.ID, draft.Generation, digest, storageRoute(route), compilerDigest, actor(ctx).ID).Scan(&revisionID)
		}
		if err != nil {
			return out, err
		}
		selections = append(selections, apiSelection{draft.ID, revisionID, route})
	}
	previous := snapshot.Routes
	snapshot.Routes = mergeSelectedAPIs(previous, selections)
	if err = validateReleaseRoutes(snapshot.Routes, snapshot.Upstreams); err != nil {
		return out, err
	}
	comparison, err := diffRoutes(previous, snapshot.Routes)
	if err != nil {
		return out, err
	}
	comparison.ActiveVersion = versionID
	out = apiChangePreview{releaseComparison: comparison, ID: platform.UUID(), ExpiresAt: time.Now().UTC().Add(30 * time.Minute)}
	evidenceDigest, _ := configDigest([]string{})
	out.Revision, err = configDigest(struct {
		ID         string
		Base       int64
		Snapshot   contract.Snapshot
		Selections []apiSelection
		Expires    time.Time
	}{out.ID, versionID, snapshot, selections, out.ExpiresAt})
	if err != nil {
		return out, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO management.change_sets(id,actor_id,base_version_id,digest,selections,preview,evidence_digest,expires_at)
VALUES($1,$2,nullif($3,0),$4,$5,$6,$7,$8)`, out.ID, actor(ctx).ID, versionID, out.Revision, selections, apiChangeDocument{snapshot, out}, evidenceDigest, out.ExpiresAt)
	if err != nil {
		return out, err
	}
	return out, tx.Commit(ctx)
}
func (s *service) publishAPIChanges(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" {
		return
	}
	var in bundlePublishInput
	if !decode(w, r, &in) {
		return
	}
	out, err := s.commitAPIChanges(r.Context(), id, in)
	s.writeBundleResult(w, r, out, http.StatusOK, err)
}
func (s *service) commitAPIChanges(ctx context.Context, id string, in bundlePublishInput) (releaseResult, error) {
	var out releaseResult
	if in.Revision == "" || len(in.Note) > 500 {
		return out, bundleInputError("Supply the reviewed revision and a release note up to 500 bytes")
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	var digest, status string
	var docRaw, selectionRaw []byte
	var base, published, generation int64
	var expired bool
	err = tx.QueryRow(ctx, `SELECT digest,status,preview,selections,coalesce(base_version_id,0),coalesce(published_version_id,0),coalesce(published_generation,0),expires_at<=now() FROM management.change_sets WHERE id=$1 FOR UPDATE`, id).
		Scan(&digest, &status, &docRaw, &selectionRaw, &base, &published, &generation, &expired)
	if err != nil {
		return out, err
	}
	if digest != in.Revision {
		return out, releaseFault{"The reviewed change set does not match"}
	}
	if status == "published" {
		return releaseResult{published, generation}, tx.Commit(ctx)
	}
	if expired {
		return out, releaseFault{"The release preview expired"}
	}
	var current int64
	if err = tx.QueryRow(ctx, "SELECT coalesce(version_id,0) FROM gateway.active FOR UPDATE").Scan(&current); err != nil {
		return out, err
	}
	if current != base {
		return out, releaseFault{"The active release changed; create a new preview"}
	}
	var doc apiChangeDocument
	var selections []apiSelection
	if err = json.Unmarshal(docRaw, &doc); err != nil {
		return out, err
	}
	if err = json.Unmarshal(selectionRaw, &selections); err != nil {
		return out, err
	}
	for _, item := range selections {
		var enabled bool
		if err = tx.QueryRow(ctx, "SELECT a.enabled AND u.enabled FROM management.apis a JOIN management.upstreams u ON u.id=a.upstream_id WHERE a.id=$1 FOR SHARE OF a,u", item.APIID).Scan(&enabled); err != nil {
			return out, err
		}
		if !enabled {
			return out, releaseFault{"Selected API or upstream was disabled; preview again"}
		}
	}
	live, err := loadRelease(ctx, tx, current)
	if err != nil {
		return out, err
	}
	before, _ := configDigest(live.Policy)
	after, _ := configDigest(doc.Snapshot.Policy)
	if before != after {
		return out, releaseFault{"Runtime policy changed; preview again"}
	}
	if err = validateReleaseRoutes(doc.Snapshot.Routes, doc.Snapshot.Upstreams); err != nil {
		return out, err
	}
	if err = persistRelease(ctx, tx, doc.Snapshot, in.Note, "api-change-set.published", id, &out); err != nil {
		return out, err
	}
	if _, err = tx.Exec(ctx, "UPDATE management.change_sets SET status='published',published_version_id=$2,published_generation=$3 WHERE id=$1", id, out.VersionID, out.Generation); err != nil {
		return out, err
	}
	if err = tx.Commit(ctx); err != nil {
		return out, err
	}
	s.notifyRelease(ctx, out)
	return out, nil
}
