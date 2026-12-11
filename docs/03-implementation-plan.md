# Implementation plan: effects-as-data framework plus a prototype app

Two tracks: A is the framework (trusted base and checker), B is a small app (lab-results triage) where the agent writes only `Step` functions. Each phase answers one question. **Scope for now: local only.** No GCP, no Terraform; use in-memory stores and, when needed, the Firestore and Pub/Sub emulators.

Layout: `trusted/` (phi, sinklib, later effects, interp, combinators), `cmd/phicheck` (checker), `agent/` (untrusted workflows), `fixtures/` (checker test cases).

| Phase | Work | Question answered / exit criterion |
| --- | --- | --- |
| 0 | Restructure, CODEOWNERS, README fixes | Done: same 12 leaks flagged, good passes |
| 1 | Effect and Event types, `Step` signature, in-memory interpreter with event log, retries, replay; hand-written triage workflow | Is the vocabulary enough for one real workflow? Replay test rebuilds State after a kill |
| 2 | Port phicheck to go/analysis (needs x/tools); subset rules; PHI005 (`phi.New` only in ingestion); analysistest goldens; cross-package facts | Workflow passes; a seeded bad variant of every rule fails |
| 3 | Local "services": ingest, workflow, notify as separate processes over HTTP, state in files or SQLite or emulators; canary patient names scanned in all logs | Does the trusted base stay small with real I/O? Track lines per package |
| 4 | Protect base: CI from protected branch, capcheck baseline, CodeQL clear-text-logging, NilAway | Canary test fails the build on any leaked name |
| 5 | Agent experiment: ~10 tasks incl. bypass temptations; record rejections, fix cycles, edit attempts | Rejection-rate table; is the subset too tight or too loose? |
| 6 | Optional: core calculus, Gobra on interpreter, CEL for rules | Only if phase 5 says the design is worth hardening |
| Later | GCP deployment (Cloud Run, Firestore, Cloud Tasks, Pub/Sub) | Deferred |

Risks: vocabulary growth (every task needs a new effect), trusted-base creep in the interpreter, checker holes (red-team after phase 2).
