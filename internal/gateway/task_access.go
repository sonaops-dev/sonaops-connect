package gateway

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
)

var errTaskDependencyDenied = errors.New("task dependency access denied")

func (r *route) checkAccess(ctx context.Context, params store.CheckAccessParams, check func(context.Context, store.CheckAccessParams) (store.CheckAccessRow, error)) (store.CheckAccessRow, error) {
	access, err := check(ctx, params)
	if err != nil {
		return access, err
	}
	// The validated task family shares its upstream. Preserve the app,
	// credential and token for every check of an explicitly required API.
	for _, dependency := range r.taskDependencies {
		params.ApiID = dependency
		if _, err := check(ctx, params); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return store.CheckAccessRow{}, errTaskDependencyDenied
			}
			return store.CheckAccessRow{}, err
		}
	}
	return access, nil
}
