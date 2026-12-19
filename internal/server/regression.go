package server

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type regressionPlan struct {
	Digest       string   `json:"digest"`
	Total        int      `json:"total"`
	Uncovered    []string `json:"uncovered"`
	LiveEligible []string `json:"live_eligible"`
}
type frozenCase struct {
	API        string
	ID         string
	Key        string
	Revision   string
	Generation int64
}
type regressionPrevious struct {
	PreviewAt       time.Time `json:"preview_at"`
	Offline         string    `json:"offline"`
	RevisionChanged bool      `json:"revision_changed"`
}

type regressionItem struct {
	Previous        *regressionPrevious `json:"previous,omitempty"`
	DatasetRows     int                 `json:"dataset_rows"`
	FixtureKind     string              `json:"fixture_kind"`
	Successful      bool                `json:"successful"`
	API             string              `json:"api_id"`
	Key             string              `json:"case_key"`
	Offline         string              `json:"offline"`
	Differences     []string            `json:"differences"`
	Live            string              `json:"live"`
	LiveDifferences []string            `json:"live_differences"`
}
type regressionReport struct {
	ID        string           `json:"id"`
	Status    string           `json:"status"`
	Remaining int              `json:"remaining"`
	Passed    int              `json:"passed"`
	Total     int              `json:"total"`
	Items     []regressionItem `json:"items"`
	Uncovered []string         `json:"uncovered"`
}

func (s *service) regressionManifest(ctx context.Context, tx pgx.Tx, change *upstreamChange, snap contract.Snapshot) (*regressionPlan, error) {
	ids := affectedIDs(change)
	// Case creation, update and archival take an exclusive lock on this parent.
	// Lock before reading so a concurrent insert cannot escape the final check.
	if _, err := tx.Exec(ctx, "SELECT id FROM management.apis WHERE id=ANY($1::uuid[]) ORDER BY id FOR SHARE", ids); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT api_id::text,id::text,case_key,revision,generation
 FROM management.api_test_cases WHERE api_id=ANY($1::uuid[]) AND archived_at IS NULL
 ORDER BY api_id,case_key`, ids)
	if err != nil {
		return nil, err
	}
	cases, err := pgx.CollectRows(rows, pgx.RowToStructByPos[frozenCase])
	if err != nil {
		return nil, err
	}
	p := &regressionPlan{Total: len(cases), Uncovered: []string{}, LiveEligible: []string{}}
	covered := map[string]bool{}
	for _, c := range cases {
		covered[c.API] = true
	}
	for _, id := range ids {
		if !covered[id] {
			p.Uncovered = append(p.Uncovered, id)
		}
	}
	for _, r := range snap.Routes {
		if r.UpstreamID == change.ID && s.liveEligible(r) {
			p.LiveEligible = append(p.LiveEligible, r.ID)
		}
	}
	p.Digest, err = configDigest(struct {
		Cases    []frozenCase
		Compiler string
		Policy   contract.RuntimePolicy
		Live     []string
	}{cases, contract.CompilerDigest(), snap.Policy, p.LiveEligible})
	return p, err
}

func (s *service) liveEligible(r contract.Route) bool {
	return slices.Contains(s.regressionReadOnly, r.ID) &&
		r.Method == "GET" && r.UpstreamMethod == "GET" &&
		r.PublicResponse.Mode == "single" && r.PublicResponse.Format == "json" &&
		r.StreamPolicy == nil && r.TransferPolicy == nil && r.WebSocketPolicy == nil &&
		r.InboundWebhook == nil && r.Task == nil && r.CallPolicy == nil && r.PublicRequest.Raw == nil
}

func (s *service) checkManifest(ctx context.Context, tx pgx.Tx, p apiChangePreview, snap contract.Snapshot) error {
	m, err := s.regressionManifest(ctx, tx, p.Upstream, snap)
	if err != nil {
		return err
	}
	if p.Upstream.Regression == nil || p.Upstream.Regression.Digest != m.Digest {
		return releaseFault{"Regression dependencies changed. Preview again"}
	}
	return nil
}

func (s *service) requireRegression(ctx context.Context, tx pgx.Tx, p apiChangePreview, snap contract.Snapshot) error {
	if err := s.checkManifest(ctx, tx, p, snap); err != nil {
		return err
	}
	var run string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM management.regression_runs
 WHERE change_set_id=$1 AND manifest=$2`, p.ID, p.Upstream.Regression.Digest).Scan(&run); err != nil {
		if err == pgx.ErrNoRows {
			return releaseFault{"Run the upstream regression before applying"}
		}
		return err
	}
	report, err := regressionSummary(ctx, tx, p, run, -1)
	if err != nil {
		return err
	}
	if report.Status != "passed" || !time.Now().Before(p.ExpiresAt) {
		return releaseFault{"Regression incomplete, failed or missing a success case"}
	}
	return nil
}

func regressionSummary(ctx context.Context, tx pgx.Tx, p apiChangePreview, run string, offset int) (regressionReport, error) {
	out := regressionReport{ID: run, Items: []regressionItem{}, Uncovered: []string{}}
	var cancelled bool
	err := tx.QueryRow(ctx, `SELECT cancelled FROM management.regression_runs WHERE id=$1 AND change_set_id=$2 AND manifest=$3`, run, p.ID, p.Upstream.Regression.Digest).Scan(&cancelled)
	if err != nil {
		return out, err
	}
	// Compute the gate over every row. Only the requested page needs diagnostics.
	rows, err := tx.Query(ctx, `SELECT api_id::text,count(*),
 count(*) FILTER (WHERE offline IN ('pending','running') OR (live='running' AND lease_until>statement_timestamp())),
 count(*) FILTER (WHERE offline='passed' AND live IN ('untested','passed')),
 bool_or(offline='passed' AND successful),bool_or(live!='untested')
 FROM management.regression_items WHERE run_id=$1 GROUP BY api_id`, run)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	covered := map[string]bool{}
	live := map[string]bool{}
	for rows.Next() {
		var api string
		var total, remaining, passed int
		var success, verified bool
		if err = rows.Scan(&api, &total, &remaining, &passed, &success, &verified); err != nil {
			return out, err
		}
		out.Total += total
		out.Remaining += remaining
		out.Passed += passed
		covered[api] = success
		if verified {
			live[api] = true
		}
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	if offset >= 0 {
		page, err := tx.Query(ctx, `WITH page AS MATERIALIZED (
 SELECT * FROM management.regression_items WHERE run_id=$1 ORDER BY api_id,case_key LIMIT 50 OFFSET $2
)
SELECT previous.result,coalesce(jsonb_array_length(d.definition->'dataset'),0),
 CASE WHEN d.definition ? 'synthetic_raw' THEN 'raw'
      WHEN d.definition->'fixture' ? 'messages' THEN 'websocket'
      WHEN d.definition->'fixture' ? 'events' THEN 'sse'
      WHEN d.definition->'fixture' ? 'records' THEN 'ndjson'
      WHEN d.definition->'expectation'->>'kind'='validation_error' THEN 'validation'
      ELSE 'single' END,
 i.successful,i.api_id::text,i.case_key,i.offline,i.differences,
 CASE WHEN i.live='running' AND i.lease_until<=statement_timestamp() THEN 'unknown' ELSE i.live END,
 i.live_differences
FROM page i
JOIN management.api_test_case_revisions d ON d.case_id=i.case_id AND d.digest=i.revision
JOIN management.regression_runs r ON r.id=i.run_id
JOIN management.change_sets c ON c.id=r.change_set_id
LEFT JOIN LATERAL (
 SELECT jsonb_build_object('preview_at',p.created_at,'offline',h.offline,'revision_changed',h.revision<>i.revision) result
 FROM management.regression_items h
 JOIN management.regression_runs prior ON prior.id=h.run_id
 JOIN management.change_sets p ON p.id=prior.change_set_id
 WHERE h.case_id=i.case_id AND h.api_id=i.api_id AND prior.upstream_id=r.upstream_id
 AND p.actor_id=c.actor_id AND p.created_at<c.created_at AND NOT prior.cancelled AND h.offline IN ('passed','failed')
 ORDER BY p.created_at DESC,p.id DESC LIMIT 1
) previous ON true
ORDER BY i.api_id,i.case_key`, run, offset)
		if err != nil {
			return out, err
		}
		out.Items, err = pgx.CollectRows(page, pgx.RowToStructByPos[regressionItem])
		if err != nil {
			return out, err
		}
	}
	for _, a := range p.Upstream.AffectedAPIs {
		if !covered[a.ID] {
			out.Uncovered = append(out.Uncovered, a.ID)
		}
	}
	for id := range live {
		if err = liveAccess(ctx, tx, p, id); err != nil {
			return out, err
		}
	}
	switch {
	case cancelled:
		out.Status = "cancelled"
	case out.Remaining > 0:
		out.Status = "running"
	case out.Total != p.Upstream.Regression.Total || out.Passed != out.Total || len(out.Uncovered) > 0:
		out.Status = "failed"
	default:
		out.Status = "passed"
	}
	return out, nil
}

func liveAccess(ctx context.Context, tx pgx.Tx, p apiChangePreview, id string) error {
	if !slices.Contains(p.Upstream.Regression.LiveEligible, id) {
		return bundleInputError("Select an allowlisted read-only JSON API")
	}
	if err := requireLockedResource(ctx, tx, "upstreams:test", "upstream", p.Upstream.ID); err != nil {
		return err
	}
	return requireLockedResource(ctx, tx, "apis:test", "api", id)
}

type regressionContext struct {
	plan     apiChangePreview
	snapshot contract.Snapshot
}

func (s *service) lockRegression(ctx context.Context, tx pgx.Tx, id string) (regressionContext, error) {
	var c regressionContext
	var doc apiChangeDocument
	if !platform.IsUUID(id) {
		return c, pgx.ErrNoRows
	}
	err := tx.QueryRow(ctx, `SELECT preview FROM management.change_sets WHERE id=$1 AND actor_id=$2 AND preview->>'kind'='upstream'
 AND published_version_id IS NULL AND expires_at>clock_timestamp() FOR UPDATE`, id, actor(ctx).ID).Scan(&doc)
	if err != nil {
		return c, err
	}
	p := doc.Preview
	u := p.Upstream
	if u == nil || u.Regression == nil || !time.Now().Before(p.ExpiresAt) {
		return c, releaseFault{"Select an active upstream regression preview"}
	}
	if err = authorizeUpstreamImpact(ctx, tx, u.ID, u.AffectedAPIs); err != nil {
		return c, err
	}
	var base int64
	if err = tx.QueryRow(ctx, "SELECT coalesce(version_id,0) FROM gateway.active FOR SHARE").Scan(&base); err != nil {
		return c, err
	}
	if base != p.BaseVersionID {
		return c, releaseFault{"Active release changed. Preview again"}
	}
	if err = checkUpstreamPreview(ctx, tx, *u, doc.ConnectionProof); err != nil {
		return c, err
	}
	c.plan = p
	c.snapshot, err = loadRelease(ctx, tx, base)
	if err != nil {
		return c, err
	}
	err = s.checkManifest(ctx, tx, p, c.snapshot)
	return c, err
}

func (s *service) regression(ctx context.Context, id, run, revision string, offset int, cancel bool) (regressionReport, error) {
	var out regressionReport
	if offset < 0 {
		return out, bundleInputError("Invalid result offset")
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
	if run == "" {
		if revision != c.plan.Revision {
			return out, releaseFault{"Preview revision changed"}
		}
		run = platform.UUID()
		tag, err := tx.Exec(ctx, `INSERT INTO management.regression_runs(id,change_set_id,manifest,upstream_id)
 VALUES($1,$2,$3,$4) ON CONFLICT(change_set_id) DO NOTHING`, run, id, c.plan.Upstream.Regression.Digest, c.plan.Upstream.ID)
		if err != nil {
			return out, err
		}
		if tag.RowsAffected() == 1 {
			_, err = tx.Exec(ctx, `INSERT INTO management.regression_items(run_id,api_id,case_id,case_key,revision)
 SELECT $1,api_id,id,case_key,revision FROM management.api_test_cases
 WHERE api_id=ANY($2::uuid[]) AND archived_at IS NULL`, run, affectedIDs(c.plan.Upstream))
			if err != nil {
				return out, err
			}
		} else if err = tx.QueryRow(ctx, "SELECT id::text FROM management.regression_runs WHERE change_set_id=$1", id).Scan(&run); err != nil {
			return out, err
		}
	} else if !platform.IsUUID(run) {
		return out, pgx.ErrNoRows
	}
	if cancel {
		if _, err = tx.Exec(ctx, "UPDATE management.regression_runs SET cancelled=true WHERE change_set_id=$1 AND id=$2", id, run); err != nil {
			return out, err
		}
	}
	out, err = regressionSummary(ctx, tx, c.plan, run, offset)
	if err != nil {
		return out, err
	}
	return out, tx.Commit(ctx)
}

func affectedIDs(u *upstreamChange) []string {
	ids := make([]string, len(u.AffectedAPIs))
	for i, a := range u.AffectedAPIs {
		ids[i] = a.ID
	}
	return ids
}
