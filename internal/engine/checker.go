package engine

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"go.kenn.io/go2tla/internal/everystate"
	"go.kenn.io/go2tla/internal/telemetry"
	"go.kenn.io/go2tla/internal/tla"
)

// Everystate can report a violation or a mismatch on a nonzero exit.
// The command that requested a verdict decides which exits it accepts.
type checkerOutput struct {
	bin            string
	stdout, stderr []byte
	code           int
	err            error
}

func invokeChecker(ctx context.Context, bin string, args ...string) checkerOutput {
	cmd := exec.CommandContext(ctx, bin, args...)
	// A child of a wrapper may hold the output open after the wrapper has ended.
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	r := checkerOutput{bin: bin, stdout: out, err: err}
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		r.code, r.stderr = exit.ExitCode(), exit.Stderr
	}
	return r
}

// A cancelled or unstarted command cannot have produced a usable verdict.
func (o *checkerOutput) runError(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if o.err != nil && o.code == 0 {
		return fmt.Errorf("run %s: %w", o.bin, o.err)
	}
	return nil
}

// Only the last line is JSON. A version manager's shim with no version
// selected can be on PATH but unable even to report the checker version.
func (o *checkerOutput) decode(ctx context.Context, dest any) error {
	out := bytes.TrimSpace(o.stdout)
	err := json.Unmarshal(out[bytes.LastIndexByte(out, '\n')+1:], dest)
	if err == nil {
		return nil
	}
	help, _ := exec.CommandContext(ctx, o.bin, "-help").Output()
	if !bytes.HasPrefix(help, []byte("everystate ")) {
		return fmt.Errorf("%w: %s is not a working checker: %s", ErrNoChecker, o.bin, bytes.TrimSpace(append(o.stdout, o.stderr...)))
	}
	return err
}

// stateProperties returns the names under PROPERTY in config that are state
// predicates. The checker tests such a property in the initial state only, so
// it would pass where the same rule as an INVARIANT fails. The checker itself
// knows which formulas are state predicates: it refuses any other formula as an
// INVARIANT, with a config error, before it searches. So each PROPERTY is
// offered to it as an INVARIANT in a one-step simulation from no initial
// state. Only that refusal
// clears a property. An answer that is no answer, such as a probe that prints
// no verdict, is an error, so a check never passes on a property it could not
// classify.
func stateProperties(ctx context.Context, bin, root string, properties []string) ([]string, error) {
	// The probe starts from no state at all. The checker refuses a formula
	// that is not a state predicate before it looks for initial states, so
	// the answer never waits on the contract's Init, however many states
	// that has. A state predicate gets "no state satisfying the initial
	// state predicate" instead.
	dir := filepath.Dir(root)
	module := filepath.Join(dir, "GoProbe.tla")
	source := "---- MODULE GoProbe ----\nEXTENDS " + strings.TrimSuffix(filepath.Base(root), ".tla") + "\nGoProbeInit == FALSE\n====\n"
	if err := os.WriteFile(module, []byte(source), 0o600); err != nil {
		return nil, err
	}
	var found []string
	for _, name := range properties {
		probe := filepath.Join(dir, "GoProbe.cfg")
		if err := os.WriteFile(probe, []byte("INIT GoProbeInit\nNEXT GoNext\nINVARIANT "+name+"\n"), 0o600); err != nil {
			return nil, err
		}
		_, run := telemetry.Start(ctx, "go2tla.everystate", attribute.String("go2tla.run", "probe"), attribute.String("go2tla.property", name))
		out := invokeChecker(ctx, bin, "-json", "-simulate", "num=1", "-depth", "1", "-config", probe, module)
		run.End()
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var report struct{ Status, Kind, Message string }
		if err := out.decode(ctx, &report); err != nil {
			if errors.Is(err, ErrNoChecker) {
				return nil, err
			}
			return nil, fmt.Errorf("could not tell whether PROPERTY %s is temporal: the probe printed no verdict (%v): %s%s", name, out.err, bytes.TrimSpace(out.stdout), out.stderr)
		}
		// A setup error means a temporal or action property, or a problem
		// such as an unknown name. The real run checks or reports it.
		// Otherwise the checker evaluated a state predicate, even if that
		// evaluation itself failed.
		if report.Status != "setup-error" {
			found = append(found, name)
		}
	}
	return found, nil
}

// checker gives the path of the Everystate executable, and fetches one where
// the machine has none. It says so on standard error.
func checker(ctx context.Context) (string, error) {
	found, err := everystate.Find(ctx, os.Stderr)
	return found.Path, err
}

// verdict is what the checker said about one search.
type verdict struct {
	Status, Name, Message      string
	Generated, Distinct, Depth int
	Queue                      *int
	Trace                      []struct {
		Action string
		State  map[string]string
	}
	// printed is all the checker wrote to its standard output.
	printed []byte
	// clean reports that the checker exited with status 0.
	clean bool
}

// constantRule is the checker's message for a rule that is FALSE whatever the
// state. It says so before it searches.
var constantRule = regexp.MustCompile(`^The (invariant|property) of (\S+) is equal to FALSE`)

// partOfRule is the name the checker gives a part of a PROPERTY that has none
// of its own: where it is.
var partOfRule = regexp.MustCompile(`^line (\d+), col \d+ to line \d+, col \d+ of module (\w+)$`)

// settle names the broken rule where the checker says it in another way. dir
// holds the modules it read.
func (v *verdict) settle(dir string) {
	if m := constantRule.FindStringSubmatch(v.Message); v.Status == "setup-error" && m != nil {
		v.Status, v.Name = "invariant-init", m[2]
		if m[1] == "property" {
			v.Status = "implied-init"
		}
		return
	}
	if m := partOfRule.FindStringSubmatch(v.Name); m != nil {
		line, err := strconv.Atoi(m[1])
		if err != nil {
			return
		}
		if text, err := os.ReadFile(filepath.Join(dir, m[2]+".tla")); err == nil {
			v.Name = cmp.Or(tla.DefinitionAt(string(text), line), v.Name)
		}
	}
}

// runSearch runs the checker on the module root with the config file cfg, probing
// its properties first, and returns its verdict. Both files are in one directory,
// where the probe for state predicates writes its own. contract names the
// check in errors.
func runSearch(ctx context.Context, root, cfg string, properties []string, contract string) (verdict, error) {
	var report verdict
	// Look for the checker last, so a wrong model, contract or config is
	// reported on a machine that cannot run the check.
	bin, err := checker(ctx)
	if err != nil {
		return report, err
	}
	plain, err := stateProperties(ctx, bin, root, properties)
	if err != nil {
		return report, err
	}
	if len(plain) > 0 {
		return report, &statePredicates{config: strings.TrimSuffix(contract, ".tla") + ".cfg", names: plain}
	}
	_, run := telemetry.Start(ctx, "go2tla.everystate", attribute.String("go2tla.run", "search"))
	started := time.Now()
	out := invokeChecker(ctx, bin, "-json", "-config", cfg, root)
	wall := time.Since(started)
	// The span ends when the checker does, and gets the verdict after.
	defer run.End(trace.WithTimestamp(started.Add(wall)))
	if err := out.runError(ctx); err != nil {
		return report, err
	}
	_, parsing := telemetry.Start(ctx, "go2tla.parse_verdict", attribute.Int("go2tla.output_bytes", len(out.stdout)))
	err = out.decode(ctx, &report)
	parsing.End()
	if err != nil {
		if errors.Is(err, ErrNoChecker) {
			return report, err
		}
		return report, fmt.Errorf("everystate returned no JSON verdict: %w\n%s%s", err, out.stdout, out.stderr)
	}
	report.printed, report.clean = out.stdout, out.err == nil
	report.settle(filepath.Dir(root))
	queue := 0
	if report.Queue != nil {
		queue = *report.Queue
	}
	telemetry.Record(ctx, telemetry.Run{
		Scenario: telemetry.Scenario(ctx, contract), Status: report.Status,
		Generated: report.Generated, Distinct: report.Distinct, Depth: report.Depth, Queue: queue, Wall: wall,
	})
	run.SetAttributes(attribute.String("go2tla.status", report.Status), attribute.Int("go2tla.generated", report.Generated),
		attribute.Int("go2tla.distinct", report.Distinct), attribute.Int("go2tla.depth", report.Depth), attribute.Int("go2tla.queue", queue))
	return report, nil
}

// statePredicates is the error for rules a config lists under PROPERTY that
// say nothing about time. names are the rules as the config the checker
// read names them.
type statePredicates struct {
	config string
	names  []string
}

func (e *statePredicates) Error() string {
	return fmt.Sprintf("%s: PROPERTY %s is a state predicate, which the checker tests in the initial state only; list it under INVARIANT, or define it with [] to say it always holds",
		e.config, strings.Join(e.names, ", "))
}
