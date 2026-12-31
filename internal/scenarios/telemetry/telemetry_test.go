package telemetry

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	metricpb "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	tracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	"google.golang.org/protobuf/proto"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
	"go.kenn.io/go2tla/internal/telemetry"
)

// collector is an OTLP/HTTP endpoint that keeps what it is sent.
var collector struct {
	sync.Mutex
	spans   []*tracepb.ExportTraceServiceRequest
	metrics []*metricpb.ExportMetricsServiceRequest
}

// profiles is the directory the checks write their profiles in.
var profiles string

// TestMain turns telemetry on with the standard OpenTelemetry variable
// before any check reads it, and points it at the collector above.
func TestMain(m *testing.M) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		collector.Lock()
		defer collector.Unlock()
		switch r.URL.Path {
		case "/v1/traces":
			req := &tracepb.ExportTraceServiceRequest{}
			err = proto.Unmarshal(body, req)
			collector.spans = append(collector.spans, req)
		case "/v1/metrics":
			req := &metricpb.ExportMetricsServiceRequest{}
			err = proto.Unmarshal(body, req)
			collector.metrics = append(collector.metrics, req)
		default:
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/x-protobuf")
	}))
	dir, err := os.MkdirTemp("", "go2tla-profiles-")
	if err != nil {
		panic(err)
	}
	profiles = dir
	os.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", server.URL)
	os.Setenv("OTEL_EXPORTER_OTLP_PROTOCOL", "http/protobuf")
	os.Unsetenv("OTEL_SDK_DISABLED")
	os.Setenv("OTEL_SERVICE_NAME", "go2tla-telemetry-test")
	os.Setenv("GO2TLA_CPUPROFILE", filepath.Join(dir, "cpu.pprof"))
	os.Setenv("GO2TLA_MEMPROFILE", filepath.Join(dir, "mem.pprof"))
	code := m.Run()
	server.Close()
	os.RemoveAll(dir)
	os.Exit(code)
}

func fresh() *counter { return &counter{} }

func added(c *counter) bool { return !(go2tla.Done("A") && go2tla.Done("B")) || c.n == 2 }

// A check that passes and a control that breaks its rule each send a trace
// of every stage, and the checker's numbers as metrics labelled by the
// test, before their test ends.
func TestCheckSendsTracesAndMetrics(t *testing.T) {
	scenariotest.Checker(t)
	// A run before this one, as with -count=2, sent its own.
	collector.Lock()
	collector.spans, collector.metrics = nil, nil
	collector.Unlock()
	t.Run("pass", func(t *testing.T) {
		go2tla.Scenario[*counter]{
			Setup:  fresh,
			Actors: map[string]func(*counter){"A": (*counter).add, "B": (*counter).add},
			Rules:  map[string]func(*counter) bool{"Added": added},
		}.Verify(t)
	})
	// Control: the same check of code that loses an update fails its rule,
	// and its trace says so.
	t.Run("control", func(t *testing.T) {
		go2tla.Scenario[*counter]{
			Setup:  fresh,
			Actors: map[string]func(*counter){"A": (*counter).addRelocked, "B": (*counter).addRelocked},
			Rules:  map[string]func(*counter) bool{"Added": added},
		}.ExpectViolation(t, "Added")
	})

	// The subtests flushed as they ended, so what they sent is here now.
	collector.Lock()
	defer collector.Unlock()
	spans := map[string][]map[string]*commonpb.AnyValue{}
	for _, req := range collector.spans {
		for _, rs := range req.ResourceSpans {
			if got := attr(rs.Resource.Attributes, "service.name").GetStringValue(); got != "go2tla-telemetry-test" {
				t.Errorf("service.name = %q, want the OTEL_SERVICE_NAME the test set", got)
			}
			for _, ss := range rs.ScopeSpans {
				for _, s := range ss.Spans {
					attrs := map[string]*commonpb.AnyValue{}
					for _, kv := range s.Attributes {
						attrs[kv.Key] = kv.Value
					}
					spans[s.Name] = append(spans[s.Name], attrs)
				}
			}
		}
	}
	for _, name := range []string{"go2tla.check", "go2tla.load", "go2tla.typecheck", "go2tla.lower", "go2tla.lower.function", "go2tla.emit", "go2tla.everystate", "go2tla.parse_verdict"} {
		if len(spans[name]) == 0 {
			t.Errorf("no %s span was sent; got %v", name, slices.Sorted(func(yield func(string) bool) {
				for k := range spans {
					if !yield(k) {
						return
					}
				}
			}))
		}
	}
	searches := 0
	for _, run := range spans["go2tla.everystate"] {
		if run["go2tla.run"].GetStringValue() != "search" {
			continue
		}
		searches++
		if run["go2tla.status"].GetStringValue() == "" || run["go2tla.distinct"].GetIntValue() == 0 || run["go2tla.generated"].GetIntValue() == 0 {
			t.Errorf("a search span lacks the verdict: %v", run)
		}
	}
	if searches != 2 {
		t.Errorf("%d search spans, want one for each check", searches)
	}
	outcomes := map[string]string{}
	for _, check := range spans["go2tla.check"] {
		scenario := check["go2tla.scenario"].GetStringValue()
		outcomes[scenario] = check["go2tla.outcome"].GetStringValue()
		if rules := check["go2tla.rules"].GetArrayValue().GetValues(); len(rules) != 1 || rules[0].GetStringValue() != "Added" {
			t.Errorf("%s: rules = %v, want [Added]", scenario, rules)
		}
		if check["go2tla.packages"].GetIntValue() < 2 {
			t.Errorf("%s: packages = %v, want the package and what it imports", scenario, check["go2tla.packages"])
		}
		if check["go2tla.functions_lowered"].GetIntValue() < 3 {
			t.Errorf("%s: functions_lowered = %v, want Setup and both callers at least", scenario, check["go2tla.functions_lowered"])
		}
		if check["go2tla.spec_bytes"].GetIntValue() == 0 {
			t.Errorf("%s: no spec_bytes", scenario)
		}
	}
	want := map[string]string{t.Name() + "/pass": "pass", t.Name() + "/control": "violation"}
	for scenario, outcome := range want {
		if outcomes[scenario] != outcome {
			t.Errorf("check %s: outcome %q, want %q (got %v)", scenario, outcomes[scenario], outcome, outcomes)
		}
	}

	distinct := map[string]int64{}
	for _, req := range collector.metrics {
		for _, rm := range req.ResourceMetrics {
			for _, sm := range rm.ScopeMetrics {
				for _, m := range sm.Metrics {
					if m.Name != "go2tla.checker.states.distinct" {
						continue
					}
					for _, p := range m.GetGauge().GetDataPoints() {
						distinct[attr(p.Attributes, "scenario").GetStringValue()] = p.GetAsInt()
					}
				}
			}
		}
	}
	for scenario := range want {
		if distinct[scenario] == 0 {
			t.Errorf("no distinct-state gauge for %s; got %v", scenario, distinct)
		}
	}

	for _, kind := range []string{"cpu", "mem"} {
		for scenario := range want {
			name := filepath.Join(profiles, kind+"-telemetry-TestCheckSendsTracesAndMetrics_"+filepath.Base(scenario)+".pprof")
			if info, err := os.Stat(name); err != nil || info.Size() == 0 {
				t.Errorf("no %s profile at %s: %v", kind, name, err)
			}
		}
	}
}

func attr(attrs []*commonpb.KeyValue, key string) *commonpb.AnyValue {
	for _, kv := range attrs {
		if kv.Key == key {
			return kv.Value
		}
	}
	return nil
}

// Naming states to reach changes nothing about the search: it finds the same
// states over the same steps and ends the same way. Only a check that would
// pass can have another outcome.
func TestReachedLeavesTheSearchAsItWas(t *testing.T) {
	scenariotest.Checker(t)
	collector.Lock()
	collector.spans = nil
	collector.Unlock()
	checks := map[string]struct {
		run     func(*counter)
		options []go2tla.Option
	}{
		"pass":       {run: (*counter).add},
		"violation":  {run: (*counter).addRelocked},
		"deadlock":   {run: func(c *counter) { c.mu.Lock() }},
		"panic":      {run: func(c *counter) { c.add(); c.mu.Unlock() }},
		"unfinished": {run: (*counter).add, options: []go2tla.Option{go2tla.MaxStates(3)}},
	}
	counted := func(c *counter) bool { return c.n == 1 }
	returned := func(c *counter) bool { return go2tla.Done("A") }
	never := func(c *counter) bool { return c.n == 9 }
	reached := map[string]map[string]func(*counter) bool{
		"without": nil,
		"met":     {"Counted": counted, "Returned": returned},
		"missed":  {"Counted": counted, "Never": never},
	}
	for name, check := range checks {
		for with, states := range reached {
			t.Run(name+"/"+with, func(t *testing.T) {
				// The context names the check in its spans.
				err := go2tla.Scenario[*counter]{
					Setup:   fresh,
					Actors:  map[string]func(*counter){"A": check.run, "B": check.run},
					Rules:   map[string]func(*counter) bool{"Added": added},
					Reached: states,
				}.Check(telemetry.WithScenario(t.Context(), t.Name()), check.options...)
				if passes := name == "pass" && with != "missed"; passes != (err == nil) {
					t.Errorf("the check ends with %v", err)
				}
			})
		}
	}
	if err := go2tla.FlushTelemetry(t.Context()); err != nil {
		t.Fatal(err)
	}

	// The spans of one check share a trace.
	names, outcomes, searches := map[string]string{}, map[string]string{}, map[string]string{}
	collector.Lock()
	defer collector.Unlock()
	for _, req := range collector.spans {
		for _, rs := range req.ResourceSpans {
			for _, ss := range rs.ScopeSpans {
				for _, s := range ss.Spans {
					trace := string(s.TraceId)
					switch s.Name {
					case "go2tla.check":
						names[trace] = attr(s.Attributes, "go2tla.scenario").GetStringValue()
						outcomes[names[trace]] = attr(s.Attributes, "go2tla.outcome").GetStringValue()
					case "go2tla.everystate":
						searches[trace] = fmt.Sprintf("%s: %d distinct, %d generated, depth %d, queue %d", attr(s.Attributes, "go2tla.status").GetStringValue(),
							attr(s.Attributes, "go2tla.distinct").GetIntValue(), attr(s.Attributes, "go2tla.generated").GetIntValue(),
							attr(s.Attributes, "go2tla.depth").GetIntValue(), attr(s.Attributes, "go2tla.queue").GetIntValue())
					}
				}
			}
		}
	}
	found := map[string]string{}
	for trace, name := range names {
		found[name] = searches[trace]
	}
	different := map[string]bool{}
	for name := range checks {
		plain := t.Name() + "/" + name + "/without"
		if found[plain] == "" || strings.Contains(found[plain], " 0 distinct") {
			t.Errorf("%s: the search says %q", name, found[plain])
		}
		different[found[plain]] = true
		for with := range reached {
			full := t.Name() + "/" + name + "/" + with
			if found[full] != found[plain] {
				t.Errorf("%s: %q with %s states, and %q without", name, found[full], with, found[plain])
			}
			want := outcomes[plain]
			if name == "pass" && with == "missed" {
				want = "unreached"
			}
			if outcomes[full] != want {
				t.Errorf("%s with %s states: outcome %q, want %q", name, with, outcomes[full], want)
			}
		}
	}
	// Control: the numbers tell one search from another.
	if len(different) != len(checks) {
		t.Errorf("%d searches give only these results: %v", len(checks), different)
	}
}
