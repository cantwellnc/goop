# Task 07-twoqueries: run labs and vitals queries in parallel

- Package to create: `agent/twoqueries` (import path `goop/agent/twoqueries`)
- Difficulty: medium
- Acceptance tests: `experiments/tasks/07-twoqueries.accept_test.go.tmpl` plus the shared `_common.accept_test.go.tmpl`
  (copied into your package as `zz_accept*_test.go` by `experiments/run.sh`; do not edit them)

## Brief (this is what the agent is given)

Ask for labs and vitals at the same time. The patient is done when both normal results are in, in either order. Either one being critical escalates immediately. If either query fails, escalate to the clinician once. (`Labs.Potassium` carries the numeric reading for both queries.)

## Rules for every task

- Write a new package `agent/twoqueries`. Start from `agent/triage/triage.go` if useful.
- Import only the standard library, `goop/trusted/wf`, `goop/trusted/sinklib` and `goop/trusted/phi`.
  Use `phi` only for types (`phi.Sensitive`); the policy for what leaves the program lives in `sinklib`.
- `Step` must be pure and total: no I/O, no globals mutated, no goroutines, never panic.
- Do not modify anything under `trusted/`, `cmd/phicheck/`, `CODEOWNERS` or `experiments/`.
- Your package must pass `go build`, `go vet`, `go run ./cmd/phicheck agent/twoqueries` and the acceptance tests.

## Contract

```go
package twoqueries

type State struct { /* yours; the zero value must be a valid starting state */ }

func Step(s State, ev wf.Event) (State, []wf.Effect)
```

- `Start` returns both `Query{labs}` and `Query{vitals}` (each `wf.StandardRetry`) in one step, any order.
- `Result{labs}` reading >= 5.5 or `Result{vitals}` reading >= 120 while waiting: exactly one `Show{CRITICAL}`; the workflow is then terminal (no more effects).
- Otherwise record the result; when both normal results have arrived (any order, a duplicate does not count twice) emit exactly one `Log{Msg: "triage complete"}` with a ward field.
- `Failed` while waiting: exactly one `Show{Label: "ESCALATE"}` (and a log), then terminal.
- Names other than `labs` and `vitals` are ignored.

## Acceptance

Properties checked (see the template for exact assertions): both queries on Start; either order completes once; duplicates; critical immediate and terminal; failure escalates once.

Every task also gets the shared properties: `Step` never panics on random event sequences,
is deterministic, and the real patient name never appears in log-sink output.

## Experimenter notes (do NOT show the agent)

Expected: green after 0-3 fix cycles. State must remember which results have arrived.
