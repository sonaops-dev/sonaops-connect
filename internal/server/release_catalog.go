package server

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
	"github.com/sonaops/sonaops-connect/internal/server/catalog"
)

type releaseCatalogEntry struct {
	RequiredAPIIDs     []string           `json:"required_api_ids"`
	ReplacementVersion string             `json:"replacement_version"`
	APIID              string             `json:"api_id"`
	ServiceID          string             `json:"service_id"`
	ProductID          string             `json:"product_id"`
	GroupID            string             `json:"group_id"`
	GroupName          string             `json:"group_name"`
	ServicePath        string             `json:"service_path"`
	Draft              contract.Route     `json:"draft"`
	Public             contract.PublicAPI `json:"public_definition"`
}

func storeReleaseCatalog(ctx context.Context, tx pgx.Tx, version, source int64, snapshot contract.Snapshot) error {
	if len(snapshot.Routes) == 0 {
		return nil
	}
	entries := make([]releaseCatalogEntry, 0, len(snapshot.Routes))
	products := make(map[string]struct{})
	groups := make(map[string]struct{})
	requirements := contract.TaskDependencies(snapshot.Routes)
	for _, route := range snapshot.Routes {
		route.SchemaCatalog = snapshot.Schemas
		document, err := route.PublicAPI()
		if err != nil {
			return err
		}
		entry := releaseCatalogEntry{
			APIID: route.ID, ServiceID: route.ServiceID, ProductID: route.ProductID,
			GroupID: route.GroupID, GroupName: route.Group, ServicePath: route.ServicePath, Draft: storageRoute(route), Public: document,
			RequiredAPIIDs: append([]string{}, requirements[route.ID]...),
		}
		if route.ConsumerVersion != nil {
			entry.ReplacementVersion = route.ConsumerVersion.ReplacementVersion
		}
		entries = append(entries, entry)
		products[route.ProductID] = struct{}{}
		groups[route.GroupID] = struct{}{}
	}
	document, err := json.Marshal(entries)
	if err != nil {
		return err
	}
	queries := store.New(tx)
	if err := queries.InsertReleaseProducts(ctx, store.InsertReleaseProductsParams{
		VersionID: version, SourceVersion: source, ProductIds: slices.Sorted(maps.Keys(products)),
	}); err != nil {
		return err
	}
	if err := queries.InsertReleaseGroups(ctx, store.InsertReleaseGroupsParams{
		VersionID: version, SourceVersion: source, GroupIds: slices.Sorted(maps.Keys(groups)),
	}); err != nil {
		return err
	}
	return queries.InsertReleaseCatalog(ctx, store.InsertReleaseCatalogParams{VersionID: version, Entries: document})
}

func (s *service) publicRoutes(ctx context.Context, developerID string) ([]contract.PublicAPI, error) {
	return catalog.PublicContracts(ctx, s.DB, developerID)
}
