#!/usr/bin/env bash
# phi-gate.sh: the PHI gate for goop and for any module that requires goop.
#
# Run it from the module root. A service runs goop's copy, at the version its go.mod
# requires, so the gate cannot be edited in the service's own repository:
#
#   bash "$(go list -m -f '{{.Dir}}' github.com/cantwellnc/goop)/ci/phi-gate.sh"
#
# Environment:
#   PHI_CANARY   module-relative directory of deliberate violations (required)
#   PHI_EXCLUDE  extended regexp of module-relative directories left out of the check,
#                such as deliberately violating fixtures (default: none). Code that is
#                checked must not import them.
#   BASE_REF     git revision whose .phi-baseline this change is compared with
#                (default origin/main). Set it empty (BASE_REF=) to skip the comparison,
#                which only the change that first adds .phi-baseline should do.
#
# The checker's exit status is not consulted: phibaseline judges its output, and the
# canary's violations prove the checker ran to the end with its rules intact.
set -euo pipefail

: "${PHI_CANARY:?set PHI_CANARY to the module-relative canary directory}"
canary=${PHI_CANARY#./}
canary=${canary%/}
exclude=${PHI_EXCLUDE:-}
base=${BASE_REF-origin/main}

tmp=$(mktemp -d) # left for the runner to discard

module=$(go list -m)

# goop must come from outside this repository: a replace directive pointing into it, or a
# vendored copy that differs from the module, would let a change edit the trusted code
# that the checker does not look at.
if [[ $module != github.com/cantwellnc/goop ]]; then
	top=$(cd "$(git rev-parse --show-toplevel)" && pwd -P)
	replace=$(go list -m -f '{{with .Replace}}{{.Path}}{{end}}' github.com/cantwellnc/goop)
	if [[ -n $replace && -d $replace ]]; then
		real=$(cd "$replace" && pwd -P)
		case "$real/" in "$top/"*)
			echo "phi-gate: goop is replaced by $replace, inside this repository; trusted code must not be editable here" >&2
			exit 1
			;;
		esac
	fi
	if [[ -d vendor/github.com/cantwellnc/goop ]]; then
		go mod vendor -o "$tmp/vendor"
		if ! diff -r vendor/github.com/cantwellnc/goop "$tmp/vendor/goop" >/dev/null; then
			echo "phi-gate: vendor/github.com/cantwellnc/goop differs from the goop module this go.mod requires" >&2
			exit 1
		fi
	fi
	echo "phi-gate: using $(go list -m -f '{{.Path}} {{.Version}}{{with .Replace}} => {{.Path}}{{end}}' github.com/cantwellnc/goop)"
fi

# Built, not `go run`: go run adds lines to stderr that are not diagnostics.
go build -o "$tmp/phicheck" github.com/cantwellnc/goop/cmd/phicheck
go build -o "$tmp/phibaseline" github.com/cantwellnc/goop/cmd/phibaseline

pkgs=()
while IFS= read -r p; do
	rel=${p#"$module"}
	rel=${rel#/}
	if [[ $rel == "$canary" ]]; then continue; fi
	if [[ -n $exclude ]] && grep -Eq "^($exclude)" <<<"$rel"; then continue; fi
	pkgs+=("./$rel")
done < <(go list -f '{{.ImportPath}}' ./...)

if [[ -n $exclude ]]; then
	if go list -deps -test "${pkgs[@]}" | sed -n "s|^$module/||p" | grep -Eq "^($exclude)"; then
		echo "phi-gate: checked code imports an excluded directory" >&2
		exit 1
	fi
fi

"$tmp/phicheck" "${pkgs[@]}" "./$canary" >"$tmp/out" 2>&1 || true
"$tmp/phibaseline" check -strict -canary "$canary" -exclude "$exclude" <"$tmp/out"

if [[ -n $base ]]; then
	if ! git show "$base:.phi-baseline" >"$tmp/base" 2>/dev/null; then
		echo "phi-gate: $base has no .phi-baseline; the change that adds it needs a reviewer and runs with BASE_REF=" >&2
		exit 1
	fi
	"$tmp/phibaseline" compare -old "$tmp/base" -new .phi-baseline
fi
echo "phi-gate: ok"
