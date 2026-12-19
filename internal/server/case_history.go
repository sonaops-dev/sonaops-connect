package server

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type caseHistoryQuery struct {
	API     string `json:"api_id"`
	Key     string `json:"case_key"`
	Against string `json:"against,omitempty"`
}
type priorCase struct {
	Revision string    `json:"revision"`
	Created  time.Time `json:"created_at"`
}
type caseHistory struct {
	Current string      `json:"current"`
	Prior   []priorCase `json:"prior"`
	Against string      `json:"against,omitempty"`
	Paths   []string    `json:"paths,omitempty"`
}

func (s *service) caseHistoryHTTP(w http.ResponseWriter, r *http.Request) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(q) > 0 && (len(q) != 1 || len(q["against"]) != 1 || q.Get("against") == "") {
		platform.Problem(w, 400, "Invalid case comparison")
		return
	}
	out, err := s.readCaseHistory(r.Context(), caseHistoryQuery{chi.URLParam(r, "id"), chi.URLParam(r, "key"), q.Get("against")})
	w.Header().Set("Cache-Control", "no-store")
	s.writeBundleResult(w, r, out, 200, err)
}

func (s *service) readCaseHistory(ctx context.Context, q caseHistoryQuery) (caseHistory, error) {
	out := caseHistory{Prior: []priorCase{}}
	if err := s.caseAccess(ctx, q.API, false); err != nil {
		return out, err
	}
	if !contract.ResourceKey(q.Key) || len(q.Against) > 71 {
		return out, bundleInputError("Invalid test case key or digest")
	}
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	var id string
	err = tx.QueryRow(ctx, "SELECT id::text,revision FROM management.api_test_cases WHERE api_id=$1 AND case_key=$2 AND archived_at IS NULL", q.API, q.Key).Scan(&id, &out.Current)
	if err != nil {
		return out, err
	}
	rows, err := tx.Query(ctx, `SELECT digest,created_at FROM management.api_test_case_revisions
 WHERE case_id=$1 AND digest<>$2 ORDER BY created_at DESC,digest LIMIT 50`, id, out.Current)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var row priorCase
		if err = rows.Scan(&row.Revision, &row.Created); err != nil {
			rows.Close()
			return out, err
		}
		out.Prior = append(out.Prior, row)
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	if q.Against == "" {
		return out, nil
	}
	var current, prior caseDefinition
	err = tx.QueryRow(ctx, `SELECT c.definition,p.definition FROM management.api_test_case_revisions c
 JOIN management.api_test_case_revisions p ON p.case_id=c.case_id
 WHERE c.case_id=$1 AND c.digest=$2 AND p.digest=$3 AND c.digest<>p.digest`, id, out.Current, q.Against).Scan(&current, &prior)
	if err != nil {
		return out, err
	}
	out.Against = q.Against
	out.Paths = mismatchPaths("", prior, current)
	return out, nil
}
