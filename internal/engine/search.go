package engine

import (
	"cmp"
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"go.opentelemetry.io/otel/attribute"

	"go.kenn.io/go2tla/internal/oneway"
)

// A search owns its generated files, including the private invariant that
// distinguishes an interrupted search from a violation of a user's rule.
type search struct {
	traced
	modelFiles
	contract  string
	maxStates int
	config    checkerConfig
	limited   string
	oneWay    *oneway.Report
	unprinted bool
}

func (s *search) close(err error) {
	_, s.keep = err.(*checkerFailure)
	s.remove()
	s.end(err)
}

// A companion is written before generating GoFlow, so a large scenario
// need not keep both modules in memory at once.
func (s *search) stage(config checkerConfig, companion companionModule) error {
	s.config = config
	s.span.SetAttributes(attribute.StringSlice("go2tla.rules", config.names))
	return s.create("go2tla-", s.contract, companion)
}

func (s *search) run(ctx context.Context, source string) (verdict, error) {
	if s.maxStates > 0 {
		var err error
		if source, err = s.limit(source); err != nil {
			return verdict{}, err
		}
	}
	root, cfg, err := s.writeFlow(source, s.config.data)
	if err != nil {
		return verdict{}, err
	}
	s.generated(s.size)
	report, err := runSearch(ctx, root, cfg, s.config.properties, s.contract)
	if err != nil {
		return verdict{}, err
	}
	return report, s.result(&report)
}

// result interprets the verdict before each kind of check adds its own
// source locations and trace. Keep the generated files for checker errors.
func (s *search) result(r *verdict) error {
	// The limit's invariant fails only while the initial states are built.
	stopped := s.limited != "" && r.Status == "invariant-init" && r.Name == s.limited
	if r.Status == "ok" && r.clean {
		if r.Distinct == 0 {
			return fmt.Errorf("everystate found no reachable states for %s", s.contract)
		}
		// A search the checker was asked to stop still reports ok, with states
		// left on its queue. Without that count a stopped search would read as
		// a finished one, so a verdict that lacks it fails the check.
		if r.Queue == nil && s.limited != "" {
			return fmt.Errorf("everystate's verdict for %s has no queue count, so a search the limit stopped cannot be told from one that finished; run `go2tla doctor` to check its version", s.contract)
		}
		if r.Queue == nil || *r.Queue <= 0 {
			return nil
		}
		stopped = true
	}
	if stopped {
		return &Unfinished{Contract: s.contract, Limit: s.maxStates, States: r.Distinct, Depth: r.Depth - 1}
	}
	switch r.Status {
	case "invariant", "invariant-init", "action-property", "implied-init", "liveness", "deadlock":
		return &Violation{Status: r.Status, Name: r.Name}
	}
	return &checkerFailure{contract: s.contract, status: r.Status, message: r.Message, dir: s.dir}
}

// A scenario can explain some checker errors using the generated program.
// Keep the model only if the caller receives this diagnostic.
type checkerFailure struct {
	contract, status, message, dir string
	// marked is set for a model that had marks of the log.
	marked bool
}

func (e *checkerFailure) Error() string {
	return fmt.Sprintf("everystate could not verify %s (%s): %s\nthe generated model is kept in %s", cmp.Or(e.contract, "the scenario"), e.status, e.message, e.dir)
}

// modelFiles stages a model for a search or a conformance check. Only
// failures that refer the caller to the generated files keep the directory.
type modelFiles struct {
	dir  string
	size int // bytes of TLA+ emitted, excluding the checker probe
	keep bool
}

func (f *modelFiles) remove() {
	if f.dir != "" && !f.keep {
		os.RemoveAll(f.dir)
	}
}

type companionModule struct {
	name   string
	source func() string
}

func (f *modelFiles) create(prefix, contract string, companion companionModule) error {
	dir, err := os.MkdirTemp("", prefix)
	if err != nil {
		return err
	}
	f.dir = dir
	if contract != "" {
		if err := f.copyModules(contract, companion.name); err != nil {
			return err
		}
	}
	if companion.name != "" {
		return f.writeModule(companion.name, []byte(companion.source()))
	}
	return nil
}

func (f *modelFiles) writeModule(name string, data []byte) error {
	if err := os.WriteFile(filepath.Join(f.dir, name), data, 0600); err != nil {
		return err
	}
	f.size += len(data)
	return nil
}

func (m *modelFiles) copyModules(contract, reserved string) error {
	// The CLI resolves EXTENDS/INSTANCE relative to the root module.
	parent := filepath.Dir(contract)
	files, err := os.ReadDir(parent)
	if err != nil {
		return err
	}
	for _, f := range files {
		if f.IsDir() || filepath.Ext(f.Name()) != ".tla" {
			continue
		}
		switch f.Name() {
		case "GoFlow.tla", "GoProbe.tla", reserved:
			if f.Name() == syncModule+".tla" {
				return fmt.Errorf("%s.tla is reserved for the state of the values in Model.Sync", syncModule)
			}
			return fmt.Errorf("%s is reserved for the generated model", f.Name())
		}
		data, err := os.ReadFile(filepath.Join(parent, f.Name()))
		if err != nil {
			return err
		}
		if err = m.writeModule(f.Name(), data); err != nil {
			return err
		}
	}
	return nil
}

func (f *modelFiles) writeFlow(source string, config []byte) (root, cfg string, err error) {
	if err := f.writeModule("GoFlow.tla", []byte(source)); err != nil {
		return "", "", err
	}
	cfg = filepath.Join(f.dir, "GoFlow.cfg")
	return filepath.Join(f.dir, "GoFlow.tla"), cfg, os.WriteFile(cfg, config, 0600)
}

// limit adds an invariant that is always true and asks the checker to stop
// once it has counted more than n states. Its definition is in a module of its
// own, read through an instance, so Naturals and TLC add no names to the
// contract. TLA+ refuses two definitions of one name, so every name the limit
// adds is new on each run: a contract cannot have it.
// Everystate's worker threads cannot evaluate TLCGet("distinct"), so a search
// with -workers and this limit runs slower than on one thread; Check does not
// pass -workers.
//
// The checker reads a stop request only between the states it expands, so it
// would build every initial state first, however many there are. While the
// initial states are built (level 1), the invariant is false instead, which
// stops the checker at once with a trace of that one state. limit keeps the
// invariant's name, so Check can tell that failure from a contract's own.
func (s *search) limit(source string) (string, error) {
	name := "GoLimit" + rand.Text()
	module := fmt.Sprintf(`---- MODULE %s ----
EXTENDS Naturals, TLC
Within == /\ TLCGet("level") = 1 => TLCGet("distinct") <= %[2]d
          /\ TLCGet("distinct") <= %[2]d \/ TLCSet("exit", TRUE)
====
`, name, s.maxStates)
	if err := s.writeModule(name+".tla", []byte(module)); err != nil {
		return "", err
	}
	source = strings.TrimSuffix(source, "====\n") + fmt.Sprintf("LOCAL %[1]sI == INSTANCE %[1]s\n%[1]sOK == %[1]sI!Within\n====\n", name)
	s.limited = name + "OK"
	s.config.data = fmt.Appendf(s.config.data, "\nINVARIANT %s\n", s.limited)
	return source, nil
}
