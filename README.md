# PHI-safe agent-written Go: docs and prototype

- docs/01-static-phi-leak-guarantees-literature-review.md: literature review of static and library-level approaches, with the fmt/slog redaction findings and the prototype results.
- docs/02-constraining-agent-written-go.md: the effects-as-data design (step function, interpreter, retries and state), the restricted subset, the assumption ledger and the build order. The architecture diagram from the original doc is not included in the Markdown export.
- code/phipoc/: Go module (go 1.24, stdlib only).
  - phi/: Sensitive[T] container with policy and default (Jeeves-lite).
  - sinklib/: trusted typed sink library (the seed of the effect vocabulary).
  - cmd/phicheck/: verifier with rules PHI001 to PHI004.
  - app/, app2/, good/: seeded violations, edge cases and a clean package.
  - cmd/demo/: shows [withheld] in logs versus the real value at the clinician sink.

Try it from code/phipoc:
  go run ./cmd/phicheck ./app    # expect 12 leaks plus the reflect import, exit 1
  go run ./cmd/phicheck ./good   # expect exit 0
  go run ./cmd/demo
