package auth

import (
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func (s *service) provisionOperator(w http.ResponseWriter, r *http.Request) {
	var in contract.OperatorAccountProvision
	if platform.ReadJSON(w, r, &in, 16384) != nil || !platform.IsUUID(in.ActorID) {
		platform.Problem(w, 400, "Invalid operator account")
		return
	}
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	if !validEmail(in.Email) || in.Scopes == nil || !contract.ValidOperatorScopes(in.Scopes) {
		platform.Problem(w, 400, "Invalid operator account")
		return
	}
	if !s.consumeLimit(w, r, "operator_account_control", in.ActorID, 30, time.Minute) {
		return
	}
	initial := platform.Secret()
	hash, err := passwordHash(initial)
	if err != nil {
		writeIdentityControlError(w, err)
		return
	}
	expires := time.Now().UTC().Add(temporaryPasswordTTL).Truncate(time.Second)
	var id string
	err = s.DB.QueryRow(r.Context(), `SELECT auth.provision_operator($1,$2::text[],$3::uuid,$4,$5)::text`, in.Email, in.Scopes, in.ActorID, string(hash), expires).Scan(&id)
	if err != nil {
		writeIdentityControlError(w, err)
		return
	}
	platform.JSON(w, 201, contract.DeveloperProvisionResult{ID: id, Email: in.Email, InitialPassword: initial, ExpiresAt: expires})
}
func (s *service) controlOperatorAccount(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var in contract.OperatorAccountAction
	if !platform.IsUUID(id) || platform.ReadJSON(w, r, &in, 16384) != nil || !platform.IsUUID(in.ActorID) {
		platform.Problem(w, 400, "Invalid operator action")
		return
	}
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	if (in.Action == "set_enabled") != (in.Enabled != nil) || (in.Action == "set_email") != (in.Email != "") || (in.Action == "set_scopes") != (in.Scopes != nil) || !contract.ValidOperatorScopes(in.Scopes) {
		platform.Problem(w, 400, "Invalid operator action")
		return
	}
	switch in.Action {
	case "set_enabled", "set_email", "set_scopes", "reset_password", "revoke_sessions":
	default:
		platform.Problem(w, 400, "Invalid operator action")
		return
	}
	if in.Email != "" && !validEmail(in.Email) {
		platform.Problem(w, 400, "Invalid email")
		return
	}
	if !s.consumeLimit(w, r, "operator_account_control", in.ActorID, 60, time.Minute) {
		return
	}
	var result contract.DeveloperProvisionResult
	var hash []byte
	var expires *time.Time
	if in.Action == "reset_password" {
		result.InitialPassword = platform.Secret()
		var err error
		hash, err = passwordHash(result.InitialPassword)
		if err != nil {
			writeIdentityControlError(w, err)
			return
		}
		result.ExpiresAt = time.Now().UTC().Add(temporaryPasswordTTL).Truncate(time.Second)
		expires = &result.ExpiresAt
	}
	err := s.DB.QueryRow(r.Context(), `SELECT id::text,email FROM auth.control_operator_account($1::uuid,$2,$3,$4,$5::uuid,$6,$7,$8::text[])`, id, in.Action, in.Enabled, in.Email, in.ActorID, string(hash), expires, in.Scopes).Scan(&result.ID, &result.Email)
	if err != nil {
		writeIdentityControlError(w, err)
		return
	}
	if in.Action == "reset_password" {
		platform.JSON(w, 200, result)
	} else {
		w.WriteHeader(204)
	}
}
