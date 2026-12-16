package server

import (
	"context"
	"errors"
	"testing"

	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func verifyAPIImportLifecycle(t *testing.T, ctx context.Context, s *service, upstream contract.Upstream, group string) {
	t.Helper()
	const doc = `openapi: 3.2.0
info: {title: Previewed import, version: 1.0.0}
paths:
  /import-one:
    get:
      responses:
        "200":
          description: Success
          content:
            application/json: {schema: {type: string}}
  /import-two:
    get:
      responses:
        "200":
          description: Success
          content:
            application/json: {schema: {type: string}}
`
	source := importInput{GroupID: group, UpstreamID: upstream.ID, Format: "openapi", Document: doc}
	candidates, err := analyzeAPIDocument(source)
	if err != nil {
		t.Fatal(err)
	}
	plan := apiImportPlanInput{Source: source, UpstreamRevision: upstream.Revision}
	for i, key := range []string{"orders.import-one", "orders.import-two"} {
		plan.Selections = append(plan.Selections, apiImportSelection{candidates[i].ID, key, candidates[i].Route, true})
	}
	checkCount := func(expected int) {
		t.Helper()
		var count int
		err := s.DB.QueryRow(ctx, "SELECT count(*) FROM management.apis WHERE key IN ('orders.import-one','orders.import-two')").Scan(&count)
		if err != nil || count != expected {
			t.Fatalf("imported draft count=%d, expected %d: %v", count, expected, err)
		}
	}
	review, err := s.planAPIImport(ctx, plan)
	if err != nil {
		t.Fatal(err)
	}
	checkCount(0)
	edited := plan
	edited.Selections = append([]apiImportSelection(nil), plan.Selections...)
	edited.Selections[0].Route.Name = "Changed since preview"
	if _, err := s.applyAPIImport(ctx, apiImportApply{edited, review.Digest}); err == nil {
		t.Fatal("a changed draft was applied against stale preview")
	}
	checkCount(0)
	limited := context.WithValue(ctx, identityKey{}, identity{ID: platform.UUID(), Role: "management"})
	limited = context.WithValue(limited, managementIdentityKey{}, contract.ManagementAccess{Scopes: []string{"apis:write"}})
	if _, err := s.applyAPIImport(limited, apiImportApply{plan, review.Digest}); err == nil {
		t.Fatal("an operator without upstream and group grants created drafts")
	}
	checkCount(0)
	first := make(chan error, 2)
	for range 2 {
		go func() {
			items, err := s.applyAPIImport(ctx, apiImportApply{plan, review.Digest})
			if err == nil && len(items) != 2 {
				err = errors.New("import did not return the complete draft selection")
			}
			first <- err
		}()
	}
	a, b := <-first, <-first
	if (a == nil) == (b == nil) {
		t.Fatalf("one atomic concurrent attempt should succeed: %v / %v", a, b)
	}
	var conflict releaseFault
	if !errors.As(errors.Join(a, b), &conflict) {
		t.Fatalf("expected a review conflict for the losing apply: %v / %v", a, b)
	}
	checkCount(2)
	var granted bool
	err = s.DB.QueryRow(ctx, `SELECT EXISTS(
  SELECT 1 FROM management.apis a
  JOIN management.developer_api_permissions g ON g.api_id=a.id
  WHERE a.key IN ('orders.import-one', 'orders.import-two'))`).Scan(&granted)
	if err != nil || granted {
		t.Fatalf("import auto-granted access or could not verify: %t, %v", granted, err)
	}
}
