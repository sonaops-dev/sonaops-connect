package catalog

import (
	"context"
	"fmt"

	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
)

type Summary struct {
	ID                 string                        `json:"id"`
	Key                string                        `json:"key"`
	Name               string                        `json:"name"`
	Method             string                        `json:"method"`
	Path               string                        `json:"path"`
	GroupID            string                        `json:"group_id"`
	Group              string                        `json:"group"`
	ProductID          string                        `json:"product_id"`
	Product            string                        `json:"product"`
	ServiceID          string                        `json:"service_id"`
	Service            string                        `json:"service"`
	Enabled            bool                          `json:"enabled"`
	Published          bool                          `json:"published"`
	PublicationStatus  contract.APIPublicationStatus `json:"publication_status"`
	FamilyID           string                        `json:"family_id"`
	APIVersion         string                        `json:"api_version,omitempty"`
	LifecycleState     string                        `json:"lifecycle_state,omitempty"`
	PublishedProductID string                        `json:"published_product_id,omitempty"`
	PublishedProduct   string                        `json:"published_product,omitempty"`
	PublishedGroupID   string                        `json:"published_group_id,omitempty"`
	PublishedGroup     string                        `json:"published_group,omitempty"`
	RatePerMinute      int                           `json:"rate_per_minute"`
	Generation         int64                         `json:"generation"`
	TestStatus         contract.TestEvidenceStatus   `json:"test_status"`
	TestMode           string                        `json:"test_mode,omitempty"`
	PublishBlocker     contract.APIPublishBlocker    `json:"publish_blocker,omitempty"`
}

type Page struct {
	Items      []Summary `json:"items"`
	NextCursor string    `json:"next_cursor,omitempty"`
}

func List(ctx context.Context, db store.DBTX, params store.ListAPISummariesParams, limit int) (Page, error) {
	params.RowLimit = int32(limit + 1)
	rows, err := store.New(db).ListAPISummaries(ctx, params)
	if err != nil {
		return Page{}, err
	}
	var page Page
	page.Items = make([]Summary, 0, len(rows))
	var family string
	var families int
	for _, row := range rows {
		if row.FamilyID != family {
			if families == limit {
				page.NextCursor = family
				break
			}
			family = row.FamilyID
			families++
		}
		publication := contract.APIPublicationStatus(row.PublicationStatus)
		evidence := contract.TestEvidenceStatus(row.TestStatus)
		blocker := contract.APIPublishBlocker(row.PublishBlocker)
		if !publication.Valid() || !evidence.Valid() || (blocker != "" && !blocker.Valid()) {
			return Page{}, fmt.Errorf("invalid API catalog state for %s", row.ID)
		}
		page.Items = append(page.Items, Summary{
			ID: row.ID, Key: row.Key, Name: row.Name, Method: row.Method, Path: row.Path,
			GroupID: row.GroupID, Group: row.GroupName, ProductID: row.ProductID, Product: row.ProductName,
			ServiceID: row.ServiceID, Service: row.ServiceName, Enabled: row.Enabled, Published: row.Published,
			PublicationStatus: publication, PublishedProductID: row.PublishedProductID,
			FamilyID: row.FamilyID, APIVersion: row.ApiVersion, LifecycleState: row.LifecycleState,
			PublishedProduct: row.PublishedProductName, PublishedGroupID: row.PublishedGroupID,
			PublishedGroup: row.PublishedGroupName, RatePerMinute: int(row.RatePerMinute), Generation: row.DraftGeneration,
			TestStatus: evidence, TestMode: row.TestMode, PublishBlocker: blocker,
		})
	}
	return page, nil
}
