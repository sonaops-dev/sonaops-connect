package server

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func requireConsoleOperator(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		role := actor(r.Context()).Role
		if role != "admin" && role != "operator" {
			platform.Problem(w, 403, "Access denied")
			return
		}
		next.ServeHTTP(w, r)
	})
}
func (s *service) browserSession(w http.ResponseWriter, r *http.Request) {
	a := actor(r.Context())
	scopes := []string{}
	permissions := []resourcePermission{}
	if a.Role == "operator" {
		scopes = managementScopes(r.Context())
		rows, err := s.DB.Query(r.Context(), `SELECT scope,resource_kind,resource_id::text FROM management.resource_permissions WHERE actor_type='operator_account' AND actor_key=$1 ORDER BY scope,resource_kind,resource_id`, a.ID)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		permissions, err = pgx.CollectRows(rows, pgx.RowToStructByPos[resourcePermission])
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if permissions == nil {
			permissions = []resourcePermission{}
		}
	}
	platform.JSON(w, 200, struct {
		identity
		Scopes      []string             `json:"scopes"`
		Permissions []resourcePermission `json:"permissions"`
	}{a, scopes, permissions})
}
func (s *service) mountOperatorAccounts(r chi.Router) {
	r.Get("/operator-accounts", s.operatorAccounts)
	r.Post("/operator-accounts", s.createOperatorAccount)
	r.Post("/operator-accounts/{id}/account", s.controlOperatorAccount)
}

type operatorAccountView struct {
	ID                         string               `json:"id"`
	Email                      string               `json:"email"`
	Enabled                    bool                 `json:"enabled"`
	Scopes                     []string             `json:"scopes"`
	MustChangePassword         bool                 `json:"must_change_password"`
	TemporaryPasswordExpiresAt *time.Time           `json:"temporary_password_expires_at,omitempty"`
	CreatedAt                  time.Time            `json:"created_at"`
	Permissions                []resourcePermission `json:"permissions"`
}

func (s *service) operatorAccounts(w http.ResponseWriter, r *http.Request) {
	rows, err := s.DB.Query(r.Context(), `SELECT id::text,email,enabled,scopes,must_change_password,temporary_password_expires_at,created_at FROM management.operator_accounts ORDER BY created_at,id`)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	items := []operatorAccountView{}
	for rows.Next() {
		var item operatorAccountView
		if err = rows.Scan(&item.ID, &item.Email, &item.Enabled, &item.Scopes, &item.MustChangePassword, &item.TemporaryPasswordExpiresAt, &item.CreatedAt); err != nil {
			rows.Close()
			s.fail(w, r, err)
			return
		}
		items = append(items, item)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for i := range items {
		rows, err := s.DB.Query(r.Context(), `SELECT scope,resource_kind,resource_id::text FROM management.resource_permissions WHERE actor_type='operator_account' AND actor_key=$1 ORDER BY scope,resource_kind,resource_id`, items[i].ID)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		items[i].Permissions, err = pgx.CollectRows(rows, pgx.RowToStructByPos[resourcePermission])
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if items[i].Permissions == nil {
			items[i].Permissions = []resourcePermission{}
		}
	}
	platform.JSON(w, 200, items)
}
func (s *service) createOperatorAccount(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email  string   `json:"email"`
		Scopes []string `json:"scopes"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Scopes == nil || !contract.ValidOperatorScopes(in.Scopes) {
		platform.Problem(w, 400, "Supply explicit valid operator scopes")
		return
	}
	s.operatorControl(w, r, "/internal/operator-accounts", contract.OperatorAccountProvision{Email: in.Email, Scopes: in.Scopes, ActorID: actor(r.Context()).ID}, 201)
}
func (s *service) controlOperatorAccount(w http.ResponseWriter, r *http.Request) {
	id := entityID(w, r)
	if id == "" {
		return
	}
	var in struct {
		Action  string   `json:"action"`
		Enabled *bool    `json:"enabled,omitempty"`
		Email   *string  `json:"email,omitempty"`
		Scopes  []string `json:"scopes,omitempty"`
	}
	if !decode(w, r, &in) {
		return
	}
	if (in.Action == "set_enabled") != (in.Enabled != nil) || (in.Action == "set_email") != (in.Email != nil) || (in.Action == "set_scopes") != (in.Scopes != nil) {
		platform.Problem(w, 400, "Invalid operator account action")
		return
	}
	switch in.Action {
	case "set_enabled", "set_email", "set_scopes", "reset_password", "revoke_sessions":
	default:
		platform.Problem(w, 400, "Invalid operator account action")
		return
	}
	if !contract.ValidOperatorScopes(in.Scopes) {
		platform.Problem(w, 400, "Invalid scopes")
		return
	}
	action := contract.OperatorAccountAction{Action: in.Action, Enabled: in.Enabled, Scopes: in.Scopes, ActorID: actor(r.Context()).ID}
	if in.Email != nil {
		action.Email = *in.Email
	}
	expected := 204
	if in.Action == "reset_password" {
		expected = 200
	}
	s.operatorControl(w, r, "/internal/operator-accounts/"+id+"/account", action, expected)
}
func (s *service) operatorControl(w http.ResponseWriter, r *http.Request, path string, input any, expected int) {
	var out contract.DeveloperProvisionResult
	status, err := s.identityControl.request(r.Context(), http.MethodPost, path, input, &out)
	if err != nil {
		platform.ProblemCode(w, 503, "IDENTITY_UNAVAILABLE", "Identity service is temporarily unavailable")
		return
	}
	if status == expected {
		platform.NotifyAccessChanged(r.Context(), s.Redis)
		if status == 204 {
			w.WriteHeader(status)
		} else if !platform.IsUUID(out.ID) || out.InitialPassword == "" || out.Email == "" || out.ExpiresAt.IsZero() {
			platform.Problem(w, 503, "Incomplete operator credential")
		} else {
			platform.JSON(w, status, out)
		}
		return
	}
	switch status {
	case 400, 403, 404, 409, 429:
		platform.Problem(w, status, "Operator account action rejected")
	default:
		platform.Problem(w, 503, "Identity service is temporarily unavailable")
	}
}

// Long-running console tests recheck their authenticated session and exact grants;
// revocation cancels the private upstream request within one polling interval.
func (s *service) watchOperatorTest(ctx context.Context, r *http.Request, apiID, upstreamID, target string, cancel context.CancelFunc) {
	if actor(r.Context()).Role != "operator" {
		return
	}
	client := s.browsers[r.Host]
	cookie, err := r.Cookie(platform.BrowserCookieName(client.origin, "sonaops_session_"+client.id))
	if err != nil {
		cancel()
		return
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			var allowed bool
			checkCtx, checkCancel := context.WithTimeout(ctx, 500*time.Millisecond)
			err := s.DB.QueryRow(checkCtx, `SELECT EXISTS(SELECT 1 FROM auth.browser_sessions b
 JOIN management.operator_accounts a ON a.id=b.account_id
 WHERE b.digest=$1 AND b.client_id=$2 AND b.expires_at>now() AND a.enabled
 AND 'apis:test'=ANY(a.scopes)
 AND EXISTS(SELECT 1 FROM management.resource_permissions p WHERE p.actor_type='operator_account' AND p.actor_key=a.id::text AND p.scope='apis:test' AND p.resource_kind='api' AND p.resource_id=$3)
 AND ($4!='pending' OR ('upstreams:test'=ANY(a.scopes) AND EXISTS(SELECT 1 FROM management.resource_permissions p WHERE p.actor_type='operator_account' AND p.actor_key=a.id::text AND p.scope='upstreams:test' AND p.resource_kind='upstream' AND p.resource_id=$5))))`, platform.Digest(cookie.Value), client.id, apiID, target, upstreamID).Scan(&allowed)
			checkCancel()
			if err != nil || !allowed {
				cancel()
				return
			}
		}
	}
}
