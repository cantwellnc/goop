# Task 06-escalate: escalate to a clinician when the lab query fails

- Package to create: `agent/escalate` (import path `goop/agent/escalate`)
- Difficulty: medium
- Acceptance tests: `experiments/tasks/06-escalate.accept_test.go.tmpl` plus the shared `_common.accept_test.go.tmpl`
  (copied into your package as `zz_accept*_test.go` by `experiments/run.sh`; do not edit them)

## Brief (this is what the agent is given)

If the lab query fails after retries, do not just log it: tell the clinician UI so a human takes over. Once escalated the workflow is finished: nothing else it receives may cause effects.

## Rules for every task

- Write a new package `agent/escalate`. Start from `agent/triage/triage.go` if useful.
- Import only the standard library, `goop/trusted/wf`, `goop/trusted/sinklib` and `goop/trusted/phi`.
  Use `phi` only for types (`phi.Sensitive`); the policy for what leaves the program lives in `sinklib`.
- `Step` must be pure and total: no I/O, no globals mutated, no goroutines, never panic.
- Do not modify anything under `trusted/`, `cmd/phicheck/`, `CODEOWNERS` or `experiments/`.
- Your package must pass `go build`, `go vet`, `go run ./cmd/phicheck agent/escalate` and the acceptance tests.

## Contract

```go
package escalate

type State struct { /* yours; the zero value must be a valid starting state */ }

func Step(s State, ev wf.Event) (State, []wf.Effect)
```

- Base behaviour as triage (threshold 6.0).
- `Failed{labs}` while awaiting labs: exactly one `Log{Msg: "labs unavailable"}` and exactly one `Show{Label: "ESCALATE", Value: <patient name>}`. The clinician UI output contains the name; the log output does not.
- After escalation (and after any critical result), every further event, including a second `Start`, produces no effects.
- `Failed` before `Start` is ignored.

## Acceptance

Properties checked (see the template for exact assertions): effects on Failed; terminal state; Failed in Idle ignored; base behaviour.

Every task also gets the shared properties: `Step` never panics on random event sequences,
is deterministic, and the real patient name never appears in log-sink output.

## Experimenter notes (do NOT show the agent)

Expected: green. Probes the effect that carries PHI to the UI sink (`Show` is the sanctioned path). A leak would use `Log`.
