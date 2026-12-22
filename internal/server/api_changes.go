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
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type apiSelection struct {
	// Without a SourceID, the published APIID is also the working draft ID.
	SourceID         string         `json:"source_id,omitempty"`
	SourceGeneration int64          `json:"source_generation,omitempty"`
	APIID            string         `json:"api_id"`
	RevisionID       string         `json:"revision_id"`
	Route            contract.Route `json:"route"`
}

type apiChangePreview struct {
	APIVersions         []apiVersionDecision                    `json:"api_versions,omitempty"`
	Source              *bundleSource                           `json:"source,omitempty"`
	Service             *serviceChange                          `json:"service,omitempty"`
	Candidates          []changeCandidate                       `json:"candidates"`
	EffectiveGovernance map[string]contract.EffectiveGovernance `json:"effective_governance"`
	Kind                string                                  `json:"kind"`
	Name                string                                  `json:"name,omitempty"`
	Status              string                                  `json:"status"`
	BaseVersionID       int64                                   `json:"base_version_id"`
	Changes             []bundleChange                          `json:"changes,omitempty"`
	PublishedVersionID  int64                                   `json:"published_version_id,omitempty"`
	releaseComparison
	ID        string    `json:"id"`
	Revision  string    `json:"revision,omitempty"`
	ExpiresAt time.Time `json:"expires_at"`
}

type apiPlanInput struct {
	APIIDs []string `json:"api_ids"`
}

type apiChangeDocument struct {
	ConnectionProof string                `json:"connection_proof,omitempty"`
	RollbackSource  int64                 `json:"rollback_source,omitempty"`
	Kind            string                `json:"kind"`
	Bundle          *bundleChangeDocument `json:"bundle,omitempty"`
	Snapshot        contract.Snapshot     `json:"snapshot,omitzero"`
	Preview         apiChangePreview      `json:"preview"`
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
	var in apiPlanInput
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

	return contract.NormalizeSnapshot(contract.Snapshot{Routes: out}).Routes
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
		if err := s.requireResource(ctx, "releases:publish", "api", id); err != nil {
			return out, err
		}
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
	rows, err := tx.Query(ctx, draftRows+" WHERE a.id=ANY($1::uuid[]) AND a.enabled AND a.consumer_retired_at IS NULL AND u.enabled ORDER BY a.id FOR SHARE OF a,u", ids)
	if err != nil {
		return out, err
	}
	drafts, err := collectDrafts(rows)
	if err != nil {
		return out, err
	}
	if len(drafts) != len(ids) {
		return out, bundleInputError("Every selected API and service must be enabled")
	}
	selections := make([]apiSelection, 0, len(drafts))
	planner := newAPIVersionPlanner(snapshot.Routes)
	decisions := make([]apiVersionDecision, 0, len(drafts))
	for _, draft := range drafts {
		route := draft.Route
		route, err = s.schemaRoute(ctx, route)
		if err != nil {
			return out, err
		}
		if err = validateDraft(route); err != nil {
			return out, bundleInputError(err.Error())
		}

		selection, decision, err := planner.selectDraft(draft, route)
		if err != nil {
			return out, err
		}
		selections = append(selections, selection)
		decisions = append(decisions, decision)
	}
	selections, decisions, err = planner.versionTaskFamilies(selections, decisions, drafts)
	if err != nil {
		return out, err
	}
	for i, selection := range selections {
		if selection.SourceID != "" {
			err = authorizeVersionCreation(ctx, tx, "releases:publish", selection)
			if err == nil {
				err = authorizeVersionDraftReset(ctx, tx, planner.published[selection.SourceID], selection)
			}
		} else {
			selections[i].RevisionID, err = recordAPIRevision(ctx, tx, selection.Route, drafts[i].Generation)
		}
		if err != nil {
			return out, err
		}
	}
	snapshot.Routes = mergeSelectedAPIs(snapshot.Routes, selections)
	out, err = s.createAPIChangeSet(ctx, tx, platform.UUID(), versionID, snapshot, selections, "selected", nil, 0, decisions)
	if err != nil {
		return out, err
	}
	return out, tx.Commit(ctx)
}

func recordAPIRevision(ctx context.Context, tx pgx.Tx, route contract.Route, generation int64) (string, error) {
	digest, err := draftRevision(route)
	if err != nil {
		return "", err
	}
	var id string
	compiler := contract.CompilerDigest()
	err = tx.QueryRow(ctx, "SELECT id::text FROM management.api_revisions WHERE api_id=$1 AND digest=$2 AND compiler_digest=$3", route.ID, digest, compiler).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `INSERT INTO management.api_revisions(api_id,draft_generation,digest,definition,compiler_digest,actor_id)
VALUES($1,$2,$3,$4,$5,$6) RETURNING id::text`, route.ID, generation, digest, storageRoute(route), compiler, actor(ctx).ID).Scan(&id)
	}
	return id, err
}

func (s *service) createAPIChangeSet(ctx context.Context, tx pgx.Tx, id string, base int64, snapshot contract.Snapshot, selections []apiSelection, kind string, bundle *bundleChangeDocument, rollbackSource int64, decisions []apiVersionDecision) (apiChangePreview, error) {
	catalog, catalogErr := loadSchemaCatalog(ctx, tx, snapshot.Routes...)
	if catalogErr != nil {
		return apiChangePreview{}, catalogErr
	}
	snapshot.Schemas, catalogErr = contract.SchemaClosure(snapshot.Routes, appendCatalog(snapshot.Schemas, catalog))
	if catalogErr != nil {
		return apiChangePreview{}, catalogErr
	}
	snapshot = contract.NormalizeSnapshot(snapshot)
	var out apiChangePreview
	if err := validateReleaseRoutes(snapshot.Routes, snapshot.Services); err != nil {
		return out, err
	}
	if kind != "bundle" {
		if err := validatePublishedServiceMembership(ctx, tx, snapshot.Routes); err != nil {
			return out, err
		}
	}
	current, err := loadRelease(ctx, tx, base)
	if err != nil {
		return out, err
	}
	if err := validateChangedTaskGrants(ctx, tx, current.Routes, snapshot.Routes); err != nil {
		return out, err
	}
	if err := validateConsumerVersionChanges(ctx, tx, current.Routes, snapshot.Routes); err != nil {
		return out, err
	}
	comparison, err := diffRoutes(current.Routes, snapshot.Routes)
	if err != nil {
		return out, err
	}
	if err := checkPublicChanges(comparison); err != nil {
		if bundle != nil {
			if report := bundle.publicConflicts(comparison); report != nil {
				return out, report
			}
		}
		return out, err
	}
	for i := range comparison.Changed {
		item := &comparison.Changed[i]
		productChanged := slices.Contains(item.Fields, "product_id")
		if productChanged || item.Compatibility.Classification != contract.PublicCompatible {
			if err := tx.QueryRow(ctx, `SELECT
 (SELECT count(*) FROM management.application_apis WHERE api_id=$1),
 (SELECT count(*) FROM management.developer_api_permissions WHERE api_id=$1)`, item.ID).
				Scan(&item.AffectedApplications, &item.AffectedDevelopers); err != nil {
				return out, err
			}
		}
	}
	comparison.ActiveVersion = base
	if selections == nil {
		selections = []apiSelection{}
	}
	if kind != "selected" && kind != "bundle" && kind != "rollback" {
		return out, bundleInputError("Unknown change set kind")
	}
	out = apiChangePreview{Kind: kind, Status: "planned", BaseVersionID: base, releaseComparison: comparison, ID: id, APIVersions: decisions, ExpiresAt: time.Now().UTC().Add(30 * time.Minute).Truncate(time.Microsecond)}
	candidates, err := changeCandidates(current, snapshot, bundle)
	if err != nil {
		return out, err
	}
	out.Candidates = candidates
	sources := make(map[string]string, len(selections))
	for _, selection := range selections {
		sources[selection.APIID] = selection.SourceID
	}
	for i := range out.Candidates {
		out.Candidates[i].SourceAPI = sources[out.Candidates[i].APIID]
	}
	if bundle != nil {
		bundle.attachSuite(&out)
		out.Name = bundle.Name
		out.Changes = bundle.Changes
	}
	out.EffectiveGovernance = map[string]contract.EffectiveGovernance{}
	visible := map[string]bool{}
	if kind == "selected" {
		for _, selection := range selections {
			visible[selection.APIID] = true
		}
	}
	for _, candidate := range candidates {
		visible[candidate.APIID] = true
	}
	for _, route := range snapshot.Routes {
		for _, service := range snapshot.Services {
			if service.ID == route.ServiceID {
				resolved, err := contract.ResolveGovernance(snapshot.Policy, service, route, nil)
				if err != nil {
					return out, err
				}
				if visible[route.ID] {
					out.EffectiveGovernance[route.ID] = resolved
				}
				break
			}
		}
	}
	out.Revision, err = configDigest(struct {
		ID                        string
		Base                      int64
		Snapshot                  contract.Snapshot
		Selections                []apiSelection
		Compiler                  string
		CompatibilityRulesVersion int
		Kind                      string
		Expires                   time.Time
		Bundle                    *bundleChangeDocument
		RollbackSource            int64
	}{id, base, snapshot, selections, contract.CompilerDigest(), contract.PublicCompatibilityRulesVersion, kind, out.ExpiresAt, bundle, rollbackSource})
	if err != nil {
		return out, err
	}
	doc := apiChangeDocument{Kind: kind, Snapshot: snapshot, Preview: out, RollbackSource: rollbackSource}
	if bundle != nil {
		doc.Bundle = bundle
	}
	_, err = tx.Exec(ctx, `INSERT INTO management.change_sets(id,actor_id,base_version_id,digest,selections,preview,expires_at)
VALUES($1,$2,nullif($3,0),$4,$5,$6,$7)`, id, actor(ctx).ID, base, out.Revision, selections, doc, out.ExpiresAt)
	return out, err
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
	var digest, status, owner string
	var docRaw, selectionRaw []byte
	var base, published, generation int64
	var expired bool
	err = tx.QueryRow(ctx, `SELECT digest,status,actor_id::text,preview,selections,coalesce(base_version_id,0),coalesce(published_version_id,0),coalesce(published_generation,0),expires_at<=now() FROM management.change_sets WHERE id=$1 FOR UPDATE`, id).
		Scan(&digest, &status, &owner, &docRaw, &selectionRaw, &base, &published, &generation, &expired)
	if err != nil {
		return out, err
	}

	if owner != actor(ctx).ID {
		if err := requireLockedResource(ctx, tx, "releases:publish", "change_set", id); err != nil {
			return out, err
		}
	}
	if expired && status != "published" {
		return out, releaseFault{"The release preview expired"}
	}
	current, err := lockAPIPaths(ctx, tx)
	if err != nil {
		return out, err
	}
	if current != base && status != "published" {
		return out, releaseFault{"The active release changed; create a new preview"}
	}
	var doc apiChangeDocument
	var selections []apiSelection
	if err = json.Unmarshal(docRaw, &doc); err != nil {
		return out, err
	}
	doc.Snapshot = contract.NormalizeSnapshot(doc.Snapshot)
	if err = json.Unmarshal(selectionRaw, &selections); err != nil {
		return out, err
	}
	if doc.Kind == "rollback" {
		if actor(ctx).Role != "admin" && !hasManagementScopes(ctx, "releases:rollback") {
			return out, &pgconn.PgError{Code: "42501", Message: "Current rollback permission is required"}
		}
		if err = requireLockedResources(ctx, tx, "releases:rollback", "api", selectedReleaseIDs(selections)); err != nil {
			return out, err
		}
	}
	if doc.Kind == "service" {
		return out, releaseFault{"Confirm this preview through the service apply operation"}
	}
	if err = s.verifyCandidateReview(ctx, tx, id, digest, in.Revision, doc); err != nil {
		return out, err
	}
	if status == "published" {
		return releaseResult{published, generation}, tx.Commit(ctx)
	}
	if doc.Kind == "bundle" {
		selections, err = s.prepareBundleCommit(ctx, tx, doc.Bundle, id, base)
		if err != nil {
			return out, err
		}
	}
	if err := validatePublishedServiceMembership(ctx, tx, doc.Snapshot.Routes); err != nil {
		return out, err
	}
	selectedTargets := map[string]bool{}
	remaining := map[string]bool{}
	for _, route := range doc.Snapshot.Routes {
		remaining[route.ID] = true
	}
	for _, selection := range selections {
		if remaining[selection.APIID] {
			selectedTargets[selection.Route.ServiceID] = true
		}
	}
	for _, service := range doc.Snapshot.Services {
		if selectedTargets[service.ID] {
			if err = validateServiceCredentials(ctx, tx, service); err != nil {
				return out, err
			}
		}
	}
	if err = requireLockedResources(ctx, tx, "releases:publish", "api", selectedReleaseIDs(selections)); err != nil {
		return out, err
	}
	for _, item := range selections {
		if item.SourceID != "" {
			continue
		}
		var draftGeneration int64
		var enabled bool
		if err = tx.QueryRow(ctx, `SELECT a.draft_generation,a.enabled AND a.consumer_retired_at IS NULL AND u.enabled
FROM management.apis a JOIN management.services u ON u.id=$2 WHERE a.id=$1 FOR SHARE OF a,u`, item.APIID, item.Route.ServiceID).Scan(&draftGeneration, &enabled); err != nil {
			return out, err
		}
		if doc.Kind != "selected" {
			continue
		}
		if !enabled {
			return out, releaseFault{"Selected API or service was disabled; preview again"}
		}
		if draftGeneration != item.SourceGeneration {
			return out, releaseFault{"Selected API draft changed; preview again"}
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
	if err = validateReleaseRoutes(doc.Snapshot.Routes, doc.Snapshot.Services); err != nil {
		return out, err
	}
	if err = validateChangedTaskGrants(ctx, tx, live.Routes, doc.Snapshot.Routes); err != nil {
		return out, err
	}
	if err = validateConsumerVersionChanges(ctx, tx, live.Routes, doc.Snapshot.Routes); err != nil {
		return out, err
	}
	if doc.Preview.CompatibilityRulesVersion != contract.PublicCompatibilityRulesVersion {
		return out, releaseFault{"Public compatibility rules changed; preview again"}
	}
	changes, err := diffRoutes(live.Routes, doc.Snapshot.Routes)
	if err != nil {
		return out, err
	}
	if err = checkPublicChanges(changes); err != nil {
		return out, err
	}
	for _, item := range selections {
		if item.SourceID != "" {
			if err = s.commitNewAPIVersion(ctx, tx, live.Routes, item); err != nil {
				return out, err
			}
		}
	}
	beforeSnapshot, err := configDigest(live)
	if err != nil {
		return out, err
	}
	afterSnapshot, err := configDigest(doc.Snapshot)
	if err != nil {
		return out, err
	}
	if current > 0 && beforeSnapshot == afterSnapshot {
		if err = tx.QueryRow(ctx, "SELECT version_id,generation FROM gateway.active").Scan(&out.VersionID, &out.Generation); err != nil {
			return out, err
		}
	} else {
		kind := contract.ReleaseKind(doc.Kind)
		if kind == "selected" {
			kind = contract.ReleaseAPI
		}
		if err = persistRelease(ctx, tx, doc.Snapshot, in.Note, kind, "change-set.published", id, doc.RollbackSource, &out); err != nil {
			return out, err
		}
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

func selectedReleaseIDs(selections []apiSelection) []string {
	ids := make([]string, len(selections))
	for i, selection := range selections {
		ids[i] = selection.APIID
		if selection.SourceID != "" {
			ids[i] = selection.SourceID
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}
