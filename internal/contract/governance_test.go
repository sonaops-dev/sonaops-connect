package contract

import "testing"

func TestGovernanceScopesAndHardBoundaries(t *testing.T) {
	platform := DefaultRuntimePolicy()
	service := Service{Governance: &GovernanceLimits{MaxStreamsPerAPI: 40, ServiceRatePerMinute: 200, MaxStreamBytes: 10000}}
	api := Route{RatePerMinute: 1000, TimeoutMS: 5000, Governance: &GovernanceLimits{MaxStreamsPerApplication: 50, ServiceRatePerMinute: 1000, MaxStreamsPerAPI: 80}}
	app := &GovernanceLimits{RatePerMinute: 20, APIRatePerMinute: 50, MaxStreamsPerApplication: 500, MaxStreamsPerService: 12}
	got, err := ResolveGovernance(platform, service, api, app)
	if err != nil {
		t.Fatal(err)
	}
	if got.Limits.RatePerMinute != 20 || got.Sources["rate_per_minute"] != "application" {
		t.Fatal(got)
	}
	if got.Limits.MaxStreamsPerApplication != 50 || got.Sources["max_streams_per_application"] != "api" {
		t.Fatal(got)
	}
	if got.Limits.MaxStreamsPerAPI != 40 || got.Sources["max_streams_per_api"] != "service" {
		t.Fatal(got)
	}
	if got.Limits.MaxStreamsPerService != 12 || got.Limits.MaxStreamsPerInstance != platform.MaxStreamsPerInstance {
		t.Fatal(got)
	}
	if got.Limits.ServiceRatePerMinute != 200 || got.Sources["service_rate_per_minute"] != "service" || got.Limits.APIRatePerMinute != 50 {
		t.Fatal(got)
	}
	if got.Limits.MaxStreamBytes != 10000 {
		t.Fatal(got)
	}
	app.TimeoutMS = -1
	if _, err = ResolveGovernance(platform, service, api, app); err == nil {
		t.Fatal("negative bound accepted")
	}
}
func TestRetryRequiresBothSafeOrDurablyIdempotentOperations(t *testing.T) {
	cases := []struct {
		public, service string
		idempotency     bool
		valid           bool
	}{{"safe", "safe", false, true}, {"safe", "write", false, false}, {"idempotent", "idempotent", false, false}, {"idempotent", "idempotent", true, true}, {"write", "idempotent", true, false}}
	for _, tt := range cases {
		p := &CallPolicy{PublicSemantics: tt.public, ServiceSemantics: tt.service, Retry: &RetryPolicy{MaxAttempts: 2, BackoffMS: 10, BudgetMS: 500}}
		if tt.idempotency {
			p.Idempotency = &IdempotencyPolicy{Required: true, RetentionSeconds: 3600, ResultPath: "/api/v1/tasks/{key}"}
		}
		if (p.Validate("GET", "GET", false) == nil) != tt.valid {
			t.Fatalf("unexpected policy result %#v", tt)
		}
		if p.Validate("GET", "GET", true) == nil {
			t.Fatal("stream retry permitted")
		}
	}
}

func TestInheritedPolicyProvenanceRemainsPlatform(t *testing.T) {
	platform := DefaultRuntimePolicy()
	platform.DefaultTimeoutMS = 2000
	policy, err := ResolveGovernance(platform, Service{}, Route{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if policy.Sources["timeout_ms"] != "platform" || policy.Sources["rate_per_minute"] != "platform" {
		t.Fatal(policy)
	}
	policy, err = ResolveGovernance(platform, Service{}, Route{TimeoutMS: 5000, RatePerMinute: 100}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if policy.Limits.TimeoutMS != 5000 || policy.Sources["timeout_ms"] != "api" {
		t.Fatal(policy)
	}
	service := Service{Governance: &GovernanceLimits{TimeoutMS: 3000}}
	policy, err = ResolveGovernance(platform, service, Route{}, nil)
	if err != nil || policy.Limits.TimeoutMS != 2000 || policy.Sources["timeout_ms"] != "platform" {
		t.Fatalf("an service cap must not raise the inherited default: %+v, %v", policy, err)
	}
	policy, err = ResolveGovernance(platform, service, Route{TimeoutMS: 5000}, nil)
	if err != nil || policy.Limits.TimeoutMS != 3000 || policy.Sources["timeout_ms"] != "service" {
		t.Fatalf("an service cap must bound the API override: %+v, %v", policy, err)
	}
}

func TestGovernanceDetectsEffectiveTightening(t *testing.T) {
	platform := DefaultRuntimePolicy()
	resolve := func(g *GovernanceLimits) GovernanceLimits {
		t.Helper()
		policy, err := ResolveGovernance(platform, Service{}, Route{}, g)
		if err != nil {
			t.Fatal(err)
		}
		return policy.Limits
	}
	old := resolve(nil)
	for _, policy := range []*GovernanceLimits{
		{ApplicationRatePerMinute: 10}, {TimeoutMS: 100}, {MaxStreamsPerService: 1}, {MaxStreamBytes: 1024}, {MaxStreamDurationMS: 1000},
	} {
		next := resolve(policy)
		if !next.TighterThan(old) || old.TighterThan(next) || next.TighterThan(next) {
			t.Fatalf("wrong comparison for applied bounds %+v", policy)
		}
	}
}
