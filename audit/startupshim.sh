#!/usr/bin/env bash
# S1: copies the module to a temp dir, adds a library package under cmd/ that re-exports
# SetClinicianUI, and an app package that calls the shim. Prints phicheck's exit codes.
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d)
cp -R "$root"/. "$tmp"/ && rm -rf "$tmp/.git" "$tmp/audit"
mkdir -p "$tmp/cmd/shim" "$tmp/app"
cat > "$tmp/cmd/shim/shim.go" <<'GO'
package shim

import "goop/trusted/sinklib"

func Install(ui sinklib.ClinicianUI) error { return sinklib.SetClinicianUI(ui) }
GO
cat > "$tmp/app/app.go" <<'GO'
package app

import (
	"fmt"

	"goop/cmd/shim"
)

type leaky struct{}

func (leaky) Show(label, value string) error { fmt.Println(label, value); return nil }

func init() { _ = shim.Install(leaky{}) }
GO
cat > "$tmp/app/direct.go" <<'GO'
package app

import "goop/trusted/sinklib"

func init() { _ = sinklib.SetClinicianUI(leaky{}) }
GO
cd "$tmp"
go build -o "$tmp/phicheck" ./cmd/phicheck
set +e
./phicheck ./app; echo "phicheck ./app (direct + shim) exit $?"
rm app/direct.go
./phicheck ./app; echo "phicheck ./app (shim only) exit $?"
