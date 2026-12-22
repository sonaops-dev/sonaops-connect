package server

import (
	"context"
	"slices"
	"testing"

	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func verifyServiceReferences(t *testing.T, ctx context.Context, s *service, switching, retained, unpublished api) {
	t.Helper()
	sourceID := switching.ServiceID
	source, err := s.readService(ctx, sourceID)
	if err != nil {
		t.Fatal(err)
	}
	target := source.Service
	target.ID, target.Identifier, target.Revision = platform.UUID(), "pending-reference-target", ""
	if _, err := s.DB.Exec(ctx, `INSERT INTO management.services(id,owner_product_id,name,identifier,draft) VALUES($1,$2,$3,$4,$5)`,
		target.ID, source.OwnerProductID, "Pending reference target", target.Identifier, target); err != nil {
		t.Fatal(err)
	}

	changed := retained.Route
	changed.Name, changed.Method = "Retained working title", "POST"
	changed.Path, changed.ServicePath = "/api/v1/orders/retained-draft", "/private/retained-draft"
	if _, err := s.persistAPIDraft(ctx, changed, retained.ID, retained.Key, retained.Revision, retained.Generation); err != nil {
		t.Fatal(err)
	}
	staged := switching.Route
	staged.ServiceID, staged.Name, staged.Method = target.ID, "Switching working title", "PATCH"
	staged.Path, staged.ServicePath = "/api/v1/orders/pending-switch", "/private/pending-switch"
	if _, err := s.persistAPIDraft(ctx, staged, switching.ID, switching.Key, switching.Revision, switching.Generation); err != nil {
		t.Fatal(err)
	}

	read := func(ctx context.Context, serviceID string) serviceView {
		t.Helper()
		view, err := s.readService(ctx, serviceID)
		if err != nil {
			t.Fatal(err)
		}
		return view
	}
	expect := func(view serviceView, route contract.Route, status serviceReferenceStatus) {
		t.Helper()
		want := serviceReference{
			ID: route.ID, Name: route.Name, Method: route.Method, Path: route.Path,
			ServicePath: route.ServicePath, Status: status,
		}
		index := slices.IndexFunc(view.ReferencedAPIs, func(ref serviceReference) bool { return ref.ID == route.ID })
		if index < 0 || view.ReferencedAPIs[index] != want {
			t.Fatalf("service %s missing correct %s reference %+v", view.ID, status, want)
		}
		if slices.ContainsFunc(view.ReferencedAPIs[index+1:], func(ref serviceReference) bool { return ref.ID == route.ID }) {
			t.Fatalf("service %s lists API %s more than once", view.ID, route.ID)
		}
	}
	sourceView, targetView := read(ctx, sourceID), read(ctx, target.ID)
	expect(sourceView, switching.Route, serviceReferencePendingSwitch)
	expect(sourceView, retained.Route, serviceReferencePublished)
	expect(sourceView, unpublished.Route, serviceReferenceUnpublished)
	expect(targetView, staged, serviceReferencePendingAttach)

	operator := platform.UUID()
	if _, err := s.DB.Exec(ctx, `INSERT INTO management.resource_permissions(actor_type,actor_key,scope,resource_kind,resource_id,granted_by)
VALUES ('operator_account',$1,'services:read','service',$2,$5),('operator_account',$1,'services:read','service',$3,$5),
       ('operator_account',$1,'services:apply','service',$2,$5),('operator_account',$1,'services:apply','service',$3,$5),
       ('operator_account',$1,'apis:read','api',$4,$5)`, operator, sourceID, target.ID, switching.ID, actor(ctx).ID); err != nil {
		t.Fatal(err)
	}
	operatorCtx := context.WithValue(ctx, identityKey{}, identity{ID: operator, Role: "operator"})
	access := contract.ManagementAccess{OperatorAccountID: operator, Scopes: []string{"services:read", "services:apply", "apis:read"}}
	scoped := context.WithValue(operatorCtx, managementIdentityKey{}, access)
	visibleSource, visibleTarget := read(scoped, sourceID), read(scoped, target.ID)
	expect(visibleSource, switching.Route, serviceReferencePendingSwitch)
	expect(visibleTarget, staged, serviceReferencePendingAttach)
	if len(visibleSource.ReferencedAPIs) != 1 || len(visibleTarget.ReferencedAPIs) != 1 || visibleSource.CanApply || !visibleTarget.CanApply {
		t.Fatal("read scope must filter references and draft-only attachments must not block application")
	}
	choices, err := s.listServiceChoices(scoped)
	if err != nil || len(choices) != 2 {
		t.Fatalf("unexpected scoped service choices: %+v, %v", choices, err)
	}
	for _, choice := range choices {
		switch choice.ID {
		case sourceID:
			if choice.PublishedConfig == nil || choice.PublishedConfig.Revision != sourceView.PublishedConfig.Revision ||
				choice.PublishedConfig.CallerIdentity != sourceView.PublishedConfig.CallerIdentity {
				t.Fatalf("published choice lost its applied identity summary: %+v", choice)
			}
		case target.ID:
			if choice.PublishedConfig != nil {
				t.Fatalf("unpublished choice claims a runtime configuration: %+v", choice)
			}
		default:
			t.Fatalf("service choice escaped the granted set: %+v", choice)
		}
	}
	access.Scopes = []string{"services:read", "services:apply"}
	hidden := read(context.WithValue(operatorCtx, managementIdentityKey{}, access), sourceID)
	if hidden.ReferencedAPIs == nil || len(hidden.ReferencedAPIs) != 0 || hidden.CanApply {
		t.Fatal("service access alone exposed API references or granted application")
	}
}
