package server

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func verifyScopedBundleExport(t *testing.T, ctx context.Context, setup *service, selected api, version int64) {
	t.Helper()
	config := setup.DB.Config()
	config.MaxConns = 1
	db, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := &service{Resources: &platform.Resources{DB: db}}
	operator := platform.UUID()
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	scoped := context.WithValue(ctx, identityKey{}, identity{ID: operator, Role: "operator"})
	scoped = context.WithValue(scoped, managementIdentityKey{}, contract.ManagementAccess{
		OperatorAccountID: operator, Scopes: []string{"bundles:export"},
	})
	in := bundleExportInput{Name: "orders", VersionID: version, APIKeys: []string{selected.Key}}
	var denied *pgconn.PgError
	if out, err := s.exportBundle(scoped, in); !errors.As(err, &denied) || denied.Code != "42501" || len(out.APIs) != 0 {
		t.Fatalf("missing bundle export grant returned content or unexpected error: %+v, %v", out.APIs, err)
	}
	if out, err := s.listReleaseAPIs(scoped, version); err != nil || len(out) != 0 {
		t.Fatalf("version list exposed an ungranted API: %+v, %v", out, err)
	}
	if _, err := setup.DB.Exec(ctx, `INSERT INTO management.resource_permissions
(actor_type, actor_key, scope, resource_kind, resource_id, granted_by)
VALUES ('operator_account', $1, 'bundles:export', 'api', $2, $3)`, operator, selected.ID, actor(ctx).ID); err != nil {
		t.Fatal(err)
	}
	if out, err := s.exportBundle(scoped, in); err != nil || len(out.APIs) != 1 || out.APIs[0].Key != selected.Key {
		t.Fatalf("authorized single-connection export failed: %+v, %v", out.APIs, err)
	}
	if out, err := s.listReleaseAPIs(scoped, version); err != nil || len(out) != 1 || out[0].Key != selected.Key || out[0].Path != selected.Path {
		t.Fatalf("authorized version API list failed: %+v, %v", out, err)
	}
}
