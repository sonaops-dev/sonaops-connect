package auth

import (
	"context"
	"encoding/hex"
	"log/slog"
	"net/http"
	"net/mail"
	"net/netip"
	"net/url"
	"os"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

const (
	console           = "sonaops-console"
	portal            = "sonaops-portal"
	sessionName       = "sonaops_session"
	oidcTokenDuration = 5 * time.Minute
)

type client struct {
	ID     string
	Origin string
	Role   string
}

type account struct {
	ID                       string
	Email                    string
	Role                     string
	DeveloperID              string
	CredentialVersion        int64
	TemporaryPasswordExpired bool
}

type service struct {
	*platform.Resources
	issuer           string
	managementOrigin string
	console          client
	portal           client
	keys             keySource
	policy           *platform.PolicyWatcher
	dummy            []byte
	controlCIDR      netip.Prefix
	controlToken     string
}

func New(ctx context.Context, resources *platform.Resources) http.Handler {
	s := &service{
		Resources: resources, issuer: platform.Origin(platform.Required("AUTH_ISSUER")).String(),
		console:          client{console, platform.Origin(platform.Required("CONSOLE_ORIGIN")).String(), "admin"},
		portal:           client{portal, platform.Origin(platform.Required("PORTAL_ORIGIN")).String(), "developer"},
		managementOrigin: platform.ManagementOrigin(),
		keys:             keySource{path: platform.Required("JWT_KEY_FILE")},
	}
	control, err := loadIdentityControl()
	if err != nil {
		slog.Error("identity control configuration failed", "error", err)
		os.Exit(1)
	}
	s.controlCIDR, s.controlToken = control.cidr, control.token
	s.dummy, err = passwordHash(platform.Secret())
	if err != nil {
		slog.Error("authentication initialization failed", "error", err)
		os.Exit(1)
	}
	if _, err := s.keys.read(); err != nil {
		slog.Error("signing key load failed", "error", err)
		os.Exit(1)
	}
	initialize, cancel := context.WithTimeout(ctx, 15*time.Second)
	err = initializeAdmin(initialize, s.DB, os.Getenv("ADMIN_PASSWORD_FILE"))
	cancel()
	if err != nil {
		slog.Error("admin initialization failed", "error", err)
		os.Exit(1)
	}
	s.policy = platform.StartPolicyWatcher(ctx, resources)
	go s.cleanup(ctx)
	r := platform.Router()
	r.Get("/readyz", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := s.policy.Current(); !ok {
			platform.Problem(w, 503, "Platform settings unavailable")
			return
		}
		s.Ready(w, r)
	})
	r.Get("/metrics", resources.Metrics("auth", func() bool { _, ok := s.policy.Current(); return ok }))
	r.Get("/.well-known/openid-configuration", s.discovery)
	r.Get("/.well-known/oauth-authorization-server", s.authorizationServer)
	r.Get("/.well-known/jwks.json", s.jwks)
	r.Get("/oauth/authorize", s.authorize)
	r.Post("/oauth/authorize", s.authorize)
	r.Post("/oauth/token", s.token)
	r.Post("/oauth/management/token", s.managementToken)
	r.Post("/oauth/revoke", s.revoke)
	r.Get("/oauth/userinfo", s.userinfo)
	r.Post("/oauth/userinfo", s.userinfo)
	r.Route("/internal/developers", func(r chi.Router) {
		r.Use(s.identityControl)
		r.Post("/", s.provisionDeveloper)
		r.Post("/{id}/account", s.controlDeveloperAccount)
	})
	r.Route("/internal/operator-accounts", func(r chi.Router) {
		r.Use(s.identityControl)
		r.Post("/", s.provisionOperator)
		r.Post("/{id}/account", s.controlOperatorAccount)
	})
	r.Route("/auth", func(r chi.Router) {
		r.Get("/login", s.start)
		r.Get("/return", s.complete)
		r.Post("/logout", s.logout)
		r.Patch("/account", s.updateAccount)
		r.Post("/logout-all", s.logoutAll)
		r.Get("/apps/{id}/credentials", s.credentials)
		r.Post("/apps/{id}/credentials", s.rotate)
		r.Delete("/apps/{id}/credentials/{credential}", s.revokeCredential)
	})
	return r
}

func (s *service) cleanup(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Minute)
	defer ticker.Stop()
	for {
		for _, query := range []string{
			"DELETE FROM auth.sessions WHERE expires_at < now()",
			"DELETE FROM auth.codes WHERE expires_at < now()",
			"DELETE FROM auth.revocations WHERE expires_at < now()",
		} {
			if _, err := s.DB.Exec(ctx, query); err != nil && ctx.Err() == nil {
				slog.Warn("auth cleanup failed", "error", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *service) clientByID(id string) (client, bool) {
	switch id {
	case console:
		return s.console, true
	case portal:
		return s.portal, true
	default:
		return client{}, false
	}
}

func (s *service) browserClient(r *http.Request) (client, bool) {
	for _, c := range []client{s.console, s.portal} {
		u, _ := url.Parse(c.Origin)
		if r.Host == u.Host {
			return c, true
		}
	}
	return client{}, false
}

func (s *service) consumeLimit(w http.ResponseWriter, r *http.Request, category, key string, count int, window time.Duration) bool {
	allowed, err := s.allow(r.Context(), category, key, count, window)
	if err != nil {
		platform.Problem(w, 503, "Authentication service temporarily unavailable")
		return false
	}
	if !allowed {
		w.Header().Set("Retry-After", "60")
		platform.Problem(w, 429, "Too many requests. Try again later.")
	}
	return allowed
}

func (s *service) allow(ctx context.Context, category, key string, count int, window time.Duration) (bool, error) {
	hash := hex.EncodeToString(platform.Digest(key))
	return platform.Allow(ctx, s.Redis, "sonaops:auth:"+category+":"+hash, count, window)
}

func validEmail(email string) bool {
	address, err := mail.ParseAddress(email)
	return err == nil && address.Address == email && len(email) <= 254
}

func authAudit(ctx context.Context, tx pgx.Tx, actor, action, subject string) error {
	_, err := tx.Exec(ctx, "INSERT INTO audit.events(actor,action,subject) VALUES($1,$2,$3)", actor, action, subject)
	return err
}
