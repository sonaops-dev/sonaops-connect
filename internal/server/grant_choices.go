package server

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
)

type grantChoiceQuery struct {
	SelectedIDs []string `json:"selected_ids,omitempty"`
	Search      string   `json:"search,omitempty"`
	Cursor      string   `json:"cursor,omitempty"`
	ProductID   string   `json:"product_id,omitempty"`
	GroupID     string   `json:"group_id,omitempty"`
	Limit       int      `json:"limit,omitempty"`
}

type grantChoice struct {
	ID         string `json:"id"`
	Key        string `json:"key,omitempty"`
	Name       string `json:"name"`
	Method     string `json:"method"`
	Path       string `json:"path"`
	ProductID  string `json:"product_id"`
	Product    string `json:"product"`
	GroupID    string `json:"group_id"`
	GroupName  string `json:"group"`
	Published  bool   `json:"published"`
	Enabled    bool   `json:"enabled"`
	Selectable bool   `json:"selectable"`
	State      string `json:"state"`
}

type grantChoicePage struct {
	Items      []grantChoice `json:"items"`
	NextCursor string        `json:"next_cursor,omitempty"`
}

type grantChoiceScope uint8

const (
	initialDeveloperGrantChoices grantChoiceScope = iota
	developerGrantChoices
	applicationGrantChoices
	portalGrantChoices
)

func (s *service) initialDeveloperChoices(w http.ResponseWriter, r *http.Request) {
	s.grantChoices(w, r, initialDeveloperGrantChoices, "")
}

func (s *service) developerChoices(w http.ResponseWriter, r *http.Request) {
	if id := entityID(w, r); id != "" {
		s.grantChoices(w, r, developerGrantChoices, id)
	}
}

func (s *service) applicationChoices(w http.ResponseWriter, r *http.Request) {
	if id := entityID(w, r); id != "" {
		s.grantChoices(w, r, applicationGrantChoices, id)
	}
}

func (s *service) portalApplicationChoices(w http.ResponseWriter, r *http.Request) {
	s.grantChoices(w, r, portalGrantChoices, "")
}

func (s *service) grantChoices(w http.ResponseWriter, r *http.Request, scope grantChoiceScope, subject string) {
	var query grantChoiceQuery
	if !decode(w, r, &query) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	result, err := s.readGrantChoices(r.Context(), scope, subject, query)
	s.writeBundleResult(w, r, result, http.StatusOK, err)
}

func (q grantChoiceQuery) validate() (grantChoiceQuery, error) {
	q.Search = strings.TrimSpace(q.Search)
	if q.SelectedIDs != nil {
		if len(q.SelectedIDs) > 100 || !validAPIIDs(q.SelectedIDs) ||
			q.Limit != 0 || q.Search != "" || q.Cursor != "" || q.ProductID != "" || q.GroupID != "" {
			return q, bundleInputError("Supply up to 100 selected API IDs without browse filters")
		}
		q.Limit = len(q.SelectedIDs)
		return q, nil
	}
	if q.Limit == 0 {
		q.Limit = 25
	}
	if q.Limit < 1 || q.Limit > 100 || !utf8.ValidString(q.Search) || utf8.RuneCountInString(q.Search) > 200 ||
		strings.ContainsRune(q.Search, 0) || q.ProductID != "" && !platform.IsUUID(q.ProductID) ||
		q.GroupID != "" && !platform.IsUUID(q.GroupID) {
		return q, bundleInputError("Invalid API choice filters")
	}
	if q.Cursor != "" {
		version, id, ok := strings.Cut(q.Cursor, "/")
		release, err := strconv.ParseInt(version, 10, 64)
		if !ok || err != nil || release < 1 || strconv.FormatInt(release, 10) != version || !platform.IsUUID(id) {
			return q, bundleInputError("Invalid API choice cursor")
		}
	}
	return q, nil
}

func (s *service) readGrantChoices(ctx context.Context, scope grantChoiceScope, subject string, query grantChoiceQuery) (grantChoicePage, error) {
	page := grantChoicePage{Items: []grantChoice{}}
	query, err := query.validate()
	if err != nil {
		return page, err
	}
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return page, err
	}
	defer tx.Rollback(ctx)

	developer, canGrant, err := grantChoiceAccess(ctx, tx, scope, subject, query.SelectedIDs == nil)
	if err != nil || query.Limit == 0 {
		return page, err
	}
	var version int64
	if err := tx.QueryRow(ctx, "SELECT coalesce(version_id,0) FROM gateway.active").Scan(&version); err != nil {
		return page, err
	}
	var after pgtype.UUID
	if query.Cursor != "" {
		prefix, id, _ := strings.Cut(query.Cursor, "/")
		if prefix != strconv.FormatInt(version, 10) {
			return page, releaseFault{"The published API catalog changed; refresh the choices"}
		}
		after, _ = platform.ParseUUID(id)
	}
	product, _ := platform.ParseUUID(query.ProductID)
	group, _ := platform.ParseUUID(query.GroupID)
	q := store.New(tx)
	if scope == portalGrantChoices {
		rows, err := q.ListPortalGrantChoices(ctx, store.ListPortalGrantChoicesParams{
			DeveloperID: developer, SelectedIds: query.SelectedIDs, ProductFilter: product, GroupFilter: group,
			SearchText: query.Search, RowLimit: int32(query.Limit + 1), AfterID: after,
		})
		if err != nil {
			return page, err
		}
		for _, row := range rows {
			page.Items = append(page.Items, grantChoice(row))
		}
	} else {
		a := actor(ctx)
		rows, err := q.ListManagementGrantChoices(ctx, store.ListManagementGrantChoicesParams{
			DeveloperID: developer, ApplicationScope: scope == applicationGrantChoices, VersionID: version,
			SelectedIds: query.SelectedIDs, ProductFilter: product, GroupFilter: group,
			SearchText: query.Search, RowLimit: int32(query.Limit + 1), AfterID: after,
			CanReadAll: a.Role == "admin", ActorType: managementAccess(ctx).ActorType(), ActorKey: a.ID, HasGrantScope: canGrant,
		})
		if err != nil {
			return page, err
		}
		for _, row := range rows {
			page.Items = append(page.Items, grantChoice(row))
		}
	}
	if len(page.Items) > query.Limit {
		page.Items = page.Items[:query.Limit]
		page.NextCursor = strconv.FormatInt(version, 10) + "/" + page.Items[query.Limit-1].ID
	}
	return page, tx.Commit(ctx)
}

func grantChoiceAccess(ctx context.Context, tx pgx.Tx, scope grantChoiceScope, subject string, browse bool) (pgtype.UUID, bool, error) {
	var empty pgtype.UUID
	denied := &pgconn.PgError{Code: "42501"}
	hasScopes := func(scopes ...string) bool {
		return actor(ctx).Role == "admin" || hasManagementScopes(ctx, scopes...)
	}
	if scope == portalGrantChoices {
		id, valid := platform.ParseUUID(actor(ctx).DeveloperID)
		if !valid || actor(ctx).Role != "developer" {
			return empty, false, denied
		}
		return id, false, nil
	}
	if !hasScopes("apis:read") {
		return empty, false, denied
	}
	switch scope {
	case initialDeveloperGrantChoices:
		if !hasScopes("developers:write", "grants:write") {
			return empty, false, denied
		}
		return empty, true, nil
	case developerGrantChoices:
		if !hasScopes("developers:read") {
			return empty, false, denied
		}
		if err := requireResourceWith(ctx, tx.QueryRow, "developers:read", "developer", subject); err != nil {
			return empty, false, err
		}
		var id pgtype.UUID
		if err := tx.QueryRow(ctx, "SELECT id FROM management.developers WHERE id=$1", subject).Scan(&id); err != nil {
			return empty, false, err
		}
		canGrant := hasScopes("grants:write")
		if canGrant {
			err := requireResourceWith(ctx, tx.QueryRow, "grants:write", "developer", subject)
			if err != nil {
				var pgErr *pgconn.PgError
				if browse || !errors.As(err, &pgErr) || pgErr.Code != "42501" {
					return empty, false, err
				}
				canGrant = false
			}
		}
		if browse && !canGrant {
			return empty, false, denied
		}
		return id, canGrant, nil
	case applicationGrantChoices:
		if !hasScopes("applications:read") {
			return empty, false, denied
		}
		if err := requireResourceWith(ctx, tx.QueryRow, "applications:read", "application", subject); err != nil {
			return empty, false, err
		}
		var id pgtype.UUID
		err := tx.QueryRow(ctx, "SELECT developer_id FROM management.applications WHERE id=$1", subject).Scan(&id)
		return id, false, err
	default:
		return empty, false, denied
	}
}
