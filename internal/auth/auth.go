package auth

import (
	"context"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"net/mail"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-openapi/internal/platform"
	"golang.org/x/crypto/bcrypt"
)

const (
	console         = "sonaops-console"
	portal          = "sonaops-portal"
	sessionName     = "sonaops_session"
	sessionDuration = 8 * time.Hour
	tokenDuration   = 5 * time.Minute
)

type client struct {
	ID     string
	Origin string
	Role   string
}

type account struct {
	ID          string
	Email       string
	Role        string
	DeveloperID string
}

type service struct {
	*platform.Resources
	issuer  string
	console client
	portal  client
	keys    keySource
	dummy   []byte
}

func New(ctx context.Context, resources *platform.Resources) http.Handler {
	s := &service{
		Resources: resources, issuer: platform.Origin(platform.Required("AUTH_ISSUER")).String(),
		console: client{console, platform.Origin(platform.Required("CONSOLE_ORIGIN")).String(), "admin"},
		portal:  client{portal, platform.Origin(platform.Required("PORTAL_ORIGIN")).String(), "developer"},
		keys:    keySource{path: platform.Required("JWT_KEY_FILE")},
	}
	s.dummy, _ = bcrypt.GenerateFromPassword([]byte(platform.Secret()), bcrypt.DefaultCost)
	if _, err := s.keys.read(); err != nil {
		slog.Error("signing key load failed", "error", err)
		os.Exit(1)
	}
	go s.cleanup(ctx)
	r := platform.Router()
	r.Get("/readyz", s.Ready)
	r.Get("/.well-known/openid-configuration", s.discovery)
	r.Get("/.well-known/oauth-authorization-server", s.discovery)
	r.Get("/.well-known/jwks.json", s.jwks)
	r.Get("/oauth/authorize", s.authorize)
	r.Post("/oauth/authorize", s.authorize)
	r.Post("/oauth/token", s.token)
	r.Post("/oauth/revoke", s.revoke)
	r.Get("/oauth/userinfo", s.userinfo)
	r.Post("/oauth/userinfo", s.userinfo)
	r.Route("/auth", func(r chi.Router) {
		r.Get("/login", s.start)
		r.Get("/return", s.complete)
		r.Post("/logout", s.logout)
		r.Get("/bootstrap", s.bootstrapStatus)
		r.Post("/bootstrap", s.bootstrap)
		r.Post("/invite", s.redeemInvite)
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
	hash := hex.EncodeToString(platform.Digest(key))
	allowed, err := platform.Allow(r.Context(), s.Redis, "sonaops:auth:"+category+":"+hash, count, window)
	if err != nil {
		platform.Problem(w, 503, "认证服务暂时不可用")
		return false
	}
	if !allowed {
		w.Header().Set("Retry-After", "60")
		platform.Problem(w, 429, "请求过于频繁，请稍后再试")
	}
	return allowed
}

func validEmail(email string) bool {
	address, err := mail.ParseAddress(email)
	return err == nil && address.Address == email && len(email) <= 254
}

func passwordHash(password string) ([]byte, error) {
	if len(password) < 14 || len(password) > 72 {
		return nil, errors.New("密码长度须为 14 至 72 字节")
	}
	return bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
}

func (s *service) bootstrapStatus(w http.ResponseWriter, r *http.Request) {
	if c, ok := s.browserClient(r); !ok || c.ID != console {
		http.NotFound(w, r)
		return
	}
	var admin bool
	if err := s.DB.QueryRow(r.Context(), "SELECT EXISTS(SELECT 1 FROM auth.accounts WHERE role = 'admin')").Scan(&admin); err != nil {
		platform.Problem(w, 503, "服务暂时不可用")
		return
	}
	platform.JSON(w, 200, map[string]bool{"available": !admin && len(os.Getenv("BOOTSTRAP_TOKEN")) >= 32})
}

type enrollment struct {
	Token    string `json:"token"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (s *service) bootstrap(w http.ResponseWriter, r *http.Request) {
	c, ok := s.browserClient(r)
	if !ok || c.ID != console || !platform.SameOrigin(r, c.Origin) {
		platform.Problem(w, 403, "请求来源无效")
		return
	}
	if !s.consumeLimit(w, r, "bootstrap", platform.RemoteIP(r), 8, time.Minute) {
		return
	}
	var in enrollment
	secret := os.Getenv("BOOTSTRAP_TOKEN")
	if platform.ReadJSON(w, r, &in, 4096) != nil || len(secret) < 32 ||
		subtle.ConstantTimeCompare(platform.Digest(in.Token), platform.Digest(secret)) != 1 {
		platform.Problem(w, 403, "初始化令牌无效")
		return
	}
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	hash, err := passwordHash(in.Password)
	if !validEmail(in.Email) || err != nil {
		platform.Problem(w, 400, "请输入有效邮箱和 14 至 72 字节的密码")
		return
	}
	tx, err := s.DB.Begin(r.Context())
	if err != nil {
		platform.Problem(w, 503, "服务暂时不可用")
		return
	}
	defer tx.Rollback(r.Context())
	var id string
	err = tx.QueryRow(r.Context(), "INSERT INTO auth.accounts(email,password_hash,role) VALUES($1,$2,'admin') ON CONFLICT DO NOTHING RETURNING id::text", in.Email, string(hash)).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		platform.Problem(w, 409, "管理员已经初始化，或邮箱已占用")
		return
	}
	if err != nil || authAudit(r.Context(), tx, id, "identity.bootstrap", id) != nil || tx.Commit(r.Context()) != nil {
		platform.Problem(w, 503, "服务暂时不可用")
		return
	}
	w.WriteHeader(204)
}

func (s *service) redeemInvite(w http.ResponseWriter, r *http.Request) {
	c, ok := s.browserClient(r)
	if !ok || c.ID != portal || !platform.SameOrigin(r, c.Origin) {
		platform.Problem(w, 403, "请求来源无效")
		return
	}
	if !s.consumeLimit(w, r, "invite", platform.RemoteIP(r), 12, time.Minute) {
		return
	}
	var in enrollment
	if platform.ReadJSON(w, r, &in, 4096) != nil || len(in.Token) != 43 || in.Email != "" {
		platform.Problem(w, 400, "邀请或表单无效")
		return
	}
	hash, err := passwordHash(in.Password)
	if err != nil {
		platform.Problem(w, 400, err.Error())
		return
	}
	tx, err := s.DB.Begin(r.Context())
	if err != nil {
		platform.Problem(w, 503, "服务暂时不可用")
		return
	}
	defer tx.Rollback(r.Context())
	var id, email string
	err = tx.QueryRow(r.Context(), "UPDATE management.developers SET invite_digest=NULL,invite_expires=NULL WHERE invite_digest=$1 AND invite_expires>now() AND enabled RETURNING id::text,email", platform.Digest(in.Token)).Scan(&id, &email)
	if errors.Is(err, pgx.ErrNoRows) {
		platform.Problem(w, 400, "邀请无效、过期或已使用")
		return
	}
	if err == nil {
		_, err = tx.Exec(r.Context(), "INSERT INTO auth.accounts(email,password_hash,role,developer_id) VALUES($1,$2,'developer',$3)", email, string(hash), id)
	}
	if err != nil || authAudit(r.Context(), tx, id, "identity.invite.redeemed", id) != nil || tx.Commit(r.Context()) != nil {
		platform.Problem(w, 503, "服务暂时不可用")
		return
	}
	w.WriteHeader(204)
}

func authAudit(ctx context.Context, tx pgx.Tx, actor, action, subject string) error {
	_, err := tx.Exec(ctx, "INSERT INTO audit.events(actor,action,subject) VALUES($1,$2,$3)", actor, action, subject)
	return err
}
