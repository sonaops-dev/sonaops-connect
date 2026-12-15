package server

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type call struct {
	OccurredAt time.Time `json:"occurred_at"`
	RequestID  string    `json:"request_id"`
	AppID      string    `json:"app_id"`
	APIID      string    `json:"api_id"`
	Method     string    `json:"method"`
	Status     int       `json:"status"`
	Code       string    `json:"code"`
	LatencyMS  int       `json:"latency_ms"`
}

func (s *service) calls(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	limit, err := positiveFilter(query.Get("limit"), 200, 50)
	status, statusErr := positiveFilter(query.Get("status"), 599, 0)
	appID, apiID := query.Get("application_id"), query.Get("api_id")
	if err != nil || statusErr != nil || (status > 0 && status < 100) ||
		(appID != "" && !platform.IsUUID(appID)) || (apiID != "" && !platform.IsUUID(apiID)) {
		platform.Problem(w, 400, "Invalid log filters")
		return
	}
	list[call](w, r, s, `SELECT c.occurred_at,c.request_id,c.app_id,c.api_id,c.method,c.status,c.code,c.latency_ms
FROM audit.calls c
WHERE ($1='' OR EXISTS(SELECT 1 FROM management.applications a WHERE a.id::text=c.app_id AND a.developer_id::text=$1))
AND ($2='' OR c.app_id=$2) AND ($3='' OR c.api_id=$3) AND ($4=0 OR c.status=$4)
ORDER BY c.occurred_at DESC,c.id DESC LIMIT $5`, actor(r.Context()).DeveloperID, appID, apiID, status, limit)
}

func positiveFilter(value string, max, fallback int) (int, error) {
	if value == "" {
		return fallback, nil
	}
	v, err := strconv.Atoi(value)
	if err != nil || v < 1 || v > max {
		return 0, errors.New("invalid numeric filter")
	}
	return v, nil
}

type event struct {
	OccurredAt      time.Time `json:"occurred_at"`
	Actor           string    `json:"actor"`
	Action          string    `json:"action"`
	Subject         string    `json:"subject"`
	ActorType       string    `json:"actor_type"`
	CredentialID    *string   `json:"credential_id,omitempty"`
	RequestID       *string   `json:"request_id,omitempty"`
	OperatorIssuer  *string   `json:"operator_issuer,omitempty"`
	OperatorSubject *string   `json:"operator_subject,omitempty"`
	OAuthClientID   *string   `json:"oauth_client_id,omitempty"`
}

func (s *service) events(w http.ResponseWriter, r *http.Request) {
	limit, err := positiveFilter(r.URL.Query().Get("limit"), 200, 50)
	if err != nil {
		platform.Problem(w, 400, "Invalid log filters")
		return
	}
	list[event](w, r, s, `SELECT occurred_at,actor,action,subject,actor_type,credential_id::text,request_id::text,
operator_issuer,operator_subject,oauth_client_id FROM audit.events ORDER BY occurred_at DESC,id DESC LIMIT $1`, limit)
}

type dashboard struct {
	Developers    int64  `json:"developers"`
	Applications  int64  `json:"applications"`
	APIs          int64  `json:"apis"`
	Calls         int64  `json:"calls"`
	Errors        int64  `json:"errors"`
	ActiveVersion *int64 `json:"active_version"`
}

func (s *service) overview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	a := actor(ctx)
	var out dashboard
	err := s.DB.QueryRow(ctx, `WITH own_apps AS (
	SELECT id FROM management.applications WHERE ($1='' OR developer_id::text=$1)
), calls AS (
	SELECT count(*) AS total,count(*) FILTER(WHERE status>=400) AS failures FROM audit.calls
	WHERE occurred_at>now()-interval '24 hours' AND ($1='' OR app_id IN (SELECT id::text FROM own_apps))
)
SELECT
	CASE WHEN $1='' THEN (SELECT count(*) FROM management.developers) ELSE 0 END,
	(SELECT count(*) FROM own_apps),
	total,failures,
	CASE WHEN $1='' THEN (SELECT version_id FROM gateway.active) ELSE NULL END
FROM calls`, a.DeveloperID).Scan(&out.Developers, &out.Applications, &out.Calls, &out.Errors, &out.ActiveVersion)
	if err == nil {
		if a.Role != "developer" {
			err = s.DB.QueryRow(ctx, "SELECT count(*) FROM management.apis").Scan(&out.APIs)
		} else {
			var routes int
			catalog, readErr := s.publicRoutes(ctx, a.DeveloperID)
			if readErr == nil {
				routes = len(catalog)
			}
			out.APIs, err = int64(routes), readErr
		}
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	platform.JSON(w, 200, out)
}

func (s *service) platformInfo(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.browsers[r.Host]; !ok {
		http.NotFound(w, r)
		return
	}
	policy, ok := s.policy.Current()
	if !ok {
		platform.Problem(w, 503, "Platform settings unavailable")
		return
	}
	platform.JSON(w, 200, map[string]string{"title": policy.Title, "support_email": policy.SupportEmail})
}

func (s *service) settings(w http.ResponseWriter, r *http.Request) {
	policy, ok := s.policy.Current()
	if !ok {
		platform.Problem(w, 503, "Platform settings unavailable")
		return
	}
	platform.JSON(w, 200, policy)
}

func (s *service) updateSettings(w http.ResponseWriter, r *http.Request) {
	var in contract.RuntimePolicy
	if !decode(w, r, &in) {
		return
	}
	in.Title = strings.TrimSpace(in.Title)
	in.SupportEmail = strings.TrimSpace(in.SupportEmail)
	if err := in.Validate(); err != nil {
		platform.Problem(w, 400, err.Error())
		return
	}
	ctx := r.Context()
	var result releaseResult
	if !s.change(w, r, func(tx pgx.Tx) error {
		var activeID int64
		if err := tx.QueryRow(ctx, "SELECT coalesce(version_id,0) FROM gateway.active FOR UPDATE").Scan(&activeID); err != nil {
			return err
		}
		snapshot, err := loadRelease(ctx, tx, activeID)
		if err != nil {
			return err
		}
		snapshot.Policy = in
		return persistRelease(ctx, tx, snapshot, "Operating settings updated", "settings.updated", "", &result)
	}) {
		return
	}
	s.policy.Refresh(ctx)
	s.notifyRelease(ctx, result)
	platform.JSON(w, 200, in)
}
