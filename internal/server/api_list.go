package server

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

type apiListItem struct {
	ID                 string `json:"id"`
	Key                string `json:"key"`
	Name               string `json:"name"`
	Method             string `json:"method"`
	Path               string `json:"path"`
	GroupID            string `json:"group_id"`
	Group              string `json:"group"`
	ProductID          string `json:"product_id"`
	Product            string `json:"product"`
	ServiceID          string `json:"service_id"`
	Service            string `json:"service"`
	Enabled            bool   `json:"enabled"`
	Published          bool   `json:"published"`
	PublicationStatus  string `json:"publication_status"`
	PublishedProductID string `json:"published_product_id,omitempty"`
	PublishedProduct   string `json:"published_product,omitempty"`
	PublishedGroupID   string `json:"published_group_id,omitempty"`
	PublishedGroup     string `json:"published_group,omitempty"`
	RatePerMinute      int    `json:"rate_per_minute"`
	Generation         int64  `json:"generation"`
}

type apiListPage struct {
	Items      []apiListItem `json:"items"`
	NextCursor string        `json:"next_cursor,omitempty"`
}

type apiListFilters struct {
	Cursor, Search, ProductID, GroupID, ServiceID, Method, Publication string
	Limit                                                              int
}

func parseAPIListFilters(query url.Values) (apiListFilters, bool) {
	filters := apiListFilters{Limit: 25}
	fields := map[string]*string{
		"cursor": &filters.Cursor, "search": &filters.Search, "product_id": &filters.ProductID,
		"group_id": &filters.GroupID, "service_id": &filters.ServiceID, "method": &filters.Method,
		"publication_status": &filters.Publication,
	}
	for key, values := range query {
		if len(values) != 1 {
			return filters, false
		}
		if key == "limit" {
			limit, err := strconv.Atoi(values[0])
			if err != nil || limit < 1 || limit > 100 {
				return filters, false
			}
			filters.Limit = limit
			continue
		}
		field, ok := fields[key]
		if !ok {
			return filters, false
		}
		*field = values[0]
	}
	filters.Search = strings.TrimSpace(filters.Search)
	if !utf8.ValidString(filters.Search) || strings.ContainsRune(filters.Search, 0) ||
		utf8.RuneCountInString(filters.Search) > 200 || (filters.Cursor != "" && !contract.ResourceKey(filters.Cursor)) {
		return filters, false
	}
	for _, id := range []string{filters.ProductID, filters.GroupID, filters.ServiceID} {
		if id != "" && !platform.IsUUID(id) {
			return filters, false
		}
	}
	switch filters.Method {
	case "", "GET", "POST", "PUT", "PATCH", "DELETE":
	default:
		return filters, false
	}
	switch filters.Publication {
	case "", "draft", "published", "unpublished_changes":
	default:
		return filters, false
	}
	return filters, true
}

const apiPublicationStatusSQL = `CASE WHEN published.api_id IS NULL THEN 'draft'
 WHEN published.draft_hash=sha256(convert_to(management.api_definition(a)::text,'UTF8')) THEN 'published'
 ELSE 'unpublished_changes' END`

const apiPublicationJoinSQL = `
LEFT JOIN management.release_api_catalog published ON published.version_id=(SELECT version_id FROM gateway.active)
 AND published.api_id=a.id
LEFT JOIN management.products published_product ON published_product.id=published.product_id`

const apiListSQL = `SELECT a.id::text,a.key,a.name,a.method,a.path,g.id::text,g.name,p.id::text,p.name,
 u.id::text,u.name,a.enabled,published.api_id IS NOT NULL,` + apiPublicationStatusSQL + `,
 coalesce(published.product_id::text,''),coalesce(published_product.name,''),
 coalesce(published.group_id::text,''),coalesce(published.group_name,''),
 coalesce((a.draft_definition->>'rate_per_minute')::integer,0),a.draft_generation
FROM management.apis a
JOIN management.api_groups g ON g.id=a.group_id
JOIN management.products p ON p.id=g.product_id
JOIN management.services u ON u.id=a.service_id` + apiPublicationJoinSQL + `
WHERE a.key > $4
  AND ($1 OR EXISTS (
    SELECT 1 FROM management.resource_permissions permission
    WHERE permission.actor_type=$2 AND permission.actor_key=$3 AND permission.scope='apis:read'
      AND permission.resource_kind='api' AND permission.resource_id=a.id))
  AND ($5='' OR strpos(lower(concat_ws(' ',a.name,a.path,g.name,p.name,a.method,a.key)),lower($5)) > 0)
  AND (nullif($6,'') IS NULL OR p.id=nullif($6,'')::uuid)
  AND (nullif($7,'') IS NULL OR g.id=nullif($7,'')::uuid)
  AND (nullif($8,'') IS NULL OR a.service_id=nullif($8,'')::uuid OR published.service_id=nullif($8,'')::uuid)
  AND ($9='' OR a.method=$9)
  AND ($10='' OR (` + apiPublicationStatusSQL + `)=$10)
ORDER BY a.key LIMIT $11`

func (s *service) apis(w http.ResponseWriter, r *http.Request) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	filter, valid := parseAPIListFilters(query)
	if err != nil || !valid {
		platform.Problem(w, http.StatusBadRequest, "Invalid API list filters")
		return
	}
	ctx := r.Context()
	identity := actor(ctx)
	rows, err := s.DB.Query(ctx, apiListSQL, identity.Role == "admin", managementAccess(ctx).ActorType(),
		identity.ID, filter.Cursor, filter.Search, filter.ProductID, filter.GroupID,
		filter.ServiceID, filter.Method, filter.Publication, filter.Limit+1)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[apiListItem])
	if err != nil {
		s.fail(w, r, err)
		return
	}
	page := apiListPage{Items: items}
	if len(items) > filter.Limit {
		page.Items = items[:filter.Limit]
		page.NextCursor = page.Items[filter.Limit-1].Key
	}
	if page.Items == nil {
		page.Items = []apiListItem{}
	}
	platform.JSON(w, http.StatusOK, page)
}
