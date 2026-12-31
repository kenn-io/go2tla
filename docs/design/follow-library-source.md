# Following library source in a Scenario

Set `Scenario.FollowLibrarySource` to true to read supported library
functions in a check with Go rules. It defaults to false. A TLA+ contract,
`Generate`, `SourceScenario` and the separate `Model` API keep their usual
dispatch. The [reference](../reference.md#following-library-source) lists
supported calls and examples.

**Once the checker follows a call, any sample or approximation in the
scenario stops generation.** Even an unrelated actor can cause a refusal.
This is the main tradeoff when enabling the option.

## What shipped

* **Stages 0 and 1.** [Boundary tests](../../internal/scenarios/boundary)
  compare checks with Go. One build graph supplies types and positions.
  Short stub names resolve against packages the scenario's package calls
  or imports. Use an import path to distinguish ambiguous names.
* **Stage 1b.** The checker records uncertainty as it lowers
  each operation. A failed expansion cannot fall back to sampling.
* **Stage 2.** Direct and stored calls to closed leaves such as
  [uuid.Nil](../../internal/scenarios/boundary/boundary_test.go#L255)
  can return an exact value without a stub. These functions have no
  receiver, type parameters or arguments. Their single return supplies an
  integer or string literal or an empty array or struct literal of supported
  scalars. A body that reads a variable or calls a helper does not qualify
  as a leaf.
* **Stage 3.** The checker reads value methods of structs whose
  fields are all private, non-embedded booleans, integers or strings.
  It follows a matching constructor only if the scenario uses an unstubbed
  value method. It refuses stored method values and unsupported operations
  such as string slicing.
* **Stage 3b.** A followed body uses its own package's types and
  facts. The checker can specialize generic receivers and link heap
  objects through field addresses. It refuses library code that needs
  unsupported facts, including closures, addresses of locals, package
  variables and interface calls.
* **Stage 4.** The checker reads the HashiCorp LRU cache's
  `New`, `Add` and `Get` for boolean, integer or string keys and values.
  The capacity must be constant at the call. Other operations on a cache
  held field by field, including `Contains` and `NewWithEvict`, need a stub.

### How the checker selects a body

The [loader](../../internal/engine/bodies.go#L191) reads the scenario's module from source
and normally gets library types from Go export data. When a candidate needs
a body, [compilation restarts](../../internal/engine/scenario.go#L165) with that package and
its importers checked from source. This keeps one identity for each type
without type-checking every dependency's source up front.

An explicit stub takes precedence over [selection](../../internal/extract/admission.go#L32).
An unselected call keeps ordinary dispatch, subject to checks on writes
and shared objects. Once selected, the checker must read the body or refuse.
A nested call needs a readable body, a supported operation or a binding.

For example, [RowsAffected](../../internal/scenarios/follow/follow_test.go#L58)
reads the private string that `pgconn.NewCommandTag` stored. The parser
handles nine digits. A tenth takes its multiplier past the checker's
32-bit range and ends the search as `Unfinished`.

The [cache](../../internal/scenarios/follow/cache_test.go#L57) needs one
representation for its map, linked list and lock. Every call taking or
returning a type [held field by field](../../internal/extract/opening.go)
must be followed, bound or refused. A constant argument or nil callback
can rule out a branch. The [generated guard](../../internal/extract/pruning.go#L147)
ends the search as `Unfinished` if that branch would run.

### Why an unrelated sample matters

Suppose two calls both return 2 in Go. Following one while sampling the
other from −1, 0 and 1 would prove they differ. Checking only direct
comparisons misses values passed through shared storage or control flow.

A single call site can run several functions. The checker records each
target's behavior during lowering, including calls through function values.
It remembers the [first followed call and first approximation](../../internal/extract/origins.go).
It checks the whole scenario, including setup, actors, goroutines and rules.
It does not try to prove independence. In [this test](../../internal/scenarios/boundary/origins_test.go#L233)
a second actor writes only a field the rule never reads. Generation still
refuses until a stub supplies the sampled result.

Exclusive mutex locking, `sync.Once.Do` and `sync.OnceFunc` do not themselves
introduce uncertainty. The callback still counts. Reader and Try locks
beside a followed value cause a refusal.

## Separate work

* **Writes through library calls.** The [source of the function](../reference.md#what-a-library-call-may-write)
  says what a call may write, whether or not following is enabled. With
  following enabled, [the type checks](../../internal/extract/writes.go)
  also refuse unknown calls into another module that can reach scenario
  memory. They can go once the source analysis has proven itself.
* **The machine's clock.** Times and durations are [computed exactly](../reference.md#times-and-the-clock),
  and count as followed values do. `time.Now` stays a guess: a check that
  follows library source needs a stub for it.
* **Closure capture and caller timeout.** The [capture](../../internal/scenarios/boundary/boundary_test.go#L64)
  and [timeout](../../internal/scenarios/boundary/boundary_test.go#L148)
  tests still record cases where the ordinary model proves the opposite
  of what Go does.
