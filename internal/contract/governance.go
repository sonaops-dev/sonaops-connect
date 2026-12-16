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

func (g *GovernanceLimits) Validate() error {
	if g == nil {
		return nil
	}
	for _, v := range []int{g.ApplicationRatePerMinute, g.APIRatePerMinute, g.UpstreamRatePerMinute, g.InstanceRatePerMinute, g.RatePerMinute, g.MaxStreamsPerApplication, g.MaxStreamsPerAPI, g.MaxStreamsPerUpstream, g.MaxStreamsPerInstance} {
		if v < 0 || v > 100000 {
			return errors.New("governance rate or concurrency out of bounds")
		}
	}
	if g.TimeoutMS < 0 || (g.TimeoutMS > 0 && g.TimeoutMS < 100) || g.TimeoutMS > 10000 || g.MaxStreamBytes < 0 || g.MaxStreamBytes > 1<<30 || g.MaxStreamDurationMS < 0 || g.MaxStreamDurationMS > 3600000 {
		return errors.New("governance timeout or stream budget out of bounds")
	}
	return nil
}
func ResolveGovernance(platform RuntimePolicy, upstream Upstream, api Route, application *GovernanceLimits) (EffectiveGovernance, error) {
	out := EffectiveGovernance{Limits: GovernanceLimits{ApplicationRatePerMinute: 60000, APIRatePerMinute: 60000, UpstreamRatePerMinute: 60000, InstanceRatePerMinute: 60000, RatePerMinute: 60000, TimeoutMS: 10000, MaxStreamsPerApplication: platform.MaxStreamsPerApplication, MaxStreamsPerAPI: platform.MaxStreamsPerAPI, MaxStreamsPerUpstream: platform.MaxStreamsPerUpstream, MaxStreamsPerInstance: platform.MaxStreamsPerInstance, MaxStreamBytes: 1 << 30, MaxStreamDurationMS: 3600000}, Sources: map[string]string{}}
	values := map[string]*int{"application_rate_per_minute": &out.Limits.ApplicationRatePerMinute, "api_rate_per_minute": &out.Limits.APIRatePerMinute, "upstream_rate_per_minute": &out.Limits.UpstreamRatePerMinute, "instance_rate_per_minute": &out.Limits.InstanceRatePerMinute, "rate_per_minute": &out.Limits.RatePerMinute, "timeout_ms": &out.Limits.TimeoutMS, "max_streams_per_application": &out.Limits.MaxStreamsPerApplication, "max_streams_per_api": &out.Limits.MaxStreamsPerAPI, "max_streams_per_upstream": &out.Limits.MaxStreamsPerUpstream, "max_streams_per_instance": &out.Limits.MaxStreamsPerInstance, "max_stream_duration_ms": &out.Limits.MaxStreamDurationMS}
	for k := range values {
		out.Sources[k] = "platform"
	}
	out.Sources["max_stream_bytes"] = "platform"
	apply := func(name string, g *GovernanceLimits) error {
		if err := g.Validate(); err != nil {
			return err
		}
		if g == nil {
			return nil
		}
		limits := map[string]int{"application_rate_per_minute": g.ApplicationRatePerMinute, "api_rate_per_minute": g.APIRatePerMinute, "upstream_rate_per_minute": g.UpstreamRatePerMinute, "instance_rate_per_minute": g.InstanceRatePerMinute, "rate_per_minute": g.RatePerMinute, "timeout_ms": g.TimeoutMS, "max_streams_per_application": g.MaxStreamsPerApplication, "max_streams_per_api": g.MaxStreamsPerAPI, "max_streams_per_upstream": g.MaxStreamsPerUpstream, "max_streams_per_instance": g.MaxStreamsPerInstance, "max_stream_duration_ms": g.MaxStreamDurationMS}
		for k, v := range limits {
			if v > 0 && v < *values[k] {
				*values[k] = v
				out.Sources[k] = name
			}
		}
		if g.MaxStreamBytes > 0 && g.MaxStreamBytes < out.Limits.MaxStreamBytes {
			out.Limits.MaxStreamBytes = g.MaxStreamBytes
			out.Sources["max_stream_bytes"] = name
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
	return out, nil
}
