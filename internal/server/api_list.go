package server

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
	"github.com/sonaops/sonaops-connect/internal/server/catalog"
)

type apiListFilters struct {
	Cursor, Search, ProductID, GroupID, ServiceID, Method, Publication string
	SelectedIDs                                                        []string
	Limit                                                              int
}

func parseAPIListFilters(query url.Values) (apiListFilters, bool) {
	filters := apiListFilters{Limit: 25}
	if values, selected := query["selected_ids"]; selected {
		if len(query) != 1 || len(values) != 1 {
			return filters, false
		}
		ids := strings.Split(values[0], ",")
		if len(ids) > 100 || !validAPIIDs(ids) {
			return filters, false
		}
		filters.SelectedIDs, filters.Limit = ids, len(ids)
		return filters, true
	}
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
	page, err := s.readAPISummaries(r.Context(), filter)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	platform.JSON(w, http.StatusOK, page)
}

func (s *service) readAPISummaries(ctx context.Context, filter apiListFilters) (catalog.Page, error) {
	identity := actor(ctx)
	policyDigest, err := defaultEvidencePolicyDigest()
	if err != nil {
		return catalog.Page{}, err
	}
	product, _ := platform.ParseUUID(filter.ProductID)
	group, _ := platform.ParseUUID(filter.GroupID)
	serviceID, _ := platform.ParseUUID(filter.ServiceID)
	return catalog.List(ctx, s.DB, store.ListAPISummariesParams{
		CanReadAll: identity.Role == "admin", ActorType: managementAccess(ctx).ActorType(), ActorKey: identity.ID,
		CursorKey: filter.Cursor, SearchText: filter.Search, ProductFilter: product, GroupFilter: group,
		ServiceFilter: serviceID, MethodFilter: filter.Method, StatusFilter: filter.Publication,
		SelectedIds: filter.SelectedIDs, DefaultPolicyDigest: policyDigest, CompilerDigest: evidenceCompilerDigest(),
	}, filter.Limit)
}
