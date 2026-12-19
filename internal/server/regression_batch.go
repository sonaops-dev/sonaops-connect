package server

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type liveSelection struct {
	API string `json:"api_id"`
	Key string `json:"case_key"`
}
type regressionBatch struct {
	ID   string         `json:"batch_id"`
	Live *liveSelection `json:"live,omitempty"`
}
type regressionJob struct {
	API        string
	Key        string
	Definition []byte
	Until      time.Time
}
type regressionResult struct {
	status      string
	differences []string
	success     bool
}

func claimRegression(ctx context.Context, tx pgx.Tx, p apiChangePreview, run string, b regressionBatch) ([]regressionJob, error) {
	digest, err := configDigest(b)
	if err != nil {
		return nil, err
	}
	var cancelled bool
	if err = tx.QueryRow(ctx, "SELECT cancelled FROM management.regression_runs WHERE id=$1 AND change_set_id=$2", run, p.ID).Scan(&cancelled); err != nil {
		return nil, err
	}
	if cancelled {
		return nil, releaseFault{"Regression cancelled"}
	}
	tag, err := tx.Exec(ctx, `INSERT INTO management.regression_batches(run_id,id,request_digest)
 VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, run, b.ID, digest)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		var previous string
		if err = tx.QueryRow(ctx, "SELECT request_digest FROM management.regression_batches WHERE run_id=$1 AND id=$2", run, b.ID).Scan(&previous); err != nil {
			return nil, err
		}
		if previous != digest {
			return nil, releaseFault{"Batch ID already used for another request"}
		}
		return nil, nil
	}
	var api, key string
	live := b.Live != nil
	if live {
		api, key = b.Live.API, b.Live.Key
		if !platform.IsUUID(api) || !contract.ResourceKey(key) {
			return nil, bundleInputError("Select a valid live case")
		}
		if err = liveAccess(ctx, tx, p, api); err != nil {
			return nil, err
		}
		// Serialize admission only. No database locks are held during outbound calls.
		if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(1892018)"); err != nil {
			return nil, err
		}
		var full bool
		if err = tx.QueryRow(ctx, `SELECT count(*)>=4 OR count(*) FILTER(WHERE r.upstream_id=$1)>0
 FROM management.regression_items i JOIN management.regression_runs r ON r.id=i.run_id
 WHERE i.live='running' AND i.lease_until>clock_timestamp()`, p.Upstream.ID).Scan(&full); err != nil {
			return nil, err
		}
		if full {
			return nil, releaseFault{"Live regression busy"}
		}
	}
	rows, err := tx.Query(ctx, `WITH picked AS (
 SELECT i.api_id,i.case_key FROM management.regression_items i WHERE i.run_id=$1 AND
 CASE WHEN $3 THEN i.api_id::text=$4 AND i.case_key=$5 AND i.offline='passed' AND i.successful
 AND (i.live!='running' OR i.lease_until<=clock_timestamp())
 ELSE i.offline='pending' OR (i.offline='running' AND i.lease_until<=clock_timestamp()) END
 ORDER BY i.api_id,i.case_key LIMIT 16 FOR UPDATE SKIP LOCKED
 ), claimed AS (
 UPDATE management.regression_items i SET batch_id=$2,attempt=attempt+1,
 lease_until=least($6::timestamptz,clock_timestamp()+interval '30 seconds'),
 offline=CASE WHEN $3 THEN offline ELSE 'running' END,
 live=CASE WHEN $3 THEN 'running' ELSE live END
 FROM picked p WHERE i.run_id=$1 AND i.api_id=p.api_id AND i.case_key=p.case_key
 RETURNING i.*
 )
 SELECT c.api_id::text,c.case_key,r.definition,c.lease_until
 FROM claimed c JOIN management.api_test_case_revisions r ON r.case_id=c.case_id AND r.digest=c.revision`, run, b.ID, live, api, key, p.ExpiresAt)
	if err != nil {
		return nil, err
	}
	jobs, err := pgx.CollectRows(rows, pgx.RowToStructByPos[regressionJob])
	if err != nil {
		return nil, err
	}
	if live {
		if len(jobs) != 1 {
			return nil, releaseFault{"Live verification requires a passed success case"}
		}
		var definition caseDefinition
		if contract.DecodeDocument(jobs[0].Definition, &definition) != nil || definition.Dataset != nil || definition.SyntheticRaw != nil {
			return nil, bundleInputError("Live verification requires one non-parameterized JSON exchange")
		}
		if err = audit(ctx, tx, "upstream.regression.live", api); err != nil {
			return nil, err
		}
	}
	return jobs, nil
}

// A batch owns a lease, not a transaction. Losing the lease invalidates the
// entire late write, including results completed before cancellation.
func (s *service) runRegressionBatch(ctx context.Context, id, run string, b regressionBatch) (regressionReport, error) {
	var out regressionReport
	if !platform.IsUUID(run) || !platform.IsUUID(b.ID) {
		return out, bundleInputError("Supply a run and batch UUID")
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	c, err := s.lockRegression(ctx, tx, id)
	if err != nil {
		return out, err
	}
	jobs, err := claimRegression(ctx, tx, c.plan, run, b)
	if err != nil {
		return out, err
	}
	if len(jobs) == 0 {
		out, err = regressionSummary(ctx, tx, c.plan, run, 0)
		if err != nil {
			return out, err
		}
		return out, tx.Commit(ctx)
	}
	if err = tx.Commit(ctx); err != nil {
		return out, err
	}
	routes := map[string]contract.Route{}
	for _, r := range c.snapshot.Routes {
		if r.UpstreamID == c.plan.Upstream.ID {
			r.SchemaCatalog = c.snapshot.Schemas
			routes[r.ID] = r
		}
	}
	work, stop := context.WithDeadline(ctx, jobs[0].Until.Add(-time.Second))
	defer stop()
	var target string
	if b.Live != nil {
		target = b.Live.API
	}
	go s.watchRegression(work, stop, run, c.plan, target)
	results := make([]regressionResult, len(jobs))
	for i, j := range jobs {
		if work.Err() != nil {
			return out, releaseFault{"Regression interrupted. Check the run before continuing"}
		}
		results[i] = s.executeRegression(work, c.plan, routes[j.API], j, b.Live != nil)
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
	}
	tx, err = s.DB.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	if _, err = s.lockRegression(ctx, tx, id); err != nil {
		return out, err
	}
	for i, j := range jobs {
		r := results[i]
		tag, err := tx.Exec(ctx, `UPDATE management.regression_items i SET lease_until=NULL,
 offline=CASE WHEN $5 THEN offline ELSE $6 END, live=CASE WHEN $5 THEN $6 ELSE live END,
 successful=CASE WHEN $5 THEN successful ELSE $7 END,
 differences=CASE WHEN $5 THEN differences ELSE $8 END,
 live_differences=CASE WHEN $5 THEN $8 ELSE live_differences END
 FROM management.regression_runs r WHERE i.run_id=$1 AND i.api_id=$2 AND i.case_key=$3 AND i.batch_id=$4
 AND i.lease_until>clock_timestamp() AND i.run_id=r.id AND NOT r.cancelled`, run, j.API, j.Key, b.ID, b.Live != nil, r.status, r.success, r.differences)
		if err != nil {
			return out, err
		}
		if tag.RowsAffected() != 1 {
			return out, releaseFault{"Regression cancelled or lease expired"}
		}
	}
	out, err = regressionSummary(ctx, tx, c.plan, run, 0)
	if err != nil {
		return out, err
	}
	return out, tx.Commit(ctx)
}

func (s *service) executeRegression(ctx context.Context, p apiChangePreview, route contract.Route, j regressionJob, live bool) regressionResult {
	fail := regressionResult{status: "failed", differences: []string{"/input"}}
	var d caseDefinition
	if route.ID == "" || contract.DecodeDocument(j.Definition, &d) != nil {
		return fail
	}
	samples, err := d.samples(j.API, j.Key)
	if err != nil {
		return fail
	}
	select {
	case regressionSlots <- struct{}{}:
		defer func() { <-regressionSlots }()
	case <-ctx.Done():
		return fail
	}
	if live {
		if len(samples) != 1 || d.Dataset != nil || d.SyntheticRaw != nil {
			return regressionResult{status: "unknown", differences: []string{}}
		}
		return s.verifyLive(ctx, p, route, samples[0])
	}
	out := regressionResult{status: "passed", differences: []string{}}
	for _, in := range samples {
		if ctx.Err() != nil {
			return fail
		}
		actual := assessSample(route, in)
		if actual.Passed {
			out.success = out.success || successfulSample(route, in)
			continue
		}
		out.status = "failed"
		prefix := ""
		if in.datasetKey != "" {
			prefix = "/dataset/" + in.datasetKey
		}
		paths := actual.Mismatches
		if len(paths) == 0 {
			field := "/input"
			if in.ExpectedValidation != nil || actual.Actual != nil && actual.Actual.Validation != nil {
				field = "/validation"
			} else if actual.Actual != nil {
				field = "/fixture"
			}
			paths = []string{field}
		}
		for _, path := range paths {
			if len(out.differences) >= 32 {
				break
			}
			out.differences = append(out.differences, prefix+path)
		}
	}
	out.success = out.success && out.status == "passed"
	return out
}

var regressionSlots = make(chan struct{}, 4)

func (s *service) verifyLive(ctx context.Context, p apiChangePreview, r contract.Route, in candidateSample) regressionResult {
	unknown := regressionResult{status: "unknown", differences: []string{}}
	compiled, err := contract.Compile(r)
	if err != nil || !s.liveEligible(r) || compiled.IsTransfer() || compiled.IsStream() || compiled.IsRawResponse() || compiled.IsWebSocket() || len(in.Input.Body) > 0 || !successfulSample(r, in) {
		return unknown
	}
	var enabled bool
	if err = s.DB.QueryRow(ctx, "SELECT enabled FROM management.upstreams WHERE id=$1", r.UpstreamID).Scan(&enabled); err != nil || !enabled {
		return unknown
	}
	input := gatewayDraftTest{Schemas: r.SchemaCatalog, Mode: "live", ActorID: actor(ctx).ID, ConfirmLive: true, Route: r, Upstream: p.Upstream.Proposed, Input: in.Input}
	var result draftTestResult
	code, err := s.requestWithLimit(ctx, http.MethodPost, "/internal/apis/test", &input, &result, 1<<20)
	if err != nil || code != 200 || result.Mode != "live" || result.Execution != "responded" || result.Response == nil || !platform.IsUUID(result.RequestID) {
		return unknown
	}
	var actual sampleResponse
	if json.Unmarshal(*result.Response, &actual) != nil {
		return unknown
	}
	diff := mismatchPaths("/response", in.Expected, actual)
	if len(diff) > 0 {
		return regressionResult{status: "failed", differences: diff}
	}
	return regressionResult{status: "passed", differences: diff}
}

func (s *service) watchRegression(ctx context.Context, stop context.CancelFunc, run string, p apiChangePreview, api string) {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			tx, err := s.DB.Begin(ctx)
			if err != nil {
				stop()
				return
			}
			var active bool
			err = tx.QueryRow(ctx, `SELECT NOT cancelled FROM management.regression_runs WHERE id=$1`, run).Scan(&active)
			if err == nil {
				err = authorizeUpstreamImpact(ctx, tx, p.Upstream.ID, p.Upstream.AffectedAPIs)
			}
			if err == nil && api != "" {
				err = liveAccess(ctx, tx, p, api)
			}
			tx.Rollback(ctx)
			if err != nil || !active {
				stop()
				return
			}
		}
	}
}
