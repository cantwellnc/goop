#!/usr/bin/env bash
# Run goop's PHI gate on a copy of careview outside the goop repository (the gate refuses
# a replace directive that points into the service's own repository).
set -euo pipefail
goop=$(cd "$(dirname "$0")/../../.." && pwd -P)
d=$(mktemp -d)/careview
mkdir -p "$d"
(cd "$goop/examples/careview" && tar --exclude=./trial -cf - .) | (cd "$d" && tar -xf -)
cd "$d"
go mod edit -replace "github.com/cantwellnc/goop=$goop"
git init -q && git add -A && git -c user.name=gate -c user.email=gate@localhost commit -qm base
PHI_CANARY=internal/phicanary BASE_REF=HEAD bash "$(go list -m -f '{{.Dir}}' github.com/cantwellnc/goop)/ci/phi-gate.sh"
