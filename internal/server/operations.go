package server

import (
	"errors"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-openapi/internal/platform"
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
	OccurredAt time.Time `json:"occurred_at"`
	Actor      string    `json:"actor"`
	Action     string    `json:"action"`
	Subject    string    `json:"subject"`
}

func (s *service) events(w http.ResponseWriter, r *http.Request) {
	limit, err := positiveFilter(r.URL.Query().Get("limit"), 200, 50)
	if err != nil {
		platform.Problem(w, 400, "Invalid log filters")
		return
	}
	list[event](w, r, s, `SELECT occurred_at,actor,action,subject FROM audit.events ORDER BY occurred_at DESC,id DESC LIMIT $1`, limit)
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
		if a.Role == "admin" {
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

type settings struct {
	Title         string `json:"title"`
	Support       string `json:"support_email"`
	RetentionDays int    `json:"retention_days,omitempty"`
}

func (s *service) settings(w http.ResponseWriter, r *http.Request) {
	var out settings
	err := s.DB.QueryRow(r.Context(), "SELECT title,support_email,retention_days FROM management.settings").
		Scan(&out.Title, &out.Support, &out.RetentionDays)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if actor(r.Context()).Role != "admin" {
		out.RetentionDays = 0
	}
	platform.JSON(w, 200, out)
}

func (s *service) updateSettings(w http.ResponseWriter, r *http.Request) {
	var in settings
	if !decode(w, r, &in) {
		return
	}
	in.Title = strings.TrimSpace(in.Title)
	in.Support = strings.TrimSpace(in.Support)
	email, err := mail.ParseAddress(in.Support)
	if in.Title == "" || len(in.Title) > 120 || in.RetentionDays < 1 || in.RetentionDays > 365 ||
		(in.Support != "" && (err != nil || email.Address != in.Support || len(in.Support) > 254)) {
		platform.Problem(w, 400, "Invalid platform name, support email, or log retention period")
		return
	}
	if s.change(w, r, func(tx pgx.Tx) error {
		_, err := tx.Exec(r.Context(), "UPDATE management.settings SET title=$1,support_email=$2,retention_days=$3",
			in.Title, in.Support, in.RetentionDays)
		if err != nil {
			return err
		}
		return audit(r.Context(), tx, "settings.updated", "system")
	}) {
		platform.JSON(w, 200, in)
	}
}
