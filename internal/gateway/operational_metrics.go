package gateway

import (
	"context"
	"fmt"
	"io"
	"time"
)

func (s *Service) writeOperationalMetrics(w io.Writer) {
	s.writeNodeMetrics(w)
	s.tracing.writeMetrics(w)
	ready := s.release.Load() != nil && s.verifier != nil && s.verifier.Ready() && s.instanceReady()
	s.resources.WriteHealthMetrics(w, "gateway", ready)
	if s.resources != nil && s.resources.DB != nil && s.resources.Redis != nil {
		pg := s.resources.DB.Stat()
		cache := s.resources.Redis.PoolStats()
		fmt.Fprintln(w, "# TYPE sonaops_gateway_pool_waits_total counter")
		fmt.Fprintf(w, "sonaops_gateway_pool_waits_total{dependency=%q} %d\n", "postgres", pg.EmptyAcquireCount())
		fmt.Fprintf(w, "sonaops_gateway_pool_waits_total{dependency=%q} %d\n", "redis", cache.WaitCount)
		fmt.Fprintln(w, "# TYPE sonaops_gateway_pool_wait_seconds_total counter")
		fmt.Fprintf(w, "sonaops_gateway_pool_wait_seconds_total{dependency=%q} %.9f\n", "postgres", pg.EmptyAcquireWaitTime().Seconds())
		fmt.Fprintf(w, "sonaops_gateway_pool_wait_seconds_total{dependency=%q} %.9f\n", "redis", time.Duration(cache.WaitDurationNs).Seconds())
	}
	s.releaseMu.Lock()
	desired := s.status.AttemptedGeneration
	pending := s.pendingSince
	s.releaseMu.Unlock()
	pendingSeconds := 0.0
	if !pending.IsZero() {
		pendingSeconds = max(0, time.Since(pending).Seconds())
	}
	fmt.Fprintf(w, "# TYPE sonaops_gateway_desired_generation gauge\nsonaops_gateway_desired_generation %d\n", desired)
	fmt.Fprintf(w, "# TYPE sonaops_gateway_release_pending_seconds gauge\nsonaops_gateway_release_pending_seconds %.3f\n", pendingSeconds)
	var certificates, expired int64
	var earliest *time.Time
	available := 0
	if s.resources != nil && s.resources.DB != nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		err := s.resources.DB.QueryRow(ctx, "SELECT active_certificates, expired_certificates, earliest_expiry FROM gateway.certificate_health").Scan(&certificates, &expired, &earliest)
		cancel()
		if err == nil {
			available = 1
		}
	}
	fmt.Fprintf(w, "# TYPE sonaops_gateway_certificate_health_available gauge\nsonaops_gateway_certificate_health_available %d\n", available)
	fmt.Fprintf(w, "# TYPE sonaops_gateway_certificates_active gauge\nsonaops_gateway_certificates_active %d\n", certificates)
	fmt.Fprintf(w, "# TYPE sonaops_gateway_certificates_expired gauge\nsonaops_gateway_certificates_expired %d\n", expired)
	if earliest != nil {
		fmt.Fprintf(w, "# TYPE sonaops_gateway_certificate_earliest_expiry_timestamp_seconds gauge\nsonaops_gateway_certificate_earliest_expiry_timestamp_seconds %d\n", earliest.Unix())
	}
}

// Topology labels would expose private addresses and create unbounded series.
func (s *Service) writeNodeMetrics(w io.Writer) {
	var primary, backup, unavailable, failedOver, exhausted int
	now := time.Now()
	if release := s.release.Load(); release != nil {
		for _, u := range release.upstreams {
			p := u.pool
			p.mu.Lock()
			havePrimary, haveBackup := false, false
			for _, node := range p.nodes {
				switch {
				case node.down || !node.breaker.available(now):
					unavailable++
				case node.backup:
					backup++
					haveBackup = true
				default:
					primary++
					havePrimary = true
				}
			}
			p.mu.Unlock()
			if !havePrimary {
				if haveBackup {
					failedOver++
				} else {
					exhausted++
				}
			}
		}
	}
	fmt.Fprintln(w, "# TYPE sonaops_gateway_upstream_nodes gauge")
	fmt.Fprintf(w, "sonaops_gateway_upstream_nodes{state=%q} %d\n", "primary_ready", primary)
	fmt.Fprintf(w, "sonaops_gateway_upstream_nodes{state=%q} %d\n", "backup_ready", backup)
	fmt.Fprintf(w, "sonaops_gateway_upstream_nodes{state=%q} %d\n", "unavailable", unavailable)
	fmt.Fprintf(w, "# TYPE sonaops_gateway_upstreams_on_backup gauge\nsonaops_gateway_upstreams_on_backup %d\n", failedOver)
	fmt.Fprintf(w, "# TYPE sonaops_gateway_upstreams_exhausted gauge\nsonaops_gateway_upstreams_exhausted %d\n", exhausted)
}
