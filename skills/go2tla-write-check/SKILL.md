---
name: go2tla-write-check
description: Write or change a go2tla model check, a Go test that tries every order in which concurrent callers can run. Use when the user asks for a model check, a TLA+ check or proof that callers cannot interleave badly in Go, when editing a `go2tla.Scenario` or `go2tla.Model`, or when Go code reads shared state under a lock, lets go, and acts on what it read. Ordinary unit tests, benchmarks and data races (`go test -race`) are outside it.
---

# Write a go2tla check

A check names callers that run your real functions, and a rule. go2tla tries every order of their lock, atomic and channel operations and fails with the steps that break the rule.

A pass means little by itself, because a scenario that never reaches the interesting state passes too. So a check is finished when it **names the states it must reach**, and when it has **failed on purpose** once, to show that the protection is what keeps the rule. A check that finds a bug still needs the opposite: [show that it can pass](#8-run-it).

Write one where a rule spans more than one step of overlapping callers: check then act, a lease or version that can go stale, two locks, a close that races a send. A rule that lives inside one critical section, or in SQL or a remote service, needs an ordinary test.

## 1. Install

```sh
go get -tool go.kenn.io/go2tla/cmd/go2tla
go tool go2tla doctor
```

When the checker is missing, `doctor` prints the version to pin and how. Done when it prints a version and a path.

The documentation of the version you have is on disk. This prints its directory:

```sh
go list -m -f '{{.Dir}}' go.kenn.io/go2tla
```

`docs/reference.md` there is long. List its headings with `grep -n '^##'` and read the section you need: "Rules in Go", "Stubs", "Sampled results" or "What a scenario reads".

## 2. State the question

Write one sentence that says who overlaps, what they share, and which outcome is forbidden. Take the rule from what the code promises (its comments, its errors, the user), not from what the code does. Done when every caller in it is a function in the code and the forbidden outcome can be computed from fields.

## 3. Choose the function

```sh
go tool go2tla scan ./shop
go tool go2tla inspect shop/shelf.go shelf.reserve
```

`scan` takes one directory or file, reads everything below it, and lists the functions that take a lock themselves. `inspect` takes a function or `Type.method`, without the package. The function to check is often a caller of the ones `scan` lists, the one that does two locked things in a row. Check what production calls, from the outermost function you can.

## 4. Write the scenario

The test belongs to the same package as the code (`package shop`, not `shop_test`) and its name starts with `TestGo2tla`. For this code:

```go
// shop/shelf.go
package shop

import "sync"

type shelf struct {
	mu   sync.Mutex
	left int
}

// reserve takes one item. It reports false when none is left.
func (s *shelf) reserve() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.left == 0 {
		return false
	}
	s.left--
	return true
}
```

the whole check is:

```go
// shop/shelf_go2tla_test.go
package shop

import (
	"testing"

	"go.kenn.io/go2tla"
)

// sale is a shelf and what each caller was told.
type sale struct {
	shelf    *shelf
	ann, bob bool
}

func soldOnce(s *sale) bool   { return !(s.ann && s.bob) }
func bobRefused(s *sale) bool { return go2tla.Done("Bob") && !s.bob }

func TestGo2tlaReserve(t *testing.T) {
	check := go2tla.Scenario[*sale]{
		// One item for two callers, so that they compete.
		Setup: func() *sale { return &sale{shelf: &shelf{left: 1}} },
		Actors: map[string]func(*sale){
			"Ann": func(s *sale) { s.ann = s.shelf.reserve() },
			"Bob": func(s *sale) { s.bob = s.shelf.reserve() },
		},
		Rules: map[string]func(*sale) bool{"SoldOnce": soldOnce},
		// Bob can come second and be refused.
		Reached: map[string]func(*sale) bool{"BobRefused": bobRefused},
	}
	check.Verify(t)

	// Control: the same code, letting go of the lock between look and take.
	check.Actors = map[string]func(*sale){
		"Ann": func(s *sale) { s.ann = s.shelf.reserveRelocked() },
		"Bob": func(s *sale) { s.bob = s.shelf.reserveRelocked() },
	}
	t.Log(check.ExpectViolation(t, "SoldOnce"))
}

func (s *shelf) reserveRelocked() bool {
	s.mu.Lock()
	left := s.left
	s.mu.Unlock()
	if left == 0 {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.left--
	return true
}
```

- **Setup** starts one step from the limit: one item left, one slot free, a lease about to change hands. Two callers with room for three can never break a limit of three.
- **Actors** call the real functions. A result, or a moment such as "the lease was still mine when I sent", goes into a field of your own struct on the next line. In the model no other caller runs between the function's final `Unlock` and that line.
- **Rules** and **Reached** may use comparisons, fields, map entries, `&&`, `||`, `!`, `go2tla.Done` and `go2tla.All`. Arithmetic and an index into a slice are refused, so record the value in a field from the actor.
- The functions are read, never run. Write each literal on its own line. A literal may not use a variable of the function around it, so a helper that takes the function under test as a parameter is refused. Share a scenario as above: keep `check` and replace its `Actors` or `Rules`.

Use `go2tla.Model`, with a hand-written TLA+ contract, only when a `Scenario` still refuses the function after you have tried stubs and a smaller function. `docs/adopting.md` walks through one.

## 5. Look at every library call

List the calls out of the package that the actors reach. go2tla does not run them. It refuses some and names the stub to add. For the rest it **samples** the result: a signed integer is -1, 0 or 1 (row counts too), a string is empty or one made-up text (what `fmt.Sprint` returns too), a context never ends. A branch such as `n >= 10` is then never taken, and the check passes without it:

```go
// shop/bulk.go
package shop

import "strconv"

type bulk struct{ shelf, asked int }

func (b *bulk) order(quantity string) {
	n, err := strconv.Atoi(quantity)
	if err == nil && n >= 10 {
		b.asked = n
	}
}
```

```go
// shop/bulk_go2tla_test.go
package shop

import (
	"testing"

	"go.kenn.io/go2tla"
)

func TestGo2tlaBulk(t *testing.T) {
	check := go2tla.Scenario[*bulk]{
		Setup:  func() *bulk { return &bulk{} },
		Actors: map[string]func(*bulk){"Ann": func(b *bulk) { b.order("12") }},
		Rules:  map[string]func(*bulk) bool{"NeverAsked": func(b *bulk) bool { return b.asked == 0 }},
	}
	check.Verify(t) // Passes, and is wrong: Go sets asked to 12.

	check.Stubs = map[string]any{
		"strconv.Atoi": func(string) (int, error) { return 12, nil },
	}
	check.ExpectViolation(t, "NeverAsked")
}
```

Done when each result that a branch or the rule depends on has a stub that returns the value that matters, or you can say why the sample is enough. A stub keeps the writes and errors the rule depends on, and never replaces the code whose order you are checking.

## 6. Show that it is reached

Name in `Reached` each state the rule is about: the second caller refused, the recheck losing, the heavy branch taken. The check fails and names every state that no order of the callers comes to. `Reached` works only beside `Rules`. With a `Contract`, claim the opposite of the state as a rule and expect that rule to fail.

A state the scenario starts in is reached too, so name what a caller did: `go2tla.Done("Bob") && !s.bob`, not `!s.bob`. A condition is read in the states before it is met as well, so ask `s.lease != nil` before you read through `s.lease`.

Done when the check passes with a name for each such state.

Then read what the check did not test. Where the rules hold, `Verify` logs it, and `go test` shows the log only with `-v`. So run a new or changed check once with `-v` and read it, also in a repository whose make target or CI runs without `-v`. With `&shelf{}` in the `Setup` of step 4, which forgets the item, nobody is ever served, and `SoldOnce` still passes. The code shows why:

```text
go2tla: the rules hold, but these conditions only ever went one way:
  shelf.go:15:5  s.left == 0  is never false
```

Without the line of Ann in `Actors`, the rule is about a sale that no caller makes:

```text
go2tla: the rules hold, but these parts of them read the same values in every state, or were never reached:
  s.ann  is false wherever the rule reads it here, and no caller sets it
    SoldOnce  shelf_go2tla_test.go:16:42  never came to  s.bob (16:51)
```

- **Parts of the rules**: a cause, and below it each place in a rule where it holds. "Never came to" means that no state got as far as the conditions behind it. Any other line has a condition that read the same values each time. The pass says little about these conditions; the rest of the rule may be at work. If a line is about a state you mean to check, change `Setup` or the callers until the rule gets there. If the code writes a count and restores it in one step, no state shows it: record the moment in a field of your own, as in step 4, or let the rule read a value that is there between two steps. A state that this scenario leaves out on purpose needs no change. The log stays silent where it is in doubt, so no line does not mean that a rule was tested.
- **Only one way**: the check says nothing about the code on the other side. If a rule depends on that code, change `Setup`, the callers or a stub until both ways are taken.

Each list is cut after ten lines, and some conditions are only counted. `GO2TLA_ONE_WAY=all` shows them all. The list says which way a condition went, not that the callers met there, so it does not replace `Reached`. Where a state is missed, look here first for the reason.

## 7. Add the control

Run the same scenario on a copy of the function that differs in one thing, its protection **weakened**, and expect the real rule to fail. Give up the lock after the look and take it back for the write, or leave out the recheck.

Keep every access under the lock. go2tla switches callers only at a lock, atomic or channel operation, so code with no lock at all is one step and passes. For the same reason a check does not see a data race: run `go test -race` on a test that makes the real calls at the same time.

Done when `ExpectViolation` passes with the real rule's name, and the trace has the overlap you described in step 2.

## 8. Run it

```sh
go test -count=1 -v -run '^TestGo2tla' ./shop
```

The indented lines under a step say what it changed. If the check fails, skips or stops, use the go2tla-check-result skill.

Done when you have read the result of every test in its final form, the control included. A run that is still queued or in the background has no result, so wait for it before you report.

If the real function breaks the rule, you have found a bug, and that test stays red until the code is fixed. Show in a second test that the scenario can pass: `Verify` it on a copy with the missing protection put back, and keep the `Reached` of step 6 in it. Once the code is fixed, drop that copy and keep the old form as the control.

In CI the ordinary `go test ./...` runs the check. The first check fetches the checker from github.com, so the job needs no step for it. With `CI` set a test without a checker fails, and elsewhere it skips and the package still says `ok`.

## 9. Say what it proves

Report the callers, the setup and the rule, then the limits that apply here:

- It covers these callers, once each, from this setup. A third caller or another start is not covered.
- It assumes no data race.
- Stubbed calls do what the stub says. Other library results are samples.
- A callback that a library keeps and runs later is not run, and a timeout never passes.

Write "holds in every order of these callers", not "is free of races".
