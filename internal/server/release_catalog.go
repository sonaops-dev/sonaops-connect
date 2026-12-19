package server

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
)

type releaseCatalogEntry struct {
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
	for _, route := range snapshot.Routes {
		route.SchemaCatalog = snapshot.Schemas
		document, err := route.PublicAPI()
		if err != nil {
			return err
		}
		entry := releaseCatalogEntry{
			APIID: route.ID, ServiceID: route.ServiceID, ProductID: route.ProductID,
			GroupID: route.GroupID, GroupName: route.Group, Draft: storageRoute(route), Public: document,
		}
		if route.ConsumerVersion != nil {
			entry.ReplacementVersion = route.ConsumerVersion.ReplacementVersion
		}
		entries = append(entries, entry)
	}
	_, err := tx.Exec(ctx, `INSERT INTO management.release_api_catalog
 (version_id,api_id,service_id,product_id,group_id,group_name,draft_hash,public_definition,replacement_version)
SELECT $1,entry.api_id,entry.service_id,entry.product_id,entry.group_id,entry.group_name,
       sha256(convert_to(entry.draft::text,'UTF8')),entry.public_definition,entry.replacement_version
FROM jsonb_to_recordset($2::jsonb) AS entry(api_id uuid,service_id uuid,product_id uuid,
 group_id uuid,group_name text,draft jsonb,public_definition jsonb,replacement_version text)`, version, entries)
	return err
}

func (s *service) publicRoutes(ctx context.Context, developerID string) ([]contract.PublicAPI, error) {
	return publicRoutesFrom(ctx, s.DB, developerID)
}

func publicRoutesFrom(ctx context.Context, db store.DBTX, developerID string) ([]contract.PublicAPI, error) {
	rows, err := db.Query(ctx, `SELECT catalog.public_definition,product.name,catalog.replacement_version
FROM gateway.active active
JOIN management.release_api_catalog catalog ON catalog.version_id=active.version_id
JOIN management.apis a ON a.id=catalog.api_id AND a.enabled AND a.consumer_retired_at IS NULL
 AND (a.consumer_sunset_at IS NULL OR a.consumer_sunset_at > now())
JOIN management.services u ON u.id=catalog.service_id AND u.enabled
JOIN management.products product ON product.id=catalog.product_id
JOIN management.developer_api_permissions p ON p.developer_id=$1 AND p.api_id=a.id
JOIN management.developers d ON d.id=p.developer_id AND d.enabled
ORDER BY catalog.api_id`, developerID)
	if err != nil {
		return nil, err
	}
	replacements := map[string]string{}
	apis, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (contract.PublicAPI, error) {
		var api contract.PublicAPI
		var document json.RawMessage
		var product, replacement string
		err := row.Scan(&document, &product, &replacement)
		if err == nil {
			err = json.Unmarshal(document, &api)
		}
		api.Product = product
		if replacement != "" {
			replacements[api.ID] = replacement
		}
		return api, err
	})
	if err != nil {
		return nil, err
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
