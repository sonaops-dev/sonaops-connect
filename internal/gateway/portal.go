package gateway

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func (s *Service) authorizePortalCall(ctx context.Context, w http.ResponseWriter, r *http.Request, record *callRecord, tokenDeveloper string) bool {
	_, developer, ok := s.portalDeveloper(ctx, w, r, record)
	if !ok {
		return false
	}
	if developer != tokenDeveloper {
		record.terminate(reasonAuthorization)
		record.respond(w, http.StatusForbidden, "PORTAL_SESSION_MISMATCH", "Use an application from the signed-in developer account", nil, nil)
		return false
	}
	return true
}

func (s *Service) portalDeveloper(ctx context.Context, w http.ResponseWriter, r *http.Request, record *callRecord) ([]byte, string, bool) {
	session, err := r.Cookie(s.portalCookie)
	if err != nil || len(session.Value) != 43 {
		record.terminate(reasonAuthentication)
		record.respond(w, http.StatusUnauthorized, "PORTAL_SESSION_REQUIRED", "Sign in to the developer portal", nil, nil)
		return nil, "", false
	}
	digest := platform.Digest(session.Value)
	developer, err := s.queries.GetPortalSessionDeveloper(ctx, digest)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		record.terminate(reasonAuthentication)
		record.respond(w, http.StatusUnauthorized, "PORTAL_SESSION_REQUIRED", "Sign in to the developer portal", nil, nil)
	case err != nil:
		record.terminate(reasonDependency)
		record.respond(w, http.StatusServiceUnavailable, "AUTHORIZATION_UNAVAILABLE", "Authorization unavailable", nil, nil)
	case developer.Valid:
		return digest, developer.String(), true
	default:
		record.fail(w, executionFailure{reasonAuthentication, 401, "PORTAL_SESSION_REQUIRED", "Sign in to the developer portal"})
	}
	return nil, "", false
}
