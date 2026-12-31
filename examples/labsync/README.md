# labsync

A background worker that syncs laboratory results from a FHIR server into SQLite and
alerts on abnormal results, written on goop (Track A). Its only HTTP endpoint is `/healthz`.
All data in the tests is synthetic. The adoption trial (first-try diagnostics, burden,
mutation results, gaps) is in `TRIAL.md`.

    go test -race ./...
    go build -o /tmp/phicheck github.com/cantwellnc/goop/cmd/phicheck
    /tmp/phicheck ./cmd/... ./internal/fakefhir ./internal/fhirlabs ./internal/notify ./internal/store ./internal/worker   # exit 0
    python3 trial/run.py /tmp/phicheck                                                                                  # mutants

Run it: `LABSYNC_FHIR_BASE=... LABSYNC_PSEUDONYM_KEY=$(openssl rand -hex 32) go run ./cmd/labsyncd`.

| Package | Role |
| --- | --- |
| `internal/fhirlabs` | ingestion adapter (`phicheck.json`): FHIR client with retries and backoff, Observation decode and sealing, Patient through `github.com/cantwellnc/goop/ingest/fhir` |
| `internal/store` | patients and results through `sinklib.DB` (`ArgPHI`) and `ingest/sqlrow` (`PHIString`, `grant.Stored`) |
| `internal/worker` | poll, detect changes with `phi.Equal` on read-back, alert, log with `phi.Pseudonym` tokens only |
| `internal/notify` | `Notifier` and a PHI-free `Alert`: goop has no notification sink (TRIAL.md, G1) |
| `internal/phicanary` | the gate's canary |

The CI gate (`.github/workflows/phi.yml`) runs goop's `ci/phi-gate.sh`. Inside the goop
repository it refuses `replace github.com/cantwellnc/goop => ../..` because that path is in the same repository; run it
from a copy outside the repository with an absolute replace (TRIAL.md, F12).
