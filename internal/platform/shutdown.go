package platform

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"
)

// handlerDrain serializes admission with WaitGroup.Add. Once stopped, no future
// request can access service resources or race the final handler wait.
type handlerDrain struct {
	mu      sync.Mutex
	stopped bool
	active  sync.WaitGroup
	next    http.Handler
}

func (d *handlerDrain) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	if d.stopped {
		d.mu.Unlock()
		http.Error(w, "Service shutting down", http.StatusServiceUnavailable)
		return
	}
	d.active.Add(1)
	d.mu.Unlock()
	defer d.active.Done()
	d.next.ServeHTTP(w, r)
}
func (d *handlerDrain) stop() { d.mu.Lock(); d.stopped = true; d.mu.Unlock() }
func (d *handlerDrain) wait(ctx context.Context) error {
	done := make(chan struct{})
	go func() { d.active.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// shutdownAndDrain allows accepted streams to finish during grace. Closing
// remaining connections afterward cancels their request contexts, then waits
// for deferred audit records and quota release before service resources close.
func shutdownAndDrain(server *http.Server, handler *handlerDrain, grace, forced time.Duration) error {
	handler.stop()
	graceful, cancel := context.WithTimeout(context.Background(), grace)
	err := server.Shutdown(graceful)
	cancel()
	if err != nil {
		if closeErr := server.Close(); closeErr != nil && !errors.Is(closeErr, http.ErrServerClosed) {
			return closeErr
		}
	}
	completion, stop := context.WithTimeout(context.Background(), forced)
	defer stop()
	return handler.wait(completion)
}
