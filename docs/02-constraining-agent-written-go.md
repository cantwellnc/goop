# Constraining Agent-Written Go: Effects as Data, a Restricted Subset, and Conditional Guarantees

Dec 11, 2026 · @Daniel

## Bottom line

You can stay in Go and still get formal guarantees about agent-written code, if you shrink what the agent writes to small pure functions inside a human-owned scaffold and have a checker reject everything else. The guarantees are conditional: they hold if the model of Go, the trusted packages and the checker are correct.

- **Shape.** Agent code is a pure step function, `State × Event → State × []Effect`, so state and retries are built in. It returns *effects* drawn from a closed vocabulary (`Log`, `Query`, `Send`, and so on). A small trusted interpreter performs them, persists the state, applies retry policy and feeds each outcome back as an event.
- **Variability.** A closed combinator library (`Map`, `Filter`, `Fold`), fixed signatures, one formatter and linter config, and sampling plus differential testing leave the agent fewer ways to write the same thing.
- **Restriction.** One analyzer defines "the subset": no panics, no raw loops or recursion, no goroutines, no ambient authority, no `reflect`, `unsafe` or cgo, and no extraction of PHI outside trusted code.
- **Compatible with the PHI work.** The earlier PHI container, typed sinks and checker rules carry over unchanged. Effects-as-data turns the PHI denylist into an allowlist and makes those rules cheaper to apply.
- **Stronger tiers when needed.** NilAway as a nil net, Gobra for proofs on a critical core, Dafny or CEL for logic that must be total, and a sandbox as the runtime backstop.

## The design: pure core, effects as data

Agent-written code can only return values; it cannot perform actions. Anything that touches the outside world is described as an `Effect` value and carried out later by trusted code. This is my proposed design, built on the PHI prototype from the earlier review.

Three parts:

1. **Effect vocabulary (trusted).** A closed sum type. Constructors take typed fields only, never `any`, and PHI-bearing fields use the `Sensitive[T]` container.
2. **Agent step function (untrusted).** A fixed signature, `func(State, Event) (State, []Effect)`. Pure and total, with no I/O, globals or goroutines. A stateless task is the special case where `State` is empty.
3. **Interpreter (trusted).** Owns the loop: it persists `State`, runs the effects, feeds each outcome back as an `Event`, and enforces retry policy and budgets. Each sink decides between the real value and the default from the value's policy and the sink's identity, as in Jeeves-style concretization.

&#91;embedded content: effects-as-data architecture · 1 checker, 4 stages\]

The analyzer gates the agent function; the effect list is the only thing that crosses into trusted code.

```go
// trusted: effects.go
type Effect interface{ isEffect() }

type Log struct {
    Msg    string
    Fields []sinklib.Field // typed; PHI only via sinklib.PHI(...)
}
type Query struct {
    Name  string
    Retry RetryPolicy // enforced by the interpreter, not by agent code
}

type Event interface{ isEvent() }
type Start struct{ Patient Patient }
type Result struct{ Name string; Labs Labs }
type Failed struct{ Name string } // delivered only after retries are exhausted

// untrusted: agent package, checked by the analyzer
type State struct {
    Phase   Phase
    Patient Patient // PHI fields are phi.Sensitive[...]
}

func Step(s State, ev Event) (State, []Effect) {
    switch ev := ev.(type) {
    case Start:
        s.Patient, s.Phase = ev.Patient, AwaitingLabs
        return s, []Effect{Query{Name: "labs", Retry: StandardRetry}}
    case Result:
        s.Phase = Done
        return s, []Effect{Log{Msg: "labs received", Fields: []sinklib.Field{
            sinklib.Str("ward", s.Patient.Ward),
            sinklib.PHI("name", s.Patient.Name), // shows [withheld] in logs
        }}}
    case Failed:
        s.Phase = Escalated
        return s, []Effect{Log{Msg: "labs unavailable"}}
    }
    return s, nil // an exhaustiveness linter rejects a missing case
}
```

**Why this shape.** The agent has a single way to affect anything, so the set of possible behaviors is the effect vocabulary, which humans write and review. Pure functions also verify modularly: the checker can analyze each function alone, because it has no hidden state or callees outside the vocabulary and the combinator library.

**State and retries are part of the design.** The step function and the interpreter handle them; they are not bolted on:

- **State** is a typed, serializable value passed in and returned by each step. PHI inside it stays `Sensitive[T]`, and saving or loading it is trusted code.
- **Retries** are policy the interpreter enforces (attempt limit, backoff, deadline), declared on the effect, as in `Query{..., Retry: StandardRetry}`. The agent sees only the final `Failed` event and decides what to do next. It never loops.
- **Idempotency.** The interpreter derives an idempotency key from the workflow ID and step number, so a retried effect is not applied twice downstream.
- **Replay.** Because each step is pure, the interpreter can rebuild `State` after a crash by replaying the event log.
- **Concurrency.** Fan-out is an effect (`Parallel`) that the interpreter runs. Agent code stays single-threaded.
- **Bounds.** Each step terminates and is total under the subset rules. The workflow as a whole is bounded by interpreter budgets (maximum steps, attempts and wall-clock time), so the guarantee is per-step termination plus an enforced budget, not liveness.

**Cost.** The trusted base now includes a small workflow runtime: a state store, an event log, timers and schema versioning for `State`. That is the main price of this shape, and the part to review most carefully or verify.

## Reducing variability of generated code

The goal is fewer distinct programs that satisfy a given task, so there is less to check and less that can go wrong. These are my proposals; none are tested on real agents yet.

- **Closed combinator library.** Provide `Map`, `Filter`, `Fold`, `GroupBy` and similar, each with a documented cost, and ban raw loops and recursion in agent packages. Most task variation then collapses into a choice of combinators, and termination and a resource bound follow by construction.
- **Fixed signatures and a typed spec.** Generate against a function signature, a docstring-level contract and property tests, not against a free-form prompt. The scaffold owns packaging, wiring and naming.
- **One canonical style.** Pin one `gofmt` and one linter configuration, and ban alternative idioms the subset doesn't need (for example, no `else` after `return`, no named returns). Fewer legal spellings means fewer surprises in review.
- **Normalize and compare samples.** Generate several candidates, canonicalize each through `go/ast` (consistent naming, sorted declarations), and discard duplicates. Differential-test the remainder against a reference implementation or against each other, and escalate disagreements to a human.
- **Small units.** Each function is small enough to review in one screen. A function the agent can't express within the vocabulary is a prompt to extend the vocabulary through review, not to loosen the checker.

**What this does not do.** It narrows the output space but does not prove anything by itself. The guarantees in the next sections come from the analyzer and the trusted base, and variability reduction mainly makes the analyzer's job cheaper and its error messages more predictable.

## The restricted subset

One `go/analysis` pass would define "the subset" and run on every save, commit and CI build. Only the PHI rules exist as a prototype so far; the rest are proposals.

| Rule | Property it protects | Enforced by | Status |
| --- | --- | --- | --- |
| No package-level mutable variables, no `init` | Purity, determinism | Analyzer | Proposed |
| No pointer or nilable types in agent signatures; use value types and `Option[T]` | Nil-dereference freedom | Analyzer, with NilAway as a second net | Proposed |
| No `panic`, unchecked indexing, unchecked type assertions, or raw `/` and `%`; use total helpers | Crash freedom | Analyzer | Proposed |
| Loops only as `range` over finite values or via combinators; no recursion | Termination, time bound | Analyzer | Proposed |
| No `go` statements, channels or `sync` | No data races, determinism | Analyzer | Proposed |
| Allocation only through library helpers that take explicit size caps | Memory bound | Analyzer | Proposed |
| Imports limited to the effect vocabulary and combinator packages | No ambient authority, closed effects | Analyzer, plus a capability baseline from Capslock and capcheck | Proposed |
| No `reflect`, `unsafe`, `plugin`, cgo or `go:linkname` | Closes the escape hatches | Analyzer import and directive ban | Prototype covers the imports |
| PHI-bearing types never erased, passed to external packages, revealed or concretized outside trusted code (PHI001 to 004) | No PHI egress | `phicheck` | Prototype |
| Verifier, allowlist and trusted packages are not editable by the agent | The assumption everything else rests on | CODEOWNERS or a separate repository, CI run from the protected branch | Process |

**Integer overflow.** Go integers wrap silently, which is not a crash but can break a resource bound. The subset should use checked-arithmetic helpers or bounded integer types wherever a size or count feeds a bound.

**Error format.** Each rule reports file, line, column, rule code and a one-line fix, so an agent can correct itself from the message alone.

## Relationship to the PHI work

This design absorbs the earlier PHI prototype as one layer of the checker; nothing from it is discarded. The earlier work is in the doc *Static PHI-Leak Guarantees for LLM-Written Go: Literature Review*.

| PHI prototype piece | Role in this design |
| --- | --- |
| Typed sink library (`sinklib`) | Becomes the effect vocabulary: `Log` and `Show` effects whose constructors take typed fields. The interpreter calls the real sinks. |
| `Sensitive[T]` container with policy and default | Unchanged. It lives in the trusted package, and PHI-typed fields only appear on effect constructors. |
| PHI001 (PHI to an external function) | Largely subsumed: agent packages import only the vocabulary and combinators, so there is no external function to pass PHI to. |
| PHI002 (type erasure) | Still needed. Converting a PHI value to `any` or a type parameter hides it from every later check. |
| PHI003 and PHI004 (`Reveal`, `Concretize`, `reflect`, `unsafe`) | Unchanged, and folded into the general escape-hatch ban. |
| Restricted ingestion (`phi.New`) | Fits naturally: only trusted adapters construct PHI-bearing input types. |

**What changes.** The PHI work was a denylist: these things must not reach `fmt` or `slog`. Effects-as-data is an allowlist: agent code can only produce these values. An allowlist is the stronger posture and makes the denylist rules cheaper to check. It also removes much of the prototype's known per-package limit, since agent code no longer makes arbitrary cross-package calls.

**What stays PHI-specific.** An allowlist does not stop an agent from placing PHI into a legal but wrong effect, for example by building a `Log` effect from a raw string it extracted from a PHI value. The container, the no-extraction rule and the ingestion restriction remain the core of the PHI guarantee. Effects-as-data narrows the surface and does not enforce the PHI policy itself.

## What the guarantee says

The claim has the form: if every assumption below holds, then agent code accepted by the checker cannot leak PHI, crash on a nil dereference or an unchecked panic site, or exceed its declared time and memory bounds. Keeping the assumptions in a file in the repository makes the claim auditable.

| # | Assumption | What breaks it |
| --- | --- | --- |
| 1 | The Go compiler and runtime implement the language semantics the rules rely on | A compiler or runtime bug |
| 2 | The trusted packages (`phi`, the effect vocabulary, the interpreter, the combinators) meet their specifications | A bug or leak inside trusted code, which the checker does not examine |
| 3 | The checker is sound for its rules: every program it accepts has the protected properties | A rule with a hole, such as the generic-erasure gap the prototype missed at first |
| 4 | The agent cannot modify the checker, its allowlist or the trusted packages | A permissive repository setup, or CI that runs the checker from the agent's branch |
| 5 | Dependencies and the capability baseline are unchanged | A new dependency that adds a network or file capability |
| 6 | No code outside the checked packages handles PHI | An ingestion path that wraps PHI late, or a database layer that returns plain strings |
| 7 | Deployment limits (memory, deadlines) are configured as assumed | A sandbox or cgroup misconfiguration |

**Assumption 3 is the weak point.** A set of lint rules is not a proof until the rules are shown to imply the properties. The remedy is to define a small core calculus for the subset, prove the properties there (for example in Lean), and argue that the analyzer implements that calculus. Until then, call the result "enforced by a checker", not "verified".

## Stronger tiers

The subset checker is the base layer. For code whose failure is costly, add one of these.

| Tier | What it gives | Catch | Use for |
| --- | --- | --- | --- |
| [NilAway](https://www.uber.com/ie/en/blog/nilaway-practical-nil-panic-detection-for-go/) | Interprocedural nil-panic detection that models nilability as typing constraints solved with 2-SAT | An inference tool, not a proof; the authors present it as practical | A second net behind the no-nilable-types rule |
| [Gobra](https://link.springer.com/chapter/10.1007/978-3-030-81685-8_17) | A deductive verifier for annotated Go that proves memory safety, crash safety, data-race freedom and user specifications, via Viper | Needs annotations (preconditions, loop invariants); I have not tested how well agents write them | The small trusted core, such as the interpreter and combinators |
| [Gobra in use](https://github.com/viperproject/VerifiedSCION) | VerifiedSCION runs it in CI to prove memory safety, crash freedom, race-freedom, progress and termination for a router's data plane | A large verification effort per project | Evidence that the approach works at production scale |
| [Dafny to Go](https://dafny.org/dafny/Compilation/Go) | Verified code in Dafny, compiled to Go; supports termination conditions and subset types such as bounded integers | Nullable types become Go pointers and `int` becomes a `*big.Int` wrapper, so expect a performance cost | Pure algorithms that must be correct and total |
| [CEL](https://github.com/cel-expr/cel-go) | A non-Turing-complete expression language with a Go implementation; the [spec](https://docsearch.algolia.com/mcp/docs/repo/cel-expr/cel-spec) says it evaluates in linear time and is mutation-free | Expression-only; no general programs | Rule and policy logic where termination must be by construction |
| Sandbox | A wasm runtime or cgroups with memory and deadline limits | Bounds the whole process, not each function | Runtime backstop under every tier |

**How to choose.** Put most code in the subset with the analyzer and NilAway. Put pure decision logic in CEL. Put the small core that must not fail in Gobra or Dafny. Keep the sandbox under all of it, since it limits the damage when the runtime or a resource bound misbehaves in ways no static check can see.

## Limits and build order

**Open problems**

- **Expressiveness.** A closed vocabulary and no recursion will reject some legitimate programs. The step-function shape covers state and retries, but state schema versioning, the event log and the interpreter's budgets are extra design work.
- **Soundness of the checker.** Assumption 3 above. The prototype's generic-erasure gap shows how a rule can look right and still leak.
- **Trusted base size.** The interpreter, including its state store and retry logic, the combinators and `phi` carry all the unchecked risk. Keep them small and put them under review or Gobra.
- **Agent behavior is untested.** I haven't measured how often agents hit these rules, route around them, or try to edit the checker.
- **Tooling.** The `go/analysis` port needs `golang.org/x/tools`, which was not reachable from my sandbox, so the PHI prototype uses only the standard library.

**Cheapest-first build order**

1. Build the effects-as-data shape and a minimal combinator library for one real workflow that includes state and retries, and see what the agent can and cannot express.
2. Port `phicheck` to `go/analysis` and add the subset rules from the table, with one error format.
3. Protect the trusted base: CODEOWNERS or a separate repository, and CI that runs the checker from the protected branch.
4. Add the Capslock and capcheck baseline and NilAway as extra nets.
5. Run the agent experiment: seed tasks, count rejections and fix cycles, and look for attempts to bypass or edit the checker.
6. Write the core calculus, prove the properties, and put Gobra on the interpreter and combinators.

## Sources

The external facts below come from search results; I did not open each page in full.

- [NilAway: Practical Nil Panic Detection for Go](https://www.uber.com/ie/en/blog/nilaway-practical-nil-panic-detection-for-go/) (Uber, 2023)
- [Gobra: Modular Specification and Verification of Go Programs](https://link.springer.com/chapter/10.1007/978-3-030-81685-8_17) (CAV 2021)
- [VerifiedSCION](https://github.com/viperproject/VerifiedSCION)
- [Dafny compilation to Go](https://dafny.org/dafny/Compilation/Go)
- [cel-go](https://github.com/cel-expr/cel-go) and the [CEL specification](https://docsearch.algolia.com/mcp/docs/repo/cel-expr/cel-spec)
- Earlier PHI review and prototype: *Static PHI-Leak Guarantees for LLM-Written Go: Literature Review*, with `phi-flow-poc.zip` in the chat

The design proposals (effects as data, the subset rules, the build order, the assumption ledger) are my own and are not sourced.
