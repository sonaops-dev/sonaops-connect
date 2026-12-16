package platform

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/sonaops/sonaops-connect/internal/contract"
	"github.com/sonaops/sonaops-connect/internal/platform/store"
)

type policyRevision struct {
	generation int64
	value      contract.RuntimePolicy
}

type PolicyWatcher struct {
	store   *store.Queries
	current atomic.Pointer[policyRevision]
}

func StartPolicyWatcher(ctx context.Context, resources *Resources) *PolicyWatcher {
	watcher := &PolicyWatcher{store: store.New(resources.DB)}
	watcher.Refresh(ctx)
	go watcher.run(ctx, resources)
	return watcher
}

func (w *PolicyWatcher) Current() (contract.RuntimePolicy, bool) {
	if current := w.current.Load(); current != nil {
		return current.value, true
	}
	return contract.RuntimePolicy{}, false
}

func ReadOperatingPolicy(ctx context.Context, q *store.Queries) (int64, contract.RuntimePolicy, error) {
	row, err := q.GetActiveOperatingPolicy(ctx)
	if err != nil {
		return 0, contract.RuntimePolicy{}, err
	}
	if row.Generation == 0 && row.SchemaVersion == "" && len(row.Policy) == 0 && row.PolicyHash == "" && row.CompilerDigest == "" {
		return 0, contract.DefaultRuntimePolicy(), nil
	}
	if row.Generation < 1 || row.SchemaVersion != strconv.Itoa(contract.SnapshotSchemaVersion) || row.CompilerDigest != contract.CompilerDigest() {
		return 0, contract.RuntimePolicy{}, errors.New("unsupported runtime policy release")
	}
	policy, err := contract.DecodeRuntimePolicy(row.Policy, row.PolicyHash)
	return row.Generation, policy, err
}

func (w *PolicyWatcher) Refresh(parent context.Context) {
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	generation, policy, err := ReadOperatingPolicy(ctx, w.store)
	if err != nil {
		if parent.Err() == nil {
			slog.Warn("operating policy refresh failed", "error", err)
		}
		return
	}
	for {
		current := w.current.Load()
		if current != nil && current.generation >= generation {
			return
		}
		if w.current.CompareAndSwap(current, &policyRevision{generation: generation, value: policy}) {
			return
		}
	}
}

func (w *PolicyWatcher) run(ctx context.Context, resources *Resources) {
	subscription := resources.Redis.Subscribe(ctx, contract.VersionChannel)
	defer subscription.Close()
	updates := subscription.Channel()
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case _, open := <-updates:
			if !open {
				updates = nil
			}
		}
		w.Refresh(ctx)
	}
}
