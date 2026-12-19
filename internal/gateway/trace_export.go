package gateway

import (
	"context"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"

	sdk "go.opentelemetry.io/otel/sdk/trace"
)

type traceStats struct {
	ratio                           float64
	sampled, unsampled              atomic.Uint64
	delivered, unconfirmed, dropped atomic.Uint64
	batchesOK, batchesFailed        atomic.Uint64
}

// The SDK batch processor does not expose a stable per-provider overflow
// counter. Keep a single bounded, non-blocking queue and one exporter worker.
type traceBatcher struct {
	stats    *traceStats
	exporter sdk.SpanExporter
	mu       sync.RWMutex
	closed   bool
	queue    chan batchItem
	done     chan struct{}
	cancel   context.CancelFunc
}

type batchItem struct {
	span  sdk.ReadOnlySpan
	flush chan struct{}
}

func newTraceBatcher(stats *traceStats, exporter sdk.SpanExporter, size int) *traceBatcher {
	ctx, cancel := context.WithCancel(context.Background())
	b := &traceBatcher{stats: stats, exporter: exporter, queue: make(chan batchItem, size), done: make(chan struct{}), cancel: cancel}
	go b.run(ctx)
	return b
}

func (b *traceBatcher) OnStart(context.Context, sdk.ReadWriteSpan) {}
func (b *traceBatcher) OnEnd(span sdk.ReadOnlySpan) {
	if !span.SpanContext().IsSampled() {
		return
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	if !b.closed {
		select {
		case b.queue <- batchItem{span: span}:
			return
		default:
		}
	}
	b.stats.dropped.Add(1)
}

func (b *traceBatcher) ForceFlush(ctx context.Context) error {
	b.mu.RLock()
	if b.closed {
		b.mu.RUnlock()
		return nil
	}
	ack := make(chan struct{})
	select {
	case b.queue <- batchItem{flush: ack}:
		b.mu.RUnlock()
	case <-ctx.Done():
		b.mu.RUnlock()
		return ctx.Err()
	}
	select {
	case <-ack:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (b *traceBatcher) Shutdown(ctx context.Context) error {
	b.mu.Lock()
	if !b.closed {
		b.closed = true
		close(b.queue)
	}
	b.mu.Unlock()
	defer b.cancel()
	select {
	case <-b.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (b *traceBatcher) run(ctx context.Context) {
	defer close(b.done)
	defer func() {
		end, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = b.exporter.Shutdown(end)
	}()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	spans := make([]sdk.ReadOnlySpan, 0, 256)
	flush := func() {
		if len(spans) == 0 {
			return
		}
		n := uint64(len(spans))
		if ctx.Err() != nil {
			b.stats.dropped.Add(n)
		} else {
			bounded, cancel := context.WithTimeout(ctx, 2*time.Second)
			err := b.exporter.ExportSpans(bounded, spans)
			cancel()
			// A partial OTLP acknowledgement is not proof of loss for every span.
			// Never propagate collector errors or response bodies.
			if err != nil {
				b.stats.unconfirmed.Add(n)
				b.stats.batchesFailed.Add(1)
			} else {
				b.stats.delivered.Add(n)
				b.stats.batchesOK.Add(1)
			}
		}
		clear(spans)
		spans = spans[:0]
	}
	for {
		select {
		case item, open := <-b.queue:
			if !open {
				flush()
				return
			}
			if item.flush != nil {
				flush()
				close(item.flush)
				continue
			}
			spans = append(spans, item.span)
			if len(spans) == cap(spans) {
				flush()
			}
		case <-tick.C:
			flush()
		}
	}
}

func (t *tracing) writeMetrics(w io.Writer) {
	if t == nil {
		return
	}
	s := &t.stats
	fmt.Fprintf(w, "# TYPE sonaops_gateway_trace_sample_ratio gauge\nsonaops_gateway_trace_sample_ratio %g\n", s.ratio)
	fmt.Fprintln(w, "# TYPE sonaops_gateway_trace_requests_total counter")
	fmt.Fprintf(w, "sonaops_gateway_trace_requests_total{sampled=\"true\"} %d\nsonaops_gateway_trace_requests_total{sampled=\"false\"} %d\n", s.sampled.Load(), s.unsampled.Load())
	fmt.Fprintln(w, "# TYPE sonaops_gateway_trace_spans_total counter")
	fmt.Fprintf(w, "sonaops_gateway_trace_spans_total{result=\"delivered\"} %d\nsonaops_gateway_trace_spans_total{result=\"unconfirmed\"} %d\nsonaops_gateway_trace_spans_total{result=\"dropped\"} %d\n", s.delivered.Load(), s.unconfirmed.Load(), s.dropped.Load())
	fmt.Fprintln(w, "# TYPE sonaops_gateway_trace_batches_total counter")
	fmt.Fprintf(w, "sonaops_gateway_trace_batches_total{result=\"success\"} %d\nsonaops_gateway_trace_batches_total{result=\"failure\"} %d\n", s.batchesOK.Load(), s.batchesFailed.Load())
}
