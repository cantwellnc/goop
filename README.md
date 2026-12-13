# goop: PHI discipline (Track A)

A way to keep PHI out of logs and other untrusted sinks in ordinary Go. No workflow
framework, no runtime, standard library only.

## What you adopt

| Path | What it is |
| --- | --- |
| `trusted/phi` | `Sensitive[T]`: a value with a policy and a default |
| `trusted/sinklib` | The only way PHI leaves: typed log and clinician-UI sinks |
| `ingest/` | Where `Sensitive` values are created. `ingest/fake` is a stub |
| `cmd/phicheck` | Checker for PHI001 to PHI005 |
| `CODEOWNERS` | Protects the trusted code and the checker |

## Try it

    go test ./...
    go run ./cmd/phicheck ./fixtures/good   # exit 0
    go run ./cmd/phicheck ./fixtures/app    # 12 diagnostics, exit 1

## Limits

- The guarantee is enforced by a checker, not proved. Say so.
- The checker follows types, not data flow. Runtime redaction is defense in depth only.
- A new sink or policy in trusted code is a security decision the checker cannot judge.
- The module path `goop/` is hardcoded in the checker, and it checks one directory at a time.
  Both need fixing before another project can use it as is.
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
# violating fixtures. Real code must not import what is left out.
bad='fixtures/(app|app2|redteam)(/|$)'
pkgs=$(go list -f '{{.ImportPath}}' ./... | sed -n 's|^goop/|./|p' | grep -Ev "^\./($bad|fixtures/canary$)")
deps=$(go list -deps -test $pkgs)
if grep -Eq "^goop/$bad" <<<"$deps"; then echo "checked code imports an excluded fixture"; exit 1; fi

# Canary last: phicheck stops at the first error, so its lines prove it got to the end.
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
