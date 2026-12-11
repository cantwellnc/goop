# Open items and decisions

Status as of the checker round on branch `v1`. Phases refer to docs/03-implementation-plan.md.

## Done since the last review

- Phases 0 and 1: restructure, effect/event vocabulary, in-memory interpreter, triage workflow.
- Combinators (`trusted/comb`), durable store with sealed PHI, `After`/`Timeout`/`Parallel`, budgets, `agent/medrec`.
- Subset rules SUB001-SUB005, experiment harness, red-team suite (docs/04).
- Checker round (this commit):
  - Restricted functions now matched by object, so selectors, dot-imports and method values are all caught: `phi.Reveal/Concretize/Seal/Open/NewCipher` (PHI003), `phi.New/AllowOnly` (PHI005, only `goop/ingest` and `goop/trusted`; `_test.go` files exempt), `interp.NewFileStore` (only `goop/cmd`, `goop/services`).
  - PHI-bearing now includes: sealed trusted interfaces (`wf.Event`, `wf.Effect`), func signatures, tuples, and defined types over the `Sensitive` internals (`type N phi.Sensitive[T]`).
  - New erasure sites: multi-value calls, 2:1 assignments, `var` and `return`, `append`, range-assign, method expressions (receiver index fixed).
  - Generic code: a bare type parameter passed to an untrusted interface parameter is flagged; instantiating an untrusted generic type with a PHI-bearing argument is flagged (PHI002).
  - `_test.go` files and external `_test` packages are checked; every package in a directory is checked (previously only the first).
  - `sinklib.Clinician` no longer takes an `io.Writer`, which closed the cleartext-exfil hole.
  - Replay determinism (found during the stage-2 walkthrough): a `Step` ranging over a map returned effects in random order, so positional idempotency keys named different effects on replay, and `phicheck` accepted it. Fixed in two layers: SUB006 bans `range` over a map in agent packages (use the new sorted `comb.Entries`), and the interpreter stores a fingerprint of each completed effect and fails with `ErrDiverged` if a replayed `Step` emits something different under a completed key. Test: `TestReplayDetectsDivergentStep`.
  - All 11 red-team misses that were skipped are now asserted; the exfil fixture was removed because the API no longer exists.

## Open: checker and trust boundary

| # | Item | Why it matters | Suggested next step |
| --- | --- | --- | --- |
| 1 | Checker is still type-shape analysis, not dataflow | Any new hop that hides the type (reflection-free) can reintroduce a miss; the red-team suite found 12 in one pass | Port to `go/analysis` with facts for cross-package summaries (needs `golang.org/x/tools`); rerun a fresh red-team agent afterwards |
| 2 | Non-agent code can reassign `os.Stdout` | `Clinician` and `Log` write to `os.Stdout`; a non-agent package that swaps it redirects cleartext | Keep `os` out of anything an agent can influence (already true for `agent/`); consider a sink handle owned by the interpreter |
| 3 | Restricted-function table is hand-written | A new trusted function that moves PHI is unprotected until someone adds it | Derive it: a function in a trusted package is restricted unless tagged safe; add a test that lists exported trusted functions and fails on new ones |
| 4 | Trusted base is not checked at all | `phi/seal.go` and `interp/store.go` carry the guarantee unchecked | Human review plus CODEOWNERS now; Gobra on `interp` and `comb` later (phase 6) |
| 5 | SUB005 catches only direct recursion and every `for` loop except range (range over a map is now SUB006) | Mutual recursion and recursion through function values are not detected | Call-graph pass in the `go/analysis` port |
| 6 | SUB003 does not cover unchecked indexing | Index out of range is a panic | Ban `xs[i]` in agent packages; use `comb.At` |
| 7 | Hand-written `if b != 0 { a / b }` is still flagged | False positive; agents will hit it | Message now points to `comb.Div`/`comb.Mod`; consider a simple guarded-divisor pattern |
| 8 | Type-parameter rule is conservative | Printing a bare `T` in non-agent generic code is flagged even if `T` never holds PHI | Accept for now; revisit if it is noisy in real services |
| 9 | Checker slowdown | Type-checking test files with the source importer makes the full suite about 25 seconds and the experiment self-test several minutes | Switch the importer to export data (`go list -export`) or cache per package |
| 10 | cgo fails closed by accident | `import "C"` stops type-checking (exit 2) before PHI004 can report | Fine for CI; add an explicit message |
| 11 | Seeded red-team cases are our own | They show the rules work as designed, not that the design is complete | Repeat red-team with a fresh agent after each checker change |

## Open: interpreter and runtime

| # | Item | Detail |
| --- | --- | --- |
| 12 | `After` timers are not persisted | After a crash the full delay restarts on resume. Matters for the 4-hour escalation in `agent/medrec`. Store the deadline in the log and resume against it. |
| 13 | Failed `Parallel` re-runs all children on resume | Safe only if backends dedupe on the idempotency key. |
| 14 | `Log` and `Show` inside `Parallel` can interleave on stdout | Cosmetic, but a problem for line-oriented log parsing. |
| 15 | Delivery is at-least-once | Backends must dedupe on the key; the test fake does, real ones need to. |
| 16 | `State` schema versioning | Replay of old logs against a changed `Step` is undefined. Needed before any real deployment. |
| 17 | PHI at rest: policy is stored as a set of known sinks | A sink missing from `allSinks` fails closed after reload, so adding a sink requires a store migration. Key management and rotation are the caller's problem. See docs/06-store-notes.md. |
| 18 | Trusted base size | 647 lines at the interpreter agent's report, before the checker round; re-measure and set a budget. |

## Open: combinators and vocabulary

| # | Item | Detail |
| --- | --- | --- |
| 19 | `comb` truncates silently at `Cap` (10,000) | Data loss with no signal unless callers check `WithinCap`. Recommendation: return an error or `Option` result instead. Decision needed. |
| 20 | `comb.Sum` saturates per step | Mixed-sign inputs near the limits can differ from the true clamped sum; `SumChecked` returns an `Option`. Pick one default. |
| 21 | Combinator purity is unenforced | The library cannot check that callbacks are pure and total; the analyzer must (needs the call-graph pass in item 5). |
| 21a | Determinism has other sources | The interpreter check only covers *completed* effects: a divergence in effects not yet performed is undetected, and logs written before fingerprints existed are not checked. Other nondeterminism (e.g. unstable sort callbacks) is not enumerated; the allowlist excludes `time.Now`, `math/rand`, `os`. |
| 22 | Vocabulary growth is unmeasured | Only two workflows exist. The experiment (phase 5) is what tells us whether the effect set is closed enough. |

## Open: process and experiment

| # | Item | Detail |
| --- | --- | --- |
| 23 | No real agent has run against the harness | Phase 5 proper. Run it now that the checker holes are closed, with and without checker feedback. |
| 24 | Harness limits | Tests call `Step` directly, not through `interp`; no PHI002 temptation task; tamper check is git-based and misses copying the repo elsewhere. |
| 25 | PHI at the ingestion boundary | `ingest/fake` is a stub. Real adapters (EMR/FHIR) need review, and the rule "no code outside checked packages handles PHI" (assumption 6 in doc 02) is process, not code. |
| 26 | CI does not exist | The checker, `go test`, the harness self-test and the CODEOWNERS rule are not wired to run from a protected branch. |
| 27 | CODEOWNERS assumes a GitHub handle | Set to `@cantwellnc` from the git user; confirm. It lists `/checker/`, which does not exist yet. |
| 28 | Merge history | Agent branches were merged into `v1` with merge commits. Worktrees under `.claude/worktrees/` and their branches (`worktree-agent-*`) are still present and can be deleted. |
| 29 | `main` is empty | All work is on `v1`; two agents initially branched from `main` and found nothing. Decide when `v1` becomes `main`. |

## Doc corrections

- Docs 01 and the README say "12 leaks plus the reflect import". The actual count on `fixtures/app` is 11 PHI001-003 diagnostics plus PHI004 (12 total). `TestGoldenAppCounts` pins this.
- Doc 01 describes `Clinician(w, label, s)`; the writer parameter was removed in the checker round.
- Doc 04 reflects the checker before this round; the findings are now fixed (see above), and fixtures use `// want` annotations.
- Doc 02 says the checker is one `go/analysis` pass; it is still the stdlib-only prototype (item 1).

## Decisions needed from you

1. `comb` truncation: silent (current) or explicit error/`Option` (recommended)?
2. Enforce PHI005 outside `goop/ingest` (done) — confirm the package layout for real adapters.
3. When does `v1` replace `main`, and should the agent branches be deleted?
4. Run the real-agent experiment next, or the `go/analysis` port first?
