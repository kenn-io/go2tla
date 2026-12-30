package telemetry

import (
	"testing"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

// With no endpoint set, telemetry is off: a span started under the caller's
// own span records nothing and leaves the caller's span to the caller.
func TestOffLeavesTheCallersSpanAlone(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	if Enabled() {
		t.Fatal("telemetry is on with no endpoint")
	}
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	ctx, caller := provider.Tracer("caller").Start(t.Context(), "caller")

	for _, start := range []func() trace.Span{
		func() trace.Span { _, s := Start(ctx, "modelcheck.check"); return s },
		func() trace.Span { _, s := StartChild(ctx, "modelcheck.load"); return s },
	} {
		span := start()
		if span.IsRecording() {
			t.Error("a span records with telemetry off")
		}
		span.End()
	}
	if ended := recorder.Ended(); len(ended) != 0 {
		t.Errorf("ending modelcheck's span ended %d of the caller's", len(ended))
	}
	caller.End()
	if ended := recorder.Ended(); len(ended) != 1 {
		t.Errorf("the caller's span ended %d times, want once", len(ended))
	}
}

// Two packages can hold a test of the same name, so a run's metrics carry
// the package of the test binary that ran it.
func TestRunsAreLabelledByTheirPackage(t *testing.T) {
	if got, want := binaryPackage(), "go.kenn.io/go2tla/internal/telemetry"; got != want {
		t.Fatalf("package label = %q, want %q", got, want)
	}
}
