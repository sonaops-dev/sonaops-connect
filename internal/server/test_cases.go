package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
)

type caseInput struct {
	Path    map[string]string   `json:"path,omitempty"`
	Query   map[string][]string `json:"query,omitempty"`
	Headers map[string][]string `json:"headers,omitempty"`
	Body    json.RawMessage     `json:"body,omitempty"`
	Raw     *contract.RawSample `json:"raw,omitempty"`
}

type caseExpectation struct {
	Kind       string            `json:"kind"`
	Validation *sampleValidation `json:"validation,omitempty"`
	Upstream   *sampleUpstream   `json:"upstream,omitempty"`
	Response   *sampleResponse   `json:"response,omitempty"`
}

type caseDefinition struct {
	SyntheticRaw *syntheticRaw     `json:"synthetic_raw,omitempty"`
	Dataset      []caseParameters  `json:"dataset,omitempty"`
	Input        *caseInput        `json:"input"`
	Fixture      *candidateFixture `json:"fixture,omitempty"`
	Expectation  caseExpectation   `json:"expectation"`
}

type caseSource struct {
	Kind       string          `json:"kind"`
	Definition *caseDefinition `json:"definition,omitempty"`
	Revision   string          `json:"revision,omitempty"`
}

type caseRequest struct {
	APIID   string     `json:"api_id"`
	CaseKey string     `json:"case_key"`
	Source  caseSource `json:"source"`
}

type caseView struct {
	CaseKey    string          `json:"case_key"`
	Generation int64           `json:"generation"`
	Revision   string          `json:"revision"`
	Definition *caseDefinition `json:"definition,omitempty"`
}

type caseUpdate struct {
	Generation *int64         `json:"generation"`
	Definition caseDefinition `json:"definition"`
}

type caseArchive struct {
	Generation int64 `json:"generation"`
}

func (d caseDefinition) sample(api, key string) (candidateSample, error) {
	c := candidateSample{APIID: api, CaseKey: key}
	invalid := bundleInputError("Supply a complete exchange or a validation_error expectation")
	if d.Input == nil || !contract.ResourceKey(key) {
		return c, invalid
	}
	i := d.Input
	for _, fields := range []map[string][]string{i.Query, i.Headers} {
		for _, v := range fields {
			if v == nil {
				return c, invalid
			}
		}
	}
	c.Input = draftTestInput{Path: i.Path, Query: i.Query, Headers: i.Headers, Body: i.Body, Raw: i.Raw}
	e := d.Expectation
	switch e.Kind {
	case "exchange":
		if e.Validation != nil || e.Response == nil || e.Upstream == nil || d.Fixture == nil || e.Response.Code == "" || len(e.Response.Data) == 0 || !sampleStatus(e.Response.Status) || !sampleStatus(d.Fixture.Status) {
			return c, invalid
		}
		c.Expected = *e.Response
		c.ExpectedUpstream = e.Upstream
		c.Fixture = *d.Fixture
	case "validation_error":
		if e.Validation == nil || e.Validation.Field == "" || e.Validation.Message == "" || e.Upstream != nil || e.Response != nil || d.Fixture != nil {
			return c, invalid
		}
		c.ExpectedValidation = e.Validation
	default:
		return c, invalid
	}
	if d.SyntheticRaw != nil {
		if err := d.SyntheticRaw.apply(&c); err != nil {
			return c, err
		}
	}
	c.normalize()
	return c, nil
}

func sampleStatus(status int) bool { return status == 101 || status >= 200 && status <= 599 }

func decodeCase(w http.ResponseWriter, r *http.Request, dst any, limit int64) bool {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil || contract.DecodeDocument(raw, dst) != nil {
		platform.Problem(w, 400, "Invalid test case document")
		return false
	}
	return true
}

func (s *service) caseAccess(ctx context.Context, api string, write bool) error {
	if !platform.IsUUID(api) {
		return pgx.ErrNoRows
	}
	scopes := []string{"apis:read", "apis:simulate"}
	if write {
		scopes = append(scopes, "apis:write")
	}
	if actor(ctx).Role != "admin" && !hasManagementScopes(ctx, scopes...) {
		return &pgconn.PgError{Code: "42501"}
	}
	for _, scope := range scopes {
		if err := s.requireResource(ctx, scope, "api", api); err != nil {
			return err
		}
	}
	return nil
}

func (s *service) listCases(ctx context.Context, api string) ([]caseView, error) {
	if err := s.caseAccess(ctx, api, false); err != nil {
		return nil, err
	}
	id, _ := platform.ParseUUID(api)
	rows, err := store.New(s.DB).ListAPITestCases(ctx, id)
	out := make([]caseView, 0, len(rows))
	for _, r := range rows {
		out = append(out, caseView{CaseKey: r.CaseKey, Generation: r.Generation, Revision: r.Revision})
	}
	return out, err
}

func (s *service) getCase(ctx context.Context, api, key string) (caseView, error) {
	var out caseView
	if err := s.caseAccess(ctx, api, false); err != nil {
		return out, err
	}
	id, _ := platform.ParseUUID(api)
	row, err := store.New(s.DB).ReadAPITestCase(ctx, store.ReadAPITestCaseParams{ApiID: id, CaseKey: key})
	if err != nil {
		return out, err
	}
	out = caseView{CaseKey: key, Generation: row.Generation, Revision: row.Revision, Definition: &caseDefinition{}}
	return out, contract.DecodeDocument(row.Definition, out.Definition)
}

func validateStoredCase(d caseDefinition) error {
	if e := d.Expectation.Response; e != nil {
		for key := range e.Headers {
			switch http.CanonicalHeaderKey(key) {
			case "Location", "Retry-After", "Cache-Control":
			default:
				return bundleInputError("Unsupported response header")
			}
		}
	}
	if d.Input.Raw != nil || d.Fixture != nil && d.Fixture.Raw != nil {
		return bundleInputError("Raw contents cannot be saved")
	}
	headers := []map[string][]string{d.Input.Headers}
	if e := d.Expectation.Upstream; e != nil {
		headers = append(headers, e.Headers)
	}
	for _, fields := range headers {
		for k := range fields {
			if !strings.HasPrefix(strings.ToLower(k), "x-api-param-") {
				return bundleInputError("Only declared business headers are allowed")
			}
		}
	}
	raw, err := json.Marshal(d)
	if err != nil || len(raw) > 1<<20 || !contract.SafeTestLiteral(raw) {
		return bundleInputError("Use bounded synthetic fixtures without credentials")
	}
	return nil
}

func (s *service) changeCase(ctx context.Context, api, key string, generation int64, d *caseDefinition) (caseView, error) {
	var out caseView
	if err := s.caseAccess(ctx, api, true); err != nil {
		return out, err
	}
	if !contract.ResourceKey(key) || generation < 0 || d == nil && generation == 0 {
		return out, bundleInputError("Invalid case key or generation")
	}
	var digest string
	if d != nil {
		if _, err := d.samples(api, key); err != nil {
			return out, err
		}
		if err := validateStoredCase(*d); err != nil {
			return out, err
		}
		var err error
		digest, err = configDigest(d)
		if err != nil {
			return out, err
		}
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	// Serialize the active byte budget and generation checks per API.
	var locked string
	if generation > 0 {
		err = tx.QueryRow(ctx, `SELECT id::text FROM management.api_test_cases WHERE api_id=$1 AND case_key=$2 FOR UPDATE`, api, key).Scan(&locked)
		if err != nil {
			return out, err
		}
	}
	if err = tx.QueryRow(ctx, "SELECT id::text FROM management.apis WHERE id=$1 FOR UPDATE", api).Scan(&locked); err != nil {
		return out, err
	}
	var id string
	action := "test_case.saved"
	if generation == 0 {
		id = platform.UUID()
		_, err = tx.Exec(ctx, `INSERT INTO management.api_test_cases(id,api_id,case_key,generation,revision) VALUES($1,$2,$3,1,$4)`, id, api, key, digest)
	} else {
		if d == nil {
			action = "test_case.archived"
		}
		err = tx.QueryRow(ctx, `UPDATE management.api_test_cases
 SET generation=generation+1,revision=coalesce(nullif($4,''),revision),
     archived_at=CASE WHEN $4='' THEN now() END
 WHERE api_id=$1 AND case_key=$2 AND generation=$3 AND archived_at IS NULL
 RETURNING id::text,revision`, api, key, generation, digest).Scan(&id, &digest)
		if err == pgx.ErrNoRows {
			return out, releaseFault{"Reload the current test case"}
		}
	}
	if err != nil {
		return out, err
	}
	if d != nil {
		_, err = tx.Exec(ctx, `INSERT INTO management.api_test_case_revisions(case_id,digest,definition,actor_id)
  VALUES ($1,$2,$3,$4) ON CONFLICT(case_id,digest) DO NOTHING`, id, digest, d, actor(ctx).ID)
		if err != nil {
			return out, err
		}
		var fits bool
		err = tx.QueryRow(ctx, `SELECT count(*)<=256 AND sum(octet_length(r.definition::text))<=16777216
  FROM management.api_test_cases c JOIN management.api_test_case_revisions r ON (r.case_id,r.digest)=(c.id,c.revision)
  WHERE c.api_id=$1 AND c.archived_at IS NULL`, api).Scan(&fits)
		if err != nil {
			return out, err
		}
		if !fits {
			return out, bundleInputError("Active test cases exceed the API budget")
		}
	}
	if err = audit(ctx, tx, action, id); err != nil {
		return out, err
	}
	return caseView{CaseKey: key, Generation: generation + 1, Revision: digest}, tx.Commit(ctx)
}

func (s *service) testCases(w http.ResponseWriter, r *http.Request) {
	api := entityID(w, r)
	if api == "" {
		return
	}
	key := chi.URLParam(r, "key")
	var out any
	var err error
	switch r.Method {
	case http.MethodGet:
		if key == "" {
			out, err = s.listCases(r.Context(), api)
		} else {
			out, err = s.getCase(r.Context(), api, key)
		}
	case http.MethodPut:
		var in caseUpdate
		if !decodeCase(w, r, &in, 3<<20) {
			return
		}
		if in.Generation == nil {
			platform.Problem(w, 400, "Generation required")
			return
		}
		out, err = s.changeCase(r.Context(), api, key, *in.Generation, &in.Definition)
	case http.MethodDelete:
		var in caseArchive
		if !decodeCase(w, r, &in, 1024) {
			return
		}
		out, err = s.changeCase(r.Context(), api, key, in.Generation, nil)
	}
	s.writeBundleResult(w, r, out, 200, err)
}

func (s *service) resolveCase(ctx context.Context, in caseRequest) (candidateSample, error) {
	src := in.Source
	switch src.Kind {
	case "revision":
		if src.Definition == nil && src.Revision != "" {
			current, err := s.getCase(ctx, in.APIID, in.CaseKey)
			if err != nil {
				return candidateSample{}, err
			}
			if current.Revision != src.Revision {
				return candidateSample{}, releaseFault{"Reload the current test case"}
			}
			c, err := current.Definition.candidate(in.APIID, in.CaseKey)
			c.revision = current.Revision
			return c, err
		}
	case "inline":
		if src.Definition != nil && src.Revision == "" {
			return src.Definition.candidate(in.APIID, in.CaseKey)
		}
	}
	return candidateSample{}, bundleInputError("Select exactly one case source")
}

func (s *service) runCase(ctx context.Context, id string, in caseRequest) (candidateTestResult, error) {
	c, err := s.resolveCase(ctx, in)
	if err != nil {
		return candidateTestResult{}, err
	}
	return s.runCandidateSample(ctx, id, c)
}
