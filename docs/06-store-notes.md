# Store notes: persistence, PHI at rest, crash recovery

## Log model
`interp.Store` is an append-only per-workflow log of `Entry{Origin, Events}`.
The first entry holds `Start`. Every later entry atomically records the
outcome events of one effect plus its completion marker (`Origin` = that
effect's idempotency key `workflow/eventIndex/effectIndex`, with `/pN` suffixes
for Parallel children). One JSON line per entry, fsynced.

## PHI at rest: sealed, not plaintext
`phi.Sensitive` has no serializer (its `MarshalJSON` emits `"[PHI]"`). The only
way out is `phi.Seal`, which AES-256-GCM encrypts value, default and the set of
admitted sinks under a **caller-supplied 32-byte key**, with AAD
`workflowID|field` so ciphertexts cannot be moved between workflows/fields.
`phi.Open` returns a `Sensitive` with the policy rebuilt via `AllowOnly`.
Non-PHI fields (ward, lab values, event names) are plaintext so logs stay
operable. Alternative considered: reference tokens into a separate vault; that
needs a second durable service, so we chose encryption with an external key.

Risks:
- Key custody is the whole guarantee. Lose the key: logs are unrecoverable.
  Leak it: all history is readable. No rotation yet (add a key-id to the line).
- Policies are funcs; we persist their verdict over the known sinks
  (`allSinks`). A new Sink must be added there or it fails closed after reload.
- `NewCipher`/`Seal`/`Open`/`NewFileStore` accept caller keys. Untrusted code
  that can call them can encrypt PHI under its own key and read it back.
  phicheck does not currently restrict them (checker not edited here). Recommended:
  restrict `Seal`, `Open`, `NewCipher` like `Reveal`, and forbid agent packages
  from importing `goop/trusted/interp`.
- Torn last line (crash mid-write) is ignored on load; corruption elsewhere errors.
- Metadata (ward, existence of a workflow) is not hidden.

## Crash recovery
`Resume` replays every logged event through `Step` (no effects), computing
the effect keys each event emitted; effects whose key has no completion entry
are pending and are performed in order, then the loop continues. Effects are
therefore at-least-once; Backends must dedupe on the key (see the `fake` in
interp_test.go). Log/Show are re-emitted if the crash hit before their marker.
`After` restarts its full delay on resume (start time is not persisted).
When a Parallel fails (budget/deadline) none of its children are recorded, so
all re-run on Resume under the same keys.

## Budgets
`MaxSteps` (events in log), `MaxAttempts` (total backend attempts per
invocation), `Deadline` (wall clock on the injected `Clock`). Exceeding one
returns an error and records nothing for the in-flight effect, so a later
`Resume` with a fresh budget continues.
