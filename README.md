# goop: PHI discipline + workflow rules (Track B)

Everything on `track-a`, plus rules for agent-written Temporal workflows.
Adopt this only for workflows that need durability, retries or replay.
Temporal is the runtime. Nothing here reimplements it.

## Added on top of Track A

| Path | What it is |
| --- | --- |
| `cmd/phicheck/subset.go` | SUB001 to SUB006, applied to `goop/agent/...` |
| `trusted/comb` | Total, bounded helpers for what the rules ban |
| `agent/triage` | Example workflow. Holds a patient reference, never PHI |
| `activities/triage` | Its activities. PHI is looked up here and leaves through `sinklib` |

## Try it

    go test ./...
    go run ./cmd/phicheck ./agent/triage ./activities/triage   # exit 0

## How PHI and Temporal fit

Temporal stores workflow and activity inputs and results in its history. Pass
references, not PHI. A `Sensitive` value marshals to `"[PHI]"`, so it cannot
round-trip through history, and phicheck rejects passing one to `ExecuteActivity`.

The history still holds the reference and whatever activities return. In the
example that includes a potassium value, which is clinical data. Treat the
Temporal store as in scope.

## Limits

- The example runs in Temporal's test environment only, not against a server.
- There is no worker program.
- The import allowlist has had one workflow written against it.
- The subset rules do not check which `workflow` or `temporal` functions are used.
- See the limits on `track-a`.

Change PHI rules on `track-a` and merge it into this branch.
