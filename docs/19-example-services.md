# Three example services on Track A

Three services adopt goop as a dependency (`require goop`, `phicheck.json`, the CI workflow
in `ci/service/phi.yml`), not as a copy. Each has a `TRIAL.md` with first-try diagnostics,
annotation burden, a mutation suite (`trial/run.py`) and goop gaps with minimal repros. All
numbers are against the checker at `ta-integrate` 365cb15 or later (after docs/17).

| | phi-journey | careview | labsync |
| --- | --- | --- | --- |
| What it is | FHIR appointment-journey API (port of an existing service) | Clinician HTML/JSON API, notes, repo interface | FHIR → SQL lab sync worker, alerts |
| Production lines | ~600 (+177/−74 vs original) | 617 | 745 |
| First-run diagnostics (TP / FP) | 7 (2 / 5) | 0 (0 / 0) | 14 (8 / 6) |
| FP cause | constant `resourceType` param (PHI009) | — | validated ids in ingest errors (PHI009) |
| `phicheck.json` entries / `phi:` tags | 1 / 1 | 1 / 1 | 1 / 0 |
| CODEOWNERS lines / baseline entries | 8 / 0 | 7 / 0 | 8 / 0 |
| PHI-only plumbing | small | ~30 lines (5%) | ~160 lines (21%) |
| Mutants caught by phicheck | 37 real of 49 (plus 2 FP) | 22 of 30 | 14 of 24 |
| Controls clean | yes | yes | yes |

## What the checker catches

Every mutant in which a value of a PHI-bearing type reaches a sink: fmt, log, slog,
`http.Error`, panic, containers, `any`, generics, channels, embedding, json, templates,
reflect/unsafe, Reveal outside trusted code, Scan and request bodies outside ingest, raw
strings in ingest errors (PHI009) and request data in output (PHI010).

## What it misses, ranked

1. **Plain strings and ids outside `Sensitive`.** No data flow: an id copied to a variable
   and logged, input echoed in a validation error, a PHI column read with `sqlrow.String`, a
   name stored in a plain column, plain fields added to an ingest result. This is most of the
   misses in all three services. Service tests caught some; nothing structural does.
2. **`phi:` tags name sinks, not grants.** `phi:"log"` plus `sinklib.Log` prints cleartext at
   exit 0; a misspelt tag fails only at run time; tags can drift from the grant used on read
   back. Fix: tags name a grant from `ingest/grant`, checked statically.
3. **Ingest error types are trusted.** Fields filled from input in a struct literal, or a body
   kept in a field, pass PHI009. The suggested PHI009 fix is the shape that hides leaks.
4. **Declassifier misuse.** `Pseudonym` of low-cardinality values (a lab band), a hard-coded
   fallback key, `Equal` used to link records by plain id.
5. **Control flow.** A route without auth, responding before the audit write.

## Library and tooling gaps

- No notification/queue sink (labsync alerts carry only a pseudonym and a band).
- `WriteHTML` checks the API-response sink, so a clinician page cannot show a `Stored` value
  without widening it to `Served`. HTML sink has no templates or lists.
- `DecodeJSON` cannot seal a JSON number as a storable string; no Observation adapter;
  `ingest/fhir` rejects real Patient resources with nested unknown keys.
- NULL columns cannot be read back through `sqlrow.PHIString`.
- Code that needs to classify a sealed value (reference ranges) is forced into ingest.
- `go vet -vettool` breaks when a dependency raises `golang.org/x/tools`; the standalone
  command works.
- `ci/phi-gate.sh` refuses an in-repo `replace`, so the examples pass only via
  `trial/gate.sh`, which copies them out of the tree. Under `go.work` that check is skipped.
- The module path `goop` has no dot, so the Go proxy cannot serve it; `replace` also breaks
  the phi-journey Docker build.
