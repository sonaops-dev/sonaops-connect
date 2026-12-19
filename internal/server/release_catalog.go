package server

import (
	"context"
	"encoding/json"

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

func storeReleaseCatalog(ctx context.Context, tx pgx.Tx, version int64, snapshot contract.Snapshot) error {
	entries := make([]releaseCatalogEntry, 0, len(snapshot.Routes))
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
	}
	document, err := json.Marshal(entries)
	if err != nil {
		return err
	}
	return store.New(tx).InsertReleaseCatalog(ctx, store.InsertReleaseCatalogParams{VersionID: version, Entries: document})
}

func (s *service) publicRoutes(ctx context.Context, developerID string) ([]contract.PublicAPI, error) {
	return catalog.PublicContracts(ctx, s.DB, developerID)
}
