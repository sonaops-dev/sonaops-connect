package server

import (
	"context"
	"slices"
	"testing"

	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
)

func verifyUpstreamReferences(t *testing.T, ctx context.Context, s *service, switching, retained, unpublished api) {
	t.Helper()
	sourceID := switching.UpstreamID
	source, err := s.readUpstream(ctx, sourceID)
	if err != nil {
		t.Fatal(err)
	}
	target := source.Upstream
	target.ID, target.Identifier, target.Revision = platform.UUID(), "pending-reference-target", ""
	if _, err := s.DB.Exec(ctx, `INSERT INTO management.upstreams(id,name,identifier,draft) VALUES($1,$2,$3,$4)`,
		target.ID, "Pending reference target", target.Identifier, target); err != nil {
		t.Fatal(err)
	}

	changed := retained.Route
	changed.Name, changed.Method = "Retained working title", "POST"
	changed.Path, changed.UpstreamPath = "/api/orders/retained-draft", "/private/retained-draft"
	if _, err := s.persistAPIDraft(ctx, changed, retained.ID, retained.Key, retained.Revision, retained.Generation); err != nil {
		t.Fatal(err)
	}
	staged := switching.Route
	staged.UpstreamID, staged.Name, staged.Method = target.ID, "Switching working title", "PATCH"
	staged.Path, staged.UpstreamPath = "/api/orders/pending-switch", "/private/pending-switch"
	if _, err := s.persistAPIDraft(ctx, staged, switching.ID, switching.Key, switching.Revision, switching.Generation); err != nil {
		t.Fatal(err)
	}

	read := func(ctx context.Context, upstreamID string) upstreamView {
		t.Helper()
		view, err := s.readUpstream(ctx, upstreamID)
		if err != nil {
			t.Fatal(err)
		}
		return view
	}
	expect := func(view upstreamView, route contract.Route, status upstreamReferenceStatus) {
		t.Helper()
		want := upstreamReference{
			ID: route.ID, Name: route.Name, Method: route.Method, Path: route.Path,
			UpstreamPath: route.UpstreamPath, Status: status,
		}
		index := slices.IndexFunc(view.ReferencedAPIs, func(ref upstreamReference) bool { return ref.ID == route.ID })
		if index < 0 || view.ReferencedAPIs[index] != want {
			t.Fatalf("upstream %s missing correct %s reference %+v", view.ID, status, want)
		}
		if slices.ContainsFunc(view.ReferencedAPIs[index+1:], func(ref upstreamReference) bool { return ref.ID == route.ID }) {
			t.Fatalf("upstream %s lists API %s more than once", view.ID, route.ID)
		}
	}
	sourceView, targetView := read(ctx, sourceID), read(ctx, target.ID)
	expect(sourceView, switching.Route, upstreamReferencePendingSwitch)
	expect(sourceView, retained.Route, upstreamReferencePublished)
	expect(sourceView, unpublished.Route, upstreamReferenceUnpublished)
	expect(targetView, staged, upstreamReferencePendingAttach)

	operator := platform.UUID()
	if _, err := s.DB.Exec(ctx, `INSERT INTO management.resource_permissions(actor_type,actor_key,scope,resource_kind,resource_id,granted_by)
VALUES ('operator_account',$1,'upstreams:read','upstream',$2,$5),('operator_account',$1,'upstreams:read','upstream',$3,$5),
       ('operator_account',$1,'upstreams:apply','upstream',$2,$5),('operator_account',$1,'upstreams:apply','upstream',$3,$5),
       ('operator_account',$1,'apis:read','api',$4,$5)`, operator, sourceID, target.ID, switching.ID, actor(ctx).ID); err != nil {
		t.Fatal(err)
	}
	operatorCtx := context.WithValue(ctx, identityKey{}, identity{ID: operator, Role: "operator"})
	access := contract.ManagementAccess{OperatorAccountID: operator, Scopes: []string{"upstreams:read", "upstreams:apply", "apis:read"}}
	scoped := context.WithValue(operatorCtx, managementIdentityKey{}, access)
	visibleSource, visibleTarget := read(scoped, sourceID), read(scoped, target.ID)
	expect(visibleSource, switching.Route, upstreamReferencePendingSwitch)
	expect(visibleTarget, staged, upstreamReferencePendingAttach)
	if len(visibleSource.ReferencedAPIs) != 1 || len(visibleTarget.ReferencedAPIs) != 1 || visibleSource.CanApply || !visibleTarget.CanApply {
		t.Fatal("read scope must filter references and draft-only attachments must not block application")
	}
	access.Scopes = []string{"upstreams:read", "upstreams:apply"}
	hidden := read(context.WithValue(operatorCtx, managementIdentityKey{}, access), sourceID)
	if hidden.ReferencedAPIs == nil || len(hidden.ReferencedAPIs) != 0 || hidden.CanApply {
		t.Fatal("upstream access alone exposed API references or granted application")
	}
}
