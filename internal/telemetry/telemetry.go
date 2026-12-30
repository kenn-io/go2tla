// Package telemetry sends traces and metrics of go2tla's own work to
// an OpenTelemetry collector, and writes pprof profiles of model generation.
// It is off unless the standard OpenTelemetry environment names an OTLP
// endpoint: with OTEL_EXPORTER_OTLP_ENDPOINT unset, or OTEL_SDK_DISABLED set
// to true, every tracer and instrument is a no-op and nothing is exported.
package telemetry

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/metric"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
	tracenoop "go.opentelemetry.io/otel/trace/noop"
)

// scope names the instrumentation in every span and metric.
const scope = "go.kenn.io/go2tla"

// state is what setup built. Its providers are nil when telemetry is off.
var state struct {
	once   sync.Once
	on     bool
	tracer trace.Tracer
	traces *sdktrace.TracerProvider
	meters *sdkmetric.MeterProvider
	run    runInstruments
}

// runInstruments are the gauges one checker run sets.
type runInstruments struct {
	generated, distinct, depth, queue metric.Int64Gauge
	seconds, rate                     metric.Float64Gauge
}

// setup reads the environment once and builds the providers it asks for.
func setup() {
	state.once.Do(func() {
		state.tracer = tracenoop.NewTracerProvider().Tracer(scope)
		meter := metricnoop.NewMeterProvider().Meter(scope)
		defer func() { state.run = instruments(meter) }()
		if os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT") == "" {
			return
		}
		if disabled, _ := strconv.ParseBool(os.Getenv("OTEL_SDK_DISABLED")); disabled {
			return
		}
		// The exporters speak OTLP over HTTP. A request for gRPC is not
		// silently sent somewhere else.
		if p := os.Getenv("OTEL_EXPORTER_OTLP_PROTOCOL"); p != "" && p != "http/protobuf" {
			fmt.Fprintf(os.Stderr, "modelcheck: telemetry is off: OTEL_EXPORTER_OTLP_PROTOCOL=%s, and go2tla exports http/protobuf only; unset it and point OTEL_EXPORTER_OTLP_ENDPOINT at the collector's HTTP port, usually 4318\n", p)
			return
		}
		ctx := context.Background()
		res, err := resource.Merge(
			resource.NewSchemaless(attribute.String("service.name", "go2tla")),
			// OTEL_SERVICE_NAME and OTEL_RESOURCE_ATTRIBUTES win.
			resource.Environment(),
		)
		if err != nil {
			res = resource.Environment()
		}
		spans, err := otlptracehttp.New(ctx)
		if err != nil {
			fmt.Fprintf(os.Stderr, "modelcheck: telemetry is off: %v\n", err)
			return
		}
		points, err := otlpmetrichttp.New(ctx)
		if err != nil {
			fmt.Fprintf(os.Stderr, "modelcheck: telemetry is off: %v\n", err)
			return
		}
		state.traces = sdktrace.NewTracerProvider(sdktrace.WithBatcher(spans), sdktrace.WithResource(res))
		state.meters = sdkmetric.NewMeterProvider(sdkmetric.WithReader(sdkmetric.NewPeriodicReader(points)), sdkmetric.WithResource(res))
		state.tracer = state.traces.Tracer(scope)
		meter = state.meters.Meter(scope)
		state.on = true
	})
}

func instruments(m metric.Meter) runInstruments {
	var r runInstruments
	r.generated, _ = m.Int64Gauge("modelcheck.checker.states.generated", metric.WithDescription("States the checker generated in one run"), metric.WithUnit("{state}"))
	r.distinct, _ = m.Int64Gauge("modelcheck.checker.states.distinct", metric.WithDescription("Distinct states the checker found in one run"), metric.WithUnit("{state}"))
	r.depth, _ = m.Int64Gauge("modelcheck.checker.depth", metric.WithDescription("Depth of the state graph one run searched"), metric.WithUnit("{step}"))
	r.queue, _ = m.Int64Gauge("modelcheck.checker.queue", metric.WithDescription("States left on the queue when one run ended"), metric.WithUnit("{state}"))
	r.seconds, _ = m.Float64Gauge("modelcheck.checker.duration", metric.WithDescription("Wall time of one checker run"), metric.WithUnit("s"))
	r.rate, _ = m.Float64Gauge("modelcheck.checker.states.rate", metric.WithDescription("States generated per second of wall time in one run"), metric.WithUnit("{state}/s"))
	return r
}

// Enabled reports whether spans and metrics are exported.
func Enabled() bool {
	setup()
	return state.on
}

// noSpan records nothing. Start returns it when telemetry is off, rather
// than the span ctx holds, which is the caller's to end.
var noSpan = trace.SpanFromContext(context.Background())

// Start starts a span under the one ctx holds.
func Start(ctx context.Context, name string, attrs ...attribute.KeyValue) (context.Context, trace.Span) {
	setup()
	if !state.on {
		return ctx, noSpan
	}
	return state.tracer.Start(ctx, name, trace.WithAttributes(attrs...))
}

// Run is what one checker run reported.
type Run struct {
	Scenario, Status                  string
	Generated, Distinct, Depth, Queue int
	Wall                              time.Duration
}

// Record sets the run gauges for one checker run, labelled by its scenario
// and the checker's status.
func Record(ctx context.Context, r Run) {
	setup()
	if !state.on {
		return
	}
	at := metric.WithAttributes(attribute.String("package", binaryPackage()), attribute.String("scenario", r.Scenario), attribute.String("status", r.Status))
	state.run.generated.Record(ctx, int64(r.Generated), at)
	state.run.distinct.Record(ctx, int64(r.Distinct), at)
	state.run.depth.Record(ctx, int64(r.Depth), at)
	state.run.queue.Record(ctx, int64(r.Queue), at)
	seconds := r.Wall.Seconds()
	state.run.seconds.Record(ctx, seconds, at)
	if seconds > 0 {
		state.run.rate.Record(ctx, float64(r.Generated)/seconds, at)
	}
}

// binaryPackage names the package whose test binary is running, such as
// "example.com/project-a/worker", so the same test name in two packages
// gives two series. It is empty outside a binary with build information.
var binaryPackage = sync.OnceValue(func() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	return strings.TrimSuffix(info.Path, ".test")
})

// Flush exports every span that has ended and the current metrics. It does
// nothing when telemetry is off.
func Flush(ctx context.Context) error {
	setup()
	if !state.on {
		return nil
	}
	return errors.Join(state.traces.ForceFlush(ctx), state.meters.ForceFlush(ctx))
}

// scenarioKey carries the name a check's spans and metrics are labelled by.
type scenarioKey struct{}

// WithScenario names the scenario the checks run under ctx belong to.
func WithScenario(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, scenarioKey{}, name)
}

// Scenario returns the name WithScenario gave ctx, or fallback.
func Scenario(ctx context.Context, fallback string) string {
	if name, ok := ctx.Value(scenarioKey{}).(string); ok && name != "" {
		return name
	}
	return fallback
}

// StartChild starts a span under the one ctx holds, and starts none when ctx
// holds no span, so work done outside a traced check adds no trace of its
// own.
func StartChild(ctx context.Context, name string, attrs ...attribute.KeyValue) (context.Context, trace.Span) {
	if !trace.SpanFromContext(ctx).SpanContext().IsValid() {
		return ctx, noSpan
	}
	return Start(ctx, name, attrs...)
}
