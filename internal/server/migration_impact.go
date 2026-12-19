package server

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

var migrationScopes = []string{"apis:read", "applications:read", "logs:read"}

type migrationQuery struct {
	From   string `json:"from,omitempty"`
	To     string `json:"to,omitempty"`
	Cursor string `json:"cursor,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

type migrationActivity struct {
	Calls       int64      `json:"calls"`
	ActiveDays  int64      `json:"active_utc_days"`
	Granted     bool       `json:"granted"`
	LastCall    *time.Time `json:"last_call,omitempty"`
	LastSuccess *time.Time `json:"last_success,omitempty"`
	Outcome     string     `json:"outcome,omitempty"`
}

type migrationRow struct {
	ID          string             `json:"id"`
	Name        string             `json:"name"`
	Source      migrationActivity  `json:"source"`
	Replacement *migrationActivity `json:"replacement,omitempty"`
	Observation string             `json:"observation"`
}

type migrationBucket struct {
	From        time.Time `json:"from"`
	Source      int64     `json:"source"`
	Replacement int64     `json:"replacement"`
}
type migrationImpact struct {
	Trend []migrationBucket `json:"trend"`

	Base         int64                `json:"base_version"`
	From         time.Time            `json:"from"`
	To           time.Time            `json:"to"`
	Family       string               `json:"family_id"`
	Version      string               `json:"version"`
	Replacement  string               `json:"replacement_version,omitempty"`
	Applications []migrationRow       `json:"applications"`
	Unassigned   []migrationDeveloper `json:"unassigned"`
	Next         string               `json:"next_cursor,omitempty"`
}

type migrationDeveloper struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (row migrationRow) observation() string {
	old, next := row.Source, migrationActivity{}
	if row.Replacement != nil {
		next = *row.Replacement
	}
	switch {
	case old.LastCall == nil && next.LastCall == nil:
		return "unobserved"
	case old.LastSuccess == nil && next.LastSuccess == nil:
		return "failed_only"
	case old.LastCall != nil && next.LastCall != nil:
		return "parallel"
	case old.LastCall != nil:
		return "source_only"
	default:
		return "replacement_only"
	}
}

func (s *service) migrationHTTP(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" {
		return
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		platform.Problem(w, 400, "Invalid migration filters")
		return
	}
	for key, values := range q {
		if len(values) != 1 || values[0] == "" || (key != "from" && key != "to" && key != "cursor" && key != "limit") {
			platform.Problem(w, 400, "Invalid migration filters")
			return
		}
	}
	limit, err := positiveFilter(q.Get("limit"), 100, 50)
	if err != nil {
		platform.Problem(w, 400, "Invalid page limit")
		return
	}
	result, err := s.readMigration(r.Context(), id, migrationQuery{q.Get("from"), q.Get("to"), q.Get("cursor"), limit})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	platform.JSON(w, 200, result)
}

// A continuation carries the original window even when the first page used defaults.
// Its checksum detects mixed queries. Authorization is evaluated independently on every read.
func (m migrationImpact) cursor(ctx context.Context, api, kind, id string) (string, error) {
	prefix := strings.Join([]string{m.From.Format(time.RFC3339Nano), m.To.Format(time.RFC3339Nano), strconv.FormatInt(m.Base, 10), kind, id}, "/")
	digest, err := configDigest([]string{managementAccess(ctx).ActorType(), actor(ctx).ID, api, prefix})
	return prefix + "/" + digest, err
}

func sameMigrationInstant(input, canonical string) bool {
	value, err := time.Parse(time.RFC3339Nano, input)
	return err == nil && strings.HasSuffix(input, "Z") && value.Format(time.RFC3339Nano) == canonical
}

func (m *migrationImpact) window(ctx context.Context, api string, q migrationQuery) (string, string, error) {
	invalid := bundleInputError("Use a UTC window of up to 30 days or a matching migration cursor")
	kind, id := "", ""
	var base int64
	if q.Cursor != "" {
		fields := strings.SplitN(q.Cursor, "/", 6)
		if len(fields) != 6 || (fields[3] != "application" && fields[3] != "developer") || !platform.IsUUID(fields[4]) {
			return "", "", invalid
		}
		kind, id = fields[3], fields[4]
		base, _ = strconv.ParseInt(fields[2], 10, 64)
		if base <= 0 || (q.From == "") != (q.To == "") ||
			(q.From != "" && (!sameMigrationInstant(q.From, fields[0]) || !sameMigrationInstant(q.To, fields[1]))) {
			return "", "", invalid
		}
		q.From, q.To = fields[0], fields[1]
	}
	m.To = time.Now().UTC().Truncate(time.Microsecond)
	if q.From != "" || q.To != "" {
		from, e1 := time.Parse(time.RFC3339Nano, q.From)
		to, e2 := time.Parse(time.RFC3339Nano, q.To)
		if e1 != nil || e2 != nil || !strings.HasSuffix(q.From, "Z") || !strings.HasSuffix(q.To, "Z") || !from.Before(to) || to.Sub(from) > 30*24*time.Hour {
			return "", "", invalid
		}
		m.From, m.To = from, to
	} else {
		m.From = m.To.Add(-7 * 24 * time.Hour)
	}
	if q.Cursor != "" {
		prior := *m
		prior.Base = base
		expected, err := prior.cursor(ctx, api, kind, id)
		if err != nil {
			return "", "", err
		}
		if q.Cursor != expected {
			return "", "", invalid
		}
		if base != m.Base {
			return "", "", releaseFault{"Published version changed. Refresh the migration report."}
		}
	}
	return kind, id, nil
}

func checkMigrationAPI(ctx context.Context, tx pgx.Tx, id string) error {
	for _, scope := range []string{"apis:read", "logs:read"} {
		if err := requireResourceWith(ctx, tx.QueryRow, scope, "api", id); err != nil {
			return err
		}
	}
	return nil
}

func (s *service) readMigration(ctx context.Context, id string, q migrationQuery) (migrationImpact, error) {
	var out migrationImpact
	if actor(ctx).Role != "admin" && !hasManagementScopes(ctx, migrationScopes...) {
		return out, &pgconn.PgError{Code: "42501"}
	}
	if q.Limit == 0 {
		q.Limit = 50
	}
	if q.Limit < 1 || q.Limit > 100 {
		return out, bundleInputError("Invalid page limit")
	}
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	if err = checkMigrationAPI(ctx, tx, id); err != nil {
		return out, err
	}
	if err = tx.QueryRow(ctx, "SELECT coalesce(version_id,0) FROM gateway.active").Scan(&out.Base); err != nil {
		return out, err
	}
	kind, after, err := out.window(ctx, id, q)
	if err != nil {
		return out, err
	}
	snapshot, err := loadRelease(ctx, tx, out.Base)
	if err != nil {
		return out, err
	}
	var source *contract.ConsumerVersion
	for _, r := range snapshot.Routes {
		if r.ID == id {
			source = r.ConsumerVersion
			break
		}
	}
	if source == nil {
		return out, pgx.ErrNoRows
	}
	out.Family, out.Version = source.FamilyID, source.Version
	target := ""
	for _, r := range snapshot.Routes {
		v := r.ConsumerVersion
		if source.ReplacementVersion == "" || v == nil || v.FamilyID != source.FamilyID || v.Version != source.ReplacementVersion {
			continue
		}
		if err = checkMigrationAPI(ctx, tx, r.ID); err != nil {
			var denied *pgconn.PgError
			if !errors.As(err, &denied) || denied.Code != "42501" {
				return out, err
			}
			break
		}
		target, out.Replacement = r.ID, v.Version
		break
	}
	if err = out.loadRows(ctx, tx, id, target, kind, after, q.Limit); err != nil {
		return migrationImpact{}, err
	}
	return out, tx.Commit(ctx)
}
