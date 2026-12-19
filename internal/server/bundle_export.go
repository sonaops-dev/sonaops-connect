package server

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
)

type bundleInputError string

func (e bundleInputError) Error() string { return string(e) }

type bundleExportInput struct {
	Name      string   `json:"name"`
	VersionID int64    `json:"version_id,omitempty"`
	APIKeys   []string `json:"api_keys"`
}

func (s *service) exportBundle(ctx context.Context, in bundleExportInput) (contract.APIBundle, error) {
	bundle := contract.APIBundle{APIVersion: contract.BundleVersion, Kind: contract.BundleKind, Name: in.Name}
	if !contract.ResourceKey(in.Name) || in.VersionID < 0 || len(in.APIKeys) < 1 || len(in.APIKeys) > contract.MaxBundleAPIs {
		return bundle, bundleInputError("Select a bundle name and between 1 and 200 API keys")
	}
	selected := make(map[string]bool, len(in.APIKeys))
	for _, key := range in.APIKeys {
		if !contract.ResourceKey(key) || selected[key] {
			return bundle, bundleInputError("Invalid or duplicate API key")
		}
		selected[key] = true
	}

	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return bundle, err
	}
	defer tx.Rollback(ctx)
	if in.VersionID == 0 {
		if err := tx.QueryRow(ctx, "SELECT coalesce(version_id,0) FROM gateway.active").Scan(&in.VersionID); err != nil {
			return bundle, err
		}
		if in.VersionID == 0 {
			return bundle, bundleInputError("Publish the selected APIs before exporting")
		}
	}
	snapshot, err := loadRelease(ctx, tx, in.VersionID)
	if err != nil {
		return bundle, err
	}
	rows, err := tx.Query(ctx, "SELECT id::text,key FROM management.apis WHERE key=ANY($1)", in.APIKeys)
	if err != nil {
		return bundle, err
	}
	apiKeys, err := collectResourceKeys(rows)
	if err != nil {
		return bundle, err
	}
	var groupIDs, selectedIDs []string
	for _, route := range snapshot.Routes {
		if apiKeys[route.ID] != "" {
			groupIDs = append(groupIDs, route.GroupID)
			selectedIDs = append(selectedIDs, route.ID)
		}
	}
	if a := actor(ctx); a.Role != "admin" && len(selectedIDs) != 0 {
		allowed, err := store.New(tx).CanExportSelectedAPIs(ctx, store.CanExportSelectedAPIsParams{
			ApiIds: selectedIDs, ActorType: managementAccess(ctx).ActorType(), ActorKey: a.ID,
		})
		if err != nil {
			return bundle, err
		}
		if !allowed.Valid || !allowed.Bool {
			return bundle, &pgconn.PgError{Code: "42501", Message: "Resource access denied"}
		}
	}
	metadata, err := store.New(tx).ListReleaseBundleMetadata(ctx, store.ListReleaseBundleMetadataParams{
		VersionID: in.VersionID, GroupIds: groupIDs,
	})
	if err != nil {
		return bundle, err
	}
	groupByID := make(map[string]contract.BundleGroup, len(metadata))
	products := make(map[string]contract.BundleProduct)
	for _, item := range metadata {
		groupByID[item.GroupID] = contract.BundleGroup{
			Key: item.GroupKey, Name: item.GroupName, Description: item.GroupDescription, ProductKey: item.ProductKey,
		}
		products[item.ProductKey] = contract.BundleProduct{
			Key: item.ProductKey, Name: item.ProductName, Description: item.ProductDescription,
		}
	}
	groups := make(map[string]contract.BundleGroup)
	services := make(map[string]contract.Service, len(snapshot.Services))
	for _, service := range snapshot.Services {
		services[service.ID] = service
	}
	for _, route := range snapshot.Routes {
		apiKey := apiKeys[route.ID]
		if apiKey == "" {
			continue
		}
		group, found := groupByID[route.GroupID]
		if !found {
			return bundle, fmt.Errorf("release %d has no catalog metadata for group %s", in.VersionID, route.GroupID)
		}
		service := services[route.ServiceID]
		item := contract.BundleAPI{Key: apiKey, GroupKey: group.Key, ServiceKey: service.Identifier, Definition: contract.DefinitionOf(route)}
		bundle.APIs = append(bundle.APIs, item)
		groups[group.Key] = group
		delete(selected, apiKey)
	}
	if len(selected) != 0 {
		var missing []string
		for key := range selected {
			missing = append(missing, key)
		}
		slices.Sort(missing)
		return bundle, bundleInputError(fmt.Sprintf("APIs absent from selected release: %s", strings.Join(missing, ", ")))
	}
	for _, item := range products {
		bundle.Products = append(bundle.Products, item)
	}
	slices.SortFunc(bundle.Products, func(a, b contract.BundleProduct) int { return strings.Compare(a.Key, b.Key) })
	for _, group := range groups {
		bundle.Groups = append(bundle.Groups, group)
	}
	slices.SortFunc(bundle.APIs, func(a, b contract.BundleAPI) int { return strings.Compare(a.Key, b.Key) })
	slices.SortFunc(bundle.Groups, func(a, b contract.BundleGroup) int { return strings.Compare(a.Key, b.Key) })
	selectedRoutes := []contract.Route{}
	for _, api := range bundle.APIs {
		selectedRoutes = append(selectedRoutes, api.Definition.Route("", ""))
	}
	bundle.Schemas, err = contract.SchemaClosure(selectedRoutes, snapshot.Schemas)
	if err != nil {
		return bundle, err
	}
	if err := bundle.Validate(); err != nil {
		return bundle, bundleInputError(err.Error())
	}
	if _, err := bundle.ContentDigest(); err != nil {
		return bundle, bundleInputError(err.Error())
	}
	return bundle, tx.Commit(ctx)
}

func collectResourceKeys(rows pgx.Rows) (map[string]string, error) {
	defer rows.Close()
	keys := make(map[string]string)
	for rows.Next() {
		var id, key string
		if err := rows.Scan(&id, &key); err != nil {
			return nil, err
		}
		keys[id] = key
	}
	return keys, rows.Err()
}
