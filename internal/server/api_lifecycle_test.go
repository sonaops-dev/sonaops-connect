package server

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

func TestRequiredTaskOperationLifecycle(t *testing.T) {
	for _, test := range []struct {
		name, role, submit, peer string
		withLookup               bool
		want                     error
	}{
		{"deprecate status before submit", "status", contract.ConsumerActive, contract.ConsumerDeprecated, false, taskDependencyDeprecation},
		{"deprecate lookup before submit", "lookup", contract.ConsumerActive, contract.ConsumerDeprecated, true, taskDependencyDeprecation},
		{"deprecate status after submit", "status", contract.ConsumerDeprecated, contract.ConsumerDeprecated, false, nil},
		{"retire status before submit", "status", contract.ConsumerDeprecated, contract.ConsumerRetired, false, taskDependencyRetirement},
		{"retire lookup before submit", "lookup", contract.ConsumerDeprecated, contract.ConsumerRetired, true, taskDependencyRetirement},
		{"retire status after submit", "status", contract.ConsumerRetired, contract.ConsumerRetired, false, nil},
		{"retire optional cancel", "cancel", contract.ConsumerActive, contract.ConsumerRetired, false, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			operation := func(role, state string) contract.Route {
				return contract.Route{
					ID: role, Task: &contract.TaskOperation{Family: "delivery", Version: "v1", Role: role},
					ConsumerVersion: &contract.ConsumerVersion{State: state},
				}
			}
			submit := operation("submit", test.submit)
			if test.withLookup {
				submit.CallPolicy = &contract.CallPolicy{Idempotency: &contract.IdempotencyPolicy{
					ResultPath: "/api/v1/delivery/requests/{key}/task",
				}}
			}
			status := operation("status", contract.ConsumerActive)
			routes := []contract.Route{submit, status}
			if test.role == "status" {
				routes[1].ConsumerVersion.State = test.peer
			} else {
				routes = append(routes, operation(test.role, test.peer))
			}
			if err := validateTaskConsumerLifecycle(routes); !errors.Is(err, test.want) {
				t.Fatalf("got %v, want %v", err, test.want)
			}
		})
	}
}

func verifyLifecycleReplacementAvailability(t *testing.T, ctx context.Context, s *service, sourceID string, replacement api) {
	t.Helper()
	sunset := time.Now().UTC().Add(time.Hour)
	input := apiLifecycleInput{
		State: contract.ConsumerDeprecated, SunsetAt: &sunset, MigrationGuide: "Use the successor",
		ReplacementAPIID: &replacement.ID,
	}
	for _, change := range []struct {
		query string
		id    string
	}{
		{"UPDATE management.apis SET enabled=$1 WHERE id=$2", replacement.ID},
		{"UPDATE management.services SET enabled=$1 WHERE id=$2", replacement.ServiceID},
	} {
		if _, err := s.DB.Exec(ctx, change.query, false, change.id); err != nil {
			t.Fatal(err)
		}
		view, err := s.readAPILifecycle(ctx, sourceID)
		if err != nil || slices.ContainsFunc(view.Replacements, func(item apiReplacement) bool { return item.ID == replacement.ID }) {
			t.Fatalf("unavailable replacement appeared in lifecycle choices: %+v, %v", view.Replacements, err)
		}
		if _, err := s.changeAPILifecycle(ctx, sourceID, input); !errors.Is(err, unavailableAPIReplacement) {
			t.Fatalf("unavailable replacement produced %v", err)
		}
		if _, err := s.DB.Exec(ctx, change.query, true, change.id); err != nil {
			t.Fatal(err)
		}
	}
	view, err := s.readAPILifecycle(ctx, sourceID)
	if err != nil || !slices.ContainsFunc(view.Replacements, func(item apiReplacement) bool { return item.ID == replacement.ID }) {
		t.Fatalf("available replacement missing from lifecycle choices: %+v, %v", view.Replacements, err)
	}
}
