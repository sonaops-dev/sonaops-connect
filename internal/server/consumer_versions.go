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
	before := make(map[string]contract.Route, len(current))
	for _, route := range current {
		before[route.ID] = route
	}
	now := time.Now()
	for _, route := range candidate {
		prior := before[route.ID].ConsumerVersion
		next := route.ConsumerVersion
		delete(before, route.ID)
		if prior == nil && next == nil {
			continue
		}
		if next == nil || prior != nil && (prior.FamilyID != next.FamilyID || prior.Version != next.Version) {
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
			if prior == nil || prior.State != contract.ConsumerDeprecated || now.Before(*next.SunsetAt) {
				return releaseFault{fmt.Sprintf("Consumer API %s must finish its published sunset window before retirement", route.ID)}
			}
			var grants bool
			err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM management.developer_api_permissions WHERE api_id=$1)", route.ID).Scan(&grants)
			if err != nil {
				return err
			}
			if grants {
				return releaseFault{fmt.Sprintf("Consumer API %s still has grants. Confirm consumer migration and remove the grants before retirement", route.ID)}
			}
		}
	}
	for _, route := range before {
		if route.ConsumerVersion != nil {
			return releaseFault{fmt.Sprintf("Consumer API %s must keep its version identity in the release", route.ID)}
		}
	}
	return nil
}

func saveConsumerLifecycle(ctx context.Context, tx pgx.Tx, routes []contract.Route) error {
	for _, route := range routes {
		v := route.ConsumerVersion
		if v == nil || v.State == contract.ConsumerActive {
			continue
		}
		_, err := tx.Exec(ctx, `
UPDATE management.apis
SET consumer_sunset_at=$2,
    consumer_retired_at=CASE WHEN $3 THEN coalesce(consumer_retired_at, now()) ELSE consumer_retired_at END
WHERE id=$1 AND (consumer_sunset_at IS DISTINCT FROM $2 OR ($3 AND consumer_retired_at IS NULL))`,
			route.ID, v.SunsetAt, v.State == contract.ConsumerRetired)
		if err != nil {
			return err
		}
	}
	return nil
}
