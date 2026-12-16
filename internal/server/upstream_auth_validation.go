package server

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
)

func validateUpstreamCredentials(ctx context.Context, tx pgx.Tx, u contract.Upstream) error {
	if err := u.ValidateAuthentication(); err != nil {
		return bundleInputError(err.Error())
	}
	if u.CallerIdentity.Type == "signed_jwt" {
		var ok bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM management.upstream_credentials WHERE upstream_id=$1 AND state='active')", u.ID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return releaseFault{"Activate a caller identity signing key before publishing"}
		}
	}
	profiles := map[string]string{}
	if u.Authentication.ProfileID != "" {
		profiles[u.Authentication.ProfileID] = u.Authentication.Type
	}
	if u.ClientTLS != nil {
		profiles[u.ClientTLS.ProfileID] = "client_certificate"
	}
	for id, kind := range profiles {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (
  SELECT 1
  FROM management.upstream_auth_profiles p
  JOIN management.upstream_auth_credentials c ON c.profile_id = p.id
  WHERE p.id = $1 AND p.upstream_id = $2 AND p.kind = $3
    AND p.enabled AND c.state = 'active'
    AND (c.expires_at IS NULL OR c.expires_at > now())
)`, id, u.ID, kind).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return releaseFault{"Activate a matching credential profile before publishing"}
		}
	}
	return nil
}
