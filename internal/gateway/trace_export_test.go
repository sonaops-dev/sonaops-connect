package gateway

import (
	"context"
	"testing"
	"time"

	sdk "go.opentelemetry.io/otel/sdk/trace"
)

type slowExporter struct {
	entered chan struct{}
	resume  chan struct{}
}

func (s slowExporter) ExportSpans(ctx context.Context, _ []sdk.ReadOnlySpan) error {
	select {
	case s.entered <- struct{}{}:
	default:
	}
	select {
	case <-s.resume:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s slowExporter) Shutdown(context.Context) error { return nil }

func TestTraceQueueDoesNotBlockBusiness(t *testing.T) {
	stats := &traceStats{}
	sink := slowExporter{make(chan struct{}, 1), make(chan struct{})}
	processor := newTraceBatcher(stats, sink, 256)
	provider := sdk.NewTracerProvider(sdk.WithSpanProcessor(processor))
	tracer := provider.Tracer("test")
	generate := func(count int) {
		for range count {
			_, span := tracer.Start(t.Context(), "test")
			span.End()
		}
	}
	generate(256)
	select {
	case <-sink.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("missing export")
	}
	generate(262)
	close(sink.resume)
	if err := provider.ForceFlush(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := provider.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
	if stats.dropped.Load() != 6 || stats.delivered.Load() != 512 || stats.unconfirmed.Load() != 0 {
		t.Fatal("queue accounting mismatch")
	}
}
