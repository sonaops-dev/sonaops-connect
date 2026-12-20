package server

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
)

type testEvidenceView struct {
	Status            contract.RecordedTestEvidenceStatus `json:"status"`
	ServiceTarget     string                              `json:"service_target"`
	ServiceDigest     string                              `json:"service_digest"`
	Asserted          bool                                `json:"asserted"`
	CaseKey           string                              `json:"case_key,omitempty"`
	SuccessfulCase    bool                                `json:"successful_case"`
	ChangeSetID       string                              `json:"change_set_id,omitempty"`
	ID                string                              `json:"id"`
	APIRevisionID     string                              `json:"api_revision_id"`
	APIDigest         string                              `json:"api_digest"`
	ServiceRevisionID string                              `json:"service_revision_id"`
	CompilerDigest    string                              `json:"compiler_digest"`
	PolicyDigest      string                              `json:"policy_digest"`
	CreatedAt         time.Time                           `json:"created_at"`
	Mode              string                              `json:"mode"`
	Passed            bool                                `json:"passed"`
}

var evidenceCompilerDigest = sync.OnceValue(contract.CompilerDigest)

var defaultEvidencePolicyDigest = sync.OnceValues(func() (string, error) {
	return configDigest(contract.DefaultRuntimePolicy())
})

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
	compiler := evidenceCompilerDigest()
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
	var currentServiceRevision string
	var currentServiceGeneration int64
	if err = tx.QueryRow(ctx, `SELECT coalesce(published_revision_id::text,''),draft_generation
 FROM management.services WHERE id=$1 FOR SHARE`, route.ServiceID).Scan(&currentServiceRevision, &currentServiceGeneration); err != nil {
		return nil, err
	}
	if result.Target.Kind == "applied" && result.Target.Revision != currentServiceRevision ||
		result.Target.Kind == "pending" && result.Target.DraftGeneration != currentServiceGeneration {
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
	var evidenceID string
	err = tx.QueryRow(ctx, `INSERT INTO management.test_evidence(api_id,api_revision_id,service_revision_id,policy_digest,compiler_digest,input_digest,result_digest,mode,passed,actor_id,candidate_digest,service_target,service_digest,service_draft_generation)
VALUES($1,$2,nullif($3,'')::uuid,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,nullif($14::bigint,0)) RETURNING id::text`, route.ID, apiRevision, result.Target.Revision, policyDigest, compiler, inputDigest, resultDigest, form.Mode, passed, actor(ctx).ID, digest, result.Target.Kind, result.Target.Digest, result.Target.DraftGeneration).Scan(&evidenceID)
	if err != nil {
		return nil, err
	}
	out, err := readTestEvidence(ctx, tx, route.ID, evidenceID)
	if err != nil {
		return nil, err
	}
	if out == nil {
		return nil, errors.New("Recorded test evidence could not be read")
	}
	return out, tx.Commit(ctx)
}

func readTestEvidence(ctx context.Context, db resourceReader, apiID, evidenceID string) (*testEvidenceView, error) {
	policyDigest, err := defaultEvidencePolicyDigest()
	if err != nil {
		return nil, err
	}
	var out testEvidenceView
	err = db.QueryRow(ctx, `SELECT e.id::text,coalesce(e.api_revision_id::text,''),e.candidate_digest,coalesce(e.service_revision_id::text,''),e.compiler_digest,e.policy_digest,e.created_at,e.mode,e.passed,e.asserted,e.case_key,e.successful_case,coalesce(e.change_set_id::text,''),e.service_target,e.service_digest,
 management.api_test_evidence_status(e.test_record,a,u,coalesce('sha256:' || nullif(policy.policy_hash,''),$3),$4)
FROM management.apis a
JOIN management.services u ON u.id=a.service_id
CROSS JOIN auth.active_operating_policy policy
JOIN LATERAL (
 SELECT evidence.*, evidence AS test_record FROM management.test_evidence evidence
 WHERE evidence.api_id=a.id AND ($2='' OR evidence.id=nullif($2,'')::uuid)
 ORDER BY evidence.created_at DESC,evidence.id DESC LIMIT 1
) e ON true
WHERE a.id=$1`, apiID, evidenceID, policyDigest, evidenceCompilerDigest()).
		Scan(&out.ID, &out.APIRevisionID, &out.APIDigest, &out.ServiceRevisionID, &out.CompilerDigest, &out.PolicyDigest, &out.CreatedAt, &out.Mode, &out.Passed, &out.Asserted, &out.CaseKey, &out.SuccessfulCase, &out.ChangeSetID, &out.ServiceTarget, &out.ServiceDigest, &out.Status)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !out.Status.Valid() {
		return nil, errors.New("Invalid recorded API test evidence status")
	}
	return &out, nil
}
