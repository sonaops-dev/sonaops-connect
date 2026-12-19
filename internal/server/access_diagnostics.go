package server

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

var diagnosticScopes = []string{"applications:read", "developers:read", "apis:read", "upstreams:read"}

type diagnosticInput struct {
	Application string `json:"application_id"`
	API         string `json:"api_id"`
}

type accessDiagnostic struct {
	Base         int64      `json:"base_version"`
	Published    bool       `json:"published"`
	Version      string     `json:"version,omitempty"`
	State        string     `json:"state,omitempty"`
	Developer    bool       `json:"developer_enabled"`
	Application  bool       `json:"application_enabled"`
	Grant        bool       `json:"developer_granted"`
	Assigned     bool       `json:"application_assigned"`
	Enabled      bool       `json:"api_enabled"`
	Upstream     *bool      `json:"upstream_enabled,omitempty"`
	NotRetired   bool       `json:"not_retired"`
	WithinSunset bool       `json:"within_sunset"`
	Sunset       *time.Time `json:"sunset_at,omitempty"`
	Allowed      bool       `json:"configuration_allowed"`
}

func (s *service) diagnoseHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.RawQuery != "" {
		platform.Problem(w, 400, "Unexpected query parameters")
		return
	}
	out, err := s.diagnoseAccess(r.Context(), diagnosticInput{chi.URLParam(r, "id"), chi.URLParam(r, "apiID")})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	platform.JSON(w, 200, out)
}

func (s *service) diagnoseAccess(ctx context.Context, in diagnosticInput) (accessDiagnostic, error) {
	var out accessDiagnostic
	if !platform.IsUUID(in.Application) || !platform.IsUUID(in.API) {
		return out, bundleInputError("Expected application and API UUIDs")
	}
	if actor(ctx).Role != "admin" && !hasManagementScopes(ctx, diagnosticScopes...) {
		return out, &pgconn.PgError{Code: "42501"}
	}
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	check := func(kind, id string) error { return requireResourceWith(ctx, tx.QueryRow, kind+"s:read", kind, id) }
	if err = check("application", in.Application); err != nil {
		return out, err
	}
	if err = check("api", in.API); err != nil {
		return out, err
	}
	var developer string
	if err = tx.QueryRow(ctx, "SELECT developer_id::text FROM management.applications WHERE id=$1", in.Application).Scan(&developer); err != nil {
		return out, err
	}
	if err = check("developer", developer); err != nil {
		return out, err
	}
	if err = tx.QueryRow(ctx, "SELECT coalesce(version_id,0) FROM gateway.active").Scan(&out.Base); err != nil {
		return out, err
	}
	snapshot, err := loadRelease(ctx, tx, out.Base)
	if err != nil {
		return out, err
	}
	var upstream any
	for _, route := range snapshot.Routes {
		if route.ID != in.API {
			continue
		}
		if err = check("upstream", route.UpstreamID); err != nil {
			return accessDiagnostic{}, err
		}
		upstream = route.UpstreamID
		out.Published = true
		if v := route.ConsumerVersion; v != nil {
			out.Version, out.State = v.Version, v.State
		}
		break
	}
	err = tx.QueryRow(ctx, `SELECT developer_enabled, application_enabled, developer_granted, application_assigned,
 api_enabled, upstream_enabled, not_retired, within_sunset, sunset_at, allowed
 FROM management.access_checks($1,$2,$3)`, in.Application, in.API, upstream).Scan(&out.Developer, &out.Application, &out.Grant, &out.Assigned, &out.Enabled, &out.Upstream, &out.NotRetired, &out.WithinSunset, &out.Sunset, &out.Allowed)
	if err != nil {
		return accessDiagnostic{}, err
	}
	return out, tx.Commit(ctx)
}
