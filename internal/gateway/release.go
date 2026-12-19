package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
)

const releaseConvergenceGrace = 30 * time.Second

// releaseState is immutable after publication. A request observes the same
// installed plan and convergence deadline even if its goroutine is preempted
// during a handoff. The release mutex is reserved for writers and reporting.
type releaseState struct {
	snapshot          *snapshot
	pendingSince      time.Time
	desiredGeneration int64
	desiredVersion    int64
	digest            string
	loadError         string
}

func (s *Service) releaseState() releaseState {
	if current := s.release.Load(); current != nil {
		return *current
	}
	return releaseState{}
}

func (state releaseState) generation() int64 {
	if state.snapshot != nil {
		return state.snapshot.generation
	}
	return 0
}

func (state releaseState) ready() bool {
	return state.snapshot != nil && state.loadError == "" && state.generation() == state.desiredGeneration
}

func (state releaseState) fenced(now time.Time) bool {
	return !state.pendingSince.IsZero() && now.Sub(state.pendingSince) >= releaseConvergenceGrace
}

func (state releaseState) status(instanceID string) controlStatus {
	status := controlStatus{
		InstanceID: instanceID, SnapshotDigest: state.digest,
		AttemptedGeneration: state.desiredGeneration, Error: state.loadError,
	}
	if current := state.snapshot; current != nil {
		status.ReleaseID = current.version
		status.Generation = current.generation
		status.SchemaVersion = current.schema
	}
	return status
}

func (s *Service) watchReleases(ctx context.Context) {
	defer close(s.watchDone)
	subscription := s.resources.Redis.Subscribe(ctx, contract.VersionChannel, contract.AuthorizationChannel)
	defer subscription.Close()
	updates := subscription.Channel()
	poll := time.NewTicker(3 * time.Second)
	defer poll.Stop()
	for {
		if err := s.loadRelease(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("gateway release refresh failed", "instance_id", s.instanceID, "error", err.Error())
		}
		s.reportInstance(ctx)
		select {
		case <-ctx.Done():
			return
		case <-poll.C:
		case message, open := <-updates:
			if !open {
				updates = nil
			} else if message.Channel == contract.AuthorizationChannel {
				s.signalStreamChecks()
			}
		}
	}
}

func (s *Service) activeGeneration(parent context.Context) (int64, error) {
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	var generation int64
	err := s.resources.DB.QueryRow(ctx, "SELECT generation FROM gateway.active WHERE singleton").Scan(&generation)
	if err != nil {
		return 0, errors.New("could not read active release generation")
	}
	return generation, nil
}

func (s *Service) loadRelease(parent context.Context) error {
	if current := s.releaseState().snapshot; current != nil {
		generation, err := s.activeGeneration(parent)
		if err != nil {
			s.setLoadError(err.Error())
			return err
		}
		if generation == current.generation {
			s.confirmInstalledRelease(generation)
			return nil
		}
		if generation < current.generation {
			err := errors.New("active release generation moved backwards")
			s.setLoadError(err.Error())
			return err
		}
	}
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	row, err := s.queries.ActiveVersion(ctx)
	cancel()
	if err != nil {
		err := errors.New("could not read active release")
		s.setLoadError(err.Error())
		return err
	}
	return s.applyRelease(row, func() (*snapshot, error) {
		candidate, err := compileSnapshot(row.Generation, row.VersionID.Int64, row.Snapshot, s.egress)
		if err != nil {
			return nil, err
		}
		generation, err := s.activeGeneration(parent)
		if err != nil || generation != row.Generation {
			candidate.retire()
			return nil, err // A newer candidate will be picked up on the next refresh.
		}
		return candidate, nil
	})
}

func (s *Service) beginRelease(row store.ActiveVersionRow) *releaseState {
	s.releaseMu.Lock()
	defer s.releaseMu.Unlock()

	state := s.releaseState()
	if (state.snapshot != nil && state.generation() >= row.Generation) || state.desiredGeneration > row.Generation {
		return nil
	}
	state.desiredGeneration = row.Generation
	state.desiredVersion = row.VersionID.Int64
	if state.pendingSince.IsZero() {
		state.pendingSince = time.Now()
	}
	s.release.Store(&state)
	return &state
}

// A nil candidate with no error means that the target changed during the
// build. The following refresh starts with the original convergence deadline.
func (s *Service) applyRelease(row store.ActiveVersionRow, build func() (*snapshot, error)) error {
	attempt := s.beginRelease(row)
	if attempt == nil {
		return nil
	}
	candidate, err := build()
	if err == nil && candidate == nil {
		return nil
	}
	var digest string
	if err == nil && candidate.version > 0 {
		var document struct {
			PayloadHash string `json:"payload_hash"`
		}
		if json.Unmarshal(row.Snapshot, &document) == nil && document.PayloadHash != "" {
			digest = "sha256:" + document.PayloadHash
		}
	}

	s.releaseMu.Lock()
	defer s.releaseMu.Unlock()
	if s.release.Load() != attempt {
		if candidate != nil {
			candidate.retire()
		}
		return nil
	}
	if err != nil {
		s.metrics.releaseFailures.Add(1)
		failed := *attempt
		failed.loadError = err.Error()
		s.release.Store(&failed)
		return fmt.Errorf("load release %d: %w", row.VersionID.Int64, err)
	}

	current := attempt.snapshot
	candidate.inheritCircuits(current)
	s.startHealthChecks(candidate)
	s.release.Store(&releaseState{
		snapshot: candidate, desiredGeneration: candidate.generation, desiredVersion: candidate.version, digest: digest,
	})
	if current != nil {
		current.retire()
		s.retired = append(s.retired, current)
	}
	slog.Info("gateway loaded release", "instance_id", s.instanceID,
		"release_id", candidate.version, "generation", candidate.generation, "schema_version", candidate.schema)
	return nil
}

func (s *Service) setLoadError(message string) {
	s.releaseMu.Lock()
	defer s.releaseMu.Unlock()

	state := s.releaseState()
	if state.loadError == message && !state.pendingSince.IsZero() {
		return
	}
	state.loadError = message
	if state.pendingSince.IsZero() {
		state.pendingSince = time.Now()
	}
	s.release.Store(&state)
}

func (s *Service) confirmInstalledRelease(generation int64) {
	s.releaseMu.Lock()
	defer s.releaseMu.Unlock()

	state := s.releaseState()
	if state.snapshot == nil || state.snapshot.generation != generation || state.ready() {
		return
	}
	state.desiredGeneration = generation
	state.desiredVersion = state.snapshot.version
	state.pendingSince = time.Time{}
	state.loadError = ""
	s.release.Store(&state)
}

func (s *Service) reportInstance(parent context.Context) {
	s.releaseMu.Lock()
	state := s.releaseState()
	retired := s.drainingSnapshots()
	s.releaseMu.Unlock()
	status := state.status(s.instanceID)
	id, ok := platform.ParseUUID(s.instanceID)
	if !ok {
		return
	}
	details := []rune(status.Error)
	ctx, cancel := context.WithTimeout(parent, time.Second)
	defer cancel()
	err := s.queries.ReportGatewayInstance(ctx, store.ReportGatewayInstanceParams{
		InstanceID: id, InstanceName: s.instanceName, DesiredGeneration: status.AttemptedGeneration, LoadedGeneration: status.Generation,
		LoadedVersionID:    pgtype.Int8{Int64: status.ReleaseID, Valid: status.ReleaseID > 0},
		AttemptedVersionID: pgtype.Int8{Int64: state.desiredVersion, Valid: state.desiredVersion > 0},
		SnapshotDigest:     status.SnapshotDigest, Ready: state.ready(),
		Serving: status.ReleaseID > 0 && !state.fenced(time.Now()), LoadError: string(details[:min(1000, len(details))]),
	})
	if err != nil {
		slog.Warn("gateway instance acknowledgement failed", "instance_id", s.instanceID)
		return
	}
	if state.snapshot != nil {
		s.publishRuntime(parent, s.instanceID, state.snapshot, retired)
	}
}
