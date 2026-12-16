package contract

import "errors"

// Zero omits a restriction at this layer. Every nonzero bound tightens the
// same named scope, while independent scopes remain separately enforced.
type GovernanceLimits struct {
	ApplicationRatePerMinute int   `json:"application_rate_per_minute,omitempty"`
	APIRatePerMinute         int   `json:"api_rate_per_minute,omitempty"`
	UpstreamRatePerMinute    int   `json:"upstream_rate_per_minute,omitempty"`
	InstanceRatePerMinute    int   `json:"instance_rate_per_minute,omitempty"`
	RatePerMinute            int   `json:"rate_per_minute,omitempty"`
	TimeoutMS                int   `json:"timeout_ms,omitempty"`
	MaxStreamsPerApplication int   `json:"max_streams_per_application,omitempty"`
	MaxStreamsPerAPI         int   `json:"max_streams_per_api,omitempty"`
	MaxStreamsPerUpstream    int   `json:"max_streams_per_upstream,omitempty"`
	MaxStreamsPerInstance    int   `json:"max_streams_per_instance,omitempty"`
	MaxStreamBytes           int64 `json:"max_stream_bytes,omitempty"`
	MaxStreamDurationMS      int   `json:"max_stream_duration_ms,omitempty"`
}
type EffectiveGovernance struct {
	Limits  GovernanceLimits  `json:"limits"`
	Sources map[string]string `json:"sources"`
}

type governanceLimit struct {
	name  string
	value *int
	min   int
	max   int
}

func (g *GovernanceLimits) integerLimits() [11]governanceLimit {
	return [11]governanceLimit{
		{"application_rate_per_minute", &g.ApplicationRatePerMinute, 1, 100000},
		{"api_rate_per_minute", &g.APIRatePerMinute, 1, 100000},
		{"upstream_rate_per_minute", &g.UpstreamRatePerMinute, 1, 100000},
		{"instance_rate_per_minute", &g.InstanceRatePerMinute, 1, 100000},
		{"rate_per_minute", &g.RatePerMinute, 1, 100000},
		{"timeout_ms", &g.TimeoutMS, 100, 10000},
		{"max_streams_per_application", &g.MaxStreamsPerApplication, 1, 100000},
		{"max_streams_per_api", &g.MaxStreamsPerAPI, 1, 100000},
		{"max_streams_per_upstream", &g.MaxStreamsPerUpstream, 1, 100000},
		{"max_streams_per_instance", &g.MaxStreamsPerInstance, 1, 100000},
		{"max_stream_duration_ms", &g.MaxStreamDurationMS, 1, 3600000},
	}
}

const streamByteLimit = "max_stream_bytes"

func (g *GovernanceLimits) Validate() error {
	if g == nil {
		return nil
	}
	for _, limit := range g.integerLimits() {
		v := *limit.value
		if v != 0 && (v < limit.min || v > limit.max) {
			return errors.New("governance " + limit.name + " out of bounds")
		}
	}
	if g.MaxStreamBytes < 0 || g.MaxStreamBytes > 1<<30 {
		return errors.New("governance " + streamByteLimit + " out of bounds")
	}
	return nil
}

func tighterLimit[T int | int64](current, previous T) bool {
	return current > 0 && (previous == 0 || current < previous)
}

// TighterThan reports whether any scope gained a new or smaller limit.
func (g GovernanceLimits) TighterThan(previous GovernanceLimits) bool {
	oldLimits := previous.integerLimits()
	for i, limit := range g.integerLimits() {
		if tighterLimit(*limit.value, *oldLimits[i].value) {
			return true
		}
	}
	return tighterLimit(g.MaxStreamBytes, previous.MaxStreamBytes)
}

func ResolveGovernance(platform RuntimePolicy, upstream Upstream, api Route, application *GovernanceLimits) (EffectiveGovernance, error) {
	out := EffectiveGovernance{
		Limits: GovernanceLimits{
			ApplicationRatePerMinute: 60000,
			APIRatePerMinute:         60000,
			UpstreamRatePerMinute:    60000,
			InstanceRatePerMinute:    60000,
			RatePerMinute:            60000,
			TimeoutMS:                10000,
			MaxStreamsPerApplication: platform.MaxStreamsPerApplication,
			MaxStreamsPerAPI:         platform.MaxStreamsPerAPI,
			MaxStreamsPerUpstream:    platform.MaxStreamsPerUpstream,
			MaxStreamsPerInstance:    platform.MaxStreamsPerInstance,
			MaxStreamBytes:           1 << 30,
			MaxStreamDurationMS:      3600000,
		},
		Sources: map[string]string{streamByteLimit: "platform"},
	}
	values := out.Limits.integerLimits()
	for _, limit := range values {
		out.Sources[limit.name] = "platform"
	}
	apply := func(name string, g *GovernanceLimits) error {
		if err := g.Validate(); err != nil {
			return err
		}
		if g == nil {
			return nil
		}
		for i, limit := range g.integerLimits() {
			if tighterLimit(*limit.value, *values[i].value) {
				*values[i].value = *limit.value
				out.Sources[limit.name] = name
			}
		}
		if tighterLimit(g.MaxStreamBytes, out.Limits.MaxStreamBytes) {
			out.Limits.MaxStreamBytes = g.MaxStreamBytes
			out.Sources[streamByteLimit] = name
		}
		return nil
	}
	rate, rateSource := api.RatePerMinute, "api"
	if rate == 0 {
		rate = platform.DefaultRatePerMinute
		rateSource = "platform"
	}
	timeout, timeoutSource := api.TimeoutMS, "api"
	if timeout == 0 {
		timeout = upstream.TimeoutMS
		timeoutSource = "upstream"
	}
	if timeout == 0 {
		timeout = platform.DefaultTimeoutMS
		timeoutSource = "platform"
	}
	if err := apply(rateSource, &GovernanceLimits{RatePerMinute: rate}); err != nil {
		return out, err
	}
	if err := apply(timeoutSource, &GovernanceLimits{TimeoutMS: timeout}); err != nil {
		return out, err
	}
	if upstream.TimeoutMS > 0 {
		if err := apply("upstream", &GovernanceLimits{TimeoutMS: upstream.TimeoutMS}); err != nil {
			return out, err
		}
	}
	for _, layer := range []struct {
		name   string
		limits *GovernanceLimits
	}{{"upstream", upstream.Governance}, {"api", api.Governance}, {"application", application}} {
		if err := apply(layer.name, layer.limits); err != nil {
			return out, err
		}
	}
	if api.StreamPolicy != nil {
		if err := apply("api", &GovernanceLimits{MaxStreamBytes: api.StreamPolicy.MaxBytes, MaxStreamDurationMS: api.StreamPolicy.MaxDurationMS}); err != nil {
			return out, err
		}
	}
	if p := api.WebSocketPolicy; p != nil {
		if err := apply("api", &GovernanceLimits{MaxStreamBytes: p.MaxBytes, MaxStreamDurationMS: p.MaxDurationMS}); err != nil {
			return out, err
		}
	}
	return out, nil
}
