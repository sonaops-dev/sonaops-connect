package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
	"github.com/sonaops/sonaops-connect/internal/webhook"
)

type identity struct {
	ID          string `json:"id"`
	Email       string `json:"email"`
	Role        string `json:"role"`
	DeveloperID string `json:"developer_id,omitempty"`
}

type identityKey struct{}

type browser struct {
	origin string
	role   string
	id     string
}

type service struct {
	bundleTrustFile    string
	regressionReadOnly []string
	*platform.Resources
	store    *store.Queries
	policy   *platform.PolicyWatcher
	browsers map[string]browser
	upstreamControl
	identityControl            controlClient
	issuer                     string
	managementOrigin           string
	managementVerifier         *platform.JWTVerifier
	managementOperatorProvider *managementOperatorProvider
	webhooks                   *webhook.Service
}

func New(ctx context.Context, resources *platform.Resources) http.Handler {
	console := platform.Origin(platform.Required("CONSOLE_ORIGIN"))
	portal := platform.Origin(platform.Required("PORTAL_ORIGIN"))
	s := &service{
		bundleTrustFile:    os.Getenv("BUNDLE_TRUSTED_PUBLIC_KEY_FILE"),
		regressionReadOnly: strings.Fields(os.Getenv("TEST_REGRESSION_READONLY_API_IDS")),
		Resources:          resources,
		store:              store.New(resources.DB),
		policy:             platform.StartPolicyWatcher(ctx, resources),
		browsers: map[string]browser{
			console.Host: {console.String(), "admin", "sonaops-console"},
			portal.Host:  {portal.String(), "developer", "sonaops-portal"},
		},
		upstreamControl:  loadUpstreamControl(),
		identityControl:  loadControlClient("AUTH_CONTROL_URL", "IDENTITY_CONTROL_TOKEN_FILE"),
		managementOrigin: platform.ManagementOrigin(),
		issuer:           platform.Origin(platform.Required("AUTH_ISSUER")).String(),
	}
	s.managementVerifier = loadManagementVerifier(ctx, s.managementOrigin, s.identityControl.origin)
	s.managementOperatorProvider = loadManagementOperatorProvider(ctx, s.managementOrigin)
	s.startWebhookDelivery(ctx)
	go s.retain(ctx)
	r := platform.Router()
	r.Get("/readyz", s.Ready)
	r.Get("/metrics", s.metrics)
	r.Get("/platform", s.platformInfo)
	r.Route("/manage", func(r chi.Router) {
		r.Use(s.authenticate)
		r.Get("/session", s.browserSession)
		r.Route("/admin", func(r chi.Router) {
			r.Use(requireConsoleOperator)
			s.mountManagementRoutes(r)
			r.With(requireManagementScopes("overview:read")).Get("/overview/workspace", s.overviewWorkspace)
			r.Group(func(r chi.Router) {
				r.Use(require("admin"))
				s.mountManagementClients(r)
				s.mountOperatorAccounts(r)
				s.mountEventAdmin(r)
			})
		})
		r.Route("/portal", func(r chi.Router) {
			r.Use(require("developer"))
			s.mountEventPortal(r)
			r.Get("/overview", s.portalOverview)
			r.Get("/applications", s.applications)
			r.Post("/applications", s.createApplication)
			r.Put("/applications/{id}", s.updateApplication)
			r.Get("/catalog", s.catalog)
			r.Get("/openapi.json", s.openAPI)
			r.Get("/catalog/{id}/openapi.json", s.openAPI)
			r.Get("/logs", s.calls)
		})
	})
	if s.managementOrigin != "" {
		s.mountExternalManagement(r)
		s.mountMock(r)
	}
	return r
}

func (s *service) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		client, ok := s.browsers[r.Host]
		if !ok || (r.Method != "GET" && !platform.SameOrigin(r, client.origin)) {
			platform.Problem(w, 403, "Invalid request origin")
			return
		}
		name := platform.BrowserCookieName(client.origin, "sonaops_session_"+client.id)
		cookie, err := r.Cookie(name)
		if err != nil || len(cookie.Value) != 43 {
			platform.Problem(w, 401, "Sign in to continue")
			return
		}
		row, err := s.store.GetBrowserSession(r.Context(), store.GetBrowserSessionParams{
			Digest: platform.Digest(cookie.Value), ClientID: client.id,
		})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && row.Role != client.role && !(client.role == "admin" && row.Role == "operator")) {
			platform.Problem(w, 401, "Session expired")
			return
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
		a := identity{row.AccountID.String(), row.Email, row.Role, row.DeveloperID.String()}
		ctx := context.WithValue(r.Context(), identityKey{}, a)
		if a.Role == "operator" {
			var scopes []string
			if err := s.DB.QueryRow(ctx, "SELECT scopes FROM management.operator_accounts WHERE id=$1 AND enabled", a.ID).Scan(&scopes); err != nil {
				s.fail(w, r, err)
				return
			}
			ctx = context.WithValue(ctx, managementIdentityKey{}, contract.ManagementAccess{OperatorAccountID: a.ID, Scopes: scopes, RequestID: platform.RequestID(r)})
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func actor(ctx context.Context) identity { return ctx.Value(identityKey{}).(identity) }

func require(role string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if actor(r.Context()).Role != role {
				platform.Problem(w, 403, "Access denied")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (s *service) fail(w http.ResponseWriter, r *http.Request, err error) {
	var pgErr *pgconn.PgError
	var conflict releaseFault
	var invalid bundleInputError
	switch {
	case errors.As(err, &invalid):
		platform.Problem(w, 400, invalid.Error())
	case errors.As(err, &conflict):
		platform.Problem(w, 409, conflict.Error())
	case errors.Is(err, pgx.ErrNoRows):
		platform.Problem(w, 404, "Record not found")
	case errors.As(err, &pgErr) && pgErr.Code == "23505":
		platform.Problem(w, 409, "Record already exists or route conflicts")
	case errors.As(err, &pgErr) && pgErr.Code == "42501":
		platform.Problem(w, 403, "Access denied")
	case errors.As(err, &pgErr) && pgErr.Code == "23503":
		platform.Problem(w, 400, "Related record not found")
	default:
		if errors.As(err, &pgErr) {
			slog.Warn("management request failed", "method", r.Method, "route", chi.RouteContext(r.Context()).RoutePattern(), "db_code", pgErr.Code)
		} else {
			slog.Warn("management request failed", "error", err)
		}
		platform.Problem(w, 503, "Service temporarily unavailable")
	}
}

func decode(w http.ResponseWriter, r *http.Request, into any, limits ...int64) bool {
	max := int64(128 << 10)
	if len(limits) > 0 {
		max = limits[0]
	}
	if platform.ReadJSON(w, r, into, max) != nil {
		platform.Problem(w, 400, "Invalid JSON form")
		return false
	}
	return true
}

func entityID(w http.ResponseWriter, r *http.Request) string {
	id := chi.URLParam(r, "id")
	if !platform.IsUUID(id) {
		platform.Problem(w, 404, "Record not found")
		return ""
	}
	return id
}

func list[T any](w http.ResponseWriter, r *http.Request, s *service, query string, args ...any) {
	rows, err := s.DB.Query(r.Context(), query, args...)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[T])
	if err != nil {
		s.fail(w, r, err)
		return
	}
	scope, _ := r.Context().Value(resourceContextKey{}).(resourcePermission)
	items, err = filterResourceRows(r.Context(), s, scope.Scope, scope.Kind, items)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if items == nil {
		items = []T{}
	}
	platform.JSON(w, 200, items)
}

func (s *service) change(w http.ResponseWriter, r *http.Request, fn func(pgx.Tx) error) bool {
	tx, err := s.DB.Begin(r.Context())
	if err == nil {
		defer tx.Rollback(r.Context())
		err = fn(tx)
		if err == nil {
			err = tx.Commit(r.Context())
		}
	}
	if err != nil {
		s.fail(w, r, err)
	}
	if err == nil {
		platform.NotifyAccessChanged(r.Context(), s.Redis)
	}
	return err == nil
}

func audit(ctx context.Context, tx pgx.Tx, action, subject string) error {
	access := managementAccess(ctx)
	_, err := tx.Exec(ctx, `INSERT INTO audit.events(actor,action,subject,actor_type,
credential_id,request_id,operator_issuer,operator_subject,oauth_client_id)
VALUES($1,$2,$3,$4,NULLIF($5,'')::uuid,NULLIF($6,'')::uuid,NULLIF($7,''),NULLIF($8,''),NULLIF($9,''))`,
		actor(ctx).ID, action, subject, access.ActorType(), access.CredentialID, access.RequestID,
		access.OperatorIssuer, access.OperatorSubject, access.OAuthClientID)
	return err
}

func changed(tag pgconn.CommandTag, err error) error {
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

func trimmed(value string, max int) (string, bool) {
	value = strings.TrimSpace(value)
	return value, value != "" && len(value) <= max
}

func (s *service) retain(ctx context.Context) {
	timer := time.NewTicker(time.Hour)
	defer timer.Stop()
	for {
		s.prune(ctx)
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
	}
}

func (s *service) prune(ctx context.Context) {
	ctx, stop := context.WithTimeout(ctx, 30*time.Second)
	defer stop()
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		if ctx.Err() == nil {
			slog.Warn("retention transaction failed", "error", err)
		}
		return
	}
	defer tx.Rollback(ctx)
	var acquired bool
	if err := tx.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock(802551)").Scan(&acquired); err != nil || !acquired {
		return
	}
	if _, err := tx.Exec(ctx, "SELECT management.prune_temporary_state()"); err != nil {
		slog.Warn("temporary management and instance retention failed", "error", err)
		return
	}
	policy, ok := s.policy.Current()
	if !ok {
		if err := tx.Commit(ctx); err != nil {
			slog.Warn("retention transaction commit failed", "error", err)
		}
		return
	}
	if _, err := tx.Exec(ctx, `DELETE FROM audit.calls WHERE id IN (
SELECT id FROM audit.calls WHERE occurred_at < now()-make_interval(days=>$1) ORDER BY occurred_at LIMIT 100000)`,
		policy.CallRetentionDays); err != nil {
		slog.Warn("call retention deletion failed", "error", err)
		return
	}
	if _, err := tx.Exec(ctx, `DELETE FROM audit.events WHERE id IN (
SELECT id FROM audit.events WHERE occurred_at < now()-make_interval(days=>$1) ORDER BY occurred_at LIMIT 100000)`,
		policy.AuditRetentionDays); err != nil {
		slog.Warn("audit retention deletion failed", "error", err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		slog.Warn("retention transaction commit failed", "error", err)
	}
}
