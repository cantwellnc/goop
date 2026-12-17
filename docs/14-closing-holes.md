# Closing documented holes (WP3)

Three holes were documented in `docs/09` to `docs/12` as "not enforced". For each: the
mechanism, a command that fails before and passes after, and what the fix cannot do. All
commands run from the repository root with binaries built beforehand
(`go build -o $OLD ./cmd/phicheck` at the base commit 4a803fc, `go build -o $NEW ./cmd/phicheck`
after the change); never `go run` the checker, because it adds lines to stderr.

New codes: PHI006 is reserved for labeled computation (adoption plan), and Track B uses
SUB001 to SUB006, so this work uses **PHI007** and **PHI008**.

## A. Plain `rows.Scan` of a PHI column (PHI007)

**Hole.** `database/sql`'s `Scan` writes a column into a `*string`. The destination is a plain
type, so the checker has nothing to follow, and it cannot know the column is PHI.

**Mechanism.** Any reference to `(*database/sql.Rows).Scan` or `(*database/sql.Row).Scan`, under
any spelling (call, method value, method expression, method promoted through an embedded field),
in a non-test file of a package that is neither trusted (`trusted/...`) nor below an ingest path
(`ingest/...`) is PHI007. Reads go through `ingest/sqlrow`, whose `Rows.Scan` takes `Col` values
(`String`, `Int`, `PHIString`); that is a different method, so it is not reported. This is a rule
about where raw data enters, because the only alternative (guessing which columns are PHI) is
unsound. Code: `checker/holes.go`.

**Before** (base checker, `fixtures/holes/plainscan`, five `Scan` uses):

    $ $OLD ./fixtures/holes/plainscan; echo $?
    0

**After:**

    $ $NEW ./fixtures/holes/plainscan; echo $?
    fixtures/holes/plainscan/plainscan.go:18:12: PHI007 database/sql Scan reads columns into plain destinations, ...
    (five lines: 18, 30, 41, 45, 52)
    1

**Clean** (`fixtures/holes/sqlrowclean`, the same read through `sqlrow.Query` and `rows.Scan(sqlrow.String(..), sqlrow.PHIString(..))`):

    $ $NEW ./fixtures/holes/sqlrowclean; echo $?
    0

**Tests.** `TestHoles` in `cmd/phicheck/holes_test.go` pins the `// want PHI007` lines. With
`checker/holes.go` removed it fails on all five lines ("want [PHI007], got []"); with it, it passes.

**False-positive measurement** (binary after change A):

| Set | Result |
| --- | --- |
| `./fixtures/ordinary` | exit 0, no diagnostics |
| `./trusted/... ./ingest/... ./cmd/... ./checker ./fixtures/good ./fixtures/httphandler ./fixtures/fhirhandler` | exit 0 |
| `./fixtures/sqlrepo/bad` | still exits 1; line 26 now also reports PHI007 next to the existing PHI001 |
| `./ingest/sqlrow/...` with `-ingest=goop/ingest/fake` (exemption removed on purpose) | PHI007 at `sqlrow.go:145`, the one `Scan` the adapter exists to wrap |

**Cost to adopters.** Every raw `Scan` in application code is reported, including for columns
that are not PHI, because the rule cannot tell them apart. Such reads use `sqlrow.String` or
`sqlrow.Int`. Tests are not checked by this rule (non-test files only), like PHI005.

**What it does not catch.**
- Other database libraries (sqlx, pgx's native API, GORM) and `database/sql/driver` used
  directly: only the standard `Scan` methods are named.
- Converting a `*sql.Rows` to an interface with a `Scan` method and calling that: the call is on
  the interface method, which is not matched. (Passing PHI-typed values to interface methods is
  already PHI001, but a `*string` is not PHI-typed.)
- Choosing `sqlrow.String` for a PHI column: still the reviewer's decision
  (`TestLimitPlainScanOfPHIColumnIsNotPrevented`).
- Anything inside `ingest/` or `trusted/`: they are trusted code, reviewed through `CODEOWNERS`.
