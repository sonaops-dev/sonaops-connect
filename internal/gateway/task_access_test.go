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

func TestTaskSubmitRechecksAccessToRequiredOperations(t *testing.T) {
	submit := pgtype.UUID{Bytes: [16]byte{1}, Valid: true}
	status := pgtype.UUID{Bytes: [16]byte{2}, Valid: true}
	lookup := pgtype.UUID{Bytes: [16]byte{3}, Valid: true}
	application := pgtype.UUID{Bytes: [16]byte{4}, Valid: true}
	upstream := pgtype.UUID{Bytes: [16]byte{5}, Valid: true}
	credential := pgtype.UUID{Bytes: [16]byte{6}, Valid: true}
	token := pgtype.UUID{Bytes: [16]byte{7}, Valid: true}
	params := store.CheckAccessParams{
		ApplicationID: application, ApiID: submit, UpstreamID: upstream, CredentialID: credential, TokenID: token,
	}
	databaseUnavailable := errors.New("database is unavailable")
	for _, test := range []struct {
		name      string
		route     route
		requested pgtype.UUID
		faultAt   pgtype.UUID
		fault     error
		wantErr   error
		wantCalls []pgtype.UUID
	}{
		{"all required roles are granted", route{taskDependencies: []pgtype.UUID{status, lookup}}, submit, pgtype.UUID{}, nil, nil, []pgtype.UUID{submit, status, lookup}},
		{"status was revoked", route{taskDependencies: []pgtype.UUID{status, lookup}}, submit, status, pgx.ErrNoRows, errTaskDependencyDenied, []pgtype.UUID{submit, status}},
		{"lookup was revoked", route{taskDependencies: []pgtype.UUID{status, lookup}}, submit, lookup, pgx.ErrNoRows, errTaskDependencyDenied, []pgtype.UUID{submit, status, lookup}},
		{"database failure remains a dependency error", route{taskDependencies: []pgtype.UUID{status, lookup}}, submit, status, databaseUnavailable, databaseUnavailable, []pgtype.UUID{submit, status}},
		{"denied submit does not inspect peers", route{taskDependencies: []pgtype.UUID{status, lookup}}, submit, submit, pgx.ErrNoRows, pgx.ErrNoRows, []pgtype.UUID{submit}},
		{"status keeps independent access", route{}, status, lookup, pgx.ErrNoRows, nil, []pgtype.UUID{status}},
		{"no lookup commitment", route{taskDependencies: []pgtype.UUID{status}}, submit, lookup, pgx.ErrNoRows, nil, []pgtype.UUID{submit, status}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var checks []pgtype.UUID
			params := params
			params.ApiID = test.requested
			access, err := test.route.checkAccess(context.Background(), params, func(_ context.Context, p store.CheckAccessParams) (store.CheckAccessRow, error) {
				checks = append(checks, p.ApiID)
				if p.ApplicationID != application || p.UpstreamID != upstream || p.CredentialID != credential || p.TokenID != token {
					t.Fatalf("authorization context changed: %+v", p)
				}
				if p.ApiID == test.faultAt {
					return store.CheckAccessRow{}, test.fault
				}
				if p.ApiID == test.requested {
					return store.CheckAccessRow{IpAllowlist: []string{"192.0.2.0/24"}}, nil
				}
				return store.CheckAccessRow{}, nil
			})
			if !errors.Is(err, test.wantErr) || !slices.Equal(checks, test.wantCalls) {
				t.Fatalf("checked %v, returned %v, want %v, %v", checks, err, test.wantCalls, test.wantErr)
			}
			if err == nil && !slices.Equal(access.IpAllowlist, []string{"192.0.2.0/24"}) {
				t.Fatalf("did not preserve the request's application IP policy: %v", access.IpAllowlist)
			}
		})
	}
}
