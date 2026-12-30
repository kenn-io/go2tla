// Package callsany holds the fixtures for calls outside the package that
// run a function they are given any number of times while they run.
package callsany

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"go.kenn.io/go2tla/internal/scenarios/callsany/rows"
)

type tally struct {
	holder  *rows.Holder
	loose   *rows.Loose
	manager *rows.Manager
	keeper  *rows.Keeper
	cfg     config
	store   *rows.Store
	logger  *log.Logger
	count   rows.Counter
	seen    int
	n       int
	done    bool
	buf     []byte
}

func fresh() *tally {
	return &tally{store: rows.Open(), logger: log.New(os.Stderr, "", 0), buf: []byte{1}}
}

// logNames gives Each a function that only logs the names, as a store's
// report of rows it skips does.
func (t *tally) logNames() {
	logger := t.logger
	t.n = t.store.Each(func(name string) {
		if logger != nil {
			logger.Print("skipped ", name)
		}
	})
	t.done = true
}

// logUnguarded logs without asking whether the logger is nil, which stops
// a Go program where it is.
func (t *tally) logUnguarded() {
	logger := t.logger
	t.n = t.store.Each(func(name string) { logger.Print(name) })
}

// logCaptured logs a value it captures, whose methods the logger may run.
func (t *tally) logCaptured() {
	logger, store := t.logger, t.store
	t.n = t.store.Each(func(string) {
		if logger != nil {
			logger.Print(store)
		}
	})
}

// failure is an error of the package whose Error method counts its calls.
type failure struct{}

var errorCalls int

func (failure) Error() string {
	errorCalls++
	return "failed"
}

// logGiven logs the error Report passes on from what it is given, which
// runs the box's own Error method.
func (t *tally) logGiven() {
	logger := t.logger
	t.store.Report(failure{}, func(name string, err error) {
		if logger != nil {
			logger.Print(name, err)
		}
	})
}

// logOutcome logs the error an outcome holds, which is the box's own.
func (t *tally) logOutcome() {
	logger := t.logger
	t.store.ReportOutcome(rows.Outcome{Err: failure{}}, func(name string, err error) {
		if logger != nil {
			logger.Print(name, err)
		}
	})
}

// logAll logs the first of several errors, which is the box's own.
func (t *tally) logAll() {
	logger := t.logger
	t.store.ReportAll(func(name string, err error) {
		if logger != nil {
			logger.Print(name, err)
		}
	}, failure{})
}

// pkgLogger is a logger any caller may set.
var pkgLogger = log.New(os.Stderr, "", 0)

// logPackage logs through a package's logger, which another caller may set
// to nil between the check and the call.
func (t *tally) logPackage() {
	t.n = t.store.Each(func(name string) {
		if pkgLogger != nil {
			pkgLogger.Print(name)
		}
	})
}

// logReassigned logs through a local the function sets again after.
func (t *tally) logReassigned() {
	logger := t.logger
	t.n = t.store.Each(func(name string) {
		if logger != nil {
			logger.Print(name)
		}
	})
	logger = nil
	_ = logger
}

// logVia gives Each the logging function through a variable.
func (t *tally) logVia() {
	logger := t.logger
	report := func(name string) {
		if logger != nil {
			logger.Print(name)
		}
	}
	t.n = t.store.Each(report)
}

// countNames gives Each a function that counts the names in the box.
func (t *tally) countNames() { t.n = t.store.Each(func(string) { t.seen++ }) }

// keep gives Keep a function, which it keeps to run later.
func (t *tally) keep() {
	logger := t.logger
	t.store.Keep(func(name string) {
		if logger != nil {
			logger.Print(name)
		}
	})
}

// later gives Later a function, which it runs on a goroutine.
func (t *tally) later() {
	logger := t.logger
	t.store.Later(func(name string) {
		if logger != nil {
			logger.Print(name)
		}
	})
}

// wrap gives Wrap a function, which it keeps in a literal.
func (t *tally) wrap() {
	logger := t.logger
	t.store.Wrap(func(name string) {
		if logger != nil {
			logger.Print(name)
		}
	})
}

// pass gives Pass a function, which it passes to another object's method.
func (t *tally) pass() {
	logger := t.logger
	t.store.Pass(func(name string) {
		if logger != nil {
			logger.Print(name)
		}
	})
}

// sweep gives Sweep a function, which it passes on through an interface.
func (t *tally) sweep() {
	logger := t.logger
	t.store.Sweep(func(name string) {
		if logger != nil {
			logger.Print(name)
		}
	})
}

// countOn calls a method with a pointer receiver on a counter the box
// holds, which changes it.
func (t *tally) countOn() {
	logger := t.logger
	t.count.Each(func() {
		if logger != nil {
			logger.Print("count")
		}
	})
}

// visitNil calls a value method through a nil pointer, which Go
// dereferences first.
func (t *tally) visitNil() {
	logger := t.logger
	var n *rows.Counter
	n.Visit(func() {
		if logger != nil {
			logger.Print("visit")
		}
	})
}

// visitCell calls it through a pointer to a counter.
func (t *tally) visitCell() {
	logger := t.logger
	n := new(rows.Counter)
	n.Visit(func() {
		if logger != nil {
			logger.Print("visit")
		}
	})
	t.n = 1
}

// wrapped holds a counter through an embedded pointer, which is nil.
type wrapped struct{ *rows.Counter }

// visitWrapped calls Visit through the wrapper, which Go stops at.
func (t *tally) visitWrapped() {
	logger := t.logger
	var w wrapped
	w.Visit(func() {
		if logger != nil {
			logger.Print("visit")
		}
	})
}

// clock reads the time; realClock, its one type in the package, reads it
// from time.Now.
type clock interface{ Now() time.Time }

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

// waitingClock embeds a clock and adds a method of its own, so its Now is
// the Now of the clock it holds.
type waitingClock struct{ clock }

func (waitingClock) Wait() {}

// stepper is a clock whose one type steps a time it holds.
type stepper interface{ Tick() time.Time }

type steppedClock struct{ at time.Time }

func (c *steppedClock) Tick() time.Time {
	c.at = c.at.Add(time.Second)
	return c.at
}

type config struct{ now func() time.Time }

// configure sets the clock a config holds from an interface's method, or
// time.Now, as code the scenario does not run composes it.
func configure(c clock, cfg *config) {
	if c != nil {
		cfg.now = c.Now
		return
	}
	cfg.now = time.Now
}

// withClock gives NewManager the clock the box's config holds.
func (t *tally) withClock() {
	t.manager = rows.NewManager(t.cfg.now)
	t.done = true
}

// withCounting gives NewManager a clock that counts its reads in the box.
func (t *tally) withCounting() {
	t.manager = rows.NewManager(func() time.Time {
		t.seen++
		return time.Time{}
	})
}

// withStepper gives NewManager a clock that steps a time it holds.
func (t *tally) withStepper() {
	var s stepper = &steppedClock{}
	t.manager = rows.NewManager(s.Tick)
}

// withNow gives NewManager time.Now.
func (t *tally) withNow() {
	t.manager = rows.NewManager(time.Now)
	t.done = true
}

// withReal gives NewManager the Now of a clock of the package.
func (t *tally) withReal() {
	t.manager = rows.NewManager(realClock{}.Now)
	t.done = true
}

// withNilClock gives NewManager the Now of a nil clock, which Go stops at.
func (t *tally) withNilClock() {
	var c clock
	t.manager = rows.NewManager(c.Now)
}

// withKeeper gives NewKeeper the config's clock, which it keeps as it is,
// nil or not.
func (t *tally) withKeeper() { t.keeper = rows.NewKeeper(t.cfg.now) }

// freshCounting sets the config's clock through a pointer to it, where the
// check does not see what it is set to.
func freshCounting() *tally {
	t := fresh()
	p := &t.cfg.now
	*p = func() time.Time {
		t.seen++
		return time.Time{}
	}
	return t
}

// withNilKeeper gives NewKeeper a nil clock, which it keeps as it is.
func (t *tally) withNilKeeper() { t.keeper = rows.NewKeeper(nil) }

// withLoose gives NewLoose time.Now, whose default may be nil.
func (t *tally) withLoose() { t.loose = rows.NewLoose(time.Now) }

// withInterface gives NewManager the Now of a clock held in an interface,
// a method value of an interface, which the check does not read.
func (t *tally) withInterface() {
	var c clock = realClock{}
	t.manager = rows.NewManager(c.Now)
}

// withHolder gives NewHolder the config's clock as an any.
func (t *tally) withHolder() { t.holder = rows.NewHolder(t.cfg.now) }

// clockedWrap holds a Clocked through an embedded pointer, which is nil.
type clockedWrap struct{ *rows.Clocked }

// useWrapped gives Use a clock through the wrapper, which Go stops at.
func (t *tally) useWrapped() {
	var w clockedWrap
	w.Use(time.Now)
}

// mapNames gives Map a literal that reaches nothing outside itself: it
// parses each name with a library function, and gives a number back, as a
// scan of a row into a value of the literal's own does.
func (t *tally) mapNames() {
	vals, _ := t.store.Map(func(name string) (int, error) {
		n, err := strconv.Atoi(name)
		if err != nil {
			return len(name), nil
		}
		return n, nil
	})
	t.n = len(vals)
	t.done = true
}

// everyMissing gives AllMatch, which passes the literal on to itself,
// one that only asks what type each branch is.
func (t *tally) everyMissing() {
	t.n = 0
	if rows.AllMatch(rows.Failed(), func(e error) bool {
		switch e.(type) {
		case *rows.Missing:
			return true
		}
		return false
	}) {
		t.n = 2
	}
	t.done = true
}

// mapCounted gives Map a literal that counts the names in the box.
func (t *tally) mapCounted() {
	_, _ = t.store.Map(func(name string) (int, error) {
		t.seen++
		return len(name), nil
	})
}

// mapLocal gives Map a literal that counts the names in a variable of the
// function, which the function then stores in the box.
func (t *tally) mapLocal() {
	count := 0
	_, _ = t.store.Map(func(name string) (int, error) {
		count++
		return len(name), nil
	})
	t.n = count
}

// mapPackage gives Map a literal that calls a function of the package.
func (t *tally) mapPackage() {
	_, _ = t.store.Map(func(name string) (int, error) { return parse(name), nil })
}

// parse gives the length of name.
func parse(name string) int { return len(name) }

// everyFormatted gives AllMatch a literal that calls Error on each
// branch, which may be a failure, whose Error the package declares.
func (t *tally) everyFormatted() {
	t.done = rows.AllMatch(rows.Failed(), func(e error) bool { return e.Error() != "" })
}

// everyKept gives EveryKept, which keeps what it is given, a literal that
// only asks what type each branch is.
func (t *tally) everyKept() {
	t.done = rows.EveryKept(rows.Failed(), func(e error) bool {
		_, missing := e.(*rows.Missing)
		return missing
	})
}

// mapDivided gives Map a literal that divides by a name's length, which
// stops the program at an empty name.
func (t *tally) mapDivided() {
	_, _ = t.store.Map(func(name string) (int, error) { return 10 / len(name), nil })
}

// mapIndexed gives Map a literal that reads a name's first byte, which
// stops the program at an empty name.
func (t *tally) mapIndexed() {
	_, _ = t.store.Map(func(name string) (int, error) { return int(name[0]), nil })
}

// shout gives r in upper case, as a function of the package a library may
// run.
func shout(r rune) rune { return r - 32 }

// mapShouted gives Map a literal that hands strings.Map a function of the
// package to run on each rune.
func (t *tally) mapShouted() {
	_, _ = t.store.Map(func(name string) (int, error) { return len(strings.Map(shout, name)), nil })
}

// sink counts the writes it takes in the box's package.
type sink struct{}

var sunk int

func (*sink) Write(p []byte) (int, error) {
	sunk++
	return len(p), nil
}

// mapSunk gives Map a literal that hands io.WriteString a sink of the
// package, whose Write counts in a variable of the package.
func (t *tally) mapSunk() {
	_, _ = t.store.Map(func(name string) (int, error) { return io.WriteString(new(sink), name) })
}

// reportSprinted gives Report a literal that formats the error Report
// passes on, a failure of the package whose Error counts its calls.
func (t *tally) reportSprinted() {
	t.store.Report(failure{}, func(name string, err error) { _ = fmt.Sprint(err) })
	t.n = errorCalls
}

// bufKey keys the box's bytes in a context.
type bufKey struct{}

// visitCleared gives Visit a context that holds the box's bytes, and a
// literal that takes them back out of it and clears them.
func (t *tally) visitCleared() {
	rows.Visit(context.WithValue(context.Background(), bufKey{}, t.buf), func(ctx context.Context) {
		if b, ok := ctx.Value(bufKey{}).([]byte); ok {
			clear(b)
		}
	})
}

// reportReturned gives ReportReturned a literal that gives back the
// failure of the package it is given, which ReportReturned formats.
func (t *tally) reportReturned() {
	_ = rows.ReportReturned(failure{}, func(e error) error { return e })
	t.n = errorCalls
}

// reportAsserted gives ReportReturned a literal that gives back the error
// it is given under the name a type assertion binds.
func (t *tally) reportAsserted() {
	_ = rows.ReportReturned(failure{}, func(e error) error {
		if x, ok := e.(interface {
			error
			Unwrap() error
		}); ok {
			return x
		}
		return nil
	})
}

// reportSwitched gives ReportReturned a literal that gives back the error
// it is given under the name a type switch binds.
func (t *tally) reportSwitched() {
	_ = rows.ReportReturned(failure{}, func(e error) error {
		switch x := e.(type) {
		case nil:
			return nil
		default:
			return x
		}
	})
	t.n = errorCalls
}
