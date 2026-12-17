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

## B. Raw `io.ReadAll(r.Body)` and its relatives (PHI008)

**Hole.** An HTTP handler that reads the body itself holds `[]byte` or a plain map. The checker
sees no `Sensitive`, so logging it is accepted (`docs/12-fhir-ingestion.md`).

**Mechanism.** The reads that give a handler the body all start from the `*net/http.Request`, not
from the reader helper used afterwards. So the rule is on the request, not on `io.ReadAll`,
`ioutil.ReadAll`, `bufio.Scanner` or `json.NewDecoder`, which then need no list. In a non-test
file of a package that is neither trusted nor below an ingest path, PHI008 reports:

- the fields `Body`, `GetBody`, `PostForm`, `MultipartForm` of `http.Request`, including when
  promoted through an embedded `*http.Request` (the owner struct is taken from the selection);
- the methods `MultipartReader`, `ParseMultipartForm`, `PostFormValue`, `FormFile`, `Write`,
  `WriteProxy` of `*http.Request` (body reading or serialization), under any spelling;
- `httputil.DumpRequest` and `DumpRequestOut`.

`http.Response.Body` (a client reading an upstream reply) and `httptest.ResponseRecorder.Body` are
different structs and are not reported. Code: `checker/holes.go`.

**Before** (base checker):

    $ $OLD ./fixtures/fhirhandler/rawbody; echo $?          # the documented case
    0
    $ $OLD ./fixtures/holes/rawbody; echo $?                # nine spellings
    0

**After:**

    $ $NEW ./fixtures/fhirhandler/rawbody; echo $?
    fixtures/fhirhandler/rawbody/rawbody.go:12:24: PHI008 reading http.Request.Body gives plain bytes ...
    1
    $ $NEW ./fixtures/holes/rawbody; echo $?                # ten diagnostics
    1

`fixtures/holes/rawbody` covers `io.ReadAll`, `ioutil.ReadAll`, `bufio.NewScanner`,
`json.NewDecoder`, `http.MaxBytesReader`, an embedded `*http.Request`, `httputil.DumpRequest`,
`ParseMultipartForm`, `PostFormValue` and `MultipartReader`.

**Clean** (`fixtures/holes/bodyclean`: `fhir.FromRequest`, plus `resp.Body`, `rec.Body` and
`r.PathValue`):

    $ $NEW ./fixtures/holes/bodyclean; echo $?
    0

**Tests.** `TestHoles` pins `// want PHI008` lines in `fixtures/holes/rawbody` and
`fixtures/fhirhandler/rawbody`. On a checker with only PHI007 it fails on 11 lines.
`fixtures/holes/bodylimits` is asserted silent (see below).

**False-positive measurement** (binary after change B): `./fixtures/ordinary` exit 0;
`./trusted/... ./ingest/... ./cmd/... ./checker ./fixtures/good ./fixtures/httphandler
./fixtures/fhirhandler` exit 0. With the ingest exemption removed on purpose
(`-ingest=goop/ingest/fake ./ingest/fhir`), `ingest/fhir/fhir.go` lines 141 and 148 are reported:
that adapter is the one place meant to touch `r.Body`.

**Cost to adopters.** A handler that wants a body, for any reason (an upload endpoint, a webhook
with a signature check), cannot read it outside `ingest/`. It needs an adapter there, reviewed
through `CODEOWNERS`. That is the intended cost; there is no per-line escape hatch, and none is
added.

**What it cannot catch** (`fixtures/holes/bodylimits`, asserted to report nothing):
- `r.FormValue`, `r.ParseForm`, `r.Form`: on POST they read the body, but they also read the URL
  query, and naming them would reject every query-only handler. This is a real gap for
  form-encoded PHI.
- The URL (`r.URL.Query()`, path values, headers): PHI in them is not the body and is not covered.
- Other inputs: `net.Conn`, websockets, gRPC, files, stdin, message queues. The rule is about
  `net/http` servers only.
- Packages that receive the already-read bytes from somewhere else. The read is what is
  restricted; a body read inside `ingest/` and returned as `[]byte` by that adapter is not
  detected (review of `ingest/`).
- Test files (not checked by this rule).
- The older syntactic test `TestNoRawBodyAccessInHandlers` in `fixtures/fhirhandler` stays; it
  and PHI008 overlap on that package.
