package server

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
)

type serviceChoice struct {
	ID               string                  `json:"id"`
	Name             string                  `json:"name"`
	OwnerProductID   string                  `json:"owner_product_id"`
	Enabled          bool                    `json:"enabled"`
	SharedProductIDs []string                `json:"shared_product_ids"`
	PublishedConfig  *servicePublishedChoice `json:"published_config"`
}

type servicePublishedChoice struct {
	Revision       string                  `json:"revision"`
	CallerIdentity contract.CallerIdentity `json:"caller_identity"`
}

func (s *service) serviceChoices(w http.ResponseWriter, r *http.Request) {
	out, err := s.listServiceChoices(r.Context())
	s.writeBundleResult(w, r, out, http.StatusOK, err)
}

func (s *service) listServiceChoices(ctx context.Context) ([]serviceChoice, error) {
	a := actor(ctx)
	rows, err := store.New(s.DB).ListServiceChoices(ctx, store.ListServiceChoicesParams{
		CanReadAll: a.Role == "admin", CanReadProducts: hasManagementScopes(ctx, "products:read"),
		ActorType: managementAccess(ctx).ActorType(), ActorKey: a.ID,
	})
	if err != nil {
		return nil, err
	}
	out := make([]serviceChoice, 0, len(rows))
	for _, row := range rows {
		item := serviceChoice{
			ID: row.ID, Name: row.Name, OwnerProductID: row.OwnerProductID, Enabled: row.Enabled,
			SharedProductIDs: row.SharedProductIds,
		}
		if row.PublishedRevision != "" {
			item.PublishedConfig = &servicePublishedChoice{
				Revision: row.PublishedRevision, CallerIdentity: contract.CallerIdentity{Type: row.CallerIdentity},
			}
		}
		out = append(out, item)
	}
	return out, nil
}

func readServiceReferences(ctx context.Context, tx pgx.Tx, id string) (map[string]serviceReferences, error) {
	filter, _ := platform.ParseUUID(id)
	rows, err := store.New(tx).ListServiceReferences(ctx, filter)
	if err != nil {
		return nil, err
	}
	refs := make(map[string]serviceReferences)
	for _, row := range rows {
		refs[row.ServiceID] = append(refs[row.ServiceID], serviceReference{
			ID: row.ApiID, Name: row.Name, Method: row.Method, Path: row.Path,
			ServicePath: row.ServicePath, Status: serviceReferenceStatus(row.Status),
		})
	}
	return refs, nil
}
