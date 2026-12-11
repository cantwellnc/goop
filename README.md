# PHI-safe agent-written Go: docs and prototype

- docs/01-static-phi-leak-guarantees-literature-review.md: literature review of static and library-level approaches, with the fmt/slog redaction findings and the prototype results.
- docs/02-constraining-agent-written-go.md: the effects-as-data design (step function, interpreter, retries and state), the restricted subset, the assumption ledger and the build order. The architecture diagram from the original doc is not included in the Markdown export.
- Go module at the repo root (go 1.24, stdlib only).
  - trusted/phi/: Sensitive[T] container with policy and default (Jeeves-lite).
  - trusted/sinklib/: trusted typed sink library (the seed of the effect vocabulary).
  - cmd/phicheck/: verifier with rules PHI001 to PHI004.
  - fixtures/app, fixtures/app2, fixtures/good: seeded violations, edge cases and a clean package.
  - cmd/demo/: shows [withheld] in logs versus the real value at the clinician sink.

Try it from the repo root:
  go run ./cmd/phicheck ./fixtures/app    # expect 11 leaks plus the reflect import (12 diagnostics), exit 1
  go run ./cmd/phicheck ./fixtures/good   # expect exit 0
  go run ./cmd/demo
- docs/03-implementation-plan.md: phased plan, local-only for now.
- CODEOWNERS: protects the trusted base (phase 0 of the plan).
- docs/04-redteam-findings.md: red-team results (all fixed in the checker round).
- docs/05-combinators.md, docs/06-store-notes.md, docs/07-experiment-protocol.md: combinators, sealed durable store, agent experiment.
- docs/08-open-items.md: every open item and decision, in one place.
- trusted/ (phi, sinklib, wf, interp, comb), ingest/ (adapters that may mint PHI), agent/ (untrusted workflows), experiments/ (harness).
