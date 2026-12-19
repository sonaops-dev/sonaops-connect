package server

import (
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/server/statistics"
)

type portalOverview struct {
	statistics.Traffic
	APIs           int                      `json:"apis"`
	Applications   []statistics.Application `json:"applications"`
	FirstSuccessAt *time.Time               `json:"first_success_at"`
	TopAPIs        []statistics.RankedAPI   `json:"top_apis"`
	RecentFailures []statistics.Failure     `json:"recent_failures"`
}

func (s *service) portalOverview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	owner := actor(ctx)
	if owner.Role != "developer" || owner.DeveloperID == "" {
		platform.Problem(w, http.StatusForbidden, "Access denied")
		return
	}
	window, ok := statistics.ParseWindow(r.URL.Query(), time.Now())
	query := r.URL.Query()
	selected := query.Get("application_id")
	if !ok || len(query["application_id"]) > 1 || (selected != "" && !platform.IsUUID(selected)) {
		platform.Problem(w, http.StatusBadRequest, "Invalid overview filters")
		return
	}

	// Resolve ownership, the published public contract, grants, and activity
	// against one snapshot. No management draft can supply a portal API name.
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	out := portalOverview{
		Traffic:        window.EmptyTraffic(),
		TopAPIs:        []statistics.RankedAPI{},
		RecentFailures: []statistics.Failure{},
	}
	out.APIs, out.Applications, err = statistics.ReadPortalApplications(ctx, tx, window, owner.DeveloperID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	found := selected == ""
	for i := range out.Applications {
		app := &out.Applications[i]
		app.APIs = len(app.APIIDs)
		if selected != "" && app.ID != selected {
			continue
		}
		if selected != "" {
			found = true
			out.APIs = app.APIs
		}
		if app.FirstSuccessAt != nil && (out.FirstSuccessAt == nil || app.FirstSuccessAt.Before(*out.FirstSuccessAt)) {
			out.FirstSuccessAt = app.FirstSuccessAt
		}
	}
	if !found {
		platform.Problem(w, http.StatusNotFound, "Application not found")
		return
	}
	activity, err := statistics.ReadPortalActivity(ctx, tx, window, owner.DeveloperID, selected)
	out.Traffic = activity.Traffic
	out.TopAPIs = activity.TopAPIs
	out.RecentFailures = activity.RecentFailures
	if err != nil {
		out.MarkUnavailable(ctx, "traffic", err)
	} else {
		for i := range out.Applications {
			app := &out.Applications[i]
			app.Total = activity.Applications[app.ID].Total
			app.Success = activity.Applications[app.ID].Success
		}
	}
	platform.JSON(w, http.StatusOK, out)
}
