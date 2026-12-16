package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type apiImportPlanInput struct {
	Source           importInput          `json:"source"`
	UpstreamRevision string               `json:"upstream_revision"`
	Selections       []apiImportSelection `json:"selections"`
}

type apiImportSelection struct {
	CandidateID         string         `json:"candidate_id"`
	Key                 string         `json:"key"`
	Route               contract.Route `json:"route"`
	ConfirmPublicFields bool           `json:"confirm_public_fields"`
}

type apiImportDraft struct {
	CandidateID string         `json:"candidate_id"`
	Key         string         `json:"key"`
	Route       contract.Route `json:"route"`
}

type apiImportPlan struct {
	Digest           string           `json:"digest"`
	UpstreamRevision string           `json:"upstream_revision"`
	Drafts           []apiImportDraft `json:"drafts"`
}

type apiImportApply struct {
	Plan   apiImportPlanInput `json:"plan"`
	Digest string             `json:"digest"`
}

func (s *service) importAPIPlan(w http.ResponseWriter, r *http.Request) {
	var in apiImportPlanInput
	if !decode(w, r, &in, 8<<20) {
		return
	}
	out, err := s.planAPIImport(r.Context(), in)
	s.writeBundleResult(w, r, out, http.StatusOK, err)
}

func (s *service) importAPIApply(w http.ResponseWriter, r *http.Request) {
	var in apiImportApply
	if !decode(w, r, &in, 8<<20) {
		return
	}
	out, err := s.applyAPIImport(r.Context(), in)
	s.writeBundleResult(w, r, out, http.StatusCreated, err)
}

func selectImportDrafts(in apiImportPlanInput, candidates []importCandidate) ([]apiImportDraft, error) {
	if len(in.Selections) == 0 || len(in.Selections) > 100 || !platform.IsUUID(in.UpstreamRevision) {
		return nil, bundleInputError("Select up to 100 operations and the published upstream revision")
	}
	byID := make(map[string]importCandidate, len(candidates))
	for _, candidate := range candidates {
		byID[candidate.ID] = candidate
	}
	drafts := make([]apiImportDraft, 0, len(in.Selections))
	seenIDs, seenKeys, seenRoutes := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, selection := range in.Selections {
		candidate, found := byID[selection.CandidateID]
		if !found || seenIDs[candidate.ID] || candidate.Status == "unsupported" || candidate.Status == "conflict" {
			return nil, bundleInputError("Select known, supported operations with no duplicate selections")
		}
		if !selection.ConfirmPublicFields || !contract.ResourceKey(selection.Key) || seenKeys[selection.Key] {
			return nil, bundleInputError("Assign each operation a unique stable key and explicitly approve its public fields")
		}
		r := selection.Route
		if r.ID != "" || r.Group != "" || len(r.SchemaCatalog) > 0 ||
			r.GroupID != in.Source.GroupID || r.UpstreamID != in.Source.UpstreamID ||
			(r.UpstreamRevision != "" && r.UpstreamRevision != in.UpstreamRevision) ||
			r.Method != candidate.Source.Method || r.UpstreamMethod != candidate.Source.Method || r.UpstreamPath != candidate.Source.Path {
			return nil, bundleInputError("An imported operation must retain its source method, upstream path and selected scope")
		}
		if candidate.Route.PublicResponse.Format == "sse" && r.PublicResponse.Format != "sse" {
			return nil, bundleInputError("An SSE operation needs explicit event mappings and stream policy")
		}
		if candidate.requiresBody && r.UpstreamRequest.Format == "none" {
			return nil, bundleInputError("Provide an explicit upstream request body contract")
		}
		if candidate.requiresResponse && r.PublicResponse.Schema == nil && r.PublicResponse.Raw == nil {
			return nil, bundleInputError("Provide an explicit success response contract")
		}
		for name := range candidate.Route.PublicResponse.Events {
			if _, exists := r.PublicResponse.Events[name]; !exists {
				return nil, bundleInputError("Provide an explicit upstream mapping for every declared event")
			}
		}
		if err := candidate.validateExtensions(r); err != nil {
			return nil, bundleInputError(err.Error())
		}
		r.UpstreamRevision = in.UpstreamRevision
		r.Name = strings.TrimSpace(r.Name)
		shape := contract.Shape(r)
		if seenRoutes[shape] {
			return nil, releaseFault{"Selected operations have conflicting public route shapes"}
		}
		seenIDs[candidate.ID], seenKeys[selection.Key], seenRoutes[shape] = true, true, true
		drafts = append(drafts, apiImportDraft{candidate.ID, selection.Key, r})
	}
	slices.SortFunc(drafts, func(a, b apiImportDraft) int { return strings.Compare(a.CandidateID, b.CandidateID) })
	return drafts, nil
}

func (s *service) planAPIImport(ctx context.Context, in apiImportPlanInput) (apiImportPlan, error) {
	candidates, err := analyzeAPIDocument(in.Source)
	if err != nil {
		return apiImportPlan{}, bundleInputError(err.Error())
	}
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return apiImportPlan{}, err
	}
	defer tx.Rollback(ctx)
	out, err := prepareAPIImport(ctx, tx, in, candidates)
	return out, apiImportConflict(err)
}

func prepareAPIImport(ctx context.Context, tx pgx.Tx, in apiImportPlanInput, candidates []importCandidate) (apiImportPlan, error) {
	var out apiImportPlan
	drafts, err := selectImportDrafts(in, candidates)
	if err != nil {
		return out, err
	}
	if err := requireResourceWith(ctx, tx.QueryRow, "apis:write", "api_group", in.Source.GroupID); err != nil {
		return out, err
	}
	if err := requireResourceWith(ctx, tx.QueryRow, "apis:write", "upstream", in.Source.UpstreamID); err != nil {
		return out, err
	}
	var groupID string
	if err := tx.QueryRow(ctx, "SELECT id::text FROM management.api_groups WHERE id=$1 FOR SHARE", in.Source.GroupID).Scan(&groupID); err != nil {
		return out, err
	}
	var upstream contract.Upstream
	err = tx.QueryRow(ctx, `SELECT u.published_revision_id::text,r.definition
FROM management.upstreams u JOIN management.upstream_revisions r ON r.id=u.published_revision_id
WHERE u.id=$1 AND u.enabled FOR SHARE OF u`, in.Source.UpstreamID).Scan(&out.UpstreamRevision, &upstream)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && in.UpstreamRevision != out.UpstreamRevision {
		return out, releaseFault{"The upstream's published revision changed or is unavailable. Select its current published revision and preview again."}
	}
	if err != nil {
		return out, err
	}
	taskRoutes := make([]contract.Route, 0, len(drafts))
	for i := range drafts {
		draft := &drafts[i]
		route, err := schemaRouteWith(ctx, tx, draft.Route)
		if err != nil {
			return out, err
		}
		if err := validateDraft(route); err != nil {
			return out, bundleInputError(fmt.Sprintf("%s: %s", draft.CandidateID, err))
		}
		expanded, err := contract.ResolveRouteSchemas(route, route.SchemaCatalog)
		if err != nil {
			return out, bundleInputError(fmt.Sprintf("%s: %s", draft.CandidateID, err))
		}
		if err := contract.ValidateRouteUpstream(expanded, upstream); err != nil {
			return out, bundleInputError(fmt.Sprintf("%s: %s", draft.CandidateID, err))
		}
		draft.Route = route
		taskRoutes = append(taskRoutes, route)
		var duplicate bool
		err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM management.apis
WHERE key=$1 OR method=$2 AND regexp_replace(path,'\{[^{}]+\}', '{}', 'g') = $3)`,
			draft.Key, route.Method, strings.TrimPrefix(contract.Shape(route), route.Method+" ")).Scan(&duplicate)
		if err != nil {
			return out, err
		}
		if duplicate {
			return out, releaseFault{"An imported key or public route conflicts with an existing API"}
		}
	}
	if err := contract.ValidateTaskFamilies(taskRoutes); err != nil {
		return out, bundleInputError(err.Error())
	}
	out.Drafts = drafts
	out.Digest, err = configDigest(struct {
		Actor, Compiler string
		Source          importInput
		Candidates      []importCandidate
		Revision        string
		Drafts          []apiImportDraft
	}{actor(ctx).ID, contract.CompilerDigest(), in.Source, candidates, out.UpstreamRevision, out.Drafts})
	return out, err
}

func (s *service) applyAPIImport(ctx context.Context, in apiImportApply) ([]api, error) {
	candidates, err := analyzeAPIDocument(in.Plan.Source)
	if err != nil {
		return nil, bundleInputError(err.Error())
	}
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	reviewed, err := prepareAPIImport(ctx, tx, in.Plan, candidates)
	if err != nil {
		return nil, apiImportConflict(err)
	}
	if in.Digest != reviewed.Digest {
		return nil, releaseFault{"Import preview changed. Review the current selections again."}
	}
	out := make([]api, 0, len(reviewed.Drafts))
	for _, draft := range reviewed.Drafts {
		item, err := s.persistAPIDraftTx(ctx, tx, draft.Route, "", draft.Key, "", 0)
		if err != nil {
			return nil, apiImportConflict(err)
		}
		out = append(out, item)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, apiImportConflict(err)
	}
	return out, nil
}

func apiImportConflict(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && (pgErr.Code == "40001" || pgErr.Code == "23505") {
		return releaseFault{"An API or dependency changed concurrently. Review the current selections again."}
	}
	return err
}
