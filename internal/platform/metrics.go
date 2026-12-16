package platform

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"sync"
	"time"
)

// WriteHealthMetrics exposes bounded operational metadata on the internal listener.
// A dependency failure remains a successful scrape, so alerts retain its cause.
func (r *Resources) WriteHealthMetrics(w io.Writer, service string, ready bool) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	database, redis := false, false
	var probes sync.WaitGroup
	if r != nil {
		if r.DB != nil {
			probes.Go(func() { database = r.DB.Ping(ctx) == nil })
		}
		if r.Redis != nil {
			probes.Go(func() { redis = r.Redis.Ping(ctx).Err() == nil })
		}
	}
	probes.Wait()
	flag := func(value bool) int {
		if value {
			return 1
		}
		return 0
	}
	fmt.Fprintln(w, "# TYPE sonaops_dependency_up gauge")
	fmt.Fprintf(w, "sonaops_dependency_up{service=%q,dependency=\"postgres\"} %d\n", service, flag(database))
	fmt.Fprintf(w, "sonaops_dependency_up{service=%q,dependency=\"redis\"} %d\n", service, flag(redis))
	fmt.Fprintln(w, "# TYPE sonaops_service_ready gauge")
	fmt.Fprintf(w, "sonaops_service_ready{service=%q} %d\n", service, flag(ready && database && redis))
	var memory runtime.MemStats
	runtime.ReadMemStats(&memory)
	fmt.Fprintln(w, "# TYPE sonaops_process_heap_bytes gauge")
	fmt.Fprintf(w, "sonaops_process_heap_bytes{service=%q} %d\n", service, memory.HeapAlloc)
	fmt.Fprintln(w, "# TYPE sonaops_process_goroutines gauge")
	fmt.Fprintf(w, "sonaops_process_goroutines{service=%q} %d\n", service, runtime.NumGoroutine())
}

func (r *Resources) Metrics(service string, ready func() bool) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		w.Header().Set("Cache-Control", "no-store")
		r.WriteHealthMetrics(w, service, ready())
	}
}
