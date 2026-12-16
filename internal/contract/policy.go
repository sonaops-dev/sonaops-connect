package contract

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/mail"
	"strings"
)

const MaxApplicationTokenSeconds = 900

type RuntimePolicy struct {
	MaxStreamsPerApplication int    `json:"max_streams_per_application"`
	MaxStreamsPerAPI         int    `json:"max_streams_per_api"`
	MaxStreamsPerUpstream    int    `json:"max_streams_per_upstream"`
	MaxStreamsPerInstance    int    `json:"max_streams_per_instance"`
	Title                    string `json:"title"`
	SupportEmail             string `json:"support_email"`
	SessionMinutes           int    `json:"session_minutes"`
	TokenSeconds             int    `json:"token_seconds"`
	DefaultTimeoutMS         int    `json:"default_timeout_ms"`
	DefaultRatePerMinute     int    `json:"default_rate_per_minute"`
	DefaultBreakerFailures   int    `json:"default_breaker_failures"`
	DefaultBreakerCooldownMS int    `json:"default_breaker_cooldown_ms"`
	CallRetentionDays        int    `json:"call_retention_days"`
	AuditRetentionDays       int    `json:"audit_retention_days"`
}

func DefaultRuntimePolicy() RuntimePolicy {
	return RuntimePolicy{
		MaxStreamsPerApplication: 100, MaxStreamsPerAPI: 500, MaxStreamsPerUpstream: 500, MaxStreamsPerInstance: 1000,
		Title: "Sonaops Connect", SessionMinutes: 480, TokenSeconds: 300,
		DefaultTimeoutMS: 10000, DefaultRatePerMinute: 60,
		DefaultBreakerFailures: 5, DefaultBreakerCooldownMS: 30000,
		CallRetentionDays: 30, AuditRetentionDays: 90,
	}
}

func (p RuntimePolicy) Validate() error {
	for _, n := range []int{p.MaxStreamsPerApplication, p.MaxStreamsPerAPI, p.MaxStreamsPerUpstream, p.MaxStreamsPerInstance} {
		if !within(n, 1, 100000) {
			return errors.New("stream concurrency limit out of range")
		}
	}
	if strings.TrimSpace(p.Title) == "" || len(p.Title) > 120 {
		return errors.New("platform name must be between 1 and 120 bytes")
	}
	if p.SupportEmail != "" {
		address, err := mail.ParseAddress(p.SupportEmail)
		if err != nil || address.Address != p.SupportEmail || len(p.SupportEmail) > 254 {
			return errors.New("invalid support email")
		}
	}
	if !within(p.SessionMinutes, 15, 1440) || !within(p.TokenSeconds, 60, MaxApplicationTokenSeconds) {
		return errors.New("session or application token lifetime is out of range")
	}
	if !within(p.DefaultTimeoutMS, 100, 10000) || !within(p.DefaultRatePerMinute, 1, 60000) ||
		!within(p.DefaultBreakerFailures, 1, 100) || !within(p.DefaultBreakerCooldownMS, 1000, 300000) {
		return errors.New("request timeout, rate or circuit breaker defaults are out of range")
	}
	if !within(p.CallRetentionDays, 1, 365) || !within(p.AuditRetentionDays, 1, 365) {
		return errors.New("log retention must be between 1 and 365 days")
	}
	return nil
}

func within(value, low, high int) bool {
	return value >= low && value <= high
}

// DecodeRuntimePolicy validates the narrow projection read by the identity service.
func DecodeRuntimePolicy(raw []byte, hash string) (RuntimePolicy, error) {
	tree, err := parseSnapshotJSON(raw)
	if err != nil {
		return RuntimePolicy{}, err
	}
	object, ok := tree.(map[string]any)
	if !ok || len(object) != 14 {
		return RuntimePolicy{}, errors.New("invalid runtime policy fields")
	}
	canonical, err := json.Marshal(object)
	if err != nil || hashSnapshotPayload(canonical) != hash {
		return RuntimePolicy{}, errors.New("runtime policy digest mismatch")
	}
	var policy RuntimePolicy
	decoder := json.NewDecoder(bytes.NewReader(canonical))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&policy); err != nil {
		return RuntimePolicy{}, err
	}
	return policy, policy.Validate()
}
