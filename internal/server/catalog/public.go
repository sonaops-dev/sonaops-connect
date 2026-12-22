package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
)

func PublicContracts(ctx context.Context, db store.DBTX, developerID string) ([]contract.PublicAPI, error) {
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
		major, _, err := contract.ParseBusinessAPIPath(api.Path)
		if err != nil || api.ConsumerVersion == nil || major != api.ConsumerVersion.Version {
			return nil, fmt.Errorf("invalid consumer version or public path for catalog API %s", api.ID)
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
		v := api.ConsumerVersion
		visibleVersions[[2]string{v.FamilyID, v.Version}] = api.ID
	}
	for _, api := range apis {
		if api.CallPolicy != nil && api.CallPolicy.Idempotency != nil && !visiblePaths[api.CallPolicy.Idempotency.ResultPath] {
			api.CallPolicy.Idempotency.ResultPath = ""
		}
		if v := api.ConsumerVersion; replacements[api.ID] != "" {
			v.ReplacementAPIID = visibleVersions[[2]string{v.FamilyID, replacements[api.ID]}]
		}
	}
}
