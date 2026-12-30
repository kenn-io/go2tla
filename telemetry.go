package modelcheck

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"go.kenn.io/go2tla/internal/telemetry"
)

// FlushTelemetry exports the spans and metrics of the checks that have
// ended. Verify, ExpectViolation and the Scenario methods that take a test
// flush when the test ends. A program that calls Check outside a test calls
// FlushTelemetry before it exits. It does nothing when telemetry is off,
// which it is unless OTEL_EXPORTER_OTLP_ENDPOINT is set.
func FlushTelemetry(ctx context.Context) error { return telemetry.Flush(ctx) }

// testContext is the context a test helper checks under: the test's, with
// the test's name as the scenario's. When telemetry is on, the test flushes
// it as it ends, before the process can exit.
func testContext(t testing.TB) context.Context {
	if telemetry.Enabled() {
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			// The failure goes to stderr, not the test's log: a collector
			// that is down is not the test's concern.
			if err := telemetry.Flush(ctx); err != nil {
				fmt.Fprintf(os.Stderr, "modelcheck: telemetry was not exported: %v\n", err)
			}
		})
	}
	return telemetry.WithScenario(t.Context(), t.Name())
}

// traced is the trace of one check.
type traced struct {
	span, emit trace.Span
	profile    *telemetry.Profile
}

// startCheck starts the span of one check of contract, and the profile of
// its generation. The check is named by the test that runs it, or else by
// its contract.
func startCheck(ctx context.Context, contract string) (context.Context, *search) {
	fallback := strings.TrimSuffix(filepath.Base(contract), ".tla")
	if contract == "" {
		fallback = "GoRules"
	}
	name := telemetry.Scenario(ctx, fallback)
	ctx = telemetry.WithScenario(ctx, name)
	ctx, span := telemetry.Start(ctx, "modelcheck.check",
		attribute.String("modelcheck.scenario", name), attribute.String("modelcheck.contract", contract))
	return ctx, &search{contract: contract, traced: traced{span: span, profile: telemetry.StartProfile(name)}}
}

func (c *traced) emitting(ctx context.Context) {
	_, c.emit = telemetry.Start(ctx, "modelcheck.emit")
}

// generated records the emitted model's size and ends the profile of the generation.
func (c *traced) generated(bytes int) {
	if telemetry.Enabled() {
		size := attribute.Int("modelcheck.spec_bytes", bytes)
		c.emit.SetAttributes(size)
		c.span.SetAttributes(size)
	}
	c.emit.End()
	c.emit = nil
	c.profile.Stop()
}

// end ends the check's span with its outcome.
func (c *traced) end(err error) {
	if c.emit != nil {
		c.emit.End()
	}
	c.profile.Stop()
	outcome := "pass"
	if v, ok := errors.AsType[*Violation](err); ok {
		outcome = "violation"
		c.span.SetAttributes(attribute.String("modelcheck.violated", v.Name))
	} else if _, ok := errors.AsType[*Unfinished](err); ok {
		outcome = "unfinished"
	} else if err != nil {
		outcome = "error"
		c.span.SetStatus(codes.Error, err.Error())
	}
	c.span.SetAttributes(attribute.String("modelcheck.outcome", outcome))
	c.span.End()
}
