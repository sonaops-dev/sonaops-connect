package server

import (
	"context"
	"net/http"
	"slices"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type coverageQuery struct {
	Plan string `json:"change_set_id"`
	API  string `json:"api_id"`
}

type coverageCell struct {
	Scenario string   `json:"scenario"`
	Status   string   `json:"status"`
	Cases    []string `json:"cases"`
}

// Scenario keys describe observable assertions, never a count of branches
// internal to an expression or a claim about live transport failures.
func applicableScenarios(route contract.Route) []coverageCell {
	req := route.PublicRequest
	hasInput := req.Format == "json" || req.Body != nil || req.Raw != nil || len(req.Query)+len(req.Path)+len(req.Headers) > 0
	cells := []coverageCell{}
	add := func(name string, applicable bool) {
		state := "not_applicable"
		if applicable {
			state = "unwritten"
		}
		cells = append(cells, coverageCell{name, state, []string{}})
	}
	add("success", true)
	add("validation", hasInput)
	add("mapping", len(route.Bindings) > 0)
	add("projection", route.PublicResponse.Mapping != nil)
	add("finite_stream", route.StreamPolicy != nil && route.StreamPolicy.Kind == "finite" && len(route.PublicResponse.Events) > 0)
	add("records", route.PublicResponse.Mode == "records")
	add("duplex", route.WebSocketPolicy != nil)
	add("raw", req.Raw != nil || route.PublicResponse.Raw != nil)
	for _, status := range route.Outcome.ErrorStatuses {
		add(errorScenario(status, status, "SERVICE_BUSINESS_ERROR"), true)
	}
	if len(route.Outcome.Errors)+len(route.Outcome.ErrorStatuses) == 0 {
		add("error", false)
	}
	for _, rule := range route.Outcome.Errors {
		key := errorScenario(rule.ServiceStatus, rule.Status, rule.Code)
		if !slices.ContainsFunc(cells, func(cell coverageCell) bool { return cell.Scenario == key }) {
			add(key, true)
		}
	}
	return cells
}

func errorScenario(status, public int, code string) string {
	return "error/" + strconv.Itoa(status) + "/" + strconv.Itoa(public) + "/" + code
}

func sampleScenarios(route contract.Route, in candidateSample) []string {
	paths := []string{}
	if in.ExpectedValidation != nil {
		return []string{"validation"}
	}
	if len(route.Bindings) > 0 && in.ExpectedService != nil {
		paths = append(paths, "mapping")
	}
	if successfulSample(route, in) {
		paths = append(paths, "success")
		if route.PublicResponse.Mapping != nil {
			paths = append(paths, "projection")
		}
		if len(in.Fixture.Events) > 0 {
			paths = append(paths, "finite_stream")
		}
		if in.Fixture.Records != nil && len(*in.Fixture.Records) > 0 {
			paths = append(paths, "records")
		}
		if len(in.Fixture.Messages) > 0 {
			paths = append(paths, "duplex")
		}
		if in.Input.Raw != nil || in.Fixture.Raw != nil {
			paths = append(paths, "raw")
		}
	}
	for _, rule := range route.Outcome.Errors {
		if rule.ServiceStatus == in.Fixture.Status && rule.Status == in.Expected.Status && rule.Code == in.Expected.Code {
			paths = append(paths, errorScenario(rule.ServiceStatus, rule.Status, rule.Code))
			break
		}
	}
	if in.Expected.Status == in.Fixture.Status && slices.Contains(route.Outcome.ErrorStatuses, in.Expected.Status) && in.Expected.Code == "SERVICE_BUSINESS_ERROR" {
		paths = append(paths, errorScenario(in.Expected.Status, in.Expected.Status, in.Expected.Code))
	}
	return paths
}

func caseScenarios(route contract.Route, in candidateSample) []string {
	if in.dataset == nil {
		return sampleScenarios(route, in)
	}
	all := []string{}
	for _, row := range in.dataset {
		all = append(all, sampleScenarios(route, row)...)
	}
	slices.Sort(all)
	return slices.Compact(all)
}

var coverageScopes = []string{"apis:read", "apis:simulate"}

func (s *service) coverageHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.RawQuery != "" {
		platform.Problem(w, 400, "Unexpected query")
		return
	}
	out, err := s.readCoverage(r.Context(), coverageQuery{chi.URLParam(r, "id"), chi.URLParam(r, "apiID")})
	w.Header().Set("Cache-Control", "no-store")
	s.writeBundleResult(w, r, out, 200, err)
}

func (s *service) readCoverage(ctx context.Context, q coverageQuery) ([]coverageCell, error) {
	if !platform.IsUUID(q.Plan) || !platform.IsUUID(q.API) {
		return nil, pgx.ErrNoRows
	}
	if actor(ctx).Role != "admin" && !hasManagementScopes(ctx, coverageScopes...) {
		return nil, &pgconn.PgError{Code: "42501"}
	}
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err = requireResourceWith(ctx, tx.QueryRow, "apis:simulate", "change_set", q.Plan); err != nil {
		return nil, err
	}
	var doc apiChangeDocument
	var valid, exists bool
	err = tx.QueryRow(ctx, `SELECT preview,status='planned' AND expires_at>now(),EXISTS(SELECT FROM management.apis WHERE id=$2) FROM management.change_sets WHERE id=$1`, q.Plan, q.API).Scan(&doc, &valid, &exists)
	if err != nil {
		return nil, err
	}
	var route contract.Route
	var synthetic []syntheticCase
	var sourceAPI string
	for _, c := range doc.Preview.Candidates {
		if c.APIID == q.API {
			route = c.Definition
			synthetic = c.Synthetic
			sourceAPI = c.SourceAPI
			break
		}
	}
	if route.ID == "" {
		return nil, pgx.ErrNoRows
	}
	if exists {
		sourceAPI = q.API
	}
	if sourceAPI != "" {
		for _, scope := range coverageScopes {
			if err = requireResourceWith(ctx, tx.QueryRow, scope, "api", sourceAPI); err != nil {
				return nil, err
			}
		}
	}
	for kind, id := range map[string]string{"api_group": route.GroupID, "service": route.ServiceID} {
		if err = requireResourceWith(ctx, tx.QueryRow, "apis:simulate", kind, id); err != nil {
			return nil, err
		}
	}
	var active int64
	if err = tx.QueryRow(ctx, "SELECT coalesce(version_id,0) FROM gateway.active").Scan(&active); err != nil {
		return nil, err
	}
	valid = valid && active == doc.Preview.ActiveVersion
	policy, err := configDigest(doc.Snapshot.Policy)
	if err != nil {
		return nil, err
	}
	digest, err := draftRevision(route)
	if err != nil {
		return nil, err
	}
	service, upDigest, err := candidateService(doc.Snapshot, route.ServiceID)
	if err != nil {
		return nil, err
	}
	cells := applicableScenarios(route)
	priorities := map[string]int{"unwritten": 0, "not_run": 1, "expired": 2, "passed": 3, "failed": 4}
	record := func(paths []string, key, state string) {
		for i := range cells {
			cell := &cells[i]
			if !slices.Contains(paths, cell.Scenario) {
				continue
			}
			// Even a parameterless route can reject an unexpected body or query.
			if cell.Status == "not_applicable" && cell.Scenario == "validation" {
				cell.Status = "unwritten"
			}
			if cell.Status == "not_applicable" {
				continue
			}
			if priorities[state] > priorities[cell.Status] {
				cell.Status = state
				cell.Cases = []string{}
			}
			if state == cell.Status && len(cell.Cases) < 20 {
				cell.Cases = append(cell.Cases, key)
			}
		}
	}
	for _, item := range synthetic {
		record([]string{"validation"}, item.Key, "not_run")
	}
	rows, err := tx.Query(ctx, `SELECT c.case_key,r.definition FROM management.api_test_cases c
 JOIN management.api_test_case_revisions r ON (r.case_id,r.digest)=(c.id,c.revision)
 WHERE c.api_id=$1 AND c.archived_at IS NULL ORDER BY c.case_key`, q.API)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var key string
		var d caseDefinition
		if err = rows.Scan(&key, &d); err != nil {
			rows.Close()
			return nil, err
		}
		sample, e := d.candidate(q.API, key)
		if e != nil {
			rows.Close()
			return nil, e
		}
		record(caseScenarios(route, sample), key, "not_run")
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	rows, err = tx.Query(ctx, `WITH latest AS (
 SELECT DISTINCT ON(case_key) * FROM management.candidate_attempts
 WHERE change_set_id=$1 AND api_id=$2 ORDER BY case_key,id DESC)
 SELECT a.case_key,a.scenarios,
 CASE WHEN NOT $8 OR (a.case_id IS NOT NULL AND c.id IS NULL) THEN 'expired'
 WHEN e.id IS NULL THEN CASE WHEN a.expires_at>now() AND NOT EXISTS(SELECT FROM management.test_evidence WHERE attempt_id=a.id) THEN 'not_run' ELSE 'expired' END
 WHEN e.passed THEN 'passed' ELSE 'failed' END
 FROM latest a LEFT JOIN management.api_test_cases c
 ON c.id=a.case_id AND c.revision=a.revision AND c.archived_at IS NULL
 LEFT JOIN management.test_evidence e ON e.attempt_id=a.id AND e.candidate_digest=$3 AND e.service_revision_id=$4
 AND e.policy_digest=$5 AND e.compiler_digest=$6 AND e.service_digest=$7 AND e.asserted AND e.service_target='applied'
 AND e.input_digest=a.input_digest AND e.mode='simulate' ORDER BY a.case_key`, q.Plan, q.API, digest, service.Revision, policy, contract.CompilerDigest(), upDigest, valid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var key, state string
		var paths []string
		if err = rows.Scan(&key, &paths, &state); err != nil {
			return nil, err
		}
		record(paths, key, state)
	}
	return cells, rows.Err()
}
