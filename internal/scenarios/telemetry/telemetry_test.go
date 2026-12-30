package telemetry

import (
	"cmp"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	metricpb "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	tracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	"google.golang.org/protobuf/proto"

	"go.kenn.io/go2tla"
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
	dir, err := os.MkdirTemp("", "modelcheck-profiles-")
	if err != nil {
		panic(err)
	}
	profiles = dir
	os.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", server.URL)
	os.Setenv("OTEL_EXPORTER_OTLP_PROTOCOL", "http/protobuf")
	os.Unsetenv("OTEL_SDK_DISABLED")
	os.Setenv("OTEL_SERVICE_NAME", "modelcheck-telemetry-test")
	os.Setenv("MODELCHECK_CPUPROFILE", filepath.Join(dir, "cpu.pprof"))
	os.Setenv("MODELCHECK_MEMPROFILE", filepath.Join(dir, "mem.pprof"))
	code := m.Run()
	server.Close()
	os.RemoveAll(dir)
	os.Exit(code)
}

func fresh() *counter { return &counter{} }

func added(c *counter) bool { return !(modelcheck.Done("A") && modelcheck.Done("B")) || c.n == 2 }

// A check that passes and a control that breaks its rule each send a trace
// of every stage, and the checker's numbers as metrics labelled by the
// test, before their test ends.
func TestCheckSendsTracesAndMetrics(t *testing.T) {
	if _, err := exec.LookPath(cmp.Or(os.Getenv("EVERYSTATE_BIN"), "everystate")); err != nil && os.Getenv("CI") == "" {
		t.Skip("everystate is not installed: run mise install")
	}
	// A run before this one, as with -count=2, sent its own.
	collector.Lock()
	collector.spans, collector.metrics = nil, nil
	collector.Unlock()
	t.Run("pass", func(t *testing.T) {
		modelcheck.Scenario[*counter]{
			Setup:  fresh,
			Actors: map[string]func(*counter){"A": (*counter).add, "B": (*counter).add},
			Rules:  map[string]func(*counter) bool{"Added": added},
		}.Verify(t, "")
	})
	// Control: the same check of code that loses an update fails its rule,
	// and its trace says so.
	t.Run("control", func(t *testing.T) {
		modelcheck.Scenario[*counter]{
			Setup:  fresh,
			Actors: map[string]func(*counter){"A": (*counter).addRelocked, "B": (*counter).addRelocked},
			Rules:  map[string]func(*counter) bool{"Added": added},
		}.ExpectViolation(t, "", "Added")
	})

	// The subtests flushed as they ended, so what they sent is here now.
	collector.Lock()
	defer collector.Unlock()
	spans := map[string][]map[string]*commonpb.AnyValue{}
	for _, req := range collector.spans {
		for _, rs := range req.ResourceSpans {
			if got := attr(rs.Resource.Attributes, "service.name").GetStringValue(); got != "modelcheck-telemetry-test" {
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
	for _, name := range []string{"modelcheck.check", "modelcheck.load", "modelcheck.typecheck", "modelcheck.lower", "modelcheck.lower.function", "modelcheck.emit", "modelcheck.everystate", "modelcheck.parse_verdict"} {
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
	for _, run := range spans["modelcheck.everystate"] {
		if run["modelcheck.run"].GetStringValue() != "search" {
			continue
		}
		searches++
		if run["modelcheck.status"].GetStringValue() == "" || run["modelcheck.distinct"].GetIntValue() == 0 || run["modelcheck.generated"].GetIntValue() == 0 {
			t.Errorf("a search span lacks the verdict: %v", run)
		}
	}
	if searches != 2 {
		t.Errorf("%d search spans, want one for each check", searches)
	}
	outcomes := map[string]string{}
	for _, check := range spans["modelcheck.check"] {
		scenario := check["modelcheck.scenario"].GetStringValue()
		outcomes[scenario] = check["modelcheck.outcome"].GetStringValue()
		if rules := check["modelcheck.rules"].GetArrayValue().GetValues(); len(rules) != 1 || rules[0].GetStringValue() != "Added" {
			t.Errorf("%s: rules = %v, want [Added]", scenario, rules)
		}
		if check["modelcheck.packages"].GetIntValue() < 2 {
			t.Errorf("%s: packages = %v, want the package and what it imports", scenario, check["modelcheck.packages"])
		}
		if check["modelcheck.functions_lowered"].GetIntValue() < 3 {
			t.Errorf("%s: functions_lowered = %v, want Setup and both callers at least", scenario, check["modelcheck.functions_lowered"])
		}
		if check["modelcheck.spec_bytes"].GetIntValue() == 0 {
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
					if m.Name != "modelcheck.checker.states.distinct" {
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
