package gateway

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdk "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

// Collector errors can include URLs, headers or response bodies. Keep them
// out of the SDK's global error handler.
type safeExporter struct{ sdk.SpanExporter }

func (e safeExporter) ExportSpans(ctx context.Context, spans []sdk.ReadOnlySpan) error {
	if err := e.SpanExporter.ExportSpans(ctx, spans); err != nil {
		return errors.New("gateway trace export failed")
	}
	return nil
}

type tracing struct {
	provider *sdk.TracerProvider
	tracer   trace.Tracer
	client   *http.Client
}

func newTracing(ctx context.Context, endpoint string) (*tracing, error) {
	t := &tracing{}
	opts := []sdk.TracerProviderOption{sdk.WithResource(resource.NewSchemaless(attribute.String("service.name", "sonaops-gateway")))}
	if endpoint == "" {
		opts = append(opts, sdk.WithSampler(sdk.NeverSample()))
	} else {
		u, err := url.Parse(endpoint)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.Path == "" ||
			u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
			return nil, errors.New("GATEWAY_OTLP_TRACES_ENDPOINT requires a complete HTTPS URL without credentials, query or fragment")
		}
		t.client = &http.Client{
			Timeout:       2 * time.Second,
			Transport:     &http.Transport{IdleConnTimeout: 30 * time.Second},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
		exporter, err := otlptracehttp.New(ctx,
			otlptracehttp.WithEndpointURL(endpoint),
			otlptracehttp.WithHTTPClient(t.client),
			otlptracehttp.WithRetry(otlptracehttp.RetryConfig{Enabled: false}),
		)
		if err != nil {
			return nil, errors.New("cannot initialize gateway trace exporter")
		}
		opts = append(opts, sdk.WithSampler(sdk.AlwaysSample()), sdk.WithBatcher(safeExporter{exporter},
			sdk.WithMaxQueueSize(2048), sdk.WithMaxExportBatchSize(256),
			sdk.WithBatchTimeout(time.Second), sdk.WithExportTimeout(2*time.Second),
		))
	}
	t.provider = sdk.NewTracerProvider(opts...)
	t.tracer = t.provider.Tracer("sonaops/gateway")
	return t, nil
}

func (t *tracing) close() {
	if t == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := t.provider.Shutdown(ctx); err != nil {
		slog.Warn("gateway trace flush incomplete")
	}
	if t.client != nil {
		t.client.CloseIdleConnections()
	}
}

// Gateway is the public trust boundary. Always restart, including for requests
// received through Edge. Never pass client sampling, vendor state or baggage.
func (t *tracing) begin(c *callRecord) {
	if t == nil {
		return
	}
	_, span := t.tracer.Start(context.Background(), "gateway.request", trace.WithNewRoot(), trace.WithSpanKind(trace.SpanKindServer), trace.WithTimestamp(c.clock.start))
	c.clock.span = span
	c.traceID = span.SpanContext().TraceID().String()
	c.spanID = span.SpanContext().SpanID().String()
}

func (c *callRecord) endTrace() {
	span := c.clock.span
	if span == nil {
		return
	}
	defer span.End()
	if !span.IsRecording() {
		return
	}
	span.SetAttributes(
		attribute.String("sonaops.request_id", c.requestID),
		attribute.String("sonaops.api_id", c.apiID),
		attribute.String("sonaops.outcome", c.execution.outcome),
		attribute.String("sonaops.termination_reason", string(c.execution.reason)),
		attribute.String("sonaops.format", c.responseFormat),
		attribute.Int("http.response.status_code", c.status),
	)
	if c.version != nil {
		span.SetAttributes(attribute.Int64("sonaops.version_id", *c.version))
	}
	if c.status >= 500 || c.execution.outcome == "upstream_failure" || c.execution.outcome == "internal_failure" || c.execution.outcome == "dependency_failure" {
		span.SetStatus(codes.Error, string(c.execution.reason))
	}
	// Bounded even for long-lived streams with millions of projected events.
	timing := c.timing
	for _, stage := range []struct {
		name string
		us   *int64
	}{
		{"authentication", timing.Authentication},
		{"authorization", timing.Authorization},
		{"admission", timing.Admission},
		{"request_mapping", timing.RequestMapping},
		{"response_mapping", timing.ResponseMapping},
		{"downstream_write", timing.DownstreamWrite},
	} {
		if stage.us != nil {
			span.SetAttributes(attribute.Int64("sonaops."+stage.name+"_us", *stage.us))
		}
	}
}

func (t *timeline) startAttempt(req *http.Request) (*http.Request, trace.Span) {
	ctx, parent := req.Context(), t.span
	ctx = trace.ContextWithSpan(ctx, parent)
	ctx, child := parent.TracerProvider().Tracer("sonaops/gateway").Start(ctx, "upstream.request", trace.WithSpanKind(trace.SpanKindClient), trace.WithAttributes(attribute.Int("sonaops.attempt", len(t.attempts)+1)))
	out := req.Clone(ctx)
	out.Header.Del("Baggage")
	out.Header.Del("Tracestate")
	propagation.TraceContext{}.Inject(ctx, propagation.HeaderCarrier(out.Header))
	return out, child
}
