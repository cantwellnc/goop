# Static PHI-Leak Guarantees for LLM-Written Go: Literature Review

Dec 6, 2026 · @Daniel

## Bottom line

You can get a CI-enforced guarantee that LLM-written Go never sends PHI to an untrusted sink, but it comes from making PHI an opaque *type* and banning every way out of it, not from taint tracking alone. Taint analyzers make a good second layer.

- **Type, not taint.** Google's [Safe Coding](https://research.google/pubs/safe-coding-rigorous-modular-reasoning-about-software-safety-2/) moves safety from individual developers into libraries: risky operations live inside safe abstractions whose preconditions become type invariants, so hard reasoning is localized and reviewed once. That is the model for PHI sinks.
- **Runtime redaction is not the guarantee in Go.** I tested a wrapper with redacting `String`, `Format` and `LogValue` methods. It redacts when printed directly, but leaks the raw value when it sits in an unexported struct field under `fmt` and `slog`'s text handler. The verifier has to be the guarantee, not the type's methods.
- **Jeeves-lite is worth building; faceted execution is not.** A policy container with a default value plus typed sinks gives Jeeves' output rule in about 90 lines of Go. Details below.
- **Prototype result.** A stdlib-only verifier (`phicheck`, 385 lines) flagged all 12 seeded leak patterns and the banned `reflect` import, passed the 3 allowed patterns, and caught a generic type-parameter erasure hole I had missed on the first run.
- **Go taint tools are bug finders.** [go-flow-levee](https://pkg.go.dev/github.com/google/go-flow-levee) states that static taint analysis is undecidable, and a [2026 paper](https://arxiv.org/pdf/2609.28750) says no static taint analysis for Go models unsafe pointers, reflection and concurrency. Use them to catch strays, not as the proof.

The recommended stack is under *Recommended stack*. The prototype is attached to the chat as a zip.

## What the verifier must prove

The property is that no value derived from PHI reaches a sink outside a small trusted set. For LLM-authored Go I would split that into four obligations (my framing):

1. **Unforgeable and non-extractable.** Only trusted code can construct or read a PHI container. That means unexported fields, a restricted `Reveal`, and a ban on `reflect`, `unsafe` and cgo outside the trusted tree.
2. **No type erasure.** A PHI-bearing value is never converted to `any`, an interface or a type parameter outside trusted code. Once erased, no later check can see it.
3. **Closed sinks.** PHI-typed values go only to in-module functions (which are checked in turn) or to trusted sinks, never to external packages such as `fmt`, `log`, `slog`, `net/http` or third-party SDKs.
4. **Protected trusted base.** The agent cannot edit the trusted packages, the verifier or its allowlist. Without this, the cheapest way for an agent to make a failing check pass is to change the check.

**Why method-based redaction fails.** I ran a wrapper type that redacts through `String`, `GoString`, `Format`, `MarshalJSON` and `LogValue` (Go 1.24):

| Case | Result |
| --- | --- |
| `fmt.Println(wrapper)` and `slog.Info("k", wrapper)` | Redacted |
| `%v`, `%+v`, `%#v` of a struct with the wrapper in an *exported* field | Redacted |
| `%v`, `%+v`, `%#v` of a struct with the wrapper in an *unexported* field | **Leaks the raw value** |
| `slog` text handler given such a struct | **Leaks the raw value** |
| `slog` JSON handler / `json.Marshal` of such a struct | Unexported field skipped, safe |
| Plain `type Named string` with a `String()` method | `%+v` leaks unexported fields; `string(x)` extracts it |

The pattern is consistent with `fmt`'s reflection-based printing, which cannot call methods through unexported fields. The consequence: any redaction scheme built on formatting hooks is a defense in depth, and the guarantee has to come from the static check that PHI-typed values never reach `fmt` or `slog` at all.

## Techniques that exist

Four families are relevant and the first three work in Go today; none alone covers all four obligations above.

| Technique | What it gives | In Go today | Main false negatives |
| --- | --- | --- | --- |
| Safe abstractions plus API bans ([Safe Coding](https://research.google/pubs/safe-coding-rigorous-modular-reasoning-about-software-safety-2/), [API hardening](https://research.google/pubs/pub49950/)) | By-construction guarantee for the covered class; Google reports [over an order of magnitude fewer critical XSS bugs](https://bughunters.google.com/blog/6644316274294784/secure-by-design-google-s-blueprint-for-a-high-assurance-web-framework) | Build it yourself: unexported types plus a linter enforcing the bans | Anything outside the abstraction; only as strong as the ban enforcement |
| Capability analysis ([Capslock](https://github.com/google/capslock), [capcheck](https://pkg.go.dev/github.com/git-pkgs/capcheck)) | Lists privileged operations a package reaches transitively; capcheck fails CI when a new capability appears and prints the call path | Native Go | Knows operations, not data: cannot tell PHI from a harmless string reaching the same sink |
| Taint analyzers ([go-flow-levee](https://pkg.go.dev/github.com/google/go-flow-levee), [Argot](https://github.com/awslabs/ar-go-tools), [CodeQL `go/clear-text-logging`](https://codeql.github.com/codeql-query-help/go/go-clear-text-logging), [gosec taint](https://docsearch.algolia.com/mcp/docs/repo/securego/gosec)) | Source to sink traces with sanitizers; CodeQL accepts custom [source and sink models](https://codeql.github.com/docs/codeql-language-guides/customizing-library-models-for-go) | Native Go, config-driven | Undecidable in general; `unsafe`, reflection and concurrency unmodeled; sanitizer lists drift |
| Type-based tainting ([Checker Framework](https://drops.dagstuhl.de/storage/00lipics/lipics-vol333-ecoop2025/html/LIPIcs.ECOOP.2025.18/LIPIcs.ECOOP.2025.18.html)) | Fast modular checking from annotations, no interprocedural analysis | Java only; the design to copy | Tracks direct flows only |

**What the Go analyzers actually claim.** go-flow-levee explores flows with pointer, SSA and taint analysis, requires sources to pass a sanitizer before sinks, and is labeled not an officially supported Google product. Argot's README documents a `taint` subcommand but I could not confirm its soundness story from the page. CodeQL's Go clear-text logging query is rated high precision and severity error, and is a path-problem query that shows the flow.

**Outside Go, but the closest designs.**

- **[Sesame](https://par.nsf.gov/servlets/purl/10579612)** (Rust). Policy containers force use of privacy regions; its Scrutinizer analysis soundly rejects regions that leak into captured or global variables, system calls or unsafe code, with selective dynamic enforcement and code review as fallbacks. Caution: a [2026 PLOS paper](https://sing.stanford.edu/site/assets/publications/tiffany-plos26.pdf) reports a case where "safe" extension code leaks private data in Sesame, so the trusted base still needs review.
- **[Paralegal](https://www.usenix.org/conference/osdi25/presentation/adam)** (OSDI 2025). A Rust privacy linter that splits work between the analyzer, privacy engineers and application developers.
- **[Cocoon](https://arxiv.org/abs/2311.00097v2) and [Carapace](https://par.nsf.gov/biblio/10635264)** (Rust). Compile only if no secret leaks except by explicit declassification or `unsafe`, on the stock compiler.
- **[secrecy](https://docs.rs/secrecy)** (Rust). The small-library version: redacting `Debug` plus an explicit `ExposeSecret` that makes every exposure auditable.
- **Classic IFC languages.** [JFlow/Jif](https://www.doi.org/10.1145/292540.292561) (static labels), [LIO](https://arxiv.org/pdf/1207.1457) (dynamic floating label), [Jeeves](https://dspace.mit.edu/handle/1721.1/101468) (policies separate from code), all needing their own compiler or runtime. [Sabelfeld and Myers](https://www.cse.chalmers.se/~andrei/jsac.pdf) is the survey.
- **Industrial taint.** Meta's [Pysa](https://engineering.fb.com/security/pysa/) is used to check that code uses internal privacy frameworks properly, and its [Zoncolan/Infer experience](https://cacm.acm.org/magazines/2019/8/238344-scaling-static-analyses-at-facebook/pdf) shows taint tools finding thousands of security and privacy bugs while balancing false positives against missed bugs.

## Jeeves in Go: which part is worth building

Borrow Jeeves' output rule and its default values; skip faceted execution. [Jeeves](https://dspace.mit.edu/handle/1721.1/101468) specifies information-flow policies separately from application code and has the runtime enforce them. A key feature is the programmer-designated [default value](https://arxiv.org/pdf/1607.03445) shown wherever the real value is not visible, so a failed policy check degrades output instead of crashing.

| Jeeves feature | Worth it in Go? | Why |
| --- | --- | --- |
| Policy attached to a value, with a default | Yes | About 60 lines with generics; a log line shows `[withheld]` instead of failing, which is a useful failure mode for agent-written code |
| Output rule: concretize only at a sink | Yes | Sinks decide real value versus default from the policy and the sink identity; verified in the prototype |
| Faceted execution (compute on both real and default) | No | It exists so branching on a secret cannot leak. If the verifier forbids extracting the real value, code cannot branch on it |
| Policies that depend on sensitive values (consent flags) | Later | Closures captured in a trusted constructor; no new machinery |
| Derived values (age band, ward census) | Needs a catalog | Without facets or Sesame-style regions, derivations must be a small reviewed set of functions in the trusted package |

So Jeeves-lite is the runtime half. It does not replace the verifier: Go cannot stop code from handing a value to `fmt`, and the redaction gap in the previous section shows what happens when you rely on formatting hooks alone.

## Prototype: container, trusted sinks and a stdlib verifier

I built a small module to test whether the design holds up. It is about 470 lines of Go and uses only the standard library (`go/parser`, `go/types`), because the Go proxy was unreachable in my sandbox. A port to `go/analysis` is mechanical but needs `golang.org/x/tools`.

**Pieces**

- **`phi`** (57 lines). `Sensitive[T]` has only unexported fields: the value, a default and a policy. `Concretize(s, sink)` returns the real value if the policy allows that sink and the default otherwise; a nil policy fails closed. `Reveal` is restricted. Redaction methods exist as defense in depth only.
- **`sinklib`** (31 lines). The only egress. `Log(msg, ...Field)` takes typed `Field` values built by `Str` and `PHI`; there are no `any` parameters. `Clinician(w, label, s)` concretizes against the clinician-UI sink.
- **`phicheck`** (about 385 lines). Loads each package with full type information and applies four rules:

| Rule | Fires on |
| --- | --- |
| PHI001 | A value whose type contains `Sensitive` (walked through named types, type arguments, pointers, slices, maps, channels and all struct fields, exported or not) passed to an untrusted external function, an interface or func-value callee, or `panic`/`print`/`println` |
| PHI002 | Erasure: conversion of such a value to an interface or type parameter, in call arguments, assignments, typed `var`, returns, channel sends, composite literals and explicit conversions |
| PHI003 | `phi.Reveal` or `phi.Concretize` used outside trusted packages |
| PHI004 | Import of `reflect`, `unsafe`, `plugin` or `C` outside trusted packages |

This is type-based tracking rather than dataflow taint. PHI has no raw form outside the trusted packages, so tracking the type is enough, and the check stays modular and fast, in the spirit of the Checker Framework design.

**Results**

- A file with 12 seeded leaks (Printf, Println, slog, errors, struct wrapping, closures, goroutines, containers) produced all 12 diagnostics plus the `reflect` import, and the 3 allowed patterns passed.
- A clean package using `sinklib` exited 0.
- Edge cases: generic erasure was **missed on the first run**, because the instantiated signature had already substituted the type parameter. Checking the declared (uninstantiated) signature fixed it. Func values, `Fprintln` to a writer, slices, maps, deferred calls and goroutine closures were all flagged.
- The demo shows the Jeeves-style behavior: a log line prints `name="[withheld]"` while the clinician sink prints the real name.

Diagnostics are concrete, with file, line, column, rule code and a hint, for example `PHI002 ... converts app2.P ... to T`, which is what an agent needs to self-correct.

**Known gaps**

- Analysis is per package; there is no cross-package summary yet.
- `phi.New` still accepts raw strings anywhere. It should join the restricted set, allowed only in reviewed EMR/FHIR ingestion packages.
- cgo is only caught by the import ban.
- A PHI value that is *formatted into a plain string inside trusted code* is out of scope by definition; the trusted base must be reviewed.
- Seeded cases are my own, so this shows the rules work as designed, not that the design is complete.

## Recommended stack and agent loop

Layered, cheapest and strongest first. Layers 1 to 3 are the guarantee; 4 to 6 are nets and process.

1. **Opaque container.** `Sensitive[T]` with unexported fields and a per-value policy and default, as in the prototype. All PHI enters the program wrapped.
2. **Typed sink library.** The only egress for logs, metrics, traces, HTTP responses and queues. Parameters are typed fields, never `any`. Each sink concretizes against its own identity, so the same value can show the real name to a clinician and `[withheld]` in logs.
3. **Verifier in CI, pre-commit and agent hooks.** Rules PHI001 to PHI004, plus a fifth I recommend adding: `phi.New` is allowed only in reviewed ingestion packages (EMR and FHIR adapters). Without it, an agent can wrap or unwrap data at will and the container proves nothing.
4. **Capability gate.** Run [capcheck](https://pkg.go.dev/github.com/git-pkgs/capcheck) over the module and dependencies with a committed baseline, so a new network, file or exec capability reaching your code, including via a new dependency, fails the build with the offending call path.
5. **Taint backstop.** CodeQL `go/clear-text-logging` with custom source and sink models for your PHI-bearing types, and optionally go-flow-levee or Argot. These catch what slips past the type rules, for example PHI laundered through a trusted function's output, but their failures are silent, so treat their findings as bugs in the design, not as the proof.
6. **Protect the base.** Put the verifier, its allowlist and the trusted packages behind CODEOWNERS or in a separate repository, and run CI from the protected branch's copy of the verifier. This is my recommendation rather than a sourced result, but it follows from obligation 4.

**Agent loop.** Make the verifier a tool the agent can call and a hook it cannot skip: run it on every save and before every commit, and return its output verbatim. The format that works is file, line, column, rule code and a one-line fix ("use `sinklib.PHI`; do not pass `Sensitive` to `fmt`"). Document the allowed pattern in the agent's instructions, but treat the instructions as advisory and the verifier as authoritative.

**Why this suits agents.** The failure mode is not malice, it is an agent taking the shortest path to a passing test. A closed sink API plus a hard CI failure makes the shortest path the correct one. Related work on constraining generation, such as [type-constrained decoding](https://arxiv.org/pdf/2504.09246v2.pdf), which more than halved compile errors on HumanEval, targets language types, not domain properties like PHI, so a post-hoc verifier is still the practical route here.

## Limits and open problems

- **Trusted base is the whole proof.** Everything inside `phi` and `sinklib` is unchecked by the verifier. Sesame's own authors pair static analysis with signed, reviewed code for custom I/O, and a [2026 study](https://sing.stanford.edu/site/assets/publications/tiffany-plos26.pdf) found a leak through "safe" extensions anyway. Keep the trusted base tiny and reviewed by humans.
- **Derived data.** Age bands, counts and joins produce new values from PHI. Without faceted execution or Sesame-style privacy regions, each derivation must be a reviewed function in the trusted package, which will be the main friction point for product work.
- **Whole-program reach.** The prototype checks one package at a time and trusts in-module calls that do not erase PHI. A real version needs cross-package summaries or a `go/analysis` fact-based port.
- **Escape hatches.** `reflect`, `unsafe`, cgo, `plugin`, `go:linkname` and assembly are handled by import bans and review, not by analysis. The [Go taint-analysis paper](https://arxiv.org/pdf/2609.28750) is explicit that no existing static analysis soundly models these.
- **Ingestion discipline.** The guarantee starts when data is wrapped. If an agent can call `phi.New` anywhere, or read PHI from a database row into a plain string, the container is bypassed upstream. Typed repository layers that return `Sensitive` fields are the fix, and need the same protection as the verifier.
- **Dependencies.** Third-party SDKs may log whatever you hand them; the type rule stops PHI from entering, and capcheck flags new capabilities, but neither inspects what a dependency does with non-PHI data derived from PHI.
- **Formatted-to-string leakage inside trusted code.** Out of scope by construction; covered only by review.
- **Unvalidated against real agents.** I have not measured how often LLM agents hit these rules, route around them, or edit the checker. That is the experiment I would run next.
- **Adjacent, out of scope.** Runtime agent IFC (CaMeL, FIDES and similar) addresses an LLM acting at runtime, which is a different problem from LLM-authored code.

## Sources

**Safe abstractions and Google**

- [Safe Coding: Rigorous Modular Reasoning about Software Safety](https://research.google/pubs/safe-coding-rigorous-modular-reasoning-about-software-safety-2/) (CACM 2026)
- [If It's Not Secure, It Should Not Compile](https://research.google/pubs/pub49950/) (ICSE 2021)
- [Secure by design: Google's blueprint for a high-assurance web framework](https://bughunters.google.com/blog/6644316274294784/secure-by-design-google-s-blueprint-for-a-high-assurance-web-framework)

**Privacy-by-construction systems**

- [Sesame](https://par.nsf.gov/servlets/purl/10579612) (SOSP 2024)
- [Paralegal](https://www.usenix.org/conference/osdi25/presentation/adam) (OSDI 2025)
- [Cocoon](https://arxiv.org/abs/2311.00097v2) and [Carapace](https://par.nsf.gov/biblio/10635264)
- [Extension leakage in Sesame](https://sing.stanford.edu/site/assets/publications/tiffany-plos26.pdf) (PLOS 2026)
- [secrecy crate](https://docs.rs/secrecy)

**Go tooling**

- [Capslock](https://github.com/google/capslock) and [capcheck](https://pkg.go.dev/github.com/git-pkgs/capcheck)
- [go-flow-levee](https://pkg.go.dev/github.com/google/go-flow-levee)
- [AWS ar-go-tools (Argot)](https://github.com/awslabs/ar-go-tools)
- [CodeQL go/clear-text-logging](https://codeql.github.com/codeql-query-help/go/go-clear-text-logging) and [custom Go library models](https://codeql.github.com/docs/codeql-language-guides/customizing-library-models-for-go)
- [gosec](https://docsearch.algolia.com/mcp/docs/repo/securego/gosec)
- [Taint analysis for Go: soundness gaps](https://arxiv.org/pdf/2609.28750)

**Industrial taint and type-based checking**

- [Pysa](https://engineering.fb.com/security/pysa/) and [Scaling Static Analyses at Facebook](https://cacm.acm.org/magazines/2019/8/238344-scaling-static-analyses-at-facebook/pdf)
- [Checker Framework tainting checker](https://drops.dagstuhl.de/storage/00lipics/lipics-vol333-ecoop2025/html/LIPIcs.ECOOP.2025.18/LIPIcs.ECOOP.2025.18.html) (ECOOP 2025)

**Classic IFC**

- [Sabelfeld and Myers, Language-Based Information-Flow Security](https://www.cse.chalmers.se/~andrei/jsac.pdf)
- [JFlow](https://www.doi.org/10.1145/292540.292561) (POPL 1999)
- [LIO](https://arxiv.org/pdf/1207.1457)
- [Jeeves](https://dspace.mit.edu/handle/1721.1/101468) and [its default-value semantics](https://arxiv.org/pdf/1607.03445)

**LLM code generation**

- [Type-constrained decoding](https://arxiv.org/pdf/2504.09246v2.pdf)

**Own experiments** (not published sources): the fmt/slog redaction tests and the `phipoc` module, attached to the chat as `phi-flow-poc.zip`.
