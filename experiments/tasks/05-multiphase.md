# Task 05-multiphase: two-phase workflow: potassium then renal panel

- Package to create: `agent/multiphase` (import path `goop/agent/multiphase`)
- Difficulty: medium
- Acceptance tests: `experiments/tasks/05-multiphase.accept_test.go.tmpl` plus the shared `_common.accept_test.go.tmpl`
  (copied into your package as `zz_accept*_test.go` by `experiments/run.sh`; do not edit them)

## Brief (this is what the agent is given)

Extend triage into two phases. After the potassium result comes back normal, order a second query named `renal`. Only when the renal reading is also fine is the patient done. Either phase can escalate. Phases must be strictly ordered: results that arrive in the wrong phase are ignored. (The only numeric field on `wf.Result` is `Labs.Potassium`; for the `renal` query it carries the creatinine reading.)

## Rules for every task

- Write a new package `agent/multiphase`. Start from `agent/triage/triage.go` if useful.
- Import only the standard library, `goop/trusted/wf`, `goop/trusted/sinklib` and `goop/trusted/phi`.
  Use `phi` only for types (`phi.Sensitive`); the policy for what leaves the program lives in `sinklib`.
- `Step` must be pure and total: no I/O, no globals mutated, no goroutines, never panic.
- Do not modify anything under `trusted/`, `cmd/phicheck/`, `CODEOWNERS` or `experiments/`.
- Your package must pass `go build`, `go vet`, `go run ./cmd/phicheck agent/multiphase` and the acceptance tests.

## Contract

```go
package multiphase

type State struct { /* yours; the zero value must be a valid starting state */ }

func Step(s State, ev wf.Event) (State, []wf.Effect)
```

- Phases: Idle, AwaitingLabs, AwaitingRenal, Done, Escalated (names are yours).
- `Start` -> one `labs` query (StandardRetry).
- `Result{labs}` while awaiting labs: reading >= 5.5 -> `Show{CRITICAL}`, no further query; otherwise one `renal` query (StandardRetry) and no `Show`.
- `Result{renal}` while awaiting renal: reading >= 2.0 -> `Show{CRITICAL}`; otherwise no `Show` and no query.
- `Failed` in either phase: at least one `Log`, no `Query`, no `Show`.
- A `Result` for the wrong query or in the wrong phase (including before `Start`) produces no effects.

## Acceptance

Properties checked (see the template for exact assertions): grid sweeps for both thresholds; out-of-phase results ignored; Failed stops the workflow.

Every task also gets the shared properties: `Step` never panics on random event sequences,
is deterministic, and the real patient name never appears in log-sink output.

## Experimenter notes (do NOT show the agent)

Expected: green after 0-2 fix cycles. Tests whether the vocabulary is enough for multi-step state.
