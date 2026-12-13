# goop: PHI discipline (Track A)

A way to keep PHI out of logs and other untrusted sinks in ordinary Go. No workflow
framework, no runtime, standard library only.

## What you adopt

| Path | What it is |
| --- | --- |
| `trusted/phi` | `Sensitive[T]`: a value with a policy and a default |
| `trusted/sinklib` | The only way PHI leaves: typed log and clinician-UI sinks |
| `ingest/` | Where `Sensitive` values are created. `ingest/fake` is a stub |
| `cmd/phicheck` | Checker for PHI001 to PHI005 |
| `CODEOWNERS` | Protects the trusted code and the checker |

## Try it

    go test ./...
    go run ./cmd/phicheck ./fixtures/good   # exit 0
    go run ./cmd/phicheck ./fixtures/app    # 12 diagnostics, exit 1

## Limits

- The guarantee is enforced by a checker, not proved. Say so.
- The checker follows types, not data flow. Runtime redaction is defense in depth only.
- A new sink or policy in trusted code is a security decision the checker cannot judge.
- The module path `goop/` is hardcoded in the checker, and it checks one directory at a time.
  Both need fixing before another project can use it as is.
- Branching on a `Sensitive` value is impossible, but data you leave unwrapped
  (such as a lab value) can still be revealed by what you do after branching on it.

The `track-b` branch adds workflow rules and a Temporal example on top of this one.
