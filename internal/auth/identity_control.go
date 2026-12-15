package auth

import (
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type identityControlConfig struct {
	cidr  netip.Prefix
	token string
}

func loadIdentityControl() (identityControlConfig, error) {
	cidr, err := netip.ParsePrefix(platform.Required("IDENTITY_CONTROL_CIDR"))
	if err != nil || cidr.Bits() < 1 || cidr != cidr.Masked() || cidr.Addr().Is4In6() {
		return identityControlConfig{}, errors.New("invalid identity control CIDR")
	}
	raw, err := os.ReadFile(platform.Required("IDENTITY_CONTROL_TOKEN_FILE"))
	if err != nil {
		return identityControlConfig{}, errors.New("could not read identity control token")
	}
	defer clear(raw)
	token := strings.TrimSpace(string(raw))
	decoded, err := hex.DecodeString(token)
	if err != nil || len(decoded) != 32 {
		return identityControlConfig{}, errors.New("identity control token must contain 32 hex-encoded bytes")
	}
	clear(decoded)
	return identityControlConfig{cidr: cidr, token: token}, nil
}

func (s *service) identityControl(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		peer, err := netip.ParseAddrPort(r.RemoteAddr)
		if err != nil || !s.controlCIDR.Contains(peer.Addr().Unmap()) || !bearer || s.controlToken == "" ||
			subtle.ConstantTimeCompare([]byte(token), []byte(s.controlToken)) != 1 {
			http.NotFound(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *service) provisionDeveloper(w http.ResponseWriter, r *http.Request) {
	var in contract.DeveloperProvisionRequest
	if platform.ReadJSON(w, r, &in, 64<<10) != nil || !platform.IsUUID(in.ActorID) {
		platform.Problem(w, http.StatusBadRequest, "Invalid developer details")
		return
	}
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	in.Name = strings.TrimSpace(in.Name)
	if !validEmail(in.Email) || in.Name == "" || len(in.Name) > 120 ||
		(in.Kind != "individual" && in.Kind != "organization") ||
		len(in.Contact) > 120 || len(in.Phone) > 64 || len(in.Note) > 4000 || len(in.APIIDs) > 500 {
		platform.Problem(w, http.StatusBadRequest, "Invalid developer details")
		return
	}
	apiIDs := make([]pgtype.UUID, 0, len(in.APIIDs))
	seen := make(map[pgtype.UUID]bool, len(in.APIIDs))
	for _, raw := range in.APIIDs {
		id, ok := platform.ParseUUID(raw)
		if !ok || seen[id] {
			platform.Problem(w, http.StatusBadRequest, "Invalid API authorization")
			return
		}
		seen[id] = true
		apiIDs = append(apiIDs, id)
	}
	if !s.consumeLimit(w, r, "developer_provision", in.ActorID, 30, time.Minute) {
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
	err = s.DB.QueryRow(r.Context(), `SELECT auth.provision_developer(
  $1, $2, $3, $4, $5, $6, $7::uuid[], $8::uuid, $9, $10, $11::jsonb
)::text`, in.Name, in.Email, in.Kind, in.Contact, in.Phone, in.Note, apiIDs, in.ActorID, string(hash), expires, in.Access).Scan(&id)
	if err != nil {
		writeIdentityControlError(w, err)
		return
	}
	platform.JSON(w, http.StatusCreated, contract.DeveloperProvisionResult{ID: id, Email: in.Email, InitialPassword: initial, ExpiresAt: expires})
}

func (s *service) controlDeveloperAccount(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var in contract.DeveloperAccountAction
	if !platform.IsUUID(id) || platform.ReadJSON(w, r, &in, 8192) != nil || !platform.IsUUID(in.ActorID) {
		platform.Problem(w, http.StatusBadRequest, "Invalid account action")
		return
	}
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	switch in.Action {
	case "reset_password", "revoke_sessions":
		if in.Enabled != nil || in.Email != "" {
			platform.Problem(w, http.StatusBadRequest, "Invalid account action")
			return
		}
	case "set_enabled":
		if in.Enabled == nil || in.Email != "" {
			platform.Problem(w, http.StatusBadRequest, "Invalid account status")
			return
		}
	case "set_email":
		if in.Enabled != nil || !validEmail(in.Email) {
			platform.Problem(w, http.StatusBadRequest, "Invalid account email")
			return
		}
	default:
		platform.Problem(w, http.StatusBadRequest, "Invalid account action")
		return
	}
	if !s.consumeLimit(w, r, "developer_account_control", in.ActorID, 60, time.Minute) {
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
	err := s.DB.QueryRow(r.Context(), `SELECT $1::uuid::text, email FROM auth.control_developer_account(
  $1::uuid, $2, $3, $4, $5::uuid, $6, $7, $8::jsonb
)`, id, in.Action, in.Enabled, in.Email, in.ActorID, string(hash), expires, in.Access).Scan(&result.ID, &result.Email)
	if err != nil {
		writeIdentityControlError(w, err)
		return
	}
	if in.Action == "reset_password" {
		platform.JSON(w, http.StatusOK, result)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeIdentityControlError(w http.ResponseWriter, err error) {
	var database *pgconn.PgError
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		platform.Problem(w, http.StatusNotFound, "Developer account not found")
	case errors.As(err, &database):
		switch database.Code {
		case "42501":
			platform.Problem(w, http.StatusForbidden, "Access denied")
		case "23505":
			platform.Problem(w, http.StatusConflict, "This email address is already in use")
		case "22023", "23503", "23514":
			platform.Problem(w, http.StatusBadRequest, "Invalid developer account or API authorization")
		default:
			platform.Problem(w, http.StatusServiceUnavailable, "Authentication service temporarily unavailable")
		}
	default:
		platform.Problem(w, http.StatusServiceUnavailable, "Authentication service temporarily unavailable")
	}
}
