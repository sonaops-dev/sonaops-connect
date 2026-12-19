package gateway

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
)

func TestTaskSubmitRechecksAccessToRequiredOperationsInOneQuery(t *testing.T) {
	submit := pgtype.UUID{Bytes: [16]byte{1}, Valid: true}
	status := pgtype.UUID{Bytes: [16]byte{2}, Valid: true}
	lookup := pgtype.UUID{Bytes: [16]byte{3}, Valid: true}
	application := pgtype.UUID{Bytes: [16]byte{4}, Valid: true}
	service := pgtype.UUID{Bytes: [16]byte{5}, Valid: true}
	credential := pgtype.UUID{Bytes: [16]byte{6}, Valid: true}
	token := pgtype.UUID{Bytes: [16]byte{7}, Valid: true}
	dependencies := []pgtype.UUID{status, lookup}
	unavailable := errors.New("database unavailable")
	for _, tc := range []struct {
		name            string
		requested       pgtype.UUID
		required        []pgtype.UUID
		requiredAllowed bool
		queryError      error
		wantError       error
	}{
		{"submit and dependencies granted", submit, dependencies, true, nil, nil},
		{"required operation denied", submit, dependencies, false, nil, errTaskDependencyDenied},
		{"main operation denied takes precedence", submit, dependencies, false, pgx.ErrNoRows, pgx.ErrNoRows},
		{"database error remains dependency failure", submit, dependencies, false, unavailable, unavailable},
		{"status has independent access", status, nil, true, nil, nil},
		{"only the declared status operation is required", submit, dependencies[:1], true, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item := route{taskDependencies: tc.required}
			params := store.CheckAccessParams{
				ApplicationID: application, ApiID: tc.requested, ServiceID: service, CredentialID: credential, TokenID: token,
			}
			calls := 0
			access, err := item.checkAccess(t.Context(), params, func(_ context.Context, actual store.CheckAccessParams) (store.CheckAccessRow, error) {
				calls++
				if actual.ApplicationID != application || actual.ApiID != tc.requested || actual.ServiceID != service ||
					actual.CredentialID != credential || actual.TokenID != token || !slices.Equal(actual.RequiredApiIds, tc.required) {
					t.Fatalf("authorization context changed: %+v", actual)
				}
				return store.CheckAccessRow{
					IpAllowlist: []string{"192.0.2.0/24"}, RequiredApisAllowed: tc.requiredAllowed,
				}, tc.queryError
			})
			if !errors.Is(err, tc.wantError) || calls != 1 {
				t.Fatalf("queried %d times and returned %v, want one query and %v", calls, err, tc.wantError)
			}
			if err == nil && !slices.Equal(access.IpAllowlist, []string{"192.0.2.0/24"}) {
				t.Fatalf("did not preserve the application's source addresses: %v", access.IpAllowlist)
			}
		})
	}
}
