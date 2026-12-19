package server

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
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

func (s *service) apis(w http.ResponseWriter, r *http.Request) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	filter, valid := parseAPIListFilters(query)
	if err != nil || !valid {
		platform.Problem(w, http.StatusBadRequest, "Invalid API list filters")
		return
	}
	ctx := r.Context()
	identity := actor(ctx)
	product, _ := platform.ParseUUID(filter.ProductID)
	group, _ := platform.ParseUUID(filter.GroupID)
	serviceID, _ := platform.ParseUUID(filter.ServiceID)
	rows, err := store.New(s.DB).ListAPISummaries(ctx, store.ListAPISummariesParams{
		CanReadAll: identity.Role == "admin", ActorType: managementAccess(ctx).ActorType(), ActorKey: identity.ID,
		CursorKey: filter.Cursor, SearchText: filter.Search, ProductFilter: product, GroupFilter: group,
		ServiceFilter: serviceID, MethodFilter: filter.Method, StatusFilter: filter.Publication,
		RowLimit: int32(filter.Limit + 1),
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var page apiListPage
	if len(rows) > filter.Limit {
		rows = rows[:filter.Limit]
		page.NextCursor = rows[filter.Limit-1].Key
	}
	page.Items = make([]apiListItem, 0, len(rows))
	for _, row := range rows {
		page.Items = append(page.Items, apiListItem{
			ID: row.ID, Key: row.Key, Name: row.Name, Method: row.Method, Path: row.Path,
			GroupID: row.GroupID, Group: row.GroupName, ProductID: row.ProductID, Product: row.ProductName,
			ServiceID: row.ServiceID, Service: row.ServiceName, Enabled: row.Enabled, Published: row.Published,
			PublicationStatus: row.PublicationStatus, PublishedProductID: row.PublishedProductID,
			PublishedProduct: row.PublishedProductName, PublishedGroupID: row.PublishedGroupID,
			PublishedGroup: row.PublishedGroupName, RatePerMinute: int(row.RatePerMinute), Generation: row.DraftGeneration,
		})
	}
	platform.JSON(w, http.StatusOK, page)
}
