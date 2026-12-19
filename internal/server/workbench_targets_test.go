package server

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func verifyWorkbenchTargets(t *testing.T, ctx context.Context, s *service, service contract.Service, api api) {
	t.Helper()
	pending := service
	pending.ID = platform.UUID()
	pending.Identifier = "workbench-pending"
	pending.Revision = ""
	if _, err := s.DB.Exec(ctx, `INSERT INTO management.services(id,owner_product_id,name,identifier,draft)
 VALUES($1,(SELECT product_id FROM management.api_groups WHERE id=$2),'Unapplied test service',$3,$4)`,
		pending.ID, api.GroupID, pending.Identifier, pending); err != nil {
		t.Fatal(err)
	}
	route := api.Route
	route.ServiceID = pending.ID
	resolved, selection, err := s.resolveTestService(ctx, route, "simulate", "")
	if err != nil || selection == nil || selection.Kind != "pending" ||
		resolved.ID != pending.ID || selection.Revision != "" || selection.DraftGeneration != 1 {
		t.Fatalf("offline validation of an unapplied service failed: %+v %v", selection, err)
	}
	var problem draftTestProblem
	if _, _, err := s.resolveTestService(ctx, route, "live", ""); !errors.As(err, &problem) || problem.status != http.StatusConflict {
		t.Fatalf("unapplied service was allowed as the default live target: %v", err)
	}
	operator := context.WithValue(ctx, identityKey{}, identity{ID: platform.UUID(), Role: "operator"})
	operator = context.WithValue(operator, managementIdentityKey{}, contract.ManagementAccess{
		CredentialID: platform.UUID(), Scopes: []string{"apis:test"},
	})
	if _, _, err := s.resolveTestService(operator, route, "live", "pending"); !errors.As(err, &problem) || problem.status != http.StatusForbidden {
		t.Fatalf("pending live target bypassed service test permission: %v", err)
	}
	_, applied, err := s.resolveTestService(operator, api.Route, "live", "")
	if err != nil || applied == nil || applied.Kind != "applied" || applied.Revision == "" {
		t.Fatalf("default live target could not resolve applied configuration: %+v %v", applied, err)
	}
	_, edited, err := s.resolveTestService(ctx, api.Route, "live", "pending")
	if err != nil || edited == nil || edited.Kind != "pending" || edited.Digest == applied.Digest {
		t.Fatalf("explicit pending target did not resolve separate configuration: %+v %v", edited, err)
	}
}
