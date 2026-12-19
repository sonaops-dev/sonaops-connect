package server

import (
	"context"

	"testing"
)

func verifyUpstreamMetadataSave(t *testing.T, ctx context.Context, s *service, id string) {
	t.Helper()
	before, err := s.readUpstream(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	var generation int64
	if err := s.DB.QueryRow(ctx, "SELECT generation FROM gateway.active").Scan(&generation); err != nil {
		t.Fatal(err)
	}
	edit := upstreamInput{
		Generation:         before.DraftGeneration,
		Name:               "Order Service Renamed",
		Description:        "Updated ownership note",
		Scheme:             before.Scheme,
		Nodes:              before.Nodes,
		Balance:            before.Balance,
		HealthIntervalMS:   before.HealthIntervalMS,
		HealthTimeoutMS:    before.HealthTimeoutMS,
		UnhealthyThreshold: before.UnhealthyThreshold,
		HealthyThreshold:   before.HealthyThreshold,
		Authentication:     before.Authentication,
		CallerIdentity:     before.CallerIdentity,
		ClientTLS:          before.ClientTLS,
		Governance:         before.Governance,
		AllowCIDRs:         before.AllowCIDRs,
		HealthPath:         before.HealthPath,
		BreakerFailures:    before.BreakerFailures,
		BreakerCooldownMS:  before.BreakerCooldownMS,
	}
	if _, err := s.saveUpstreamConfiguration(ctx, before.ID, edit); err != nil {
		t.Fatal(err)
	}
	after, err := s.readUpstream(ctx, before.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Name != edit.Name || after.Description != edit.Description ||
		after.DraftGeneration != before.DraftGeneration || after.PendingChanges != before.PendingChanges ||
		after.PublishedConfig == nil || after.PublishedConfig.Revision != before.PublishedConfig.Revision {
		t.Fatalf("metadata save changed staged or applied runtime configuration: %+v", after)
	}
	var afterGeneration int64
	if err := s.DB.QueryRow(ctx, "SELECT generation FROM gateway.active").Scan(&afterGeneration); err != nil || afterGeneration != generation {
		t.Fatalf("metadata save must not submit a deployment: generation=%d before=%d error=%v", afterGeneration, generation, err)
	}
	var count int
	if err := s.DB.QueryRow(ctx, "SELECT count(*) FROM audit.events WHERE action='upstream.metadata_updated' AND subject=$1", id).Scan(&count); err != nil || count != 1 {
		t.Fatalf("metadata save must be audited: count=%d error=%v", count, err)
	}
}

func verifyUpstreamHistoryRestorePreservesMetadata(t *testing.T, ctx context.Context, s *service, id string, recordID int64) {
	t.Helper()
	before, err := s.readUpstream(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	records, err := s.readUpstreamHistory(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	var historicalDigest string
	for _, record := range records {
		if record.ID == recordID {
			historicalDigest, err = configDigest(record.Config)
			if err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	if historicalDigest == "" {
		t.Fatalf("no historical configuration for record %d", recordID)
	}
	if err := s.restoreUpstreamDraft(ctx, id, upstreamRestoreInput{Generation: before.DraftGeneration, RecordID: recordID}); err != nil {
		t.Fatal(err)
	}
	after, err := s.readUpstream(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	digest, err := configDigest(after.Upstream)
	if err != nil {
		t.Fatal(err)
	}
	if digest != historicalDigest || after.Name != before.Name || after.Description != before.Description ||
		after.DraftGeneration != before.DraftGeneration+1 || !after.PendingChanges ||
		after.PublishedConfig == nil || after.PublishedConfig.Revision != before.PublishedConfig.Revision {
		t.Fatalf("history restore must stage the exact historical configuration and preserve metadata: %+v", after)
	}
}
