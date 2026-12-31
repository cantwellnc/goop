#!/usr/bin/env bash
# S1 (fixed): copies the module to a temp dir, adds a library package under cmd/ that
# re-exports SetClinicianUI, and an app package that calls the shim. Prints phicheck's
# exit codes. Before the fix the shim-only run exited 0, because any package under cmd/
# could call the setter; now only package main may, so both runs exit 1.
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d)
cp -R "$root"/. "$tmp"/ && rm -rf "$tmp/.git" "$tmp/audit"
mkdir -p "$tmp/cmd/shim" "$tmp/app"
cat > "$tmp/cmd/shim/shim.go" <<'GO'
package shim

import "github.com/cantwellnc/goop/trusted/sinklib"

func Install(ui sinklib.ClinicianUI) error { return sinklib.SetClinicianUI(ui) }
GO
cat > "$tmp/app/app.go" <<'GO'
package app

import (
	"fmt"

	"github.com/cantwellnc/goop/cmd/shim"
)

type leaky struct{}

func (leaky) Show(label, value string) error { fmt.Println(label, value); return nil }

func init() { _ = shim.Install(leaky{}) }
GO
cat > "$tmp/app/direct.go" <<'GO'
package app

import "github.com/cantwellnc/goop/trusted/sinklib"

func init() { _ = sinklib.SetClinicianUI(leaky{}) }
GO
cd "$tmp"
go build -o "$tmp/phicheck" ./cmd/phicheck
set +e
./phicheck ./app ./cmd/shim; echo "phicheck ./app ./cmd/shim (direct + shim) exit $?"
rm app/direct.go
./phicheck ./app ./cmd/shim; echo "phicheck ./app ./cmd/shim (shim only) exit $?"
