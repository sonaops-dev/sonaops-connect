package server

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
)

type releaseCatalogEntry struct {
	RequiredAPIIDs     []string           `json:"required_api_ids"`
	ReplacementVersion string             `json:"replacement_version"`
	APIID              string             `json:"api_id"`
	ServiceID          string             `json:"service_id"`
	ProductID          string             `json:"product_id"`
	GroupID            string             `json:"group_id"`
	GroupName          string             `json:"group_name"`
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
			GroupID: route.GroupID, GroupName: route.Group, Draft: storageRoute(route), Public: document,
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
	return publicRoutesFrom(ctx, s.DB, developerID)
}

func publicRoutesFrom(ctx context.Context, db store.DBTX, developerID string) ([]contract.PublicAPI, error) {
	developer, _ := platform.ParseUUID(developerID)
	records, err := store.New(db).ListPublicCatalog(ctx, developer)
	if err != nil {
		return nil, err
	}
	replacements := make(map[string]string)
	apis := make([]contract.PublicAPI, 0, len(records))
	for _, item := range records {
		var api contract.PublicAPI
		if err := json.Unmarshal(item.PublicDefinition, &api); err != nil {
			return nil, err
		}
		api.Product = item.ProductName
		if item.ReplacementVersion != "" {
			replacements[api.ID] = item.ReplacementVersion
		}
		apis = append(apis, api)
	}
	filterCatalogLinks(apis, replacements)
	return apis, nil
}

// Only expose recovery paths and replacement IDs visible to the same developer.
func filterCatalogLinks(apis []contract.PublicAPI, replacements map[string]string) {
	visiblePaths := make(map[string]bool, len(apis))
	visibleVersions := make(map[[2]string]string, len(apis))
	for _, api := range apis {
		if api.Method == http.MethodGet {
			visiblePaths[api.Path] = true
		}
		if v := api.ConsumerVersion; v != nil {
			visibleVersions[[2]string{v.FamilyID, v.Version}] = api.ID
		}
	}
	for _, api := range apis {
		if api.CallPolicy != nil && api.CallPolicy.Idempotency != nil && !visiblePaths[api.CallPolicy.Idempotency.ResultPath] {
			api.CallPolicy.Idempotency.ResultPath = ""
		}
		if v := api.ConsumerVersion; v != nil && replacements[api.ID] != "" {
			v.ReplacementAPIID = visibleVersions[[2]string{v.FamilyID, replacements[api.ID]}]
		}
	}
}
