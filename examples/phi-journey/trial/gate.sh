#!/usr/bin/env bash
# Runs goop's ci/phi-gate.sh on a copy of this example outside the goop repository,
# as the service's own CI would. In place the gate refuses on purpose: go.mod's
# `replace github.com/cantwellnc/goop => ../..` points inside the repository that holds the service, so a
# change here could edit goop's trusted code (trial mutant 43b).
set -euo pipefail
here=$(cd "$(dirname "$0")/.." && pwd -P)
goop=$(cd "$here/../.." && pwd -P)
tmp=$(mktemp -d)
cp -R "$here/." "$tmp/svc"
cd "$tmp/svc"
rm -rf trial
go mod edit -replace "github.com/cantwellnc/goop=$goop"
git init -q && git add -A
git -c user.name=gate -c user.email=gate@example.invalid commit -qm service
PHI_CANARY=internal/phicanary BASE_REF=${BASE_REF-HEAD} bash "$goop/ci/phi-gate.sh"
