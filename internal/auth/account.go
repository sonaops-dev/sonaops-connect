package auth

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func (s *service) updateAccount(w http.ResponseWriter, r *http.Request) {
	session, ok := s.browserAccount(w, r)
	if !ok {
		return
	}
	c, _ := s.browserClient(r)
	if !s.consumeLimit(w, r, "login_account", session.Email, 10, time.Minute) {
		return
	}
	var in struct {
		Email           string `json:"email"`
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if platform.ReadJSON(w, r, &in, 16<<10) != nil {
		platform.Problem(w, 400, "Invalid account form")
		return
	}
	email := strings.ToLower(strings.TrimSpace(in.Email))
	if c.ID == console && email == "" && in.NewPassword != "" {
		email = session.Email
	}
	if c.ID == console {
		if !validEmail(email) {
			platform.Problem(w, 400, "Enter a valid email address")
			return
		}
	} else {
		if email != "" || in.NewPassword == "" {
			platform.Problem(w, 400, "Enter a new password")
			return
		}
		email = session.Email
	}
	a, hash, mustChange, err := s.accountByEmail(r, session.Email, session.Role)
	if err != nil || a.ID != session.ID || a.CredentialVersion != session.CredentialVersion || mustChange {
		platform.Problem(w, 401, "Session expired. Sign in again.")
		return
	}
	if !checkPassword(hash, in.CurrentPassword) {
		platform.Problem(w, 403, "Incorrect current password")
		return
	}
	if email == a.Email && in.NewPassword == "" {
		platform.Problem(w, 400, "Change your email or enter a new password")
		return
	}
	if in.NewPassword != "" {
		if in.NewPassword == in.CurrentPassword {
			platform.Problem(w, 400, "Use a password different from your current password")
			return
		}
		hash, err = passwordHash(in.NewPassword)
		if err != nil {
			platform.Problem(w, 400, err.Error())
			return
		}
	}

	ctx := r.Context()
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		platform.Problem(w, 503, "Authentication service temporarily unavailable")
		return
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE auth.accounts SET email=$2,password_hash=$3,credential_version=credential_version+1
WHERE id=$1 AND enabled AND credential_version=$4 AND NOT must_change_password`, a.ID, email, string(hash), a.CredentialVersion)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		platform.Problem(w, 409, "This email address is already in use")
		return
	}
	if err == nil && tag.RowsAffected() == 0 {
		platform.Problem(w, 401, "Account credentials changed. Sign in again.")
		return
	}
	if err != nil || revokeAccountSessions(ctx, tx, a.ID) != nil ||
		authAudit(ctx, tx, a.ID, "identity.account.updated", a.ID) != nil || tx.Commit(ctx) != nil {
		platform.Problem(w, 503, "Authentication service temporarily unavailable")
		return
	}
	cookie(w, sessionName+"_"+c.ID, "", c.Origin, -1)
	w.WriteHeader(http.StatusNoContent)
}

func (s *service) logoutAll(w http.ResponseWriter, r *http.Request) {
	a, ok := s.browserAccount(w, r)
	if !ok {
		return
	}
	c, _ := s.browserClient(r)
	ctx := r.Context()
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		platform.Problem(w, 503, "Authentication service temporarily unavailable")
		return
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE auth.accounts SET credential_version=credential_version+1
WHERE id=$1 AND enabled AND credential_version=$2 AND NOT must_change_password`, a.ID, a.CredentialVersion)
	if err == nil && tag.RowsAffected() == 0 {
		platform.Problem(w, 401, "Account credentials changed. Sign in again.")
		return
	}
	if err != nil || revokeAccountSessions(ctx, tx, a.ID) != nil ||
		authAudit(ctx, tx, a.ID, "identity.sessions.revoked", a.ID) != nil || tx.Commit(ctx) != nil {
		platform.Problem(w, 503, "Authentication service temporarily unavailable")
		return
	}
	cookie(w, sessionName+"_"+c.ID, "", c.Origin, -1)
	w.WriteHeader(http.StatusNoContent)
}
