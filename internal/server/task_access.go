package server

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/contract"
)

func checkNewAPIGrants(ctx context.Context, tx pgx.Tx, added, selected []string) error {
	if len(added) == 0 {
		return nil
	}
	var version int64
	if err := tx.QueryRow(ctx, "SELECT coalesce(version_id,0) FROM gateway.active FOR SHARE").Scan(&version); err != nil {
		return err
	}
	snapshot, err := loadRelease(ctx, tx, version)
	if err != nil {
		return err
	}
	dependencies := contract.TaskDependencies(snapshot.Routes)
	for _, route := range snapshot.Routes {
		if route.InboundWebhook != nil && slices.Contains(added, route.ID) {
			return releaseFault{fmt.Sprintf("Webhook API %s uses a signing profile and cannot receive application grants", route.ID)}
		}
		if route.ConsumerVersion != nil && route.ConsumerVersion.State != contract.ConsumerActive && slices.Contains(added, route.ID) {
			return releaseFault{fmt.Sprintf("Consumer API %s no longer accepts new grants", route.ID)}
		}
	}
	for _, id := range added {
		if missing := missingTaskGrants(dependencies[id], selected); len(missing) > 0 {
			return releaseFault{fmt.Sprintf("Task submit %s requires explicit access to API IDs %s", id, strings.Join(missing, ", "))}
		}
	}
	return nil
}

func missingTaskGrants(dependencies, selected []string) []string {
	var missing []string
	for _, required := range dependencies {
		if !slices.Contains(selected, required) {
			missing = append(missing, required)
		}
	}
	return missing
}

func validateChangedTaskGrants(ctx context.Context, tx pgx.Tx, current, candidate []contract.Route) error {
	before := contract.TaskDependencies(current)
	after := contract.TaskDependencies(candidate)
	for _, id := range slices.Sorted(maps.Keys(after)) {
		added := missingTaskGrants(after[id], before[id])
		for _, required := range added {
			var developers, applications int
			err := tx.QueryRow(ctx, `
SELECT
  (SELECT count(*) FROM management.developer_api_permissions s
    WHERE s.api_id=$1 AND NOT EXISTS (
      SELECT 1 FROM management.developer_api_permissions d
      WHERE d.developer_id=s.developer_id AND d.api_id=$2)),
  (SELECT count(*) FROM management.application_apis s
    WHERE s.api_id=$1 AND NOT EXISTS (
      SELECT 1 FROM management.application_apis d
      WHERE d.application_id=s.application_id AND d.api_id=$2))`, id, required).Scan(&developers, &applications)
			if err != nil {
				return err
			}
			if developers != 0 || applications != 0 {
				return releaseFault{fmt.Sprintf("Task submit %s now requires API %s. Review explicit grants for %d developers and %d applications", id, required, developers, applications)}
			}
		}
	}
	return nil
}
