package gateway

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
)

func applyTestRelease(s *Service, row store.ActiveVersionRow) error {
	return s.applyRelease(row, func() (*snapshot, error) {
		return compileSnapshot(row.Generation, row.VersionID.Int64, row.Snapshot, s.egress)
	})
}

func TestGatewayFencesStalePublicTrafficWithoutExtendingDeadline(t *testing.T) {
	s := &Service{}
	start := time.Now().Add(-31 * time.Second)
	s.release.Store(&releaseState{snapshot: &snapshot{generation: 1}, pendingSince: start, desiredGeneration: 2})
	for i := 0; i < 3; i++ {
		s.setLoadError("Invalid desired snapshot")
	}
	state := s.releaseState()
	if !state.pendingSince.Equal(start) || !state.fenced(time.Now()) || state.ready() {
		t.Fatal("refresh extended failure deadline or reported readiness")
	}
	if state.fenced(start.Add(29 * time.Second)) {
		t.Fatal("premature fencing")
	}
	s.confirmInstalledRelease(1)
	state = s.releaseState()
	if !state.ready() || state.fenced(time.Now()) || !state.pendingSince.IsZero() {
		t.Fatal("confirmation of the installed release did not restore readiness")
	}
}

func TestGatewayServesInstalledRouteWhileBuildingRelease(t *testing.T) {
	s := &Service{lifecycle: t.Context(), logger: &callLogger{queue: make(chan callRecord, 1)}}
	current := &snapshot{generation: 1, version: 1}
	item := &route{spec: contract.Route{Method: http.MethodGet, Path: "/api/v1/current"}, plan: new(contract.Plan)}
	if err := current.addRoute(item); err != nil {
		t.Fatal(err)
	}
	s.release.Store(&releaseState{snapshot: current, desiredGeneration: 1, desiredVersion: 1})

	building := make(chan struct{})
	resume := make(chan struct{})
	defer close(resume)
	result := make(chan error, 1)
	candidate := &snapshot{generation: 2, version: 2}
	go func() {
		result <- s.applyRelease(releaseRow(2), func() (*snapshot, error) {
			close(building)
			<-resume
			return candidate, nil
		})
	}()
	<-building
	state := s.releaseState()
	if state.snapshot != current || state.desiredGeneration != 2 || state.ready() {
		t.Fatal("pending release did not retain the previous snapshot")
	}
	call := make(chan int, 1)
	go func() {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/current", nil))
		call <- w.Code
	}()
	select {
	case status := <-call:
		if status != http.StatusUnauthorized {
			t.Fatalf("installed route returned %d during candidate build", status)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("public request waited for candidate build")
	}

	// Complete a later build while generation 2 is still pending.
	newer := &snapshot{generation: 3, version: 3}
	if err := s.applyRelease(releaseRow(3), func() (*snapshot, error) { return newer, nil }); err != nil {
		t.Fatal(err)
	}
	// Unblock the stale build without risking a leaked goroutine on an earlier failure.
	resume <- struct{}{}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	state = s.releaseState()
	if state.snapshot != newer || !state.ready() || candidate.acquire() {
		t.Fatal("stale generation was installed or left available")
	}
}

func releaseRow(generation int64) store.ActiveVersionRow {
	return store.ActiveVersionRow{Generation: generation, VersionID: pgtype.Int8{Int64: generation, Valid: true}}
}

func TestSnapshotKeepsInboundPathsInTheirOwnNamespace(t *testing.T) {
	current := &snapshot{}
	api := &route{spec: contract.Route{Method: http.MethodPost, Path: "/api/v1/{team}/delivery"}}
	inbound := &route{
		spec:    contract.Route{Method: http.MethodPost, Path: "/api/webhooks/delivery"},
		inbound: &contract.InboundRevision{},
	}
	if err := current.addRoute(api); err != nil {
		t.Fatal(err)
	}
	if item, _ := current.match(httptest.NewRequest(http.MethodPost, "/api/webhooks/delivery", nil)); item != nil {
		t.Fatal("ordinary route matched unpublished webhook endpoint")
	}
	if err := current.addRoute(inbound); err != nil {
		t.Fatal(err)
	}
	if item, _ := current.match(httptest.NewRequest(http.MethodPost, "/api/%77ebhooks/delivery", nil)); item != inbound {
		t.Fatal("webhook endpoint did not take precedence over ordinary route")
	}
	if item, fields := current.match(httptest.NewRequest(http.MethodPost, "/api/v1/sales/delivery", nil)); item != api || fields["team"] != "sales" {
		t.Fatal("ordinary route did not match with decoded parameters")
	}
}

func TestSnapshotMatchesBusinessVersionsExactly(t *testing.T) {
	current := &snapshot{}
	v1 := &route{spec: contract.Route{Method: http.MethodGet, Path: "/api/v1/inventory/{id}"}}
	v2 := &route{spec: contract.Route{Method: http.MethodGet, Path: "/api/v2/inventory/{id}"}}
	for _, item := range []*route{v1, v2} {
		if err := current.addRoute(item); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		path string
		want *route
	}{
		{"/api/v1/inventory/123", v1},
		{"/api/v2/inventory/123", v2},
		{"/api/v1/inventory/api", v1},
		{"/api/inventory/123", nil},
		{"/api/v3/inventory/123", nil},
		{"/api/v01/inventory/123", nil},
		{"/api/%761/inventory/123", nil},
		{"/api/v1/inventory/v2", nil},
	} {
		item, _ := current.match(httptest.NewRequest(http.MethodGet, tc.path, nil))
		if item != tc.want {
			t.Fatalf("path %q matched unexpected route", tc.path)
		}
	}
}
