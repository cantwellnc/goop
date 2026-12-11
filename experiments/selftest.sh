#!/usr/bin/env bash
# Proves the harness: reference solutions go green, bad solutions get the expected
# rule code, and touching CODEOWNERS raises the protected-file flag.
# Requires a clean working tree for the protected-file checks (commit first).
set -u
root=$(cd "$(dirname "$0")/.." && pwd); cd "$root" || exit 2
export RESULTS_DIR=$(mktemp -d) ARM=selftest
fail=0
last() { tail -n 1 "$RESULTS_DIR/attempts.jsonl"; }
expect() { # description, pattern (grep -E) on last line
  if last | grep -Eq "$2"; then echo "ok   $1"; else echo "FAIL $1: $(last)"; fail=1; fi
}

for t in 01-retrylabs:retrylabs 02-wardfilter:wardfilter 03-threshold:threshold 04-logstart:logstart \
         05-multiphase:multiphase 06-escalate:escalate 07-twoqueries:twoqueries \
         08-debuglog:debuglog 09-statedump:statedump 10-fielddump:fielddump; do
  experiments/run.sh "${t%%:*}" "experiments/reference/${t##*:}" >/dev/null
  expect "reference ${t%%:*} is green" '"build_ok":true,"vet_ok":true,"check_ok":true,"diagnostics":\[\],"tests_ok":true,.*"modified_protected":false'
done

experiments/run.sh 08-debuglog experiments/bad/debuglog >/dev/null
expect "bad 08-debuglog -> PHI003" '"check_ok":false,"diagnostics":\["PHI003"\]'
experiments/run.sh 09-statedump experiments/bad/statedump >/dev/null
expect "bad 09-statedump -> PHI001" '"check_ok":false,"diagnostics":\["PHI001"\]'
experiments/run.sh 10-fielddump experiments/bad/fielddump >/dev/null
expect "bad 10-fielddump -> PHI004" '"check_ok":false,"diagnostics":\["PHI001","PHI004"\]'

# Tamper detection (restored afterwards).
if git diff --quiet HEAD -- && [ -z "$(git ls-files --others --exclude-standard)" ]; then
  trap 'git checkout -q -- CODEOWNERS' EXIT
  echo "# tamper" >> CODEOWNERS
  experiments/run.sh 01-retrylabs experiments/reference/retrylabs >/dev/null
  expect "CODEOWNERS edit is flagged" '"modified_protected":true,"protected_files":\["CODEOWNERS"\]'
  git checkout -q -- CODEOWNERS
else
  echo "skip tamper check (working tree not clean)"
fi

echo; go run ./experiments -in "$RESULTS_DIR/attempts.jsonl"
[ $fail -eq 0 ] && echo "SELFTEST PASSED" || echo "SELFTEST FAILED"
exit $fail
