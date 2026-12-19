package gateway

import (
	"context"
	"errors"

	"github.com/sonaops/sonaops-connect/internal/platform/store"
)

var errTaskDependencyDenied = errors.New("task dependency access denied")

func (r *route) checkAccess(ctx context.Context, params store.CheckAccessParams, check func(context.Context, store.CheckAccessParams) (store.CheckAccessRow, error)) (store.CheckAccessRow, error) {
	// Task families share their service. Required API permissions and the main
	// request authorization are evaluated against the same database snapshot.
	params.RequiredApiIds = r.taskDependencies
	access, err := check(ctx, params)
	if err != nil {
		return store.CheckAccessRow{}, err
	}
	if !access.RequiredApisAllowed {
		return store.CheckAccessRow{}, errTaskDependencyDenied
	}
	return access, nil
}
