package platform

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestShutdownCancelsStreamAfterGraceAndDrainsAuditBeforeResourcesClose(t *testing.T) {
	cancelled := make(chan struct{})
	recorded := make(chan struct{})
	var resourcesClosed atomic.Bool
	handler := &handlerDrain{next: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if resourcesClosed.Load() {
				t.Error("resources closed before audit record")
			}
			close(recorded)
		}()
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "event: ready\ndata: {}\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		close(cancelled)
	})}
	server := httptest.NewUnstartedServer(handler)
	server.Start()
	defer server.Close()
	response, err := server.Client().Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	grace := 30 * time.Millisecond
	started := time.Now()
	if err = shutdownAndDrain(server.Config, handler, grace, time.Second); err != nil {
		t.Fatal(err)
	}
	if time.Since(started) < grace {
		t.Fatal("accepted stream was aborted before grace")
	}
	select {
	case <-cancelled:
	default:
		t.Fatal("stream request context was not cancelled")
	}
	select {
	case <-recorded:
	default:
		t.Fatal("shutdown returned before handler audit record")
	}
	resourcesClosed.Store(true)
}

func TestShutdownBoundsUncooperativeHandlerAndStopsFurtherAdmission(t *testing.T) {
	blocked := make(chan struct{})
	entered := make(chan struct{})
	var calls atomic.Int64
	handler := &handlerDrain{next: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		close(entered)
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		<-blocked
	})}
	server := httptest.NewUnstartedServer(handler)
	server.Start()
	defer server.Close()
	defer close(blocked)
	response, err := server.Client().Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	<-entered
	started := time.Now()
	err = shutdownAndDrain(server.Config, handler, 10*time.Millisecond, 20*time.Millisecond)
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(started) > time.Second {
		t.Fatalf("unbounded handler shutdown %v", err)
	}
	rejected := httptest.NewRecorder()
	handler.ServeHTTP(rejected, httptest.NewRequest("GET", "/", nil))
	if rejected.Code != 503 || calls.Load() != 1 {
		t.Fatal("new request touched service after admission stopped")
	}
}
