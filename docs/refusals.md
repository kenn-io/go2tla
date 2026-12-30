# When a scenario refuses a function

Start with the last part of the message. It tells you whether you can give the
call a stub. The first location points to the call. A second location can show
which write the check found inside the callee.

## Add a stub under the quoted name

```text
outside.go:327:29: lib.Fill is outside the package the check reads, and is given b.names, a []string, which lib.Fill writes into through its parameter xs at lib.go:73, so the check cannot know what it holds after: add a stub for it, "lib.Fill", to the scenario's Stubs
```

Here [the caller](../internal/scenarios/outside/outside.go#L327) passes a slice
to [a helper that replaces its first element](../internal/scenarios/outside/lib/lib.go#L73).
Use the exact key `"lib.Fill"` in the scenario’s [Stubs](reference.md#stubs).
Give the stub the same parameters and results as the function. For a scenario
named `s`, this stub preserves the write the rule depends on.

```go
s.Stubs = map[string]any{
    "lib.Fill": func(xs []string) { xs[0] = "x" },
}
```

## Wrap a variadic call in a function with fixed parameters

```text
libreads.go:320:32: keys.Redefine is outside the package the check reads, and is given s.reasons, a []string, which keys.Redefine writes into through its parameter reasons at define.go:30, so the check cannot know what it holds after: call it from a function of the package with fixed parameters, and give that function a stub
```

A stub cannot take a variable number of arguments. In [this call](../internal/scenarios/libreads/libreads.go#L320),
replace `keys.Redefine("x", s.reasons...)` with `setReason("x", s.reasons)`.
Define the helper in the caller’s package. Only the helper expands the slice.

```go
func setReason(name string, reasons []string) {
    keys.Redefine(name, reasons...)
}
```

In the test, stub the helper by its local name. Like
[the original function](../internal/scenarios/libreads/keys/define.go#L30),
this stub updates the caller’s first element.

```go
s.Stubs = map[string]any{
    "setReason": func(name string, reasons []string) { reasons[0] = name },
}
```

## Name a stub as the call is named

```text
names_test.go:14:1: the stub "feed.Stream.Recv" names no function, method or function variable of the package or of a package it uses, so it stands in for no call: name a stub as a refusal names the call; the check reads a call of "feed.Stream[event].Recv"
```

A stub runs only where the check reads a call under the stub's name. In
[this call](../internal/scenarios/stubs/names.go#L22), `Recv` is a method of
`feed.Stream[event]`, so the name holds the type argument. Use the name the
message quotes last. Where the message says the call's types go between the
brackets, write them in place of the type parameters.

```go
s.Stubs = map[string]any{
    "feed.Stream[event].Recv": func(*feed.Stream[event]) (event, error) { return event{n: 7}, nil },
}
```

The location is the stub's function. A stub whose name is that of a function
the scenario does not call is not refused, so several scenarios can share one
map of stubs.

## List a function in the literal of its slice

```text
the value holds a function the check did not see the package make, at funcslices.go:285:3: the check knows a function a slice holds only where a slice literal lists the function itself, so list it there, or call it by its name
```

[This loop](../internal/scenarios/funcslices/funcslices.go#L285) calls each
function of a slice, and `append` put the last one in. The check runs the
functions the literal lists and stops at that one, with nothing proven. Write
the slice as one literal.

```go
runs := []func(){s.one, s.two, s.three}
```

Where the function is in the slice only some of the time, call it by its name
after the loop.

## Recognize a limit

```text
refused.go:26:9: c.again (counter.again) is already running, and a scenario check does not read a function that reaches itself
```

In [this example](../internal/scenarios/defers/refused.go#L26), the scenario
would have to follow a recursive call. If your rule depends on the recursion
itself, keep testing that behavior in Go. A stub would check only the behavior
you supplied. See [what a scenario reads](reference.md#what-a-scenario-reads).
