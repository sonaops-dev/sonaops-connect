package server

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type upstreamChange struct {
	Regression      *regressionPlan    `json:"regression,omitempty"`
	ID              string             `json:"id"`
	Generation      int64              `json:"generation"`
	Current         *contract.Upstream `json:"current"`
	Proposed        contract.Upstream  `json:"proposed"`
	AffectedInbound []routeChange      `json:"affected_inbound,omitempty"`
	AffectedAPIs    []routeChange      `json:"affected_apis"`
	Probe           *upstreamProbe     `json:"probe,omitempty"`
}

type upstreamDraftInput struct {
	Generation int64 `json:"generation"`
}

type upstreamApplyInput struct {
	PreviewID string `json:"preview_id"`
	Note      string `json:"note"`
}

type upstreamRestoreInput struct {
	Generation int64 `json:"generation"`
	RecordID   int64 `json:"record_id"`
}

func (s *service) previewUpstreamApply(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	var in upstreamDraftInput
	if id == "" || !decode(w, r, &in) {
		return
	}
	out, err := s.planUpstreamApply(r.Context(), id, in.Generation)
	status := http.StatusCreated
	if out.Status == "failed" {
		status = http.StatusOK
	}
	s.writeBundleResult(w, r, out, status, err)
}

func (s *service) applyUpstream(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	var in upstreamApplyInput
	if id == "" || !decode(w, r, &in) {
		return
	}
	out, err := s.commitUpstreamApply(r.Context(), id, in)
	s.writeBundleResult(w, r, out, http.StatusOK, err)
}

// Upstream impact authorization uses the upstream application scope for
// the resource itself and each affected API. Read grants cover preview details.
func authorizeUpstreamImpact(ctx context.Context, tx pgx.Tx, id string, affected []routeChange) error {
	if err := requireLockedResource(ctx, tx, "upstreams:apply", "upstream", id); err != nil {
		return err
	}
	if actor(ctx).Role == "admin" {
		return nil
	}
	// A changed target could redirect signed endpoint traffic even when no API uses it.
	var inbound []string
	if err := tx.QueryRow(ctx, `SELECT ARRAY(SELECT id::text FROM management.inbound_endpoints
 WHERE upstream_id=$1 AND published_revision IS NOT NULL ORDER BY id)`, id).Scan(&inbound); err != nil {
		return err
	}
	for _, endpoint := range inbound {
		for _, scope := range []string{"inbound:read", "inbound:publish"} {
			if err := requireLockedResource(ctx, tx, scope, "inbound_endpoint", endpoint); err != nil {
				return err
			}
		}
	}
	if len(affected) == 0 {
		return nil
	}
	denied := &pgconn.PgError{Code: "42501", Message: "Access to all published upstream references is required"}
	if !hasManagementScopes(ctx, "apis:read", "apis:simulate") {
		return denied
	}
	ids := make([]string, 0, len(affected))
	for _, api := range affected {
		ids = append(ids, api.ID)
	}
	rows, err := tx.Query(ctx, `SELECT p.scope FROM management.resource_permissions p
 WHERE p.actor_type=$1 AND p.actor_key=$2 AND p.resource_kind='api'
 AND p.scope IN ('apis:read','apis:simulate','upstreams:apply') AND p.resource_id=ANY($3::uuid[]) FOR SHARE`,
		managementAccess(ctx).ActorType(), actor(ctx).ID, ids)
	if err != nil {
		return err
	}
	scopes, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	if len(scopes) != 3*len(ids) {
		return denied
	}
	return nil
}

func readUpstreamChange(ctx context.Context, db resourceReader, id string, lock bool) (upstreamChange, int64, error) {
	change := upstreamChange{ID: id, AffectedAPIs: []routeChange{}}
	var base int64
	query := `SELECT u.draft,u.draft_generation,r.definition,coalesce(a.version_id,0)
 FROM management.upstreams u CROSS JOIN gateway.active a
 LEFT JOIN management.upstream_revisions r ON r.id=u.published_revision_id WHERE u.id=$1`
	if lock {
		query += " FOR UPDATE OF u"
	}
	err := db.QueryRow(ctx, query, id).Scan(&change.Proposed, &change.Generation, &change.Current, &base)
	return change, base, err
}

func upstreamConnection(config contract.Upstream) contract.Upstream {
	config.Revision = ""
	config.Governance = nil
	config.BreakerFailures, config.BreakerCooldownMS = 0, 0
	return config
}

func connectionChanged(config upstreamChange) (bool, error) {
	if config.Current == nil {
		return true, nil
	}
	return differentConfig(upstreamConnection(*config.Current), upstreamConnection(config.Proposed))
}

func differentConfig(before, after any) (bool, error) {
	left, err := configDigest(before)
	if err != nil {
		return false, err
	}
	right, err := configDigest(after)
	return left != right, err
}

func upstreamConnectionProof(ctx context.Context, db resourceReader, u contract.Upstream) (string, error) {
	tlsProfile := ""
	if u.ClientTLS != nil {
		tlsProfile = u.ClientTLS.ProfileID
	}
	var active []string
	err := db.QueryRow(ctx, `SELECT ARRAY(
 SELECT c.id::text FROM management.upstream_auth_profiles p JOIN management.upstream_auth_credentials c ON c.profile_id=p.id
 WHERE p.upstream_id=$1 AND p.enabled AND p.id::text IN ($2,$3)
 AND c.state='active' AND (c.expires_at IS NULL OR c.expires_at > now())
 UNION SELECT k.id::text FROM management.upstream_credentials k
 WHERE $4 AND k.upstream_id=$1 AND k.state='active' ORDER BY 1)`,
		u.ID, u.Authentication.ProfileID, tlsProfile, u.CallerIdentity.Type == "signed_jwt").Scan(&active)
	if err != nil {
		return "", err
	}
	return configDigest(struct {
		Connection  contract.Upstream
		Credentials []string
	}{upstreamConnection(u), active})
}

func setUpstreamInSnapshot(snapshot *contract.Snapshot, config contract.Upstream) {
	for i := range snapshot.Upstreams {
		if snapshot.Upstreams[i].ID == config.ID {
			snapshot.Upstreams[i] = config
			return
		}
	}
	snapshot.Upstreams = append(snapshot.Upstreams, config)
}

func (s *service) checkUpstreamImpact(ctx context.Context, tx pgx.Tx, snapshot contract.Snapshot, change *upstreamChange) (map[string]contract.EffectiveGovernance, error) {
	var affected []contract.Route
	for _, route := range snapshot.Routes {
		if route.UpstreamID != change.ID {
			continue
		}
		affected = append(affected, route)
		change.AffectedAPIs = append(change.AffectedAPIs, routeChange{ID: route.ID, Name: route.Name, Method: route.Method, Path: route.Path})
	}
	if err := authorizeUpstreamImpact(ctx, tx, change.ID, change.AffectedAPIs); err != nil {
		return nil, err
	}
	if err := contract.ValidateTaskFamilies(snapshot.Routes); err != nil {
		return nil, releaseFault{err.Error()}
	}
	effective := make(map[string]contract.EffectiveGovernance, len(affected))
	for _, route := range affected {
		if err := contract.ValidateRouteUpstream(route, change.Proposed); err != nil {
			return nil, releaseFault{err.Error()}
		}
		resolved, err := contract.ResolveGovernance(snapshot.Policy, change.Proposed, route, nil)
		if err != nil {
			return nil, releaseFault{err.Error()}
		}
		effective[route.ID] = resolved
	}
	for _, v := range snapshot.Inbound {
		if v.Definition.UpstreamID != change.ID {
			continue
		}
		if change.Proposed.CallerIdentity.Type != "signed_jwt" {
			return nil, releaseFault{"Inbound webhook endpoints require signed caller identity"}
		}
		route, _, err := v.Definition.Compile(v.ID)
		if err != nil {
			return nil, releaseFault{err.Error()}
		}
		if err := contract.ValidateRouteUpstream(route, change.Proposed); err != nil {
			return nil, releaseFault{err.Error()}
		}
		resolved, err := contract.ResolveGovernance(snapshot.Policy, change.Proposed, route, nil)
		if err != nil {
			return nil, releaseFault{err.Error()}
		}
		effective[v.ID] = resolved
		change.AffectedInbound = append(change.AffectedInbound, routeChange{ID: v.ID, Name: route.Name, Method: route.Method, Path: route.Path})
	}
	if change.Probe != nil {
		if err := validateUpstreamCredentials(ctx, tx, change.Proposed); err != nil {
			return nil, err
		}
	}
	return effective, nil
}

func (s *service) planUpstreamApply(ctx context.Context, id string, generation int64) (apiChangePreview, error) {
	var out apiChangePreview
	if err := s.requireResource(ctx, "upstreams:apply", "upstream", id); err != nil {
		return out, err
	}
	change, base, err := readUpstreamChange(ctx, s.DB, id, false)
	if err != nil {
		return out, err
	}
	if change.Generation != generation {
		return out, releaseFault{"The upstream configuration changed; reload and preview again"}
	}
	if err := change.Proposed.Validate(); err != nil {
		return out, bundleInputError(err.Error())
	}
	if change.Current != nil {
		changed, err := differentConfig(*change.Current, change.Proposed)
		if err != nil {
			return out, err
		}
		if !changed {
			return out, releaseFault{"The saved configuration is already applied"}
		}
	}
	networkChanged, err := connectionChanged(change)
	if err != nil {
		return out, err
	}
	proof, err := upstreamConnectionProof(ctx, s.DB, change.Proposed)
	if err != nil {
		return out, err
	}
	// Outbound validation runs before the transaction acquires any publication locks.
	if networkChanged {
		if err := s.authorizeUpstreamProbe(ctx, id, base); err != nil {
			return out, err
		}
		result, err := s.probeUpstreamConfiguration(ctx, change.Proposed)
		if err != nil {
			return out, err
		}
		change.Probe = &result
		if result.Code != "ok" {
			return apiChangePreview{
				Kind: "upstream", Status: "failed", Upstream: &change, Candidates: []changeCandidate{},
				EffectiveGovernance: map[string]contract.EffectiveGovernance{},
				releaseComparison:   releaseComparison{ValidationError: "Connection check failed"},
			}, nil
		}
	}

	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	var active int64
	if err = tx.QueryRow(ctx, "SELECT coalesce(version_id,0) FROM gateway.active FOR SHARE").Scan(&active); err != nil {
		return out, err
	}
	if active != base {
		return out, releaseFault{"The active release changed; preview again"}
	}
	if err := checkUpstreamPreview(ctx, tx, change, proof); err != nil {
		return out, err
	}
	snapshot, err := loadRelease(ctx, tx, base)
	if err != nil {
		return out, err
	}
	setUpstreamInSnapshot(&snapshot, change.Proposed)
	effective, err := s.checkUpstreamImpact(ctx, tx, snapshot, &change)
	if err != nil {
		return out, err
	}
	if len(change.AffectedAPIs) > 0 {
		proposed := change.Proposed
		proposed.Revision = proof
		setUpstreamInSnapshot(&snapshot, proposed)
		if _, err = contract.EncodeSnapshot(snapshot); err != nil {
			return out, releaseFault{err.Error()}
		}
		change.Regression, err = s.regressionManifest(ctx, tx, &change, snapshot)
		if err != nil {
			return out, err
		}
	}
	out = apiChangePreview{
		ID: platform.UUID(), Kind: "upstream", Status: "planned", BaseVersionID: base,
		ExpiresAt: time.Now().UTC().Add(15 * time.Minute), Upstream: &change, Candidates: []changeCandidate{},
		EffectiveGovernance: effective,
	}
	digest, err := configDigest(struct {
		ID     string
		Base   int64
		Change upstreamChange
	}{out.ID, base, change})
	if err != nil {
		return out, err
	}
	out.Revision = digest
	doc := apiChangeDocument{Kind: out.Kind, Preview: out, ConnectionProof: proof}
	if _, err := tx.Exec(ctx, `INSERT INTO management.change_sets(id,actor_id,base_version_id,digest,selections,preview,expires_at)
 VALUES($1,$2,nullif($3,0),$4,'[]',$5,$6)`, out.ID, actor(ctx).ID, base, digest, doc, out.ExpiresAt); err != nil {
		return out, err
	}
	return out, tx.Commit(ctx)
}

// Authorize the published impact before probing, then repeat the check under
// the publication lock. The short preliminary transaction never makes HTTP calls.
func (s *service) authorizeUpstreamProbe(ctx context.Context, id string, base int64) error {
	if actor(ctx).Role == "admin" {
		return nil
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT route->>'id' FROM gateway.versions,
 jsonb_array_elements(snapshot->'payload'->'routes') route WHERE id=$1 AND route->>'upstream_id'=$2`, base, id)
	if err != nil {
		return err
	}
	impact, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (routeChange, error) {
		var api routeChange
		err := row.Scan(&api.ID)
		return api, err
	})
	if err != nil {
		return err
	}
	if err = authorizeUpstreamImpact(ctx, tx, id, impact); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func checkUpstreamPreview(ctx context.Context, tx pgx.Tx, change upstreamChange, expectedProof string) error {
	current, _, err := readUpstreamChange(ctx, tx, change.ID, true)
	if err != nil {
		return err
	}
	changed, err := differentConfig(current.Proposed, change.Proposed)
	if err != nil {
		return err
	}
	if changed || current.Generation != change.Generation {
		return releaseFault{"The upstream settings changed; preview again"}
	}
	var profileIDs []string
	if profile := current.Proposed.Authentication.ProfileID; profile != "" {
		profileIDs = append(profileIDs, profile)
	}
	if tls := current.Proposed.ClientTLS; tls != nil {
		profileIDs = append(profileIDs, tls.ProfileID)
	}
	if _, err := tx.Exec(ctx, `SELECT id FROM management.upstream_auth_profiles WHERE id=ANY($1::uuid[]) ORDER BY id FOR SHARE`, profileIDs); err != nil {
		return err
	}
	proof, err := upstreamConnectionProof(ctx, tx, current.Proposed)
	if err != nil {
		return err
	}
	if proof != expectedProof {
		return releaseFault{"Active credentials changed; preview again"}
	}

	return nil
}

func (s *service) commitUpstreamApply(ctx context.Context, id string, in upstreamApplyInput) (releaseResult, error) {
	var out releaseResult
	if !platform.IsUUID(in.PreviewID) || len(in.Note) > 500 {
		return out, bundleInputError("Select a preview and use a note of up to 500 bytes")
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	var doc apiChangeDocument
	var base int64
	var expired bool
	err = tx.QueryRow(ctx, `SELECT preview,coalesce(base_version_id,0),expires_at<=now(),
 coalesce(published_version_id,0),coalesce(published_generation,0)
 FROM management.change_sets WHERE id=$1 AND actor_id=$2 AND preview->>'kind'='upstream' FOR UPDATE`,
		in.PreviewID, actor(ctx).ID).Scan(&doc, &base, &expired, &out.VersionID, &out.Generation)
	if err != nil {
		return out, err
	}
	change := doc.Preview.Upstream
	if change == nil || change.ID != id {
		return out, pgx.ErrNoRows
	}
	if err := authorizeUpstreamImpact(ctx, tx, id, change.AffectedAPIs); err != nil {
		return out, err
	}
	if out.VersionID > 0 {
		return out, tx.Commit(ctx)
	}
	if expired {
		return out, releaseFault{"The configuration preview expired"}
	}
	var active int64
	if err := tx.QueryRow(ctx, "SELECT coalesce(version_id,0) FROM gateway.active FOR UPDATE").Scan(&active); err != nil {
		return out, err
	}
	if active != base {
		return out, releaseFault{"The active release changed; preview again"}
	}
	if err := checkUpstreamPreview(ctx, tx, *change, doc.ConnectionProof); err != nil {
		return out, err
	}
	snapshot, err := loadRelease(ctx, tx, base)
	if err != nil {
		return out, err
	}
	if len(change.AffectedAPIs) > 0 {
		if err = s.requireRegression(ctx, tx, doc.Preview, snapshot); err != nil {
			return out, err
		}
	}
	config := change.Proposed
	if change.Probe != nil {
		if err := validateUpstreamCredentials(ctx, tx, config); err != nil {
			return out, err
		}
	}
	digest, err := configDigest(config)
	if err != nil {
		return out, err
	}
	err = tx.QueryRow(ctx, "SELECT id::text FROM management.upstream_revisions WHERE upstream_id=$1 AND digest=$2", id, digest).Scan(&config.Revision)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `INSERT INTO management.upstream_revisions(upstream_id,draft_generation,digest,definition,actor_id)
 VALUES($1,$2,$3,$4,$5) RETURNING id::text`, id, change.Generation, digest, change.Proposed, actor(ctx).ID).Scan(&config.Revision)
	}
	if err != nil {
		return out, err
	}
	setUpstreamInSnapshot(&snapshot, config)
	if err = persistReleaseKind(ctx, tx, snapshot, strings.TrimSpace(in.Note), "upstream", "upstream.applied", id, &out); err != nil {
		return out, err
	}
	if _, err = tx.Exec(ctx, "UPDATE management.upstreams SET published_revision_id=$2 WHERE id=$1", id, config.Revision); err != nil {
		return out, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO management.upstream_applications(release_id,upstream_id,config_id) VALUES($1,$2,$3)`, out.VersionID, id, config.Revision); err != nil {
		return out, err
	}
	if _, err = tx.Exec(ctx, "UPDATE management.change_sets SET status='published',published_version_id=$2,published_generation=$3 WHERE id=$1", in.PreviewID, out.VersionID, out.Generation); err != nil {
		return out, err
	}
	if err = tx.Commit(ctx); err != nil {
		return out, err
	}
	s.notifyRelease(ctx, out)
	return out, nil
}
func (s *service) restoreUpstreamConfig(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	var in upstreamRestoreInput
	if id == "" || !decode(w, r, &in) {
		return
	}
	if in.RecordID < 1 || in.Generation < 1 {
		platform.Problem(w, http.StatusBadRequest, "Select an upstream change record and supply the current generation")
		return
	}
	ctx := r.Context()
	err := s.restoreUpstreamDraft(ctx, id, in)
	s.writeBundleResult(w, r, struct{}{}, http.StatusOK, err)
}

func (s *service) restoreUpstreamDraft(ctx context.Context, id string, in upstreamRestoreInput) error {
	for _, scope := range []string{"upstreams:restore", "upstreams:write"} {
		if err := s.requireResource(ctx, scope, "upstream", id); err != nil {
			return err
		}
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var config contract.Upstream
	if err = tx.QueryRow(ctx, `SELECT r.definition FROM management.upstream_applications a
 JOIN management.upstream_revisions r ON r.id=a.config_id
 WHERE a.release_id=$1 AND a.upstream_id=$2`, in.RecordID, id).Scan(&config); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE management.upstreams SET draft=$3
 WHERE id=$1 AND draft_generation=$2`, id, in.Generation, config)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return releaseFault{"The upstream configuration changed; reload before restoring the record"}
	}
	if err = audit(ctx, tx, "upstream.restored-draft", id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
