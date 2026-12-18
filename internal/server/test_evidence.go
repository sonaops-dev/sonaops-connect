package server

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
)

type testEvidenceView struct {
	UpstreamTarget     string    `json:"upstream_target"`
	UpstreamDigest     string    `json:"upstream_digest"`
	Asserted           bool      `json:"asserted"`
	CaseKey            string    `json:"case_key,omitempty"`
	SuccessfulCase     bool      `json:"successful_case"`
	ChangeSetID        string    `json:"change_set_id,omitempty"`
	ID                 string    `json:"id"`
	APIRevisionID      string    `json:"api_revision_id"`
	APIDigest          string    `json:"api_digest"`
	UpstreamRevisionID string    `json:"upstream_revision_id"`
	CompilerDigest     string    `json:"compiler_digest"`
	PolicyDigest       string    `json:"policy_digest"`
	CreatedAt          time.Time `json:"created_at"`
	Mode               string    `json:"mode"`
	Passed             bool      `json:"passed"`
}

func (s *service) recordTestEvidence(ctx context.Context, route contract.Route, form draftTestForm, result draftTestResult) (*testEvidenceView, error) {
	if result.Target == nil {
		return nil, errors.New("Test execution target is missing")
	}
	var response struct {
		Status int    `json:"status"`
		Code   string `json:"code"`
	}
	if result.Response != nil {
		_ = json.Unmarshal(*result.Response, &response)
	}
	passed := result.Validation == nil && response.Code == "OK" && response.Status >= 200 && response.Status < 300
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var current int64
	if err = tx.QueryRow(ctx, "SELECT coalesce(version_id,0) FROM gateway.active FOR SHARE").Scan(&current); err != nil {
		return nil, err
	}
	compiler := contract.CompilerDigest()
	digest, err := draftRevision(route)
	if err != nil {
		return nil, err
	}
	var apiRevision string
	err = tx.QueryRow(ctx, "SELECT id::text FROM management.api_revisions WHERE api_id=$1 AND digest=$2 AND compiler_digest=$3", route.ID, digest, compiler).Scan(&apiRevision)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `INSERT INTO management.api_revisions(api_id,draft_generation,digest,definition,compiler_digest,actor_id)
SELECT id,draft_generation,$2,$3,$4,$5 FROM management.apis WHERE id=$1 RETURNING id::text`, route.ID, digest, storageRoute(route), compiler, actor(ctx).ID).Scan(&apiRevision)
	}
	if err != nil {
		return nil, err
	}
	snapshot, err := loadRelease(ctx, tx, current)
	if err != nil {
		return nil, err
	}
	policyDigest, err := configDigest(snapshot.Policy)
	if err != nil {
		return nil, err
	}
	if result.PolicyDigest != "" && result.PolicyDigest != policyDigest {
		passed = false
	}
	if result.PolicyDigest != "" {
		policyDigest = result.PolicyDigest
	}
	var currentUpstreamRevision string
	var currentUpstreamGeneration int64
	if err = tx.QueryRow(ctx, `SELECT coalesce(published_revision_id::text,''),draft_generation
 FROM management.upstreams WHERE id=$1 FOR SHARE`, route.UpstreamID).Scan(&currentUpstreamRevision, &currentUpstreamGeneration); err != nil {
		return nil, err
	}
	if result.Target.Kind == "applied" && result.Target.Revision != currentUpstreamRevision ||
		result.Target.Kind == "pending" && result.Target.DraftGeneration != currentUpstreamGeneration {
		passed = false
	}
	inputDigest, err := configDigest(form)
	if err != nil {
		return nil, err
	}
	resultDigest, err := configDigest(result)
	if err != nil {
		return nil, err
	}
	out := &testEvidenceView{APIRevisionID: apiRevision, APIDigest: digest, UpstreamRevisionID: result.Target.Revision, UpstreamTarget: result.Target.Kind, UpstreamDigest: result.Target.Digest,
		CompilerDigest: compiler, PolicyDigest: policyDigest, Mode: form.Mode, Passed: passed}
	err = tx.QueryRow(ctx, `INSERT INTO management.test_evidence(api_revision_id,upstream_revision_id,policy_digest,compiler_digest,input_digest,result_digest,mode,passed,actor_id,candidate_digest,upstream_target,upstream_digest)
VALUES($1,nullif($2,'')::uuid,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) RETURNING id::text,created_at`, apiRevision, result.Target.Revision, policyDigest, compiler, inputDigest, resultDigest, form.Mode, passed, actor(ctx).ID, digest, result.Target.Kind, result.Target.Digest).Scan(&out.ID, &out.CreatedAt)
	if err != nil {
		return nil, err
	}
	return out, tx.Commit(ctx)
}
func (s *service) latestTestEvidence(ctx context.Context, id string) (*testEvidenceView, error) {
	var out testEvidenceView
	err := s.DB.QueryRow(ctx, `SELECT e.id::text,coalesce(r.id::text,''),e.candidate_digest,coalesce(e.upstream_revision_id::text,''),e.compiler_digest,e.policy_digest,e.created_at,e.mode,e.passed,e.asserted,e.case_key,e.successful_case,coalesce(e.change_set_id::text,''),e.upstream_target,e.upstream_digest
FROM management.test_evidence e LEFT JOIN management.api_revisions r ON r.id=e.api_revision_id WHERE r.api_id=$1 OR e.candidate_api_id=$1 ORDER BY e.created_at DESC,e.id DESC LIMIT 1`, id).
		Scan(&out.ID, &out.APIRevisionID, &out.APIDigest, &out.UpstreamRevisionID, &out.CompilerDigest, &out.PolicyDigest, &out.CreatedAt, &out.Mode, &out.Passed, &out.Asserted, &out.CaseKey, &out.SuccessfulCase, &out.ChangeSetID, &out.UpstreamTarget, &out.UpstreamDigest)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &out, err
}
