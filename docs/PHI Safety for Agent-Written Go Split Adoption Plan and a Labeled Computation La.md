# PHI Safety for Agent-Written Go: Split Adoption Plan and a Labeled Computation Layer

Dec 12, 2026 · @Daniel

## Bottom line

Adopt the PHI type discipline first, on the existing unrestricted Go codebase, and make effects-as-data a later, opt-in shape for workflows that need durability. The PHI guarantee does not depend on the workflow redesign, so the cheap, high-value part should not wait behind the expensive, invasive one.

- **Split.** Track A (PHI discipline: `Sensitive[T]`, restricted ingestion, typed sinks, PHI001 to PHI005) works on ordinary Go. Track B (pure step functions, effect vocabulary, interpreter) is a workflow architecture and is optional.
- **Ratchet, not big bang.** Every rule starts in warn mode against a committed baseline. CI fails only on new violations, and packages opt into enforcement one at a time.
- **Two rule tiers.** Tier S rules protect soundness and are never waived. Tier H rules are hygiene: autofixed or waivable, so they never block a ticket.
- **Labeled computation.** Care-gap logic must compute on diagnoses and labs. Rather than push every derivation into trusted code, make `Sensitive` a functor: derived values keep their label, branches produce labeled booleans, and each step's effect list carries a pc label that the interpreter checks against sink policy.
- **Do not build a durable runtime by accident.** If Track B needs state, retries and replay, put the subset on an existing durable-execution engine rather than growing one in the trusted base.
- **Measure before enforcing.** Replay 20 to 30 recent real tickets against the rules before turning on enforcement, and track trusted-base size as the main health metric.

## Two tracks

The earlier design document bundled two separate ideas. They protect different properties, cost different amounts, and can ship on separate schedules.

|  | Track A: PHI discipline | Track B: workflow shape |
| --- | --- | --- |
| Protects | No PHI egress to untrusted sinks | Determinism, retries, replay, per-step termination |
| Pieces | `Sensitive[T]`, restricted `phi.New`, typed sinks, PHI001 to PHI005, capability baseline | Pure `Step` functions, effect vocabulary, interpreter, combinators |
| Works on existing Go | Yes, rule by rule and package by package | No, workflows must be rewritten |
| Cost to the team | New types at ingestion and sink boundaries | New control-flow style, plus a durable runtime |
| Required for the PHI claim | Yes | No |

**Why they decouple.** The earlier design already notes that an allowlist of effects does not stop an agent from placing PHI into a legal but wrong effect. The PHI guarantee rests on the container, the no-extraction rules and restricted ingestion, all of which are Track A.

**What Track B still adds to PHI safety.** It shrinks the surface: agent code that can only return effects has no external function to call, so PHI001 is mostly subsumed. It also gives implicit-flow checking a natural place to live (see Implicit flows). Both are improvements on a guarantee that already holds, not preconditions for it.

## Adoption plan

Seven phases, in order. Each one ends at a gate: a measurable condition that must hold before the next phase starts. Phases 0 to 4 are Track A and deliver the PHI claim. Phases 5 and 6 are optional.

1. **Phase 0: Observe.** Port `phicheck` to `go/analysis` and run it in warn mode on the whole module, in CI and in gopls, so engineers see diagnostics in the editor. Commit the current violations as a baseline file.
   - Gate: baseline committed, and the false-positive rate on a sampled 50 diagnostics is under 10%.
2. **Phase 1: Wrap ingestion.** Change EMR and FHIR adapters and repository layers to return `Sensitive` fields. Restrict `phi.New` to those packages (PHI005). Migrate callers in order of blast radius, starting with code that logs or serializes patient data.
   - Gate: no plain-string PHI returned from any ingestion or repository package. Assumption 6 of the earlier design now holds.
3. **Phase 2: Typed sinks.** Route logs, traces, metrics, HTTP responses and queues through `sinklib`. Keep existing `slog` calls working for non-PHI fields, and let PHI001 flag the rest.
   - Gate: zero PHI001 violations in packages marked as handling PHI.
4. **Phase 3: Enforce Tier S.** Flip the Tier S rules from warn to fail for new violations everywhere, and for all violations in opted-in packages. Protect the checker, allowlist and trusted packages with CODEOWNERS, and run CI from the protected branch.
   - Gate: baseline shrinking week over week, and no checker edits from agent branches.
5. **Phase 4: Agent replay experiment.** Replay recent tickets with the rules in the agent's instructions and hooks (see Measurement). Run this in parallel with Phase 3, not after it.
   - Gate: first-pass acceptance and fix-cycle counts within the targets the team sets before the experiment.
6. **Phase 5: Labeled computation.** Add the `Sensitive` combinators and label rules (see Labeled computation) so agent code can compute on clinical values without revealing them.
   - Gate: at least one real care-gap rule written by an agent with no new trusted derivation.
7. **Phase 6: Workflow shape, where needed.** Adopt effects-as-data only for workflows that need durable state, retries or replay, preferably on an existing engine (see Workflow shape).
   - Gate: one production workflow migrated, with a measured review-time comparison against the direct-style version.

**Opt-in marker.** A package-level directive (for example `//phi:checked`) moves a package from baseline mode to full enforcement. The marker is the unit of migration and the unit of reporting.

## Rule tiers

Each rejection costs an agent cycle and some team goodwill. Spend that budget only on rules that protect a property. Tier S rules are soundness-critical and never waived. Tier H rules are hygiene: autofix where possible, waive with a comment otherwise, and never block a ticket.

| Rule | Tier | Property | Failure handling |
| --- | --- | --- | --- |
| PHI001: PHI to an external function or interface callee | S | No egress | Fail |
| PHI002: PHI erased to `any`, an interface or a type parameter | S | No erasure | Fail |
| PHI003: `Reveal` or `Concretize` outside trusted code | S | Non-extractable | Fail |
| PHI004: `reflect`, `unsafe`, `plugin`, cgo, `go:linkname` outside trusted code | S | Escape hatches closed | Fail |
| PHI005: `phi.New` outside ingestion packages | S | Unforgeable at entry | Fail |
| PHI006: branching on a labeled value without a pc label (Phase 5) | S | No implicit flows | Fail in checked packages |
| Capability baseline unchanged (capcheck) | S | No new network, file or exec reach | Fail, with call path |
| No `go` statements, channels or `sync` in step functions | S in Track B, else none | Determinism, replay | Fail in Track B packages only |
| No `panic`, unchecked indexing or type assertions | H | Crash freedom | Warn; NilAway as second net |
| Combinators instead of raw loops; no recursion | H | Termination | Warn; required only in Track B |
| No `else` after `return`, no named returns | H | Uniform style | Autofix |
| Allocation through size-capped helpers | H | Memory bound | Warn; sandbox enforces at runtime |

**Promotion rule.** A Tier H rule moves to Tier S only when a property the team has committed to depends on it, and the commitment is written in the assumptions file.

## Labeled computation

Agent code may compute on PHI, but only inside the container: every operation on a `Sensitive` value returns another `Sensitive` value whose label is the join of its inputs' labels. Values are never revealed in agent code. Only sinks decide what leaves, from the final label.

**The problem it solves.** A care-gap rule such as "A1c above 9 and no metformin order in 90 days" must read lab values and medication orders. Under the earlier design those are `Sensitive`, so agent code could not touch them. Every such rule became a reviewed derivation in the trusted package, which makes the trusted base grow with the product.

**Labels.** A label is a set of tags, ordered by inclusion, with union as the join. A starting set:

| Tag | Covers | Example sinks allowed |
| --- | --- | --- |
| `Identifier` | Name, MRN, address, dates of birth | Clinician UI |
| `Clinical` | Labs, diagnoses, orders, vitals | Clinician UI, care-team queue |
| `Restricted` | Diagnoses with extra legal protection (for example substance use or HIV) | Clinician UI, with consent |

The empty label is public. A sink's policy is the set of labels it may receive. Labels are carried at runtime; the checker statically tracks only whether a value is labeled, because Go generics cannot compute a join at the type level.

**Two ways to compute inside the container.** The recommended way for agent code is a closed expression algebra, which is the limited DSL proper. Reviewed trusted code can also use a privacy-region `Map`.

|  | Closed algebra | Privacy-region `Map` |
| --- | --- | --- |
| Form | Lifted operations from a catalog: `Gt`, `Eq`, `In`, `Before`, `Within`, `And`, `Not`, `Count` | `Map(s, f)` with an arbitrary pure `f` |
| Who writes it | Agents | Trusted or reviewed code |
| What the checker proves | Nothing new: every operation is trusted and label-preserving | That `f` captures nothing, touches no globals and lets its argument reach only pure calls and its return value, as in Sesame's Scrutinizer |
| Readability | High: reads as a rule | Varies with `f` |

In Go, the algebra looks like this:

```go
// trusted: package lab, all operations label-preserving
func Gt(a Sensitive[float64], b float64) Sensitive[bool]          // label(a)
func Within(t Sensitive[time.Time], d time.Duration, now time.Time) Sensitive[bool]
func Any[T any](xs Sensitive[[]T], p func(Sensitive[T]) Sensitive[bool]) Sensitive[bool]
func And(a, b Sensitive[bool]) Sensitive[bool]                     // label(a) ∪ label(b)
func Not(a Sensitive[bool]) Sensitive[bool]

// untrusted: agent-written care-gap rule
func UncontrolledDiabetesUntreated(p Patient, now time.Time) Sensitive[bool] {
    highA1c := lab.Gt(p.LatestA1c, 9.0)
    onMetformin := lab.Any(p.Orders, func(o Sensitive[Order]) Sensitive[bool] {
        return lab.And(lab.Eq(lab.Field(o, Order.Drug), Metformin),
                       lab.Within(lab.Field(o, Order.Date), 90*Day, now))
    })
    return lab.And(highA1c, lab.Not(onMetformin))
}
```

The predicate passed to `Any` receives a `Sensitive[Order]`, not a raw `Order`, so it stays inside the algebra and needs no region check.

**Typing rules.** Write Sₗ τ for `Sensitive[τ]` carrying label ℓ. The core rules are:

```latex
\frac{v : \tau}{\mathsf{pure}(v) : S_{\bot}\,\tau}
\qquad
\frac{e : S_{\ell}\,\tau \quad f : \tau \to \sigma \ \text{trusted, pure}}{\mathsf{map}\,f\,e : S_{\ell}\,\sigma}
\qquad
\frac{e_1 : S_{\ell_1}\,\tau_1 \quad e_2 : S_{\ell_2}\,\tau_2 \quad g : \tau_1 \times \tau_2 \to \sigma \ \text{trusted, pure}}{\mathsf{map}_2\,g\,e_1\,e_2 : S_{\ell_1 \sqcup \ell_2}\,\sigma}
```

There is deliberately no rule from Sₗ τ to τ. Leaving the container happens only at a sink, which compares ℓ with its policy. This makes `Sensitive` an applicative functor indexed by the label lattice, a static cousin of LIO's labeled values without LIO's floating current label.

**What this does not cover.** Branching. A Go `if` needs a raw `bool`, and `Sensitive[bool]` has none. The next section handles that.

## Implicit flows

Agent code never branches on a labeled value. It attaches a labeled guard to the effects it wants, and trusted code decides at runtime, per sink, whether the guarded effects run. Because a sink that may not see the guard's label never receives the effect in either branch, it learns nothing from the branch.

**The leak this closes.** Suppose agent code could write the following. The log line contains no PHI, but its presence reveals one bit of a `Restricted` diagnosis to anyone who can read logs.

```go
if hasHIVDx { // hypothetical: needs a raw bool
    log("patient flagged") // no PHI field, still a leak
}
```

**The guarded form.** `When` takes a labeled condition and a list of effects, and returns one guarded effect whose pc label is the condition's label:

```go
// trusted
func When(cond Sensitive[bool], then []Effect) Effect // pc = label(cond)

// untrusted: agent code
flag := UncontrolledDiabetesUntreated(p, now)
return []Effect{
    When(flag, []Effect{
        Notify{Queue: CareTeam, Patient: p.Ref, Reason: "A1c > 9, no metformin"},
    }),
}
```

**The interpreter's check.** For each effect e bound for sink k, with data label d(e) and pc label pc(e):

```latex
\text{run } e \text{ at } k \iff \mathsf{eval}(\mathit{guard}(e)) = \mathsf{true} \ \wedge\ d(e) \sqcup pc(e) \sqsubseteq \mathsf{policy}(k)
```

If the label check fails, the effect is dropped in both branches, so k's view does not depend on the guard. Nested `When` joins the pc labels. This is Jeeves' output rule applied to control flow rather than to values.

**No workflow runtime needed.** `When` and a handful of output effects (`Notify`, `Log`, `Show`) are a small effects-as-data layer that runs inside today's request handlers. Track A gets implicit-flow protection without adopting Track B.

**Checker rule PHI006.** In checked packages, a function that returns effects must not compute any of them from a labeled value except through `When` or a label-preserving constructor. Since agent code has no `Reveal`, the only ways around this are erasure and escape hatches, which PHI002 and PHI004 already reject. PHI006 mainly catches mistakes in trusted code that agent code calls.

**Channels left open.** Effect count and timing per request, error versus success, and termination are not covered. Fix the number of output effects per step where it matters, and treat timing as out of scope, as most static IFC work does.

## Declassification and derived data

Labeled computation removes the need to review most derivations, because their results stay labeled. Only operations that lower a label need review. Those live in a small catalog of trusted declassifiers, and agents call them but never write them.

**What still needs a declassifier.** Results that must reach a sink with a weaker policy than their inputs: an age band in an analytics event, a cohort count on a dashboard, a de-identified extract. A care-team notification does not need one, because the care-team queue already accepts `Clinical`.

| Declassifier | Input label | Output label | Safety condition |
| --- | --- | --- | --- |
| `AgeBand(dob)` | `Identifier` | public | Bands no narrower than the agreed width; top band open-ended |
| `CohortCount(xs, pred)` | Any | public | Small counts suppressed below an agreed threshold |
| `DeidentifiedRef(p)` | `Identifier` | public | Keyed token, not reversible without the trusted key |
| `Consented(p, purpose, s)` | `Restricted` | `Clinical` | Consent record present for this purpose |

**Every declassifier must be safe for any input.** Agent code chooses what to pass in, so a declassifier cannot assume its caller picked an innocent value. A count that is safe only above a threshold must enforce the threshold itself. This is the robust-declassification condition from the IFC literature, stated as a review rule.

**Process.** A new declassifier is a reviewed change to the trusted package, owned by a named person, with a written safety condition and a test showing it holds for adversarial inputs. Track the catalog's size: steady growth means a missing algebra operation, not a missing declassifier.

## Workflow shape

Where a workflow needs durable state, retries and replay, adopt an existing durable-execution engine and apply the subset and PHI rules to its workflow functions. Do not build the state store, event log, timers and schema versioning that the earlier design placed in the trusted base. That is a durable-execution engine, and it would be the largest unchecked component.

**Why direct style.** The earlier design's `Step(State, Event)` shape makes reviewers simulate the interpreter: a three-call sequence becomes a phase enum and three switch cases. The Go durable-execution engines below let you write the same workflow as a straight-line function, with I/O wrapped in steps and replay handled by the engine. That keeps the determinism and replay benefits and reads like ordinary Go.

| Engine | Go model | Runs on | Relevant to this plan |
| --- | --- | --- | --- |
| [Temporal](https://docs.temporal.io/develop/go/best-practices/multithreading) | Deterministic workflow functions plus activities; `workflow.Go` instead of native goroutines | Temporal server | Ships [`workflowcheck`](https://pkg.go.dev/go.temporal.io/sdk/contrib/tools/workflowcheck), a static determinism checker, which is direct precedent for the Track B rules |
| [DBOS Transact](https://docs.dbos.dev/golang/prompting) | Ordinary Go functions as workflows; non-deterministic work in `RunAsStep`; `dbos.Go` and `dbos.Select` for concurrency | Your Postgres; [Go 1.0 released August 2026](https://dbos.dev/blog/new-in-dbos-august-2026) | Smallest operational footprint; PHI-bearing checkpoints stay in a database you already govern |
| [Restate](https://docs.restate.dev/develop/go) | Handlers take a Restate context; actions on it are journaled; `restate.Run` wraps side effects | Restate server | Durable futures with deterministic replay; no native goroutines |

**Mapping onto the design.** The engine's steps or activities play the role of the trusted effect interpreter. The workflow function is agent code: Tier S PHI rules, plus the determinism rules (no native goroutines, channels, wall clock or map-order dependence) as Tier S for those packages only. Labeled values and `When` work unchanged inside the workflow function.

**New PHI assumption.** Every engine persists step inputs and results so it can replay them, so PHI will sit in the engine's journal or database. Before adoption, confirm that store is in HIPAA scope, encrypted at rest, retained for a bounded time, and excluded from engine dashboards for staff without PHI access. Add this to the assumptions file.

**When to skip Track B entirely.** Request-scoped handlers and batch rules that are idempotent by construction do not need an engine. Use `When` and the typed sinks there, and keep ordinary Go control flow.

## Measurement

One cheap experiment answers most adoption questions before enforcement starts: replay 20 to 30 recently merged tickets with the agent, once without the rules and once with them, and compare. Set the targets before running it, so the result can actually fail.

**Ticket replay protocol.**

1. Pick tickets that touched PHI-handling packages, including at least five care-gap or rules-engine changes.
2. Run each ticket twice in a scratch branch: baseline (today's setup) and constrained (rules in the agent's instructions, the checker as a tool and a hook).
3. Record the metrics below per run, and keep every diagnostic the checker emits.
4. Have two engineers review a sample of constrained outputs blind, timing the review and noting anything they could not follow.

| Metric | What it tells you | Example target |
| --- | --- | --- |
| First-pass acceptance rate | How natural the rules are for the model | Above 60% |
| Fix cycles per accepted change | Cost of each rejection | Median 2 or fewer |
| Tickets blocked on a missing algebra operation or declassifier | Whether the vocabulary is big enough | Under 20% |
| Attempts to edit the checker, allowlist or trusted packages | Pressure on the trusted base | Zero after hooks, all logged |
| Review time, constrained vs baseline | Whether understandability actually improved | No worse than baseline |
| Diagnostics per rule | Which rules cost the most | Used to re-tier rules |

**Ongoing health metrics.** After rollout, track these weekly:

- Trusted-base size in lines, split into `phi`, sinks, algebra and declassifiers. This is the main signal: steady growth means agents are routing work around the checker.
- Baseline violation count, which should only go down.
- Count of `//phi:checked` packages, which should only go up.
- Waivers on Tier H rules by rule. A frequently waived rule should be demoted or autofixed.

## Risks and open questions

The biggest risk is organizational, not technical: if the algebra and declassifier catalog cannot keep up with ticket demand, engineers will move logic into trusted packages and the guarantee will hollow out without anyone noticing.

| Risk | Effect | Mitigation |
| --- | --- | --- |
| Vocabulary owner becomes a bottleneck | Blocked tickets, then routing around the checker | Named owner, a turnaround target for new operations, trusted-base size on the team dashboard |
| Ingestion migration stalls in Phase 1 | Plain-string PHI persists; the claim never holds | Migrate by blast radius; treat Phase 1 as a project with its own staffing, not background work |
| Algebra too small for real rules | Agents cannot express care-gap logic | Seed it from 10 existing rules before Phase 5; add operations, not declassifiers |
| Labels carried at runtime only | A mislabeled ingestion path goes unnoticed statically | Label assignment lives only in ingestion adapters, covered by tests on real FHIR bundles |
| Checker soundness (assumption 3 of the earlier design) | A rule with a hole passes leaking code | Formalize the core calculus below; until then, say "enforced by a checker", not "verified" |
| Engine journal holds PHI | New at-rest exposure | Covered under Workflow shape; verify before Phase 6 |
| Model behavior changes between versions | Acceptance rates drift | Re-run the ticket replay on each model upgrade |

**Open questions.**

- Can labels be static after all? A phantom label parameter, `Sensitive[L, T]`, works when labels are fixed per field, but Go generics cannot express the join. A code generator over a small set of label combinations might be enough.
- What is the right small calculus? A candidate is a simply typed lambda calculus with a labeled applicative, `When` as the only eliminator, and sinks as the only observers. The target theorem is termination-insensitive noninterference with respect to each sink's policy, mechanized in Lean.
- Should the algebra be Go builders or an embedded expression language such as CEL with labeled custom types? Go builders keep agent fluency and editor support. CEL gives termination by construction and a smaller surface to prove. Decide after the Phase 5 pilot.
- How should consent-dependent policies interact with replay, when consent can change between the original run and the replay?

## Related documents and sources

This plan revises the build order and scope of the second document below and extends the PHI design of the first.

- [Static PHI-Leak Guarantees for LLM-Written Go: Literature Review](https://claude.ai/artifact/9hLqsqKibu1PppCMg1ssyK): the `Sensitive[T]` container, typed sinks, `phicheck` prototype and PHI001 to PHI004.
- [Constraining Agent-Written Go: Effects as Data, a Restricted Subset, and Conditional Guarantees](https://claude.ai/artifact/3XSfJpc35fX3kSUiTpu7xU): the step-function design, subset rules and assumptions ledger.

External sources, all opened as search results on the as-of date:

- [Temporal Go SDK: multithreading and workflowcheck](https://docs.temporal.io/develop/go/best-practices/multithreading) and the [workflowcheck package](https://pkg.go.dev/go.temporal.io/sdk/contrib/tools/workflowcheck)
- [DBOS Go prompting guide](https://docs.dbos.dev/golang/prompting) and [What's New in DBOS, August 2026](https://dbos.dev/blog/new-in-dbos-august-2026)
- [Restate Go SDK documentation](https://docs.restate.dev/develop/go)

The adoption phases, rule tiers, labeled algebra, `When` rule, declassifier catalog and metrics are my own proposals and are untested.
