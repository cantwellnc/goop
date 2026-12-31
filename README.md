# goop: PHI discipline (Track A)

A way to keep PHI out of logs and other untrusted sinks in ordinary Go. No workflow
framework, no runtime. The code you ship uses the standard library only; the checker
is built on `golang.org/x/tools/go/analysis`.

## What you adopt

| Path | What it is |
| --- | --- |
| `trusted/phi` | `Sensitive[T]`: a value with a policy and a default. `Equal` compares two values. `Pseudonym` is a keyed HMAC token, safe to log (key set once at start-up with `SetPseudonymKey`). `DecodeJSON` decodes a body into `Sensitive` fields whose `phi:"sink,..."` tags name their sinks (ingest only) |
| `trusted/sinklib` | The only way PHI leaves: typed log, clinician-UI, JSON/HTML response and database sinks. `Log` goes to stdout unless a `LogDestination` is registered at start-up. `WriteJSON` writes an object; `WriteJSONValue` writes any `JSONValue` (`ValArr`, `ValStrs`, `ValPHI`, ...) |
| `ingest/` | Where `Sensitive` values are created. `ingest/fhir`, `ingest/sqlrow` (database reads). `ingest/fake` is a stub; `ingest/fake/json.go` shows `DecodeJSON` |
| `ingest/grant` | The reviewed, named policies (`ClinicianOnly`, `Stored`, `Served`) that adapters seal under. Services name one; they never write a `phi.Policy` |
| `checker/` | Analyzer for PHI001 to PHI005, PHI007 and PHI008 (`checker.Analyzer`); PHI006 is reserved |
| `cmd/phicheck` | Its command: standalone or `go vet -vettool` |
| `CODEOWNERS` | Protects the trusted code and the checker |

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

Copy `trusted/` and `ingest/` into your module and change their `goop/` imports to
your module path. Build the checker from this repository and run it in your module:

    go build -o /usr/local/bin/phicheck ./cmd/phicheck   # here
    phicheck ./...                                       # there

Exit status is 0 when clean, 1 with diagnostics and 2 when something cannot be
checked. Each diagnostic is `file:line:col: CODE message`. Paths are derived from the
analyzed module and can be overridden:

| Flag | Default |
| --- | --- |
| `-phi` | `<module>/trusted/phi` |
| `-trusted` (replaces the list) | `<module>/trusted/phi`, `<module>/trusted/sinklib` |
| `-ingest` (replaces the list; packages below these may mint PHI) | `<module>/ingest` |
| `-module` | the analyzed module |
| `-tags` | none |

`go vet -vettool=$(which phicheck) ./...` also works. Flags are then spelled
`-phicheck.ingest=...`. Gate CI on the standalone command, because `go vet`:

- never visits a directory whose files are all excluded by build constraints;
- prints its own `# package` lines, may repeat a diagnostic, and omits the column
  for code under a `//line` directive without one;
- does not check that the `-phi` package exists, so a wrong path passes everything.

## Limits

- The guarantee is enforced by a checker, not proved. Say so.
- The checker follows types, not data flow. Runtime redaction is defense in depth only.
- A new sink or policy in trusted code is a security decision the checker cannot judge.
- Calls into other packages of your module are trusted because those packages are
  checked too. Run it on `./...`. A nested module under your module path is not covered
  by `./...`, yet calls into it are treated the same way.
- Files excluded by build constraints are checked together with the rest of their
  directory. Per-platform files that declare the same names therefore fail the run.
- cgo outside trusted packages fails the run. `fixtures/redteam/cgo` is such a case, so
  `phicheck ./...` exits 2 in this repository.
- Passing PHI to any interface method is reported, including your own repository or store
  interfaces. Use a concrete type, or a sink in `sinklib`.
- PHI007 forbids `database/sql` `Scan` outside `ingest/` and `trusted/`, so a PHI column is read
  through `ingest/sqlrow`. It cannot tell PHI columns from others, so every raw `Scan` in
  application code is reported; it does not cover other database libraries (sqlx, ORMs) or
  driver-level access.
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
  `phi:` tags on an ingest struct choose policies, as `phi.AllowOnly` does, and the checker cannot
  judge them. See `docs/16-library-api.md`.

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

CI script, run from the module root:

```sh
#!/usr/bin/env bash
set -euo pipefail
tmp=$(mktemp -d)
go build -o "$tmp/phicheck" ./cmd/phicheck          # not `go run`: it adds lines to stderr
go build -o "$tmp/phibaseline" ./cmd/phibaseline

# Every package, as module-relative directories, minus this repository's deliberately
# violating fixtures. Real code must not import what is left out.
bad='fixtures/(app|app2|redteam|holes|fhirhandler/rawbody|sqlrepo/attacks|sqlrepo/bad)(/|$)|audit(/|$)'
pkgs=$(go list -f '{{.ImportPath}}' ./... | sed -n 's|^goop/|./|p' | grep -Ev "^\./($bad|fixtures/canary$)")
deps=$(go list -deps -test $pkgs)
if grep -Eq "^goop/$bad" <<<"$deps"; then echo "checked code imports an excluded fixture"; exit 1; fi

# phicheck prints nothing unless every package was checked, so the canary's lines prove it ran
# to completion with its rules intact.
# The exit status is ignored on purpose; the output is what gets judged.
"$tmp/phicheck" $pkgs ./fixtures/canary >"$tmp/out" 2>&1 || true
"$tmp/phibaseline" check -strict -canary fixtures/canary <"$tmp/out"

git show "origin/${BASE_BRANCH:-main}:.phi-baseline" >"$tmp/base"   # fails the job if absent
"$tmp/phibaseline" compare -old "$tmp/base" -new .phi-baseline
```

The change that first adds `.phi-baseline` has nothing to compare against and needs a reviewer.
An intended increase (a new checker rule, or a renamed file or function) fails `compare` and
needs a reviewer to override it. Give `/.phi-baseline`, `/cmd/phibaseline/`, `/fixtures/canary/`
and the CI script and workflow to a human owner in `CODEOWNERS`.
