package server

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func verifyAccessDiagnostic(t *testing.T, admin context.Context, s *service, db *pgxpool.Pool, one api, owner string, apps map[string]string) {
	t.Helper()
	exec := func(stmt string, args ...any) {
		t.Helper()
		if _, err := db.Exec(admin, stmt, args...); err != nil {
			t.Fatal(err)
		}
	}
	app := apps["parallel"]
	credential := platform.UUID()
	exec("INSERT INTO auth.credentials(id,application_id,digest) VALUES($1,$2,'fixture')", credential, app)
	user := platform.UUID()
	ctx := context.WithValue(admin, identityKey{}, identity{ID: user, Role: "operator"})
	access := contract.ManagementAccess{Scopes: diagnosticScopes, CredentialID: platform.UUID()}
	ctx = context.WithValue(ctx, managementIdentityKey{}, access)
	input := diagnosticInput{app, one.ID}
	for _, p := range []resourcePermission{
		{"applications:read", "application", app}, {"apis:read", "api", one.ID}, {"developers:read", "developer", owner}, {"services:read", "service", one.ServiceID},
	} {
		if _, err := s.diagnoseAccess(ctx, input); err == nil {
			t.Fatal("allowed incomplete scope", p)
		}
		exec("INSERT INTO management.resource_permissions(actor_type,actor_key,scope,resource_kind,resource_id,granted_by) VALUES($1,$2,$3,$4,$5,$6)", access.ActorType(), user, p.Scope, p.Kind, p.ID, actor(admin).ID)
	}
	check := func(want bool) accessDiagnostic {
		t.Helper()
		report, err := s.diagnoseAccess(ctx, input)
		if err != nil {
			t.Fatal(err)
		}
		var gateway bool
		err = db.QueryRow(admin, `SELECT EXISTS(
  SELECT FROM gateway.check_access($1,$2,$3,$4,$5,ARRAY[]::uuid[]) WHERE required_apis_allowed
)`, app, one.ID, one.ServiceID, credential, platform.UUID()).Scan(&gateway)
		if err != nil || report.Allowed != want || gateway != want {
			t.Fatalf("diagnostic %+v gateway %v want %v %v", report, gateway, want, err)
		}
		return report
	}
	if report := check(true); report.State != contract.ConsumerDeprecated || !report.WithinSunset {
		t.Fatal(report)
	}
	for _, row := range []struct{ table, id string }{{"developers", owner}, {"applications", app}, {"services", one.ServiceID}, {"apis", one.ID}} {
		exec("UPDATE management."+row.table+" SET enabled=false WHERE id=$1", row.id)
		check(false)
		exec("UPDATE management."+row.table+" SET enabled=true WHERE id=$1", row.id)
	}
	exec("UPDATE management.apis SET consumer_sunset_at=now() WHERE id=$1", one.ID)
	if check(false).WithinSunset {
		t.Fatal("sunset not enforced")
	}
	exec("UPDATE management.apis SET consumer_retired_at=now() WHERE id=$1", one.ID)
	if check(false).NotRetired {
		t.Fatal("retirement not enforced")
	}
	exec("UPDATE management.apis SET consumer_retired_at=NULL,consumer_sunset_at=$2 WHERE id=$1", one.ID, one.ConsumerVersion.SunsetAt)
	check(true)
	report, err := s.diagnoseAccess(admin, diagnosticInput{apps["source_only"], one.ID})
	if err != nil || report.Allowed || !report.Grant || report.Assigned {
		t.Fatalf("lost assignment boundary %+v %v", report, err)
	}
}
