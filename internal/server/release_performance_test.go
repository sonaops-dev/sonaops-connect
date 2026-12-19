package server

import (
	"context"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"testing"
)

func verifyReleasePerformance(t *testing.T, ctx context.Context, s *service, fixture *pgxpool.Pool, first, second, next int64) {
	t.Helper()
	api, app, hidden := platform.UUID(), platform.UUID(), platform.UUID()
	_, err := fixture.Exec(ctx, `
 INSERT INTO audit.calls(trace_id,span_id,timing,occurred_at,version_id,request_id,app_id,api_id,method,status,code,response_format,latency_ms,event_count,first_event_ms,outcome,upstream_observation,termination_reason,write_outcome_unknown)
 SELECT md5(gen_random_uuid()::text),left(md5(gen_random_uuid()::text),16),$1,v.created_at+offset_us*interval '1 microsecond',release,gen_random_uuid()::text,application,$2,'GET',200,'OK',fmt,100,1,7,terminal,'ignored',reason,false
 FROM gateway.versions v CROSS JOIN (VALUES
 (-1,$3::bigint,$4::text,'json','success','completed'),
 (0,$5::bigint,$4,'sse','upstream_failure','upstream_timeout'),
 (0,$5,$6::text,'json','success','completed'),
 (0,$3,$4,'sse','success','stream_closed'),
 (0,NULL,$4,'json','success','completed'),
 (0,$3,$6,'json','success','completed'),
 (0,$3,'','json','success','completed'),
 (-1,$5,$4,'json','success','completed')
 ) c(offset_us,release,application,fmt,terminal,reason) WHERE v.id=$5`, fixtureTiming, api, first, app, second, hidden)
	if err != nil {
		t.Fatal(err)
	}
	q := performanceQuery{Version: second}
	out, err := s.readPerformance(ctx, q)
	if err != nil || out.SampleStatus != "small" || out.AfterExcluded != (sampleExclusions{1, 1, 2}) || out.BeforeExcluded.OtherVersion != 1 || out.Previous != first || !out.Confirmed || !out.Shortened || out.To.Sub(out.Published) != out.Published.Sub(out.From) || out.Summary.Before.Total != 1 || out.Summary.After.Total != 2 || len(out.Applications) != 2 || len(out.APIs) != 1 {
		t.Fatalf("unexpected windows or totals: %+v %v", out, err)
	}
	operator := platform.UUID()
	limited := context.WithValue(ctx, identityKey{}, identity{ID: operator, Role: "management"})
	limited = context.WithValue(limited, managementIdentityKey{}, contract.ManagementAccess{CredentialID: platform.UUID(), Scopes: performanceScopes})
	for _, scope := range performanceScopes {
		kind, id := "api", api
		if scope == "applications:read" {
			kind, id = "application", app
		}
		if _, err := fixture.Exec(ctx, `INSERT INTO management.resource_permissions(actor_type,actor_key,scope,resource_kind,resource_id,granted_by) VALUES('management_client',$1,$2,$3,$4,$5)`, operator, scope, kind, id, actor(ctx).ID); err != nil {
			t.Fatal(err)
		}
	}
	out, err = s.readPerformance(limited, q)
	after := out.Summary.After
	if err != nil || out.AfterExcluded != (sampleExclusions{0, 1, 1}) || len(out.Applications) != 1 || out.Applications[0].ID != app || after.Total != 1 || after.Success != 0 || after.Errors != 1 || after.Timeouts != 1 || after.HTTP.P95 != nil || after.Stream.P95 == nil || *after.Stream.P95 != 7 {
		t.Fatalf("incorrect scope, terminal or latency: %+v %v", out, err)
	}
	q.App = hidden
	if out, err = s.readPerformance(limited, q); err != nil || out.AfterExcluded != (sampleExclusions{}) || out.Summary.After.Total != 0 || len(out.APIs) != 0 {
		t.Fatalf("filtered hidden app: %+v %v", out, err)
	}
	if out, err = s.readPerformance(ctx, performanceQuery{Version: next}); err != nil || out.Confirmed {
		t.Fatalf("unconfirmed release: %+v %v", out, err)
	}
}
