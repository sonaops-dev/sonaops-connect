package server

import (
	"testing"

	"github.com/sonaops/sonaops-connect/internal/contract"
)

func TestAPILimits(t *testing.T) {
	policy := contract.DefaultRuntimePolicy()
	policy.DefaultTimeoutMS = 5000
	policy.DefaultRatePerMinute = 120
	limits := &contract.GovernanceLimits{TimeoutMS: 3000}
	in := apiLimitInput{Governance: &contract.GovernanceLimits{APIRatePerMinute: 600}}
	result, err := in.resolve(policy, limits)
	if err != nil || result.DefaultTimeoutMS != 5000 || result.Effective.Limits.TimeoutMS != 3000 || result.Effective.Sources["timeout_ms"] != "upstream" || result.Effective.Limits.APIRatePerMinute != 600 || result.Effective.Limits.RatePerMinute != 120 {
		t.Fatalf("unexpected preview %+v %v", result, err)
	}
	in.RatePerMinute = 240
	in.Governance.RatePerMinute = 180
	in.TimeoutMS = 1000
	result, err = in.resolve(policy, limits)
	if err != nil || result.Effective.Limits.RatePerMinute != 180 || result.Effective.Limits.TimeoutMS != 1000 {
		t.Fatalf("unexpected overrides %+v %v", result, err)
	}
	in.TimeoutMS = 10
	if _, err = in.resolve(policy, limits); err == nil {
		t.Fatal("accepted invalid timeout")
	}
}
