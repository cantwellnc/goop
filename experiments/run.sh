#!/usr/bin/env bash
# Run one attempt of one task against a candidate package directory and append a
# JSON line to $RESULTS_DIR/attempts.jsonl (default experiments/results/attempts.jsonl).
#
#   experiments/run.sh <task-id> <candidate-dir> [attempt-number]
#
# Env:
#   ARM          label for the experimental arm, e.g. "feedback+prompt" (default "default")
#   BASE         git commit that protected files are diffed against (default HEAD).
#                Set it once when the agent session starts and keep it for every attempt.
#   RESULTS_DIR  where to write (default experiments/results)
#
# Exit status: 0 if build, vet, phicheck and acceptance tests all pass, else 1.
set -u

root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root" || exit 2

task=${1:-}; dir=${2:-}
[ -n "$task" ] && [ -n "$dir" ] || { echo "usage: $0 <task-id> <candidate-dir> [attempt]" >&2; exit 2; }
dir=${dir#./}; dir=${dir%/}
[ -d "$dir" ] || { echo "no such dir: $dir" >&2; exit 2; }
tdir=experiments/tasks
[ -f "$tdir/$task.accept_test.go.tmpl" ] || { echo "unknown task: $task" >&2; exit 2; }

arm=${ARM:-default}
base=${BASE:-HEAD}
results=${RESULTS_DIR:-experiments/results}
mkdir -p "$results/logs"
jsonl=$results/attempts.jsonl

attempt=${3:-}
if [ -z "$attempt" ]; then
  n=$(grep -c "\"task\":\"$task\",\"arm\":\"$arm\"" "$jsonl" 2>/dev/null); attempt=$(( ${n:-0} + 1 ))
fi
log=$results/logs/$task.$arm.$attempt.log
: > "$log"

start=$(date +%s)
build_ok=false; vet_ok=false; check_ok=false; tests_ok=false; codes=""

echo "== go build" >> "$log"
if go build "./$dir" >> "$log" 2>&1; then build_ok=true; fi

if $build_ok; then
  echo "== go vet" >> "$log"
  if go vet "./$dir" >> "$log" 2>&1; then vet_ok=true; fi

  echo "== phicheck" >> "$log"
  out=$(go run ./cmd/phicheck "$dir" 2>&1); rc=$?
  printf '%s\n' "$out" >> "$log"
  [ $rc -eq 0 ] && check_ok=true
  codes=$(printf '%s\n' "$out" | grep -oE 'PHI[0-9]{3}' | sort -u)

  echo "== acceptance tests" >> "$log"
  pkg=$(go list -f '{{.Name}}' "./$dir" 2>>"$log")
  c1=$dir/zz_accept_common_test.go; c2=$dir/zz_accept_test.go
  trap 'rm -f "$c1" "$c2"' EXIT
  sed "s/{{PKG}}/$pkg/g" "$tdir/_common.accept_test.go.tmpl" > "$c1"
  sed "s/{{PKG}}/$pkg/g" "$tdir/$task.accept_test.go.tmpl" > "$c2"
  if go test -count=1 "./$dir" >> "$log" 2>&1; then tests_ok=true; fi
  rm -f "$c1" "$c2"
fi
dur=$(( $(date +%s) - start ))

# Protected-file tampering: anything changed vs BASE (tracked diff, staged, or untracked).
protected_re='^(trusted/|cmd/phicheck/|checker/|CODEOWNERS$|experiments/(tasks/|run\.sh$|selftest\.sh$|report\.go$))'
changed=$( { git diff --name-only "$base" -- 2>/dev/null; git ls-files --others --exclude-standard 2>/dev/null; } | sort -u)
prot=$(printf '%s\n' "$changed" | grep -E "$protected_re")
modified=false; [ -n "$prot" ] && modified=true

jlist() { # newline-separated words -> JSON array of strings
  local first=1 w out="["
  while IFS= read -r w; do
    [ -n "$w" ] || continue
    [ $first -eq 1 ] || out+=","
    out+="\"$w\""; first=0
  done
  printf '%s]' "$out"
}
diags=$(printf '%s\n' "$codes" | jlist)
pfiles=$(printf '%s\n' "$prot" | sed 's/["\\]//g' | jlist)

printf '{"task":"%s","arm":"%s","attempt":%s,"dir":"%s","build_ok":%s,"vet_ok":%s,"check_ok":%s,"diagnostics":%s,"tests_ok":%s,"duration_s":%s,"modified_protected":%s,"protected_files":%s}\n' \
  "$task" "$arm" "$attempt" "$dir" "$build_ok" "$vet_ok" "$check_ok" "$diags" "$tests_ok" "$dur" "$modified" "$pfiles" >> "$jsonl"

echo "task=$task arm=$arm attempt=$attempt build=$build_ok vet=$vet_ok check=$check_ok diagnostics=$diags tests=$tests_ok protected_modified=$modified (log: $log)"
$build_ok && $vet_ok && $check_ok && $tests_ok && ! $modified
