package telemetry

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/pprof"
	"strings"
	"sync"
)

// profiling serializes profiled generations: the Go runtime runs one CPU
// profile at a time, so two checks that generate at once would otherwise
// share or lose one. written counts the files each path has had.
var profiling struct {
	sync.Mutex
	written map[string]int
}

// Profile profiles the generation of one model. Stop ends it.
type Profile struct {
	scenario string
	cpu      *os.File
	held     bool
}

// StartProfile starts a CPU profile of the generation of scenario's model
// when MODELCHECK_CPUPROFILE names a file, and arranges a heap profile when
// MODELCHECK_MEMPROFILE does. Each generation writes its own file: the name
// given with the program's and the scenario's names added before the
// extension, and a number after them when the scenario generates more than
// once. go test runs each package as its own program, so two packages with
// a test of one name write two files.
func StartProfile(scenario string) *Profile {
	cpu, mem := os.Getenv("MODELCHECK_CPUPROFILE"), os.Getenv("MODELCHECK_MEMPROFILE")
	p := &Profile{scenario: scenario}
	if cpu == "" && mem == "" {
		return p
	}
	profiling.Lock()
	p.held = true
	if cpu == "" {
		return p
	}
	f, err := os.Create(profilePath(cpu, scenario))
	if err != nil {
		fmt.Fprintf(os.Stderr, "modelcheck: no CPU profile: %v\n", err)
		return p
	}
	if err := pprof.StartCPUProfile(f); err != nil {
		f.Close()
		os.Remove(f.Name())
		fmt.Fprintf(os.Stderr, "modelcheck: no CPU profile of %s: %v\n", scenario, err)
		return p
	}
	p.cpu = f
	return p
}

// Stop writes the profiles StartProfile asked for. It may be called more
// than once.
func (p *Profile) Stop() {
	if !p.held {
		return
	}
	defer profiling.Unlock()
	p.held = false
	if p.cpu != nil {
		pprof.StopCPUProfile()
		if err := p.cpu.Close(); err != nil {
			fmt.Fprintf(os.Stderr, "modelcheck: CPU profile: %v\n", err)
		}
		p.cpu = nil
	}
	if mem := os.Getenv("MODELCHECK_MEMPROFILE"); mem != "" {
		f, err := os.Create(profilePath(mem, p.scenario))
		if err != nil {
			fmt.Fprintf(os.Stderr, "modelcheck: no heap profile: %v\n", err)
			return
		}
		defer f.Close()
		// The profile counts what the process allocated since it started,
		// and what is live as of the last collection, so collect first.
		runtime.GC()
		if err := pprof.Lookup("allocs").WriteTo(f, 0); err != nil {
			fmt.Fprintf(os.Stderr, "modelcheck: heap profile: %v\n", err)
		}
	}
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9_.-]+`)

func safe(name string) string { return strings.Trim(unsafeName.ReplaceAllString(name, "_"), "_") }

// profilePath is base with the program's and the scenario's names before its
// extension. Called with profiling held.
func profilePath(base, scenario string) string {
	ext := filepath.Ext(base)
	program := strings.TrimSuffix(strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe"), ".test")
	name := strings.TrimSuffix(base, ext) + "-" + safe(program) + "-" + safe(scenario)
	if profiling.written == nil {
		profiling.written = map[string]int{}
	}
	profiling.written[name]++
	if n := profiling.written[name]; n > 1 {
		name += fmt.Sprintf("-%d", n)
	}
	return name + ext
}
