# Database sink: writing and reading PHI with `database/sql`

Answers the trial's rank-2 need (`docs/09-track-a-trial.md`): the "database bind and scan"
diagnostics were right, and the team had no safe way to write the code. All data in the tests
is synthetic.

| Piece | Where |
| --- | --- |
| `phi.SinkDatabase`, `phi.Admits` | `trusted/phi/sink_db.go` |
| `sinklib.Arg`, `ArgString/Int/Float/Bool/Time/Null/PHI`, `DB`, `OnDB/OnTx/OnConn`, `DB.Exec`, `DB.QueryRows`, `DeniedError`, `DBError` | `trusted/sinklib/db.go` |
| `sqlrow.Query`, `Rows`, `Col` (`String`, `Int`, `PHIString`), `Error` | `ingest/sqlrow/sqlrow.go` |
| A repository using both | `ingest/sqlrow/example` |
| The hand-written version the checker rejects | `fixtures/sqlrepo/bad` |
| Things a caller might try | `fixtures/sqlrepo/attacks` |

## API

Write (the repository code is the whole example; see `example.go`):

```go
db := sinklib.OnDB(sqlDB) // or OnTx(tx), OnConn(conn)
_, err := db.Exec(ctx, `INSERT INTO patients (id, ward, name, phone) VALUES (?, ?, ?, ?)`,
    sinklib.ArgString(p.ID), sinklib.ArgString(p.Ward),
    sinklib.ArgPHI(p.Name), sinklib.ArgPHI(p.Phone))
```

Read:

```go
rows, err := sqlrow.Query(ctx, db, `SELECT id, ward, name, phone FROM patients WHERE id = ?`, sinklib.ArgString(id))
defer rows.Close()
if rows.Next() {
    err = rows.Scan(sqlrow.String(&p.ID), sqlrow.String(&p.Ward),
        sqlrow.PHIString(&p.Name, "[withheld]", grant.Stored),   // a reviewed grant from ingest/grant
        sqlrow.PHIString(&p.Phone, "[withheld]", grant.Stored))
}
```

A value that is to be written back must be sealed under a grant that names the database sink:
`grant.Stored` (clinician-ui, database) or `grant.Served` (also api-response). `SinkDatabase` is
never implied by another sink.

## Decisions

1. **`Arg` is a struct, not `any`.** Plain values get typed constructors; PHI gets one,
   `ArgPHI(Sensitive[string])`. The Sensitive value stays inside the `Arg` until `Exec` resolves
   it in trusted code. Nothing returns the raw value. Only `string` PHI is supported; other
   types need their own constructor and a review.
2. **`DB` is a concrete type, not an interface.** Any interface that `*sql.DB` satisfies
   (`ExecContext(ctx, q, args ...any)`) can also be satisfied by a caller's own type, which
   would then receive the concretized PHI as plain `any`. `DB` has unexported function fields and
   is built only from `*sql.DB`, `*sql.Tx` or `*sql.Conn`. Cost: one more line to wrap a handle,
   and no mock of the interface in tests; tests use a fake driver (`sql.OpenDB`) instead.
3. **Denial is an error, never a placeholder.** `Concretize` returns the default when the policy
   denies, which for a database would silently store `[withheld]`. `phi.Admits` answers
   yes/no without returning a value, so `bind` can refuse. Every argument is resolved before the
   driver is called, so a denial in argument 3 leaves nothing written. The policy is asked before
   and after the value is read; a policy that changes its answer in between (policies must be
   pure) is also a denial. A zero `Sensitive` has no policy and is denied.
4. **`phi.Admits` is not on the checker's restricted list.** It returns one bit, so anyone may
   call it. It must never gain a variant that returns the value: the checker only restricts
   `Reveal` and `Concretize` by name, and cannot be changed from this change.
5. **Errors are rebuilt, not wrapped.** Writes: when at least one argument is PHI, a driver
   error is replaced by `*sinklib.DBError`; only `context.Canceled`, `DeadlineExceeded`,
   `sql.ErrConnDone`, `sql.ErrTxDone` and `driver.ErrBadConn` survive for `errors.Is`. Without
   a PHI argument the original error is returned, because there is nothing to protect and
   losing it costs debugging. Reads: every error from `Next`, `Scan`, `Err` and `Close` is
   replaced by `*sqlrow.Error` (position and sentinel only), because `database/sql`'s own scan
   error quotes the value ("converting driver.Value type string ("...") to a int64"), which the
   tests demonstrate. Cost: constraint violations (`unique`, `foreign key`) are no longer
   distinguishable by driver code. If that is needed, add a classifier in `sinklib` that maps
   known driver codes to a fixed enum, and review it as a new sink.
6. **`DeniedError` has a plain `string` sink field.** The checker treats any struct holding a
   `phi.*` named type as PHI-bearing, so a `phi.Sink` field would make `errors.As(err, &den)`
   in application code a PHI001.
7. **Reads live in `ingest/sqlrow` because minting needs `phi.New`.** The caller names a
   reviewed grant (`ingest/grant`) and a placeholder at the boundary; it cannot pass a
   `phi.Policy` (audit W1: a func literal admitting every sink widened a clinician-only value
   to the log on read-back). `PHIString` rejects an invalid grant and a NULL column is an error.
   The grant is not stored with the row, so the reader still chooses among the reviewed grants;
   the widest is `grant.Served`, and none admits the log. Scanning is all-or-nothing: temporaries are filled
   first, destinations are assigned only if the whole row scanned, and temporaries are cleared
   after a failure.
8. **`sqlrow.Query` hides the rows; `sinklib.DB.QueryRows` returns `*sinklib.Rows`.**
   `QueryRows` must be exported so `sqlrow` can use it. It returns a wrapper, not `*sql.Rows`,
   whose `Next`/`Scan`/`Err`/`Close` errors keep only sentinels (audit W2: a driver's iteration
   error quoted the bound PHI argument). `QueryRows` and `Rows.Scan` are PHI007 outside
   `ingest/` and `trusted/` (audit W3), so application code calls `sqlrow.Query` only.
9. **A repository that mints values lives under `ingest/`** (`example` does), because it
   calls `phi.New`. A repository elsewhere reads with `sqlrow.PHIString(.., grant.X)`.
   Outside `ingest/` and `trusted/`, naming the type `phi.Policy` or converting a func to it is
   PHI005, so a new ingest API that took a policy would not reopen W1 unnoticed.
10. **`Arg` redacts itself** under `fmt`, JSON and `slog`. `fmt` cannot call methods on an
    unexported struct field, so a struct holding an `Arg` would otherwise print the Sensitive's
    fields. The checker also reports `Arg` going to untrusted code, since it is PHI-bearing.

## Review checklist for a change to this code

It is trusted: `CODEOWNERS` covers `trusted/` and `ingest/`, and the checker does not look
inside `trusted/`.

- No exported function or method in `phi` or `sinklib` returns a `T` from a `Sensitive[T]`,
  a value derived from it that reveals content (length, hash, a prefix), or a pointer to it.
  `phi.Admits` returns `bool` only.
- No `any`, `interface{}`, `reflect`, `unsafe`, `io.Writer` or `fmt.Stringer`-style hook in the
  exported signatures. `DB` must stay concrete with unexported fields.
- Every path that calls `phi.Concretize` first calls `phi.Admits` for `SinkDatabase`, and every
  denial returns before the first `d.exec` / `d.query`.
- No error returned to a caller contains: an argument, the placeholder, a driver error's text
  (when a PHI argument is bound), or the SQL text of a statement with PHI. `%w` of a driver error
  is a leak. Sentinels are matched with `errors.Is` and re-created, never wrapped.
- New `Arg` kinds: check `Format`/`String` redaction still holds and that `bind` has a case
  (the default branch must stay an error).
- `sqlrow`: every `phi.New` takes its policy from a reviewed `grant.Grant`, never a caller's `phi.Policy`;
  nothing logs or stores `raw`; a failed scan assigns nothing and clears temporaries.
- Anything new that exposes `*sql.Rows`, `*sql.Row`, `*sinklib.Rows` or a `sql.Scanner` to
  callers: that is a raw read path. `QueryRows` outside `ingest/` is PHI007; inside it, review.
- `SinkDatabase` stays opt-in. No policy helper should add it by default.
- Tests still cover: round trip, denial writes nothing (including a flapping policy), driver
  echo withheld on write, read and iteration, the redaction of `Arg`, and the documented limit.

## What this does not protect against

- **The driver and the database see the real value.** That is the point of the sink. A driver,
  a `driver.Connector` or a proxy given to `sql.OpenDB` is part of the trusted base: a malicious or
  buggy one can log or capture every argument. Review and `CODEOWNERS`-protect wherever `sql.Open`
  or `sql.OpenDB` is called. The checker does not look at drivers.
- **Driver and server query logging.** Statement and bind-value logging (`log_statement`,
  slow-query logs, tracing wrappers such as an `otelsql` driver) records PHI in the clear.
  Turn it off or redact there. Not in this code's reach.
- **Other error paths.** Errors from the driver while the *caller* has no PHI argument are
  returned unchanged (decision 5), so a plain-string argument that is really PHI can be quoted
  back. `database/sql` errors that do not pass through `Exec`/`QueryRows`/`sqlrow` (for example
  `Begin`, `Commit`, `Ping`, `sql.Open`) are the caller's, and `Rows.Scan` on a `*sql.Rows` the
  caller got elsewhere is reported as PHI007 outside `ingest/`, but not guarded inside it.
- **SQL text built from PHI.** The query string is a plain `string`. Code that builds it from
  unwrapped data (concatenation, `fmt.Sprintf`) can put PHI in the statement text, and the text can reach driver and server
  logs. A `Sensitive` cannot be put in a string without `Concretize`, so
  this only affects data that is already plain. Use constants with placeholders.
- **Scanning a PHI column into a plain destination.** `sqlrow.String(&s)` on the `name` column
  returns the raw text, and the checker cannot know the column is PHI. This is asserted in
  `TestLimitPlainScanOfPHIColumnIsNotPrevented`. That remains true inside `ingest/`. Outside
  it, `rows.Scan` / `row.Scan` from `database/sql` and sinklib's `QueryRows` / `Rows.Scan` are
  reported as PHI007 (`docs/14-closing-holes.md`),
  so application code cannot read a column into a plain variable except through
  `sqlrow.String`/`Int`, where the choice of a plain column is explicit in the code. Choosing
  `sqlrow.String` for a PHI column is still not detected; the mitigation is review: a PHI column
  is read only by `PHIString`.
- **Plain arguments that are PHI.** `ArgString(p.Name)` is only reachable if the caller already
  holds a raw string.
- **Data at rest, the wire, access control, and what a row means** are unchanged. A policy that
  admits `SinkDatabase` says the value may be stored, not who may read it back.
- **Stateful policies.** The double `Admits` check catches a policy that flips; it does not make
  an impure policy safe.
- **Timing and size** of the statement and error latency are visible to the database.
- Only `Sensitive[string]` is supported. NULL PHI columns are errors, not a value.
