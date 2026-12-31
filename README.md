# goop: PHI discipline (Track A)

A way to keep PHI out of logs and other untrusted sinks in ordinary Go. No workflow
framework, no runtime. The code you ship uses the standard library only; the checker
is built on `golang.org/x/tools/go/analysis`.

## What you adopt

| Path | What it is |
| --- | --- |
| `trusted/phi` | `Sensitive[T]`: a value with a policy and a default |
| `trusted/sinklib` | The only way PHI leaves: typed log and clinician-UI sinks. `Log` goes to stdout unless a `LogDestination` is registered at start-up |
| `ingest/` | Where `Sensitive` values are created. `ingest/fake` is a stub |
| `checker/` | Analyzer for PHI001 to PHI005, PHI007 and PHI008 (`checker.Analyzer`); PHI006 is reserved |
| `cmd/phicheck` | Its command: standalone or `go vet -vettool` |
| `CODEOWNERS` | Protects the trusted code and the checker |

## Try it

    go test ./...
    go run ./cmd/phicheck ./fixtures/good   # exit 0
    go run ./cmd/phicheck ./fixtures/app    # 12 diagnostics, exit 1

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
| `-ingest` (replaces the list; these packages and those below them may mint PHI and read raw input) | `<module>/ingest` |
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
- PHI008 forbids reading the body of an `*http.Request` (`r.Body`, `GetBody`, multipart and
  post-form access, `httputil.DumpRequest`) outside `ingest/` and `trusted/`, so bodies enter
  through an adapter such as `fhir.FromRequest`. It does not cover `r.FormValue`/`ParseForm`
  (they also read the URL query), the URL itself, or any non-`net/http` input. Neither rule
  checks test files. See `docs/14-closing-holes.md`.
- Branching on a `Sensitive` value is impossible, but data you leave unwrapped
  (such as a lab value) can still be revealed by what you do after branching on it.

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
# violating fixtures and the trial services (trial/ keeps its drafts' violations on purpose).
# Real code must not import what is left out.
bad='(fixtures/(app|app2|redteam|holes|fhirhandler/rawbody|sqlrepo/(attacks|bad))|trial)(/|$)'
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
