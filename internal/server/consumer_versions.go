package server

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
)

func validateConsumerVersionChanges(ctx context.Context, tx pgx.Tx, current, candidate []contract.Route) error {
	if err := contract.ValidateConsumerVersions(candidate, true); err != nil {
		return releaseFault{err.Error()}
	}
	if err := validateTaskConsumerLifecycle(candidate); err != nil {
		return err
	}
	before := make(map[string]contract.Route, len(current))
	for _, route := range current {
		before[route.ID] = route
	}
	now := time.Now()
	for _, route := range candidate {
		prior := before[route.ID].ConsumerVersion
		next := route.ConsumerVersion
		delete(before, route.ID)
		if prior != nil && (prior.FamilyID != next.FamilyID || prior.Version != next.Version) {
			return releaseFault{fmt.Sprintf("Consumer version identity for API %s is immutable", route.ID)}
		}
		if prior != nil && prior.State == contract.ConsumerRetired && next.State != contract.ConsumerRetired {
			return releaseFault{fmt.Sprintf("Retired API %s cannot be restored", route.ID)}
		}
		if prior != nil && prior.State == contract.ConsumerDeprecated {
			if next.State == contract.ConsumerActive || next.SunsetAt.Before(*prior.SunsetAt) {
				return releaseFault{fmt.Sprintf("Consumer API %s cannot undo deprecation or shorten its sunset window", route.ID)}
			}
		}
		if next.DeprecatedAt != nil && next.DeprecatedAt.After(now) {
			return releaseFault{fmt.Sprintf("Consumer API %s deprecation time must have started", route.ID)}
		}
		if next.State == contract.ConsumerRetired && (prior == nil || prior.State != contract.ConsumerRetired) {
			if prior == nil || prior.State != contract.ConsumerDeprecated {
				return releaseFault{fmt.Sprintf("Consumer API %s must be deprecated before retirement", route.ID)}
			}
			grants, err := hasConsumerGrants(ctx, tx, route.ID)
			if err != nil {
				return err
			}
			if grants {
				return releaseFault{fmt.Sprintf("Consumer API %s still has grants. Confirm consumer migration and remove the grants before retirement", route.ID)}
			}
		}
	}
	for id := range before {
		return releaseFault{fmt.Sprintf("Consumer API %s must keep its version identity in the release", id)}
	}
	return nil
}

func hasConsumerGrants(ctx context.Context, tx pgx.Tx, id string) (bool, error) {
	var grants bool
	err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM management.developer_api_permissions WHERE api_id=$1)", id).Scan(&grants)
	return grants, err
}

func saveConsumerLifecycle(ctx context.Context, tx pgx.Tx, routes []contract.Route) error {
	for _, route := range routes {
		v := route.ConsumerVersion
		if v.State != contract.ConsumerRetired {
			continue
		}
		_, err := tx.Exec(ctx, `
UPDATE management.apis
SET consumer_retired_at=now() WHERE id=$1 AND consumer_retired_at IS NULL`, route.ID)
		if err != nil {
			return err
		}
	}
	return nil
}
