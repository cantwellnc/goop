# Closing documented holes (WP3)

Three holes were documented in `docs/09` to `docs/12` as "not enforced". For each: the
mechanism, a command that fails before and passes after, and what the fix cannot do. All
commands run from the repository root with binaries built beforehand
(`go build -o $OLD ./cmd/phicheck` at the base commit 4a803fc, `go build -o $NEW ./cmd/phicheck`
after the change); never `go run` the checker, because it adds lines to stderr.

New codes: PHI006 is reserved for labeled computation (adoption plan), and Track B uses
SUB001 to SUB006, so this work uses **PHI007** and **PHI008**.

| Hole | Fix | Bad fixture, before to after | Clean fixture |
| --- | --- | --- | --- |
| A. raw `rows.Scan` | PHI007 | `fixtures/holes/plainscan`: exit 0 to exit 1 | `fixtures/holes/sqlrowclean`: 0 |
| B. raw request body | PHI008 | `fixtures/fhirhandler/rawbody`, `fixtures/holes/rawbody`: exit 0 to exit 1 | `fixtures/holes/bodyclean`: 0 |
| C. `Log` to stdout | `SetLogDestination` plus start-up restriction | `fixtures/redteam/startupreg` line 22: not reported to PHI003; sinklib tests | n/a |
| D. WP2 audit bypasses (A1, S1, W1, W2, W3) | PHI004, PHI003, PHI005, PHI007 extended; `sinklib.Rows`; `ingest/grant` | `audit/fixtures/*`, `audit/startupshim.sh`: exit 0 to exit 1 | `fixtures/holes/sqlrowclean`: 0 |

None of these is a proof. Each says which entry points are restricted, and the limits list what
is not.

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
| `./ingest/sqlrow/...` with `-ingest=github.com/cantwellnc/goop/ingest/fake` (exemption removed on purpose) | PHI007 at `sqlrow.go:145`, the one `Scan` the adapter exists to wrap |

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
(`-ingest=github.com/cantwellnc/goop/ingest/fake ./ingest/fhir`), `ingest/fhir/fhir.go` lines 141 and 148 are reported:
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

## C. `sinklib.Log` writes to stdout (registered destination)

**Hole.** `Log` printed every line, including PHI that a field's policy admits to `SinkLog`, to
`os.Stdout`, with no way to choose the destination and nothing to review at the call that
chooses it.

**Mechanism.** Same shape as `ClinicianUI`: `sinklib.LogDestination` (`WriteLog(line string) error`),
registered once with `SetLogDestination` (first call wins, `nil` refused, second call returns
`ErrLogDestinationAlreadySet`), and `TryLog` to see the destination's error. `SetLogDestination`
is added to the checker's `startupOnly` table, so calling it outside start-up code is
PHI003, the same as `SetClinicianUI` (since section D: outside `package main`; it was a `cmd/` or
`services/` path prefix). It is not a new code; it reuses the existing start-up rule.

**Deliberate difference from `Clinician`: the default is still stdout.** `Clinician` has no
destination by default because cleartext for a clinician's screen must never fall back to the log
stream. `Log` is the log: stdout is its normal destination, the content is already decided by
each field's policy (the default withholds), and a silent drop would lose operational logs in
every existing service. So registering a destination changes where lines go; it does not make
the unregistered case safe. With no destination, an admitted PHI field is still written to
stdout. Whether that is acceptable is a policy decision (do not admit `SinkLog`), not something
this change enforces. A failing destination does not fall back to stdout (the line could repeat
what the destination refused) and is not reported by `Log`.

**Before / after.**

    # the function is new, so there is no base-commit run of it
    $ $NEW ./fixtures/redteam/startupreg; echo $?        # line 22 is the new case
    ...x.go:22:16: PHI003 SetLogDestination may only be called from start-up code under cmd/ or services/ ...   (now: "from package main")
    1

On the previous build of the checker (binary from change B) the same fixture reports only lines 18
and 20; `TestRedteamCaught/startupreg` fails there on the missing line 22 (checked by running the
fixture, not the test, with that binary).

**Tests** (`trusted/sinklib/log_test.go`): default still stdout with the exact line; with a
destination registered, stdout and stderr stay empty and the destination receives the line with the
admitted value and, for a denied field, the default; one-shot and nil refusal; a failing destination
produces no stdout fallback and `TryLog` returns its error. With the old `sinklib.go` the test file
does not compile (`undefined: SetLogDestination`).

**False-positive measurement** (checker after change C): `./fixtures/ordinary` exit 0;
`./trusted/... ./ingest/... ./cmd/... ./checker ./fixtures/good ./fixtures/httphandler
./fixtures/fhirhandler` exit 0. `Log` call sites are unchanged.

**What it does not do.**
- It does not stop the default (stdout) or make a registered destination safe; the destination
  is trusted code that receives cleartext and needs an owner in `CODEOWNERS`.
- It does not restrict `Log` calls, only the registration.
- Registration is process-wide and one-shot, so tests that register leave it set (the new tests
  reset the package variable; other packages' tests cannot).

## D. Bypasses found by the WP2 audit (`audit/REPORT.md`)

The audit (`wp2-audit`, merged here) left ten deliberately failing tests and four fixtures. Each
fixed finding is now a passing `TestFixed*` test in `audit/` and, for checker rules, `// want`
lines under `TestHoles` in `cmd/phicheck`; each open one is a skipped `TestKnownLimit*` with its
reason. `audit/REPORT.md` has the status column. Before = checker at track-a 3d13fd3.

| Finding | Mechanism | Before | After |
| --- | --- | --- | --- |
| A1 assembly | PHI004 for `.s`/`.S`/`.sx`/`.syso` files in the package directory (from `OtherFiles` and `IgnoredFiles`, and in `CheckDir` from the directory listing, so excluded architectures count) and for any `FuncDecl` without a body. Test files included; `ingest/` not exempt. Code: `checker/lowlevel.go` | `phicheck ./audit/fixtures/asmpeek`: 0 | 1 (2 lines), also with `GOARCH=amd64` and under `go vet -vettool` |
| S1 start-up shim | A start-up-only setter may be referenced only in a non-test file of a package named `main`, or in a test file. A main package cannot be imported, so nothing can re-export the setter. The list is `startupOnly` in `checker/startup.go`: adding a setter (for example a pseudonym key) is one line | `audit/startupshim.sh` shim-only: 0 | 1 |
| W1 policy forging | `sqlrow.PHIString` takes a `grant.Grant` (reviewed table in `ingest/grant`; invalid grants are rejected), not a `phi.Policy`. Outside ingest/trusted, PHI005 also reports the type name `phi.Policy` and a func converted to it implicitly (call argument, assignment, composite literal). Code: `checker/policy.go` | the func-literal attack compiled; `phicheck ./audit/fixtures/policywiden`: 0 | does not compile; the fixture's 8 forging spellings: 1 |
| W2 `QueryRows` errors | `QueryRows` returns `*sinklib.Rows`; its `Next`/`Scan`/`Err`/`Close` errors are `*DBError` with sentinels only | driver text with the PHI argument in `rows.Err()` | withheld |
| W3 plain read-back | PHI007 for sinklib `DB.QueryRows` and `(*Rows).Scan` outside ingest/trusted (`checker/holes.go`) | `phicheck ./audit/fixtures/queryrows`: 0 | 1 (2 lines) |
| P2 FHIR dead end | `fhir.Options.Grant`: zero is `ClinicianOnly`; `Stored` adds the database, `Served` also API responses. All fields of one read share the grant | no sanctioned way to persist or serve | `TestGrantPerOption`, `TestFixedP2_FHIRReviewedGrants` |
| P1, F1, H1 (cache headers), H2 | `AllowOnly` copies its slice; `ward` is `[A-Za-z0-9.-]{1,16}`; the response sinks delete CDN/surrogate cache headers, `Expires`, `Age`; write errors are `sinklib.ErrWrite` | failing audit tests | passing |

**False-positive measurement.** The README's CI set (every package minus the deliberately
violating fixtures and `audit/`) exits 0 with the new rules. `fixtures/holes/sqlrowclean` changed
from taking a `phi.Policy` parameter to naming `grant.Stored`; that parameter would now be PHI005.

**What it does not do.**
- The reader of a database column still chooses the grant: the row does not record the grant
  it was written under. The bound is the widest reviewed grant (`Served`), not the writer's.
- PHI005 on `phi.Policy` is about spelling: a `phi.Policy` value obtained from ingest code
  (`grant.Served.Policy()`) is not reported, and outside ingest nothing accepts one. A future
  ingest API that takes a `phi.Policy` is still a review decision.
- `package main` is a weak identity: any new main package may call a setter. It only affects its
  own binary, which is the start-up code by definition; review `cmd/` mains through `CODEOWNERS`.
- Assembly and `//go:linkname` inside trusted packages are not checked (nothing inside trusted
  packages is).
- Known limits, unchanged (skipped tests in `audit/`): H1's CORS part, H3 (impure policy and
  `Withheld`), H4 (header already committed), F2 (`id` may be an MRN; log a keyed pseudonym).
