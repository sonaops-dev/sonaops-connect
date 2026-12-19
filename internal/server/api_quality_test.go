package server

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestQualityBounds(t *testing.T) {
	target := qualityTarget{Minimum: 50, TargetBPS: 9900}
	for _, tc := range []struct {
		sample qualitySample
		want   string
	}{
		{qualitySample{100, 100, 99, 1}, "met"},
		{qualitySample{100, 100, 98, 1}, "uncertain"},
		{qualitySample{100, 100, 97, 1}, "missed"},
		{qualitySample{100, 100, 40, 60}, "insufficient"},
	} {
		if got := tc.sample.evaluate(target); got != tc.want {
			t.Fatalf("%+v: %s", tc, got)
		}
	}
}

func verifyQuality(t *testing.T, ctx, limited context.Context, s *service, w *pgxpool.Pool, id string) {
	t.Helper()
	var zero int64
	in := qualityTarget{&zero, 9900, 10, 7, 1}
	if _, err := s.updateQuality(limited, id, in); err == nil {
		t.Fatal("unauthorized quality update")
	}
	if _, err := s.readQuality(limited, id); err == nil {
		t.Fatal("unauthorized quality read")
	}
	if view, err := s.readQuality(ctx, id); err != nil || view.Target != nil {
		t.Fatalf("expected unconfigured target %+v %v", view, err)
	}
	first, err := s.updateQuality(ctx, id, in)
	if err != nil || *first.Generation != 1 {
		t.Fatalf("create target: %+v %v", first, err)
	}
	if _, err = s.updateQuality(ctx, id, in); err == nil {
		t.Fatal("duplicate create")
	}
	if next, err := s.updateQuality(ctx, id, first); err != nil || *next.Generation != 2 {
		t.Fatalf("update: %+v %v", next, err)
	}
	if _, err = s.updateQuality(ctx, id, first); err == nil {
		t.Fatal("stale update")
	}
	_, err = w.Exec(ctx, `INSERT INTO audit.calls(trace_id,span_id,request_id,app_id,api_id,method,status,code,latency_ms,event_count,first_event_ms,outcome,upstream_observation,termination_reason,write_outcome_unknown,response_format,timing)
 SELECT md5(gen_random_uuid()::text),left(md5(gen_random_uuid()::text),16),gen_random_uuid()::text,'',$1,'GET',200,'OK',200,n,ms,'success','success','completed',false,fmt,$2
 FROM (VALUES('sse',1,10),('websocket',1,12),('websocket',0,0)) x(fmt,n,ms)`, id, fixtureTiming)
	if err != nil {
		t.Fatal(err)
	}
	out, err := s.readQuality(ctx, id)
	if err != nil || out.Target == nil || *out.Target.Generation != 2 {
		t.Fatalf("unexpected quality report %+v %v", out, err)
	}
	checked := 0
	for _, p := range out.Protocols {
		if p.Protocol == "stream" && p.Trend[6].Good >= 1 {
			checked++
		}
		if p.Protocol == "websocket" && p.Trend[6].Missing >= 1 && p.Trend[6].Total >= 2 {
			checked++
		}
	}
	if checked != 2 {
		t.Fatalf("stream latency: %+v", out)
	}
}
