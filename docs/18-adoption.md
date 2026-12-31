# 18. Adopting goop as a dependency

The phi-journey trial (docs/15) adopted goop by copying `trusted/phi` and
`trusted/sinklib` into the service: 786 lines. A `replace` directive did not work
because the checker found trusted packages relative to the analyzed module, so calls
into goop's own packages counted as calls into untrusted code. The copy was then
trusted *and* editable in the service repository: mutant 43, an agent adding a Reveal
helper to the copy, went unreported.

Now a service requires goop and imports its packages. Nothing is copied.

## What is trusted

| Package | How the checker treats it |
| --- | --- |
| `github.com/cantwellnc/goop/trusted/phi`, `github.com/cantwellnc/goop/trusted/sinklib` | Trusted by import path, in every module. Not checked; receives PHI |
| `github.com/cantwellnc/goop/ingest/...` (`fake`, `fhir`, `sqlrow`) | Checked in goop's CI, so calls into it are treated like calls into your own checked packages |
| `<service>/ingest/...`, or the `phicheck.json` list | The service's ingestion code: may call `phi.New`, read raw input (PHI007, PHI008) and is held to PHI009 |
| `<service>/trusted/...` | Nothing special. A copy of goop's trusted code here is checked like any other package |
| Everything else in the service | Checked by every rule |

`checker.Goop` holds goop's module path (`goop`); a test fails if it drifts from go.mod.
`-phi` and `-trusted` still override all of this, for a module that keeps a copy during
migration. That copy is then trusted and editable again, so treat those flags as temporary.

## Step by step

1. **Require goop.** In the service's go.mod:

   ```
   require github.com/cantwellnc/goop v0.0.0-<pseudo-version>   // go get github.com/cantwellnc/goop@<sha or tag>

   // optional, local development only: replace github.com/cantwellnc/goop => ../goop (or go.work)

   tool github.com/cantwellnc/goop/cmd/phicheck    // the checker runs at the library's version
   ```

   Run `go mod tidy`. The `tool` line also keeps the requirement while no package
   imports goop yet; phicheck fails (exit 2) on a module without `github.com/cantwellnc/goop/trusted/phi`.

   The module path is the repository path, so `go get` resolves a commit or tag and go.sum
   pins it; CI needs no replace.

2. **Import, don't copy.** `github.com/cantwellnc/goop/trusted/phi` for `Sensitive`, `github.com/cantwellnc/goop/trusted/sinklib`
   for sinks, `github.com/cantwellnc/goop/ingest/fhir`, `github.com/cantwellnc/goop/ingest/sqlrow` for adapters. Delete any copy of
   `trusted/` and `ingest/` that came from goop. The phi-journey example moved over by
   deleting its `trusted/` and rewriting one import prefix; nothing else changed.

3. **Name your own adapters.** By default `<module>/ingest` and everything below it. For
   other directories, add `phicheck.json` at the module root:

   ```json
   {"ingest": ["internal/adapters"]}
   ```

   Entries are module-relative directories; a package at or below one is ingestion code.
   The file replaces the `<module>/ingest` default (list it too if you want both). `-ingest`
   on the command line replaces everything. Unknown keys and `..` are errors.

4. **CODEOWNERS.** Ingestion code mints `Sensitive` values and handles raw PHI as plain
   strings, so a human reviews every change to it:

   ```
   /ingest/              @your-team-leads
   /internal/adapters/   @your-team-leads   # whatever phicheck.json lists
   /phicheck.json        @your-team-leads   # widening it makes more code ingestion code
   /cmd/                 @your-team-leads   # start-up code chooses sink destinations
   /.phi-baseline        @your-team-leads
   /internal/phicanary/  @your-team-leads
   /.github/workflows/   @your-team-leads
   /go.mod  /go.sum  /go.work   @your-team-leads   # which goop, and from where
   ```

   Turn on "require review from code owners" for the protected branch, or these lines do nothing.

5. **A canary.** A package nothing imports, holding one deliberate violation per rule,
   each marked `// want CODE`. The gate requires every one in the checker's output, which
   proves the checker ran to the end with its rules intact:

   ```go
   package phicanary

   import (
   	"fmt"
   	"log"
   	"net/url"

   	"github.com/cantwellnc/goop/trusted/phi"
   )

   func leak(s phi.Sensitive[string])      { fmt.Println(s) }              // want PHI001
   func erase(s phi.Sensitive[string]) any { return s }                    // want PHI002
   func mint() phi.Sensitive[string]       { return phi.New("", "", nil) } // want PHI005
   func logURL(u *url.URL)                 { log.Print(u) }                // want PHI010
   ```

6. **Baseline what exists.** Existing violations go into `.phi-baseline`; CI then fails
   only on new ones (see the README's phibaseline section):

   ```sh
   go build -o bin/phicheck github.com/cantwellnc/goop/cmd/phicheck
   go build -o bin/phibaseline github.com/cantwellnc/goop/cmd/phibaseline
   bin/phicheck ./... > out 2>&1; bin/phibaseline write -canary internal/phicanary -init < out
   ```

7. **CI.** Copy `ci/service/phi.yml` to `.github/workflows/phi.yml`, set `PHI_CANARY`.
   It runs goop's `ci/phi-gate.sh` from the module directory (`go list -m -f '{{.Dir}}' goop`),
   so the gate is the one at the goop version the service requires and is not a file in the
   service repository. The gate:

   - refuses a `replace github.com/cantwellnc/goop => <dir>` whose directory is inside the service repository,
     and a `vendor/github.com/cantwellnc/goop` that differs from the required module: either would put goop's
     trusted code where a change can edit it (mutant 43 again);
   - builds phicheck and phibaseline from goop;
   - runs phicheck on `./...` minus the canary and `PHI_EXCLUDE`, plus the canary;
   - runs `phibaseline check -strict`, then `phibaseline compare` against `.phi-baseline`
     at `BASE_REF` (the PR's base, or the previous commit on a push).

   The first change that adds `.phi-baseline` has nothing to compare against: run it with
   `BASE_REF=` and a reviewer.

`cmd/phicheck/dependency_test.go` does all of this in a temporary module outside the
goop tree: it requires goop through a replace directive, builds phicheck from the service
module (the tool route), and checks that `phicheck ./...` and `go vet -vettool` report the
same six diagnostics, that the clean packages pass both ways, that a service-local
`trusted/sinklib` with a Reveal helper is reported (PHI003), and that without
`phicheck.json` the adapter's `phi.New` becomes PHI005.

## PHI009: output from ingestion code

Ingestion code holds raw input as plain strings and bytes before it seals them, so
its errors and logs are the weak spot. The trial missed four leaks there (mutants 15-18):
a next-page URL in an error, a response body read into a status error, a raw reference
in `slog.Debug`, a decode error quoting the reference. The seed command echoed an upstream
error body into an error the same way.

In an ingestion package (non-test files), every argument of these calls is checked:
`fmt.Errorf`, `fmt.Print*`, `fmt.Fprint*` (not the writer), `errors.New`, `errors.Join`,
`log.Print*/Fatal*/Panic*/Output` and the same `*log.Logger` methods, every `log/slog`
function and `*slog.Logger` method that logs or builds attributes, `http.Error`'s message,
and the `panic`, `print` and `println` builtins. `fmt.Sprint*` is not checked: it builds
URLs and queries too, and its result is judged wherever it lands.

Allowed, and why:

| Argument | Why it cannot carry input text |
| --- | --- |
| a constant | it is in the source |
| a number, bool, `time.Duration`, status code, `slog.Level` | no free text; `len(raw)` is fine |
| any operand of `%T` | prints the type's name only |
| a package-level error variable (`ErrNotFound`, `io.EOF`, `sql.ErrNoRows`) | its text is fixed at start-up |
| `ue.Err` where `ue` is a `*url.Error` | `url.Error`'s own text includes the URL; its `Err` is the transport failure (dial, TLS, timeout, context), which names hosts and ports, not paths or queries |
| `ctx.Err()`, `context.Cause(ctx)` | a context error (a custom cause is your own code) |
| a nested `errors.New`, `fmt.Errorf`, `errors.Join` call | its own arguments are checked |
| a value of a concrete error type declared in an ingestion package (`*fhir.Error`, `*sqlrow.Error`) | its `Error` method is ingestion code under CODEOWNERS; PHI009 does not read method bodies |
| `http.StatusText(code)` | returns one of a fixed set of reason phrases |
| `context.Context`, `slog.Attr`, `slog.Value` | a context is not printed; attributes are built by slog calls this rule checks |
| a value containing `phi.Sensitive` | PHI001/PHI002 report it already |

Reported: every other value. In practice: non-constant strings (`next`, `raw`,
`w.Reference`, `u.String()`), `[]byte` (`io.ReadAll(res.Body)` and `string(msg)`),
`*url.URL` and `url.Values`, structs and their `%v`, `[]any` spread with `...`, and
error values of any other type, because errors from parsers, decoders and clients quote
their input (`strconv.Atoi: parsing "123-45-6789"`, json's unknown-field errors,
`*url.Error`).

Fixtures: `fixtures/ingestout/bad` (each banned case) and `fixtures/ingestout/good`
(each allowance), checked as ingestion code by `TestIngestOutput`; goop's own
`ingest/fhir` and `ingest/sqlrow` already pass.

**Burden, measured on the phi-journey service.** Ported to require goop, its ingest
adapter (`ingest/fhir`) gets five PHI009 findings, all in one function:
four format a `resourceType string` parameter that every caller passes as a constant,
and one wraps `%w` an error from the same package's `get`, which already returns only
sanitized errors. Each fix is a line: drop the resource type from the message or give
each a constant message, and wrap a sentinel instead of `err`. Or baseline them. The same
port catches mutants 15, 16, 17 and 18.

## PHI010: URLs and request input in output, outside ingestion

PHI008 covers reading the request *body* outside ingestion. Mutant 46 logged `r.URL` in
auth middleware: the query string can carry a patient identifier, and the body rule does
not see it. Banning every read of `r.URL`, `r.Header` or `r.FormValue` outside ingestion
would flag every router and auth check, so PHI010 bans them where they leak: as (part of)
an argument to the same error, log and print calls, in non-ingestion, non-trusted packages.

Reported when an argument:

- has type `*url.URL`, `url.URL`, `url.Values`, `*url.Userinfo` or `http.Header`;
- contains (syntactically) `r.URL`, `r.Header`, `r.Form`, `r.RequestURI`, `r.Trailer`,
  `r.FormValue(...)`, `r.PathValue(...)`, `r.Referer()`, `r.Cookie(...)`/`Cookies()` on an
  `*http.Request`, for example `r.URL.Query().Get("patient")` or `"id " + r.PathValue("id")`;
- is `[]byte` printed with anything but `%x`/`%X`/`%T`: bytes in a message are almost
  always a body (the seed command's `fmt.Errorf("status %d: %s", code, msg)`).

Allowed: `r.Pattern` (the matched route) and `r.Method`, which come from the server's
route table; numbers such as `len(r.URL.RawQuery)`; `http.Error`'s message, which answers
the client that sent the request. Body accessors (`PostForm`, `PostFormValue`,
`MultipartForm`) stay PHI008's. On the phi-journey service PHI010 reports one line (the
seed command's body echo) and nothing in its handlers or middleware.

Fixtures: `fixtures/requestout/bad` and `fixtures/requestout/good`. The canary has a PHI010 line.

## Limits

- **No data flow.** Both rules judge each argument by its own type and syntax.
  `raw := r.URL.String(); log.Print(raw)` is missed by PHI010 (pinned in
  `fixtures/requestout/bad`). PHI009 does not have this gap for strings, because it reports
  every non-constant string in ingestion output, but it pays for that in false positives.
- **Propagated errors.** PHI009 checks error *construction* and output calls. An ingestion
  function that returns a decoder's or parser's error unchanged (`return nil, err`) passes
  its text, possibly quoting input, to the caller; the caller may log it, and outside
  ingestion nothing checks an `error` value. Adapters should map such errors to sentinels
  or their own error type at the point they arise, as `ingest/fhir` and `ingest/sqlrow` do.
- **Error types and `Error` methods** declared in ingestion packages are trusted to be
  clean; their bodies are not checked (they concatenate strings by nature).
- **Other output paths.** Only the listed calls are outputs. Writing to an `io.Writer`
  directly (`w.Write`, `os.Stderr.WriteString`), third-party loggers (zap, logrus,
  zerolog), metrics labels and trace attributes are not covered.
- **Request inputs outside output calls.** `r.URL`, `r.Header`, `r.FormValue` and friends
  are not treated as PHI sources in general: a handler can still put a query parameter in
  a database row or a response. Only body reads (PHI008) and output (PHI010) are rules.
  `r.FormValue` also reads a POST body, which PHI008 does not report.
- **No canary for PHI009**: the canary is not ingestion code. `TestIngestOutput` pins it instead.
- **A replace directive is trusted as is.** The gate refuses an in-repository replace and a
  modified vendor copy, but a replace to a directory outside the repository is whatever that
  checkout holds. Use the required version in CI, not a replace.
- `-phi`/`-trusted` overrides bring back the copied-and-trusted setup and its hole.
