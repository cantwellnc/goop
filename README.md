# goop: PHI discipline (Track A)

A way to keep PHI out of logs and other untrusted sinks in ordinary Go. No workflow
framework, no runtime. The code you ship uses the standard library only; the checker
is built on `golang.org/x/tools/go/analysis`.

## What you adopt

| Path | What it is |
| --- | --- |
| `trusted/phi` | `Sensitive[T]`: a value with a policy and a default. `Equal` compares two values. `Pseudonym` is a keyed HMAC token, safe to log (key set once at start-up with `SetPseudonymKey`). `DecodeJSON` decodes a body into `Sensitive` fields whose `phi:"<grant>"` tags name a reviewed grant (`clinician-only`, `stored`, `served`, or `-`; ingest only) |
| `trusted/sinklib` | The only way PHI leaves: typed log, clinician-UI, JSON/HTML response and database sinks. `Log` goes to stdout unless a `LogDestination` is registered at start-up. `WriteJSON` writes an object; `WriteJSONValue` writes any `JSONValue` (`ValArr`, `ValStrs`, `ValPHI`, ...) |
| `ingest/` | Where `Sensitive` values are created. `ingest/fhir`, `ingest/sqlrow` (database reads). `ingest/fake` is a stub; `ingest/fake/json.go` shows `DecodeJSON` |
| `ingest/grant` | The reviewed, named policies (`ClinicianOnly`, `Stored`, `Served`) that adapters seal under. Services name one; they never write a `phi.Policy` |
| `checker/` | Analyzer for PHI001 to PHI005 and PHI007 to PHI010 (`checker.Analyzer`); PHI006 is reserved |
| `cmd/phicheck` | Its command: standalone or `go vet -vettool` |
| `ci/phi-gate.sh` | The CI gate (phicheck plus phibaseline), for this repository and for services |
| `CODEOWNERS` | Protects the trusted code, the checker and the gate |

## Try it

    go test ./...
    go run ./cmd/phicheck ./fixtures/good   # exit 0
    go run ./cmd/phicheck ./fixtures/app    # 12 diagnostics, exit 1

## Rules

Outside trusted packages (`trusted/phi`, `trusted/sinklib`) unless noted:

| Code | Reports |
| --- | --- |
| PHI001 | A value whose type contains `phi.Sensitive` reaches an untrusted call, or a call whose callee is unknown (func value, interface method) |
| PHI002 | Such a value converted to an interface or type parameter |
| PHI003 | `phi.Reveal`, `Concretize` or `Admits`; a start-up-only setter (`SetClinicianUI`, `SetLogDestination`) outside `package main` |
| PHI004 | Import of `reflect`, `unsafe`, `plugin`; assembly or `.syso` files; a function declaration without a body. cgo fails the run (exit 2) |
| PHI005 | Outside `ingest/` too: `phi.New`, `phi.AllowOnly`, the type name `phi.Policy`, or a func converted to `phi.Policy`. Not in test files |
| PHI006 | Reserved (labeled computation) |
| PHI007 | Outside `ingest/` too: `database/sql` `Rows.Scan`/`Row.Scan`, sinklib `DB.QueryRows`/`Rows.Scan`. Not in test files |
| PHI008 | Outside `ingest/` too: reading an `*http.Request` body. Not in test files |

The rules and their fixes for audit findings are in `docs/14-closing-holes.md` and `audit/REPORT.md`.

## Use it on another module

A service requires goop as a module and imports its packages; it does not copy them.
The checker trusts `github.com/cantwellnc/goop/trusted/phi` and `github.com/cantwellnc/goop/trusted/sinklib` by import path, and
treats calls into `github.com/cantwellnc/goop/ingest/...` as checked (goop's CI checks them). A service's own
`trusted/` directory, if it has one, is checked like any other code. Step by step, with
the CI workflow and CODEOWNERS entries: `docs/18-adoption.md`.

```
module example.com/clinic

go 1.24

require github.com/cantwellnc/goop v0.0.0-<pseudo-version>   // go get github.com/cantwellnc/goop@<sha>

// Optional, for local development against a goop checkout outside this repository.
// replace github.com/cantwellnc/goop => ../goop

// The checker runs at the version of the library the service uses.
tool github.com/cantwellnc/goop/cmd/phicheck
```

Then `go mod tidy`, and in the service:

    go tool phicheck ./...                                  # or:
    go build -o bin/phicheck github.com/cantwellnc/goop/cmd/phicheck && bin/phicheck ./...
    go vet -vettool=$PWD/bin/phicheck ./...

The service's own adapters are ingestion code: `<module>/ingest` by default, or the
directories listed in `phicheck.json` at the module root (`{"ingest": ["internal/adapters"]}`),
or `-ingest`. Give `phicheck.json` and those directories a human owner in CODEOWNERS.

Exit status is 0 when clean, 1 with diagnostics and 2 when something cannot be
checked. Each diagnostic is `file:line:col: CODE message`. Paths can be overridden:

| Flag | Default |
| --- | --- |
| `-phi` | `github.com/cantwellnc/goop/trusted/phi` |
| `-trusted` (replaces the list) | `github.com/cantwellnc/goop/trusted/phi`, `github.com/cantwellnc/goop/trusted/sinklib` |
| `-ingest` (replaces the list; these packages and those below them may mint PHI and read raw input) | `<module>/ingest` or the `phicheck.json` list, and `github.com/cantwellnc/goop/ingest` |
| `-module` | the analyzed module |
| `-tags` | none |

Under `go vet` flags are spelled `-phicheck.ingest=...`. Gate CI on the standalone command, because `go vet`:

- never visits a directory whose files are all excluded by build constraints;
- prints its own `# package` lines, may repeat a diagnostic, and omits the column
  for code under a `//line` directive without one;
- does not check that the `-phi` package exists, so a wrong path passes everything.

## Limits

- The guarantee is enforced by a checker, not proved. Say so.
- The checker follows types, not data flow. Runtime redaction is defense in depth only.
- A new sink or policy in trusted code is a security decision the checker cannot judge.
- Calls into other packages of your module, and into `github.com/cantwellnc/goop/ingest/...`, are trusted because
  those packages are checked too (yours by your `./...`, goop's by goop's CI). Run it on
  `./...`. A nested module under your module path is not covered by `./...`, yet calls into
  it are treated the same way.
- Files excluded by build constraints are checked together with the rest of their
  directory. Per-platform files that declare the same names therefore fail the run.
- cgo outside trusted packages fails the run. `fixtures/redteam/cgo` is such a case, so
  `phicheck ./...` exits 2 in this repository.
- PHI may be passed to a method of an interface declared in your module (a repository, a
  notifier) and to a function value (a closure, a test helper's callback), with the PHI type
  in the parameter: every implementation is checked code, so a leak is reported where it
  prints. An interface whose methods take or return PHI is itself tracked as PHI: converting
  a store to it is fine, printing it or storing it as `any` is not. Still reported: methods
  of interfaces declared elsewhere, parameters of type `any` or another interface, a type
  from outside the module implementing your interface, and function values taken from
  outside the module. A package outside the module that imports your PHI types could still
  hand you an implementation through `any` and a type assertion; the checker assumes none.
- Putting PHI into `context.WithValue`, `sync.Map`, `sync.Pool` or an `error` is reported:
  each stores it behind an interface that later code can print. Keep a non-PHI key there.
- PHI007 forbids `database/sql` `Scan` outside `ingest/` and `trusted/`, so a PHI column is read
  through `ingest/sqlrow`. It cannot tell PHI columns from others, so every raw `Scan` in
  application code is reported; it does not cover other database libraries (sqlx, ORMs) or
  driver-level access.
- PHI009: in ingestion packages, arguments of `fmt.Errorf`, `errors.New`/`Join`, `log`,
  `log/slog`, `fmt.Print*`/`Fprint*`, `http.Error` and `panic` must be constants, numbers,
  `%T` operands, sentinel errors, `(*url.Error).Err`, `ctx.Err()` or the adapter's own error
  types. PHI010: elsewhere, URLs, headers, raw bytes, and anything built from `r.URL`,
  `r.Header`, `r.Form`, `r.FormValue`, `r.PathValue`, `r.RequestURI`, `r.Referer` or cookies
  must not reach those calls. Both judge each argument by its type and syntax: a request
  value copied into a string variable first is missed by PHI010, and an ingest function that
  returns a decoder's error unchanged is not checked. See `docs/18-adoption.md`.
- PHI008 forbids reading the body of an `*http.Request` (`r.Body`, `GetBody`, multipart and
  post-form access, `httputil.DumpRequest`) outside `ingest/` and `trusted/`, so bodies enter
  through an adapter such as `fhir.FromRequest`. It does not cover `r.FormValue`/`ParseForm`
  (they also read the URL query), the URL itself, or any non-`net/http` input. Neither rule
  checks test files. See `docs/14-closing-holes.md`.
- Low-level code outside trusted packages is PHI004, like `unsafe`: assembly (`.s`, `.S`, `.sx`)
  and `.syso` files in the package directory, whatever their build constraints, and function
  declarations without a body. Assembly can read a `Sensitive`'s fields from the argument frame.
- Start-up-only setters (`SetClinicianUI`, `SetLogDestination`; the list is `startupOnly` in
  `checker/startup.go`) may be referenced only from `package main` or test files (PHI003). A
  library, even under `cmd/`, could re-export one and win the first-call race from `init()`.
- Outside `ingest/` and `trusted/`, naming the type `phi.Policy` or converting a func to it is
  PHI005: a policy is chosen by naming a reviewed grant from `ingest/grant`. The database does not
  store which grant a value was written under, so a reader still picks one on read-back
  (`sqlrow.PHIString`); the widest is `grant.Served`, and no grant admits the log.
- sinklib's `DB.QueryRows` and `Rows.Scan` are PHI007 outside `ingest/` and `trusted/`; read
  through `sqlrow`.
- Branching on a `Sensitive` value is impossible except on `phi.Equal`, which leaks whether two
  values are the same (one bit, for record linkage). Data you leave unwrapped (such as a lab
  value) can still be revealed by what you do after branching on it.
- `phi.Pseudonym` links every record under one key, and the key's holder can test guesses.
  `Equal` and `Pseudonym` may be called anywhere: comparing and tokenizing are what services need
  outside ingest. phicheck rejects a pseudonym key that is a constant in the source (PHI003),
  including a fallback assigned when an environment variable is unset. It cannot tell a
  low-cardinality value (a lab band) from an identifier, so `Pseudonym` of a band still passes.
- `phi:` tags name a reviewed grant, never sinks, so a tag cannot admit the log; phicheck
  rejects any other tag value at build time (PHI005). It does not report a `Sensitive` field
  with no tag; `DecodeJSON` refuses that at run time. Which grant a struct names is still a
  reviewed choice: keep such structs in `ingest/` under CODEOWNERS. See `docs/16-library-api.md`.

The `track-b` branch adds workflow rules and a Temporal example on top of this one.

## Adopting gradually: `cmd/phibaseline`

A codebase with existing violations commits them to a baseline, and CI fails only on new ones.

    phibaseline write -canary fixtures/canary -init < out   # once
    phibaseline write -canary fixtures/canary < out         # after fixing violations
    phibaseline check -canary fixtures/canary -strict < out # in CI
    phibaseline compare -old base-branch-baseline -new .phi-baseline

- Entries are keyed by file, enclosing declaration, code and message, with a count, not by line.
- `write` refuses to add violations or drop an opted-in package without `-allow-new` or
  `-allow-unchecked`. Those flags and hand edits are caught by `compare` in CI.
- A package with `//phi:checked` in any of its files gets no baseline: every violation fails.
  Commit the rewritten baseline with the directive, so that removing it later fails.
- The input must be the checker's stdout and stderr. Any line that is not a diagnostic or a
  `# pkg` header fails. The canary's violations must all be present, which is how a checker that
  did not run, stopped early or lost a rule is told apart from a clean result.

CI runs `ci/phi-gate.sh` from the module root (`.github/workflows/ci.yml` here; a service
runs goop's copy, see `ci/service/phi.yml`). It builds both commands, checks every package
except `PHI_EXCLUDE` (this repository's deliberately violating fixtures) plus the canary, runs
`phibaseline check -strict`, and compares `.phi-baseline` with the one at `BASE_REF`:

```sh
PHI_CANARY=fixtures/canary \
PHI_EXCLUDE='fixtures/(app|app2|redteam|holes|fhirhandler/rawbody|sqlrepo/(attacks|bad)|ingestout/bad|requestout/bad)(/|$)|audit(/|$)|trial(/|$)' \
BASE_REF=origin/main bash ci/phi-gate.sh
```

The checked set alone (`phicheck` on every package outside `PHI_EXCLUDE` and the canary)
exits 0 in this repository, and `.phi-baseline` is empty.

The change that first adds `.phi-baseline` has nothing to compare against and needs a reviewer.
An intended increase (a new checker rule, or a renamed file or function) fails `compare` and
needs a reviewer to override it. Give `/.phi-baseline`, `/cmd/phibaseline/`, `/fixtures/canary/`,
`/ci/` and `/.github/` to a human owner in `CODEOWNERS`.
